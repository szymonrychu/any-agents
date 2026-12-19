// Package resources serves the settings (contract.Resources): the kinds of the allow list in
// internal/kube, read and written straight in Kubernetes with the dynamic client, so that a
// field this code does not know passes through untouched and the form schema is the one the
// cluster serves.
//
// New(Options) returns the Service; it has no background loop. Options: Access (the dynamic
// access of internal/kube), Pool (the event log), Namespaces (where objects may be read and
// written, the first one is where used_by looks first), AgentNamespace (where the Agents live,
// for references that name an agent without a namespace) and Log.
//
// Every write goes through a server-side dry run when asked, needs the resourceVersion of the
// object it replaces, and is refused with managed_by_code when git or helm manages the object.
// The event of a write is stored after the cluster accepted it: Kubernetes and Postgres have no
// common transaction, so a failure to store the event is logged and the write stands.
package resources

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8sjson "k8s.io/apimachinery/pkg/util/json"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

// maxBody bounds the object or YAML of one write.
const maxBody = 1 << 20

// Options configures New.
type Options struct {
	Access         *kube.Access
	Pool           *pgxpool.Pool
	Namespaces     []string
	AgentNamespace string
	// DiscoveryNamespaces are the namespaces where ExposedSecretList may list Secrets.
	DiscoveryNamespaces []string
	Log                 *slog.Logger
}

// Service implements contract.Resources.
type Service struct {
	Options

	mu   sync.Mutex
	scan *usageScan
}

// usageTTL is how long a finished used-by scan answers reads.
const usageTTL = 5 * time.Second

type usageScan struct {
	done chan struct{}
	at   time.Time
	out  map[string][]contract.ObjectRef
	err  error
}

var _ contract.Resources = (*Service)(nil)

// New checks the options and returns the service.
func New(o Options) (*Service, error) {
	if o.Access == nil || o.Pool == nil || len(o.Namespaces) == 0 || o.AgentNamespace == "" {
		return nil, errors.New("resources: Access, Pool, Namespaces and AgentNamespace are required")
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{Options: o}, nil
}

type target struct {
	kind kube.Kind
	srv  kube.Served
	ns   string // empty for a cluster-scoped kind
}

func (s *Service) namespaced(ns string) bool { return slices.Contains(s.Namespaces, ns) }

// served finds a kind of the allow list and how the cluster serves it.
func (s *Service) served(ctx context.Context, kindID string) (kube.Kind, kube.Served, error) {
	k, ok := kube.KindByID(kindID)
	if !ok {
		return kube.Kind{}, kube.Served{}, ops.NotFound("unknown kind %q", kube.Safe(kindID))
	}
	srv, err := s.Access.Served(ctx, k)
	if err != nil {
		return kube.Kind{}, kube.Served{}, kube.Translate(err)
	}
	return k, srv, nil
}

func (s *Service) resolve(ctx context.Context, kindID, namespace, name string) (target, error) {
	k, srv, err := s.served(ctx, kindID)
	if err != nil {
		return target{}, err
	}
	t := target{kind: k, srv: srv}
	switch {
	case srv.Namespaced && namespace == "_":
		return target{}, ops.Invalid("%s is namespaced: give a namespace", k.Kind)
	case srv.Namespaced && !s.namespaced(namespace):
		return target{}, ops.Forbidden("the console serves no objects in namespace %q", kube.Safe(namespace))
	case !srv.Namespaced && namespace != "_" && namespace != "":
		return target{}, ops.Invalid("%s is cluster-scoped: the namespace is _", k.Kind)
	case srv.Namespaced:
		t.ns = namespace
	}
	if name != "" {
		if errs := validation.IsDNS1123Subdomain(name); len(errs) > 0 {
			return target{}, ops.Invalid("%q is not a valid object name", kube.Safe(name))
		}
	}
	return t, nil
}

// ResourceKindList lists the kinds of the allow list that the cluster serves, and Secrets.
func (s *Service) ResourceKindList(ctx context.Context, _ contract.ResourceKindListIn) (ops.List[contract.ResourceKind], error) {
	out := ops.List[contract.ResourceKind]{Items: []contract.ResourceKind{}}
	for _, k := range kube.Kinds {
		srv, err := s.Access.Served(ctx, k)
		if errors.Is(err, kube.ErrNotServed) {
			continue
		}
		if err != nil {
			return out, kube.Translate(err)
		}
		out.Items = append(out.Items, contract.ResourceKind{
			ID: k.ID, Group: k.Group, Version: srv.GVR.Version, Kind: k.Kind, Title: k.Title, Section: string(k.Section),
			Writable: true, Namespaced: srv.Namespaced,
		})
	}
	out.Items = append(out.Items, contract.ResourceKind{
		ID: kube.SecretsID, Version: "v1", Kind: "Secret", Title: "Secrets (names and keys only)", Section: string(kube.SectionConsole), Namespaced: true,
	})
	return out, nil
}

// ResourceSchemaGet returns the schema of the served CRD.
func (s *Service) ResourceSchemaGet(ctx context.Context, in contract.ResourceKindIn) (contract.ResourceSchema, error) {
	if in.Kind == kube.SecretsID {
		return contract.ResourceSchema{Kind: in.Kind, Schema: map[string]any{"type": "object", "description": "A Secret as the console shows it: names and keys only.",
			"properties": map[string]any{"keys": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}}}, nil
	}
	_, srv, err := s.served(ctx, in.Kind)
	if err != nil {
		return contract.ResourceSchema{}, err
	}
	return contract.ResourceSchema{Kind: in.Kind, Schema: srv.Schema}, nil
}

type cursor struct {
	NS   int    `json:"n"`
	Cont string `json:"c,omitempty"`
}

func decodeCursor(c string) (cursor, error) {
	if c == "" {
		return cursor{}, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(c)
	var cur cursor
	if err != nil || json.Unmarshal(raw, &cur) != nil || cur.NS < 0 {
		return cursor{}, ops.Invalid("the cursor is not valid")
	}
	return cur, nil
}

func (c cursor) String() string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

// ResourceList lists the objects of a kind in the namespaces the console serves.
func (s *Service) ResourceList(ctx context.Context, in contract.ResourceListIn) (ops.List[contract.Resource], error) {
	out := ops.List[contract.Resource]{Items: []contract.Resource{}}
	if in.Kind == kube.SecretsID {
		return out, ops.Forbidden("secrets are never listed: open one that an object refers to")
	}
	k, srv, err := s.served(ctx, in.Kind)
	if err != nil {
		return out, err
	}
	namespaces := []string{""}
	if srv.Namespaced {
		namespaces = s.Namespaces
		if in.Namespace != "" {
			if !s.namespaced(in.Namespace) {
				return out, ops.Forbidden("the console serves no objects in namespace %q", kube.Safe(in.Namespace))
			}
			namespaces = []string{in.Namespace}
		}
	}
	cur, err := decodeCursor(in.Cursor)
	if err != nil {
		return out, err
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	idx, cont := cur.NS, cur.Cont
	var objs []*unstructured.Unstructured
	for idx < len(namespaces) && len(objs) < limit {
		list, err := s.Access.List(ctx, srv, namespaces[idx], int64(limit-len(objs)), cont)
		if err != nil {
			return out, kube.Translate(err)
		}
		for i := range list.Items {
			objs = append(objs, &list.Items[i])
		}
		if list.GetContinue() != "" {
			cont = list.GetContinue()
			break
		}
		idx, cont = idx+1, ""
	}
	if idx < len(namespaces) {
		out.NextCursor = cursor{NS: idx, Cont: cont}.String()
	}
	if len(objs) == 0 {
		return out, nil
	}
	used, err := s.usedBy(ctx)
	if err != nil {
		return out, err
	}
	for _, o := range objs {
		r, err := view(k, o, used[refKey(k.ID, o.GetNamespace(), o.GetName())])
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, r)
	}
	return out, nil
}

// ExposedSecretList lists the Secrets labelled for discovery, by name and key names, in the
// namespaces where discovery is on. The cursor is this service's own {namespace index, last name},
// never a Kubernetes continue token, which could name a Secret that is not labelled.
func (s *Service) ExposedSecretList(ctx context.Context, in contract.ExposedSecretListIn) (ops.List[contract.ExposedSecret], error) {
	out := ops.List[contract.ExposedSecret]{Items: []contract.ExposedSecret{}}
	namespaces := s.DiscoveryNamespaces
	if in.Namespace != "" {
		if !s.namespaced(in.Namespace) {
			return out, ops.Forbidden("the console serves no objects in namespace %q", kube.Safe(in.Namespace))
		}
		if !slices.Contains(s.DiscoveryNamespaces, in.Namespace) {
			return out, ops.Forbidden("secret discovery is not enabled in namespace %q", kube.Safe(in.Namespace))
		}
		namespaces = []string{in.Namespace}
	}
	cur, err := decodeCursor(in.Cursor)
	if err != nil {
		return out, err
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	for idx, after := cur.NS, cur.Cont; idx < len(namespaces); idx, after = idx+1, "" {
		shapes, err := s.Access.ListSecretShapes(ctx, namespaces[idx])
		switch {
		case errors.Is(err, kube.ErrSecretsNotListable):
			return out, ops.Forbidden("%s", err.Error())
		case errors.Is(err, kube.ErrSecretListChanged):
			return out, ops.Unavailable("%s", err.Error())
		case err != nil:
			return out, err
		}
		for _, sh := range shapes {
			if sh.Name <= after {
				continue
			}
			if len(out.Items) == limit {
				out.NextCursor = cursor{NS: idx, Cont: after}.String()
				return out, nil
			}
			out.Items = append(out.Items, contract.ExposedSecret{Name: sh.Name, Namespace: sh.Namespace, Keys: sh.Keys})
			after = sh.Name
		}
	}
	return out, nil
}

// ResourceGet reads one object.
func (s *Service) ResourceGet(ctx context.Context, in contract.ResourceIn) (contract.Resource, error) {
	if in.Kind == kube.SecretsID {
		return s.secret(ctx, in)
	}
	t, err := s.resolve(ctx, in.Kind, in.Namespace, in.Name)
	if err != nil {
		return contract.Resource{}, err
	}
	o, err := s.Access.Get(ctx, t.srv, t.ns, in.Name)
	if err != nil {
		return contract.Resource{}, kube.Translate(err)
	}
	return s.viewWithUsage(ctx, t.kind, o)
}

func (s *Service) viewWithUsage(ctx context.Context, k kube.Kind, o *unstructured.Unstructured) (contract.Resource, error) {
	used, err := s.usedBy(ctx)
	if err != nil {
		return contract.Resource{}, err
	}
	return view(k, o, used[refKey(k.ID, o.GetNamespace(), o.GetName())])
}

// secret shows a Secret by name and the names of its keys, and only when an object refers to it.
func (s *Service) secret(ctx context.Context, in contract.ResourceIn) (contract.Resource, error) {
	if !s.namespaced(in.Namespace) {
		return contract.Resource{}, ops.Forbidden("the console serves no objects in namespace %q", kube.Safe(in.Namespace))
	}
	used, err := s.usedBy(ctx)
	if err != nil {
		return contract.Resource{}, err
	}
	refs := used[refKey(kube.SecretsID, in.Namespace, in.Name)]
	if len(refs) == 0 {
		return contract.Resource{}, ops.NotFound("no object refers to a Secret of this name")
	}
	sh, err := s.Access.SecretShape(ctx, in.Namespace, in.Name)
	if errors.Is(err, kube.ErrSecretNotReadable) {
		kinds := make([]string, len(refs))
		for i, r := range refs {
			kinds[i] = r.Kind
		}
		o := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": in.Name, "namespace": in.Namespace}, "keys": "unknown",
			"status": map[string]any{"conditions": []any{map[string]any{"type": "Readable", "status": "False", "reason": "SecretNotReadable", "message": kube.SecretNotReadable(in.Name, kinds...)}}}}}
		return view(kube.Kind{ID: kube.SecretsID, Kind: "Secret"}, o, refs)
	}
	if err != nil {
		return contract.Resource{}, kube.Translate(err)
	}
	keys := make([]any, len(sh.Keys))
	for i, k := range sh.Keys {
		keys[i] = k
	}
	o := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Secret",
		"metadata": map[string]any{"name": sh.Name, "namespace": sh.Namespace, "resourceVersion": sh.Version}, "keys": keys}}
	return view(kube.Kind{ID: kube.SecretsID, Kind: "Secret"}, o, refs)
}

// ResourceApply creates or replaces an object.
func (s *Service) ResourceApply(ctx context.Context, in contract.ResourceApplyIn) (contract.Resource, error) {
	if in.Kind == kube.SecretsID {
		return contract.Resource{}, ops.Forbidden("secrets are not written through the console")
	}
	t, err := s.resolve(ctx, in.Kind, in.Namespace, in.Name)
	if err != nil {
		return contract.Resource{}, err
	}
	obj, err := s.decode(t, in)
	if err != nil {
		return contract.Resource{}, err
	}
	var current *unstructured.Unstructured
	if in.ResourceVersion != "" {
		if current, err = s.Access.Get(ctx, t.srv, t.ns, in.Name); err != nil {
			return contract.Resource{}, kube.Translate(err)
		}
		if m := kube.ManagedBy(current); !m.Writable {
			return contract.Resource{}, managedError(m)
		}
	}
	if ferrs := markerErrors(obj); len(ferrs) > 0 {
		return contract.Resource{}, ops.InvalidFields("the object says that git or helm manage it; copy it as new without these", ferrs)
	}
	s.stamp(ctx, t.kind, obj)
	w := kube.WriteOptions{DryRun: in.DryRun, FieldManager: brand.Name}

	var written *unstructured.Unstructured
	if in.ResourceVersion == "" {
		obj.SetResourceVersion("")
		written, err = s.Access.Create(ctx, t.srv, obj, w)
		if apierrors.IsAlreadyExists(err) {
			return contract.Resource{}, s.conflict(ctx, t, in.Name, "an object of this name exists: send its resource_version to replace it")
		}
	} else {
		obj.SetResourceVersion(in.ResourceVersion)
		written, err = s.Access.Replace(ctx, t.srv, obj, w)
		if apierrors.IsConflict(err) {
			return contract.Resource{}, s.conflict(ctx, t, in.Name, "the object changed since you read it")
		}
	}
	if err != nil {
		return contract.Resource{}, kube.Translate(err)
	}
	if !in.DryRun {
		s.dropUsage()
		s.record(ctx, t, in.Name, written.GetResourceVersion(), false)
	}
	return s.viewWithUsage(ctx, t.kind, written)
}

// PutSpec makes spec the spec of an object and keeps the rest of it: its labels, annotations and
// status. Without a version it creates the object; with one it replaces the object of that
// version, and a stale version is a conflict. The typed operations of webhooks and schedules
// write through it, so they get the same checks as a settings write.
func (s *Service) PutSpec(ctx context.Context, kind, namespace, name string, spec map[string]any, version string) (contract.Resource, error) {
	t, err := s.resolve(ctx, kind, namespace, name)
	if err != nil {
		return contract.Resource{}, err
	}
	object := map[string]any{"apiVersion": t.srv.GVR.GroupVersion().String(), "kind": t.kind.Kind, "metadata": map[string]any{"name": name}, "spec": spec}
	if version != "" {
		current, err := s.Access.Get(ctx, t.srv, t.ns, name)
		if err != nil {
			return contract.Resource{}, kube.Translate(err)
		}
		current.Object["spec"] = spec
		object = current.Object
		unstructured.RemoveNestedField(object, "metadata", "managedFields")
	}
	return s.ResourceApply(ctx, contract.ResourceApplyIn{Kind: kind, Namespace: namespace, Name: name, Object: object, ResourceVersion: version})
}

// ResourceDelete deletes an object.
func (s *Service) ResourceDelete(ctx context.Context, in contract.ResourceDeleteIn) (contract.Ack, error) {
	if in.Kind == kube.SecretsID {
		return contract.Ack{}, ops.Forbidden("secrets are not deleted through the console")
	}
	t, err := s.resolve(ctx, in.Kind, in.Namespace, in.Name)
	if err != nil {
		return contract.Ack{}, err
	}
	current, err := s.Access.Get(ctx, t.srv, t.ns, in.Name)
	if err != nil {
		return contract.Ack{}, kube.Translate(err)
	}
	if m := kube.ManagedBy(current); !m.Writable {
		return contract.Ack{}, managedError(m)
	}
	if err := s.Access.Delete(ctx, t.srv, t.ns, in.Name, in.ResourceVersion); err != nil {
		if apierrors.IsConflict(err) {
			return contract.Ack{}, s.conflict(ctx, t, in.Name, "the object changed since you read it")
		}
		return contract.Ack{}, kube.Translate(err)
	}
	s.dropUsage()
	s.record(ctx, t, in.Name, "", true)
	return contract.Ack{OK: true}, nil
}

func managedError(m contract.ManagedBy) error {
	e := ops.ManagedByCode("%s", m.Reason)
	e.Details = map[string]any{"managed_by": m}
	return e
}

// conflict answers a stale version with the object as it is now.
func (s *Service) conflict(ctx context.Context, t target, name, message string) error {
	current, err := s.Access.Get(ctx, t.srv, t.ns, name)
	if err != nil {
		return ops.Conflict(message, nil)
	}
	r, err := s.viewWithUsage(ctx, t.kind, current)
	if err != nil {
		return ops.Conflict(message, nil)
	}
	return ops.Conflict(message, r)
}

// decode reads the object of a write, from the object or the YAML, and makes it say the same as
// the path: its kind, name and namespace.
func (s *Service) decode(t target, in contract.ResourceApplyIn) (*unstructured.Unstructured, error) {
	if (in.Object == nil) == (in.YAML == "") {
		return nil, ops.Invalid("give the object or its yaml, not both and not neither")
	}
	var raw []byte
	var err error
	if in.YAML != "" {
		if len(in.YAML) > maxBody {
			return nil, ops.Invalid("the yaml is longer than %d bytes", maxBody)
		}
		if raw, err = yaml.YAMLToJSONStrict([]byte(in.YAML)); err != nil {
			return nil, ops.Invalid("the yaml cannot be read: %s", kube.Safe(err.Error()))
		}
	} else if raw, err = json.Marshal(in.Object); err != nil || len(raw) > maxBody {
		return nil, ops.Invalid("the object cannot be read or is longer than %d bytes", maxBody)
	}
	var m map[string]any
	if err := k8sjson.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, ops.Invalid("the object must be a mapping")
	}
	obj := &unstructured.Unstructured{Object: m}
	var ferrs []ops.FieldError
	apiVersion := t.srv.GVR.GroupVersion().String()
	if v := obj.GetAPIVersion(); v != "" && v != apiVersion {
		ferrs = append(ferrs, ops.FieldError{Path: "apiVersion", Message: "must be " + apiVersion})
	}
	if v := obj.GetKind(); v != "" && v != t.kind.Kind {
		ferrs = append(ferrs, ops.FieldError{Path: "kind", Message: "must be " + t.kind.Kind})
	}
	if v := obj.GetName(); v != "" && v != in.Name {
		ferrs = append(ferrs, ops.FieldError{Path: "metadata.name", Message: "must be " + in.Name + ", the name in the path"})
	}
	if v := obj.GetNamespace(); v != "" && v != t.ns {
		ferrs = append(ferrs, ops.FieldError{Path: "metadata.namespace", Message: "must be the namespace in the path"})
	}
	if len(ferrs) > 0 {
		return nil, ops.InvalidFields("the object does not match the path", ferrs)
	}
	obj.SetAPIVersion(apiVersion)
	obj.SetKind(t.kind.Kind)
	obj.SetName(in.Name)
	if t.srv.Namespaced {
		obj.SetNamespace(t.ns)
	} else {
		obj.SetNamespace("")
	}
	return obj, nil
}

// markerErrors finds what would make a new object claim to come from git or helm.
func markerErrors(o *unstructured.Unstructured) []ops.FieldError {
	var out []ops.FieldError
	if o.GetLabels()[kube.LabelManagedBy] == "Helm" {
		out = append(out, ops.FieldError{Path: "metadata.labels." + kube.LabelManagedBy, Message: "marks the object as managed by Helm"})
	}
	annotations := o.GetAnnotations()
	for _, key := range []string{kube.AnnotationSourceRepository, kube.AnnotationSourcePath, kube.AnnotationHelmRelease} {
		if _, ok := annotations[key]; ok {
			out = append(out, ops.FieldError{Path: "metadata.annotations." + key, Message: "marks the object as managed by git or Helm"})
		}
	}
	return out
}

// stamp records who wrote a Matrix object, as the contract of the connector asks of a program
// that writes for somebody else.
func (s *Service) stamp(ctx context.Context, k kube.Kind, o *unstructured.Unstructured) {
	if k.Group != kube.GroupMatrix {
		return
	}
	a, ok := ops.ActorFrom(ctx)
	if !ok {
		return
	}
	annotations := o.GetAnnotations()
	if annotations == nil {
		annotations = map[string]string{}
	}
	annotations[kube.GroupMatrix+"/changed-by"] = "person:" + a.Subject
	annotations[kube.GroupMatrix+"/changed-from"] = "console"
	o.SetAnnotations(annotations)
}

// record writes the resource.updated event of a change the cluster accepted.
func (s *Service) record(ctx context.Context, t target, name, version string, deleted bool) {
	kube.RecordEvent(ctx, s.Pool, s.Log, "resource.updated", store.Subject{Kind: "resource", ID: t.kind.ID + "/" + t.ns + "/" + name},
		contract.ResourceChange{Resource: contract.ObjectRef{Kind: t.kind.ID, Namespace: t.ns, Name: name}, Version: version, Deleted: deleted})
}

func refKey(kind, ns, name string) string { return kind + "|" + ns + "|" + name }

// usedBy reads every object of the allow list in the served namespaces and inverts the
// references: for each target, who refers to it. It lists nothing but the kinds of the list.
func (s *Service) usedBy(ctx context.Context) (map[string][]contract.ObjectRef, error) {
	s.mu.Lock()
	sc := s.scan
	if sc != nil {
		select {
		case <-sc.done:
			if sc.err != nil || time.Since(sc.at) > usageTTL {
				sc = nil
			}
		default:
		}
	}
	if sc == nil {
		sc = &usageScan{done: make(chan struct{})}
		s.scan = sc
		s.mu.Unlock()
		sc.out, sc.err = s.scanUsage(context.WithoutCancel(ctx))
		sc.at = time.Now()
		close(sc.done)
	} else {
		s.mu.Unlock()
		select {
		case <-sc.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return sc.out, sc.err
}

// dropUsage makes the next read scan again.
func (s *Service) dropUsage() {
	s.mu.Lock()
	s.scan = nil
	s.mu.Unlock()
}

func (s *Service) scanUsage(ctx context.Context) (map[string][]contract.ObjectRef, error) {
	out := map[string][]contract.ObjectRef{}
	for _, k := range kube.Kinds {
		srv, err := s.Access.Served(ctx, k)
		if errors.Is(err, kube.ErrNotServed) {
			continue
		}
		if err != nil {
			return nil, kube.Translate(err)
		}
		namespaces := []string{""}
		if srv.Namespaced {
			namespaces = s.Namespaces
		}
		for _, ns := range namespaces {
			cont := ""
			for {
				list, err := s.Access.List(ctx, srv, ns, 200, cont)
				if err != nil {
					return nil, kube.Translate(err)
				}
				for i := range list.Items {
					o := &list.Items[i]
					from := contract.ObjectRef{Kind: k.ID, Namespace: o.GetNamespace(), Name: o.GetName()}
					seen := map[string]bool{}
					for _, r := range kube.References(k.ID, o, s.AgentNamespace) {
						key := refKey(r.Kind, r.Namespace, r.Name)
						if !seen[key] {
							seen[key] = true
							out[key] = append(out[key], from)
						}
					}
				}
				if cont = list.GetContinue(); cont == "" {
					break
				}
			}
		}
	}
	for _, refs := range out {
		sort.Slice(refs, func(i, j int) bool {
			return fmt.Sprint(refs[i]) < fmt.Sprint(refs[j])
		})
	}
	return out, nil
}

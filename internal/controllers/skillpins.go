package controllers

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"regexp"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/upstream"
)

// SkillPinsOptions configures NewSkillPins. Current maps <tenant>/<skill> to the bundle image
// (<Prefix>/<tenant>/...@sha256:<digest>) and the skill's directory in it, empty while the current
// version is not exported; its second result names the tenants that were read, and only the entries
// of those can be dropped.
type SkillPinsOptions struct {
	Dyn       dynamic.Interface
	Namespace string
	Prefix    string
	Current   func(context.Context) (map[string]upstream.Pin, []string, error)
	// Users returns the projects of the agents that use an object, for a plural and namespace/name;
	// nothing for an object no agent uses.
	Users func(plural, key string) []string
	Log   *slog.Logger
}

// SkillPins keeps the oci skills of the AgentTemplates and of the inline templates of Agents, whose
// repository is under Prefix, on the current bundle digest and directory of the skill, and drops the
// entry of a skill that is gone. Entries outside the prefix and entries of other kinds are never touched.
type SkillPins struct {
	SkillPinsOptions
	access *kube.Access
}

// NewSkillPins builds the follower; Pass runs one pass.
func NewSkillPins(o SkillPinsOptions) *SkillPins {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Users == nil {
		o.Users = func(string, string) []string { return nil }
	}
	o.Prefix = strings.TrimSuffix(o.Prefix, "/")
	return &SkillPins{SkillPinsOptions: o, access: kube.NewAccess(o.Dyn, 0)}
}

type pinTarget struct {
	plural string
	path   []string
}

var pinTargets = []pinTarget{
	{"agenttemplates", []string{"spec", "skills"}},
	{"agents", []string{"spec", "template", "inline", "skills"}},
}

// Pass reads the current artifacts and updates every object that mounts an older one. A failed read
// ends the pass with an error and changes nothing.
func (p *SkillPins) Pass(ctx context.Context) error {
	current, read, err := p.Current(ctx)
	if err != nil {
		return err
	}
	var failed []string
	for _, t := range pinTargets {
		kind, _ := kube.KindByID(t.plural)
		served, err := p.access.Served(ctx, kind)
		if err != nil {
			return fmt.Errorf("%s: %w", t.plural, err)
		}
		res := p.Dyn.Resource(served.GVR).Namespace(p.Namespace)
		list, err := res.List(ctx, metav1.ListOptions{})
		if err != nil {
			return fmt.Errorf("list %s: %w", t.plural, err)
		}
		for i := range list.Items {
			o := &list.Items[i]
			skills, found, _ := unstructured.NestedSlice(o.Object, t.path...)
			if !found {
				continue
			}
			pinned, changed := p.follow(skills, current, read, p.Users(t.plural, o.GetNamespace()+"/"+o.GetName()))
			if !changed {
				continue
			}
			if err := unstructured.SetNestedSlice(o.Object, pinned, t.path...); err != nil {
				return err
			}
			if _, err := res.Update(ctx, o, metav1.UpdateOptions{}); err != nil {
				failed = append(failed, t.plural+"/"+o.GetName())
				p.Log.Warn("cannot pin skills", "kind", t.plural, "name", o.GetName(), "err", kube.Safe(err.Error()))
				continue
			}
			p.Log.Info("pinned skills", "kind", t.plural, "name", o.GetName())
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("pinning failed for %s", strings.Join(failed, ", "))
	}
	return nil
}

func (p *SkillPins) follow(skills []any, current map[string]upstream.Pin, read, users []string) ([]any, bool) {
	out := make([]any, 0, len(skills))
	changed := false
	for _, s := range skills {
		entry, _ := s.(map[string]any)
		ref, _, _ := unstructured.NestedString(entry, "source", "oci")
		repo, _, _ := strings.Cut(ref, "@")
		if ref == "" || !strings.HasPrefix(repo, p.Prefix+"/") {
			out = append(out, s)
			continue
		}
		tenant, _, _ := strings.Cut(strings.TrimPrefix(repo, p.Prefix+"/"), "/")
		name, _ := entry["name"].(string)
		if tenant != config.DefaultProject && slices.ContainsFunc(users, func(project string) bool { return project != tenant }) {
			p.Log.Warn("skill pins: a pin of another project is dropped", "tenant", tenant, "skill", name)
			changed = true
			continue
		}
		pin, listed := current[tenant+"/"+name]
		switch {
		case !listed && slices.Contains(read, tenant):
			changed = true
		case !listed || pin.Ref == "":
			out = append(out, s)
		case !validPin(p.Prefix+"/"+tenant, pin):
			p.Log.Warn("skill pins: the bundle of a skill is not a digest under its tenant or its path is not one directory", "tenant", tenant, "skill", name)
			out = append(out, s)
		default:
			next := runtimeCopy(entry)
			_ = unstructured.SetNestedField(next, pin.Ref, "source", "oci")
			_ = unstructured.SetNestedField(next, pin.Path, "source", "path")
			out = append(out, next)
			changed = true
		}
	}
	return out, changed && !reflect.DeepEqual(out, skills)
}

var digestRef = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// validPin is true for <tenantRepo>/...@sha256:<64 lowercase hex>, the form the AgentTemplate accepts,
// with a path that is a single directory name.
func validPin(tenantRepo string, pin upstream.Pin) bool {
	repo, digest, ok := strings.Cut(pin.Ref, "@")
	if !ok || !strings.HasPrefix(repo, tenantRepo+"/") || !digestRef.MatchString(digest) {
		return false
	}
	return pin.Path != "" && pin.Path != "." && pin.Path != ".." && !strings.Contains(pin.Path, "/")
}

func runtimeCopy(m map[string]any) map[string]any {
	return (&unstructured.Unstructured{Object: m}).DeepCopy().Object
}

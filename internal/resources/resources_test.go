package resources_test

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/ops"
)

func room(spec map[string]any) map[string]any { return roomNamed("room-1", spec) }

func roomNamed(name string, spec map[string]any) map[string]any {
	return map[string]any{"apiVersion": "matrix.szymonrychu.github.io/v1alpha1", "kind": "MatrixRoom", "metadata": map[string]any{"name": name}, "spec": spec}
}

func harnessSpec() map[string]any {
	return map[string]any{"kagent": map[string]any{}, "substrate": map[string]any{
		"workerPoolRef": map[string]any{"name": "p"}, "snapshotPolicy": map[string]any{"location": "memory"}}}
}

func TestKindListShowsTheAllowListWithTheVersionsTheClusterServes(t *testing.T) {
	r := newRig(t)
	list, err := r.svc.ResourceKindList(r.ctx, contract.ResourceKindListIn{})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]contract.ResourceKind{}
	for _, k := range list.Items {
		byID[k.ID] = k
	}
	if k := byID["agents"]; k.Group != "api.kagent.dev" || k.Version != "v1alpha3" || !k.Namespaced || !k.Writable {
		t.Errorf("agents: %+v", k)
	}
	if k := byID["sandboxconfigs"]; k.Version != "v1" || k.Namespaced {
		t.Errorf("sandboxconfigs: %+v", k)
	}
	if k := byID["webhooks"]; k.Group != "console.szymonrychu.github.io" || k.Version != "v1alpha1" {
		t.Errorf("webhooks: %+v", k)
	}
	if k := byID["matrixrooms"]; k.Group != "matrix.szymonrychu.github.io" {
		t.Errorf("matrixrooms: %+v", k)
	}
	if k := byID["secrets"]; k.Writable || k.Kind != "Secret" {
		t.Errorf("secrets: %+v", k)
	}
	if _, ok := byID["csidriverconfigs"]; ok {
		t.Error("a kind whose CRD the cluster does not have must not be listed")
	}
	for id := range byID {
		if _, ok := kube.KindByID(id); !ok && id != "secrets" {
			t.Errorf("%s is not on the allow list", id)
		}
	}
}

func TestSchemaIsTheServedCRDSchema(t *testing.T) {
	r := newRig(t)
	got, err := r.svc.ResourceSchemaGet(r.ctx, contract.ResourceKindIn{Kind: "agents"})
	if err != nil {
		t.Fatal(err)
	}
	props, _ := got.Schema["properties"].(map[string]any)
	spec, _ := props["spec"].(map[string]any)
	if spec == nil || spec["properties"] == nil {
		t.Fatalf("schema: %v", got.Schema)
	}
	if _, err := r.svc.ResourceSchemaGet(r.ctx, contract.ResourceKindIn{Kind: "pods"}); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatalf("a kind outside the list: %v", err)
	}
}

func TestAFieldWeDoNotKnowSurvivesARoundTripInObjectAndYAML(t *testing.T) {
	r := newRig(t)
	spec := map[string]any{
		"roomID":      "!abc:example.org",
		"futureThing": map[string]any{"nested": []any{int64(1), "two", map[string]any{"deep": true}}, "ratio": 1.5},
	}
	created, err := r.apply(t, "matrixrooms", "room-1", room(spec), "")
	if err != nil {
		t.Fatal(err)
	}
	got := r.get(t, "matrixrooms", "room-1")
	if !reflect.DeepEqual(got.Object["spec"], spec) {
		t.Fatalf("spec after a round trip:\n got %#v\nwant %#v", got.Object["spec"], spec)
	}
	if got.Version == "" || got.Version != created.Version {
		t.Fatalf("version %q, created %q", got.Version, created.Version)
	}
	var back map[string]any
	if err := yaml.Unmarshal([]byte(got.YAML), &back); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.YAML, "futureThing") || back["spec"] == nil {
		t.Fatalf("yaml: %s", got.YAML)
	}
	if _, has := got.Object["metadata"].(map[string]any)["managedFields"]; has {
		t.Error("managedFields is bookkeeping of the server and is left out, as kubectl does")
	}

	// Write the YAML back as it came, with one field changed in the YAML text.
	edited := strings.Replace(got.YAML, "ratio: 1.5", "ratio: 2.5", 1)
	again, err := r.svc.ResourceApply(r.ctx, contract.ResourceApplyIn{Kind: "matrixrooms", Namespace: r.ns, Name: "room-1", YAML: edited, ResourceVersion: got.Version})
	if err != nil {
		t.Fatal(err)
	}
	future := again.Object["spec"].(map[string]any)["futureThing"].(map[string]any)
	if future["ratio"] != 2.5 || len(future["nested"].([]any)) != 3 {
		t.Fatalf("after a YAML write: %#v", future)
	}
}

func TestAStaleVersionIsAConflictThatCarriesTheCurrentObject(t *testing.T) {
	r := newRig(t)
	first, err := r.apply(t, "matrixrooms", "room-1", room(map[string]any{"a": "1"}), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.apply(t, "matrixrooms", "room-1", room(map[string]any{"a": "2"}), first.Version); err != nil {
		t.Fatal(err)
	}
	_, err = r.apply(t, "matrixrooms", "room-1", room(map[string]any{"a": "3"}), first.Version)
	oe := opsErr(t, err)
	if oe.Code != ops.CodeConflict {
		t.Fatalf("got %v", err)
	}
	cur, ok := oe.Details["current"].(contract.Resource)
	if !ok || cur.Object["spec"].(map[string]any)["a"] != "2" {
		t.Fatalf("details: %#v", oe.Details)
	}
	if got := r.get(t, "matrixrooms", "room-1"); got.Object["spec"].(map[string]any)["a"] != "2" {
		t.Fatalf("a stale write changed the object: %v", got.Object["spec"])
	}
	// A create over an existing object is a conflict as well, never an overwrite.
	if _, err := r.apply(t, "matrixrooms", "room-1", room(map[string]any{"a": "4"}), ""); opsErr(t, err).Code != ops.CodeConflict {
		t.Fatalf("create over existing: %v", err)
	}
	// And a write that names a version of an object that is gone is not found.
	if _, err := r.apply(t, "matrixrooms", "gone", roomNamed("gone", map[string]any{}), "5"); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatalf("replace of a missing object: %v", err)
	}
}

func TestDryRunValidatesWithTheClusterAndStoresNothing(t *testing.T) {
	r := newRig(t)
	good := map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": "Agent", "metadata": map[string]any{"name": "a1"},
		"spec": map[string]any{"harnessRef": map[string]any{"name": "h"}, "template": map[string]any{"ref": map[string]any{"name": "t"}}}}
	out, err := r.svc.ResourceApply(r.ctx, contract.ResourceApplyIn{Kind: "agents", Namespace: r.ns, Name: "a1", Object: good, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Name != "a1" {
		t.Fatalf("dry run result: %+v", out)
	}
	if _, err := r.svc.ResourceGet(r.ctx, contract.ResourceIn{Kind: "agents", Namespace: r.ns, Name: "a1"}); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatalf("a dry run stored the object: %v", err)
	}
	if evs := r.events(t); len(evs) != 0 {
		t.Fatalf("a dry run wrote events: %+v", evs)
	}

	bad := map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": "Agent", "metadata": map[string]any{"name": "a2"},
		"spec": map[string]any{"template": map[string]any{"ref": map[string]any{"name": "t"}}}}
	for _, dry := range []bool{true, false} {
		_, err = r.svc.ResourceApply(r.ctx, contract.ResourceApplyIn{Kind: "agents", Namespace: r.ns, Name: "a2", Object: bad, DryRun: dry})
		oe := opsErr(t, err)
		fields, _ := oe.Details["fields"].([]ops.FieldError)
		if oe.Code != ops.CodeInvalid || len(fields) == 0 || !strings.Contains(fields[0].Path, "harnessRef") {
			t.Fatalf("dry=%v: %+v", dry, oe)
		}
	}
}

func TestAnObjectManagedByGitOrHelmIsReadOnlyWithALink(t *testing.T) {
	r := newRig(t)
	r.raw(t, harnessGVR, true, map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": "Harness",
		"metadata": map[string]any{"name": "from-git", "annotations": map[string]any{
			kube.AnnotationSourceRepository: "https://git.example.com/ops/deploy", kube.AnnotationSourcePath: "raw/harness.yaml"}},
		"spec": harnessSpec()})
	r.raw(t, harnessGVR, true, map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": "Harness",
		"metadata": map[string]any{"name": "from-helm", "labels": map[string]any{kube.LabelManagedBy: "Helm"}},
		"spec":     harnessSpec()})

	git := r.get(t, "harnesses", "from-git")
	if git.ManagedBy.Source != contract.ManagedGit || git.ManagedBy.Writable ||
		git.ManagedBy.WebURL != "https://git.example.com/ops/deploy/blob/HEAD/raw/harness.yaml" {
		t.Fatalf("managed_by: %+v", git.ManagedBy)
	}
	if h := r.get(t, "harnesses", "from-helm"); h.ManagedBy.Source != contract.ManagedHelm || h.ManagedBy.Writable {
		t.Fatalf("managed_by: %+v", h.ManagedBy)
	}
	for _, name := range []string{"from-git", "from-helm"} {
		cur := r.get(t, "harnesses", name)
		_, err := r.apply(t, "harnesses", name, cur.Object, cur.Version)
		oe := opsErr(t, err)
		if oe.Code != ops.CodeManagedByCode {
			t.Fatalf("%s write: %v", name, err)
		}
		err = r.deleteErr(name, cur.Version)
		if opsErr(t, err).Code != ops.CodeManagedByCode {
			t.Fatalf("%s delete: %v", name, err)
		}
	}
	if evs := r.events(t); len(evs) != 0 {
		t.Fatalf("refused writes wrote events: %+v", evs)
	}
}

func (r *rig) deleteErr(name, version string) error {
	_, err := r.svc.ResourceDelete(r.ctx, contract.ResourceDeleteIn{Kind: "harnesses", Namespace: r.ns, Name: name, ResourceVersion: version})
	return err
}

// The guard looks at the object as it is stored, not at the body that is sent: a body that has
// dropped the Helm label or the git annotation must not make the object writable.
func TestAReplaceThatRemovesTheMarkerOfAManagedObjectIsRefused(t *testing.T) {
	r := newRig(t)
	r.raw(t, harnessGVR, true, map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": "Harness",
		"metadata": map[string]any{"name": "from-git", "annotations": map[string]any{
			kube.AnnotationSourceRepository: "https://git.example.com/ops/deploy", kube.AnnotationSourcePath: "raw/harness.yaml"}},
		"spec": harnessSpec()})
	r.raw(t, harnessGVR, true, map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": "Harness",
		"metadata": map[string]any{"name": "from-helm", "labels": map[string]any{kube.LabelManagedBy: "Helm"}},
		"spec":     harnessSpec()})
	for _, name := range []string{"from-git", "from-helm"} {
		cur := r.get(t, "harnesses", name)
		body := map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": "Harness",
			"metadata": map[string]any{"name": name}, "spec": harnessSpec()}
		_, err := r.apply(t, "harnesses", name, body, cur.Version)
		if oe := opsErr(t, err); oe.Code != ops.CodeManagedByCode {
			t.Fatalf("%s replace without the marker: %v", name, err)
		}
		if got := r.get(t, "harnesses", name); got.Version != cur.Version || got.ManagedBy.Writable {
			t.Fatalf("%s changed: %+v", name, got.ManagedBy)
		}
	}
}

func TestCopyAsNewMustNotCarryTheMarkersOfGitOrHelm(t *testing.T) {
	r := newRig(t)
	for name, meta := range map[string]map[string]any{
		"helm-label": {"labels": map[string]any{kube.LabelManagedBy: "Helm"}},
		"git-annot":  {"annotations": map[string]any{kube.AnnotationSourceRepository: "https://git.example.com/a/b"}},
	} {
		meta["name"] = name
		obj := map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": "Harness", "metadata": meta, "spec": harnessSpec()}
		_, err := r.apply(t, "harnesses", name, obj, "")
		oe := opsErr(t, err)
		fields, _ := oe.Details["fields"].([]ops.FieldError)
		if oe.Code != ops.CodeInvalid || len(fields) != 1 || !strings.HasPrefix(fields[0].Path, "metadata.") {
			t.Fatalf("%s: %+v", name, oe)
		}
	}
}

func TestUsedByAndConditions(t *testing.T) {
	r := newRig(t)
	for _, name := range []string{"reviewer-limits", "implementor-limits"} {
		pol := map[string]any{"apiVersion": "console.szymonrychu.github.io/v1alpha1", "kind": "RunPolicy", "metadata": map[string]any{"name": name}, "spec": map[string]any{}}
		if _, err := r.apply(t, "runpolicies", name, pol, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.apply(t, "webhooks", "github", example(t, "webhook-github.yaml"), ""); err != nil {
		t.Fatal(err)
	}
	p := r.get(t, "runpolicies", "reviewer-limits")
	if len(p.UsedBy) != 1 || p.UsedBy[0] != (contract.ObjectRef{Kind: "webhooks", Namespace: r.ns, Name: "github"}) {
		t.Fatalf("used_by: %+v", p.UsedBy)
	}
	if got := r.get(t, "webhooks", "github"); got.UsedBy == nil || len(got.UsedBy) != 0 {
		t.Fatalf("an unused object has an empty used_by, got %#v", got.UsedBy)
	}

	// Conditions come from status.conditions.
	access := kube.NewAccess(r.dyn, 0)
	srv, err := access.Served(t.Context(), mustKind(t, "runpolicies"))
	if err != nil {
		t.Fatal(err)
	}
	u, err := access.Get(t.Context(), srv, r.ns, "reviewer-limits")
	if err != nil {
		t.Fatal(err)
	}
	u.Object["status"] = map[string]any{"observedGeneration": int64(1), "conditions": []any{map[string]any{
		"type": "Ready", "status": "True", "reason": "Ready", "message": "fine", "lastTransitionTime": "2026-12-16T10:00:00Z", "observedGeneration": int64(1)}}}
	if _, err := r.dyn.Resource(srv.GVR).Namespace(r.ns).UpdateStatus(t.Context(), u, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	p = r.get(t, "runpolicies", "reviewer-limits")
	if len(p.Conditions) != 1 || p.Conditions[0].Type != "Ready" || p.Conditions[0].Status != "True" || p.Conditions[0].LastTransitionTime.IsZero() {
		t.Fatalf("conditions: %+v", p.Conditions)
	}
}

func mustKind(t *testing.T, id string) kube.Kind {
	t.Helper()
	k, ok := kube.KindByID(id)
	if !ok {
		t.Fatal(id)
	}
	return k
}

func TestSecretsAreNeverListedAndShowOnlyNamesOfKeysWhenAnObjectRefersToThem(t *testing.T) {
	r := newRig(t)
	secretValue := "s3cr3t-value-must-not-leak"
	r.raw(t, secretGVR, true, map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": "github-webhook"},
		"stringData": map[string]any{"WEBHOOK_SECRET": secretValue, "OTHER": "x"}})
	r.raw(t, secretGVR, true, map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": "unreferenced"}, "stringData": map[string]any{"A": "b"}})
	for _, name := range []string{"reviewer-limits", "implementor-limits"} {
		if _, err := r.apply(t, "runpolicies", name, map[string]any{"apiVersion": "console.szymonrychu.github.io/v1alpha1", "kind": "RunPolicy", "metadata": map[string]any{"name": name}, "spec": map[string]any{}}, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.apply(t, "webhooks", "github", example(t, "webhook-github.yaml"), ""); err != nil {
		t.Fatal(err)
	}

	if _, err := r.svc.ResourceList(r.ctx, contract.ResourceListIn{Kind: "secrets", Namespace: r.ns}); opsErr(t, err).Code != ops.CodeForbidden {
		t.Fatalf("list secrets: %v", err)
	}
	got := r.get(t, "secrets", "github-webhook")
	keys, _ := got.Object["keys"].([]any)
	if len(keys) != 2 || keys[0] != "OTHER" || keys[1] != "WEBHOOK_SECRET" {
		t.Fatalf("object: %#v", got.Object)
	}
	for _, text := range []string{got.YAML, mustYAML(t, got.Object)} {
		if strings.Contains(text, secretValue) || strings.Contains(text, "\ndata:") || strings.Contains(text, "stringData") {
			t.Fatalf("a secret value or data leaked: %s", text)
		}
	}
	if len(got.UsedBy) != 1 || got.UsedBy[0].Kind != "webhooks" {
		t.Fatalf("used_by: %+v", got.UsedBy)
	}
	if _, err := r.svc.ResourceGet(r.ctx, contract.ResourceIn{Kind: "secrets", Namespace: r.ns, Name: "unreferenced"}); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatalf("a secret nobody refers to: %v", err)
	}
	if _, err := r.apply(t, "secrets", "x", map[string]any{"kind": "Secret"}, ""); opsErr(t, err).Code != ops.CodeForbidden {
		t.Fatalf("write a secret: %v", err)
	}
}

func TestOnlyTheConfiguredNamespacesAndTheAllowListAreReachable(t *testing.T) {
	r := newRig(t)
	for _, in := range []contract.ResourceIn{
		{Kind: "agents", Namespace: "kube-system", Name: "x"},
		{Kind: "pods", Namespace: r.ns, Name: "x"},
		{Kind: "sandboxconfigs", Namespace: r.ns, Name: "x"},
		{Kind: "agents", Namespace: "_", Name: "x"},
		{Kind: "agents", Namespace: r.ns, Name: "Not A Name"},
	} {
		if _, err := r.svc.ResourceGet(r.ctx, in); err == nil {
			t.Errorf("%+v was served", in)
		}
	}
	if _, err := r.svc.ResourceList(r.ctx, contract.ResourceListIn{Kind: "agents", Namespace: "kube-system"}); err == nil {
		t.Error("a namespace outside the list was listed")
	}
}

func TestListPagesAcrossTheNamespacesAndTheClusterScope(t *testing.T) {
	r := newRig(t)
	for _, n := range []string{"a", "b", "c"} {
		if _, err := r.apply(t, "matrixrooms", "room-"+n, roomNamed("room-"+n, map[string]any{"n": n}), ""); err != nil {
			t.Fatal(err)
		}
	}
	var names []string
	cursor := ""
	for range 5 {
		page, err := r.svc.ResourceList(r.ctx, contract.ResourceListIn{Page: ops.Page{Limit: 2, Cursor: cursor}, Kind: "matrixrooms"})
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range page.Items {
			names = append(names, it.Name)
			if it.YAML == "" || it.Version == "" {
				t.Fatalf("item %+v", it)
			}
		}
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if !reflect.DeepEqual(names, []string{"room-a", "room-b", "room-c"}) {
		t.Fatalf("names %v", names)
	}

	r.raw(t, schema.GroupVersionResource{Group: "ate.dev", Version: "v1", Resource: "sandboxconfigs"}, false, map[string]any{
		"apiVersion": "ate.dev/v1", "kind": "SandboxConfig", "metadata": map[string]any{"name": "gvisor-default-" + r.ns},
		"spec": map[string]any{"sandboxClass": "gvisor", "defaultVersion": "v1", "versions": []any{map[string]any{"name": "v1"}}}})
	page, err := r.svc.ResourceList(r.ctx, contract.ResourceListIn{Kind: "sandboxconfigs"})
	if err != nil || len(page.Items) == 0 || page.Items[0].Namespace != "" {
		t.Fatalf("cluster scoped list: %+v %v", page, err)
	}
}

func TestEveryWriteWritesItsEventAndTheMatrixKindsGetTheirAnnotations(t *testing.T) {
	r := newRig(t)
	created, err := r.apply(t, "matrixrooms", "room-1", room(map[string]any{"a": "1"}), "")
	if err != nil {
		t.Fatal(err)
	}
	meta := created.Object["metadata"].(map[string]any)
	annotations, _ := meta["annotations"].(map[string]any)
	if annotations["matrix.szymonrychu.github.io/changed-by"] != "person:user-1" || annotations["matrix.szymonrychu.github.io/changed-from"] != "console" {
		t.Fatalf("annotations: %#v", annotations)
	}
	if _, err := r.svc.ResourceDelete(r.ctx, contract.ResourceDeleteIn{Kind: "matrixrooms", Namespace: r.ns, Name: "room-1", ResourceVersion: created.Version}); err != nil {
		t.Fatal(err)
	}
	evs := r.events(t)
	if len(evs) != 2 || evs[0].Type != "resource.updated" || evs[0].Subject.Kind != "resource" || evs[1].Type != "resource.updated" {
		t.Fatalf("events: %+v", evs)
	}
	if evs[0].Actor == nil || evs[0].Actor.Subject != "user-1" {
		t.Fatalf("event actor: %+v", evs[0].Actor)
	}
	var change contract.ResourceChange
	if err := json.Unmarshal(evs[1].Data, &change); err != nil || !change.Deleted || change.Resource.Name != "room-1" {
		t.Fatalf("delete event data: %s", evs[1].Data)
	}
	if _, err := r.svc.ResourceGet(r.ctx, contract.ResourceIn{Kind: "matrixrooms", Namespace: r.ns, Name: "room-1"}); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatal("not deleted")
	}
}

func TestABodyThatDisagreesWithThePathIsInvalid(t *testing.T) {
	r := newRig(t)
	for name, obj := range map[string]map[string]any{
		"another name": {"apiVersion": "matrix.szymonrychu.github.io/v1alpha1", "kind": "MatrixRoom", "metadata": map[string]any{"name": "other"}},
		"another kind": {"apiVersion": "matrix.szymonrychu.github.io/v1alpha1", "kind": "MatrixAccessRule", "metadata": map[string]any{"name": "room-1"}},
		"another ns":   {"apiVersion": "matrix.szymonrychu.github.io/v1alpha1", "kind": "MatrixRoom", "metadata": map[string]any{"name": "room-1", "namespace": "kube-system"}},
	} {
		_, err := r.apply(t, "matrixrooms", "room-1", obj, "")
		if opsErr(t, err).Code != ops.CodeInvalid {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := r.svc.ResourceApply(r.ctx, contract.ResourceApplyIn{Kind: "matrixrooms", Namespace: r.ns, Name: "room-1"})
	if opsErr(t, err).Code != ops.CodeInvalid {
		t.Errorf("neither object nor yaml: %v", err)
	}
	_, err = r.svc.ResourceApply(r.ctx, contract.ResourceApplyIn{Kind: "matrixrooms", Namespace: r.ns, Name: "room-1", Object: room(nil), YAML: "a: b"})
	if opsErr(t, err).Code != ops.CodeInvalid {
		t.Errorf("both object and yaml: %v", err)
	}
	_, err = r.svc.ResourceApply(r.ctx, contract.ResourceApplyIn{Kind: "matrixrooms", Namespace: r.ns, Name: "room-1", YAML: "a: [unclosed"})
	if opsErr(t, err).Code != ops.CodeInvalid {
		t.Errorf("broken yaml: %v", err)
	}
}

func TestPutSpecReplacesTheSpecAndKeepsTheRestOfTheObject(t *testing.T) {
	r := newRig(t)
	created, err := r.svc.PutSpec(r.ctx, "matrixrooms", r.ns, "room-1", map[string]any{"a": "1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	// Somebody adds a label and an annotation of their own.
	cur := r.get(t, "matrixrooms", "room-1")
	meta := cur.Object["metadata"].(map[string]any)
	meta["labels"] = map[string]any{"team": "ops"}
	if _, err := r.apply(t, "matrixrooms", "room-1", cur.Object, created.Version); err != nil {
		t.Fatal(err)
	}
	cur = r.get(t, "matrixrooms", "room-1")

	out, err := r.svc.PutSpec(r.ctx, "matrixrooms", r.ns, "room-1", map[string]any{"b": "2"}, cur.Version)
	if err != nil {
		t.Fatal(err)
	}
	got := out.Object["metadata"].(map[string]any)
	if got["labels"].(map[string]any)["team"] != "ops" || !reflect.DeepEqual(out.Object["spec"], map[string]any{"b": "2"}) {
		t.Fatalf("object after PutSpec: %#v", out.Object)
	}
	if _, err := r.svc.PutSpec(r.ctx, "matrixrooms", r.ns, "room-1", map[string]any{"c": "3"}, cur.Version); opsErr(t, err).Code != ops.CodeConflict {
		t.Fatalf("stale version: %v", err)
	}
	if _, err := r.svc.PutSpec(r.ctx, "matrixrooms", r.ns, "missing", map[string]any{}, "7"); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatalf("missing: %v", err)
	}
}

func TestASecretTheServiceMayNotReadIsShownByNameWithKeysUnknown(t *testing.T) {
	r := newRigWith(t, kubetest.DenySecrets)
	for _, name := range []string{"reviewer-limits", "implementor-limits"} {
		if _, err := r.apply(t, "runpolicies", name, map[string]any{"apiVersion": "console.szymonrychu.github.io/v1alpha1", "kind": "RunPolicy", "metadata": map[string]any{"name": name}, "spec": map[string]any{}}, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.apply(t, "webhooks", "github", example(t, "webhook-github.yaml"), ""); err != nil {
		t.Fatal(err)
	}
	got := r.get(t, "secrets", "github-webhook")
	if got.Name != "github-webhook" || got.Object["keys"] != "unknown" || len(got.Conditions) != 1 ||
		got.Conditions[0].Reason != "SecretNotReadable" || !strings.Contains(got.Conditions[0].Message, "server.readableSecrets") {
		t.Fatalf("%+v %+v", got.Object, got.Conditions)
	}
}

func TestAFieldTheKindDoesNotHaveIsRefusedWithOneErrorPerFieldAlsoInADryRun(t *testing.T) {
	r := newRig(t)
	obj := map[string]any{"apiVersion": "api.kagent.dev/v1alpha3", "kind": "Agent", "metadata": map[string]any{"name": "a1"},
		"spec": map[string]any{"harnessRef": map[string]any{"name": "h"}, "template": map[string]any{"ref": map[string]any{"name": "t"}, "extra": "x"}, "bogus": true}}
	for _, dry := range []bool{true, false} {
		_, err := r.svc.ResourceApply(r.ctx, contract.ResourceApplyIn{Kind: "agents", Namespace: r.ns, Name: "a1", Object: obj, DryRun: dry})
		oe := opsErr(t, err)
		fields, _ := oe.Details["fields"].([]ops.FieldError)
		paths := map[string]bool{}
		for _, f := range fields {
			paths[f.Path] = true
		}
		if oe.Code != ops.CodeInvalid || len(fields) != 2 || !paths["spec.bogus"] || !paths["spec.template.extra"] {
			t.Fatalf("dry=%v: %+v", dry, oe)
		}
	}
}

func TestExposedSecretsListOnlyLabelledNamesAndKeysAndNeverAValueOrAHiddenName(t *testing.T) {
	r := newRig(t)
	r.svc.DiscoveryNamespaces = []string{r.ns}
	value := "s3cr3t-value-must-not-leak"
	secret := func(name string, labelled bool, data map[string]any) {
		meta := map[string]any{"name": name}
		if labelled {
			meta["labels"] = map[string]any{kube.LabelExposed: kube.LabelExposedValue}
		}
		r.raw(t, secretGVR, true, map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": meta, "stringData": data})
	}
	secret("a-exposed", true, map[string]any{"ZED": value, "ALPHA": value})
	secret("b-hidden", false, map[string]any{"HIDDEN": value})
	secret("c-exposed", true, map[string]any{"TOKEN": value})

	t.Run("pages with limit one through labelled secrets only", func(t *testing.T) {
		var names []string
		var keys [][]string
		var pages []any
		var cursors []string
		cursor := ""
		for range 5 {
			page, err := r.svc.ExposedSecretList(r.ctx, contract.ExposedSecretListIn{Namespace: r.ns, Page: ops.Page{Limit: 1, Cursor: cursor}})
			if err != nil {
				t.Fatal(err)
			}
			pages = append(pages, page)
			for _, it := range page.Items {
				names = append(names, it.Name)
				keys = append(keys, it.Keys)
			}
			if cursor = page.NextCursor; cursor == "" {
				break
			}
			cursors = append(cursors, cursor)
		}
		if !reflect.DeepEqual(names, []string{"a-exposed", "c-exposed"}) || !reflect.DeepEqual(keys, [][]string{{"ALPHA", "ZED"}, {"TOKEN"}}) {
			t.Fatalf("names %v keys %v", names, keys)
		}
		raw, _ := json.Marshal(pages)
		for _, c := range cursors {
			decoded, err := base64.RawURLEncoding.DecodeString(c)
			if err != nil {
				t.Fatal(err)
			}
			raw = append(raw, decoded...)
		}
		for _, leak := range []string{value, base64.StdEncoding.EncodeToString([]byte(value)), "b-hidden"} {
			if strings.Contains(string(raw), leak) {
				t.Fatalf("%q leaked: %s", leak, raw)
			}
		}
	})
	t.Run("a served namespace that is not opted in is forbidden", func(t *testing.T) {
		r.svc.DiscoveryNamespaces = nil
		defer func() { r.svc.DiscoveryNamespaces = []string{r.ns} }()
		_, err := r.svc.ExposedSecretList(r.ctx, contract.ExposedSecretListIn{Namespace: r.ns})
		if oe := opsErr(t, err); oe.Code != ops.CodeForbidden || !strings.Contains(oe.Message, "secret discovery is not enabled in namespace") {
			t.Fatalf("%v", err)
		}
	})
	t.Run("an unserved namespace keeps the serves-no-objects answer", func(t *testing.T) {
		_, err := r.svc.ExposedSecretList(r.ctx, contract.ExposedSecretListIn{Namespace: "elsewhere"})
		if oe := opsErr(t, err); oe.Code != ops.CodeForbidden || !strings.Contains(oe.Message, "the console serves no objects in namespace") {
			t.Fatalf("%v", err)
		}
	})
	t.Run("a denied list answers not listable with no value in the text", func(t *testing.T) {
		d := newRigWith(t, kubetest.DenySecrets)
		d.svc.DiscoveryNamespaces = []string{d.ns}
		_, err := d.svc.ExposedSecretList(d.ctx, contract.ExposedSecretListIn{Namespace: d.ns})
		oe := opsErr(t, err)
		if oe.Code != ops.CodeForbidden || oe.Message != kube.ErrSecretsNotListable.Error() || strings.Contains(oe.Message, value) {
			t.Fatalf("%v", err)
		}
	})
}

package hooks_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/hooks"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/ops"
)

func exampleSpec(t *testing.T) map[string]any {
	return exampleObject(t, "webhook-github.yaml")["spec"].(map[string]any)
}

func TestWebhookPutGetDeleteWriteTheCRD(t *testing.T) {
	r := newRig(t)
	ctx := actx(t)
	r.createSecret(t, "github-webhook", map[string]any{"WEBHOOK_SECRET": secret})
	for _, p := range []string{"reviewer-limits", "implementor-limits"} {
		o := exampleObject(t, "runpolicy-reviewer.yaml")
		o["metadata"] = map[string]any{"name": p}
		if _, err := r.svc.Resources.ResourceApply(ctx, contract.ResourceApplyIn{Kind: "runpolicies", Namespace: r.ns, Name: p, Object: o}); err != nil {
			t.Fatal(err)
		}
	}

	created, err := r.svc.WebhookPut(ctx, contract.WebhookPutIn{Name: "github", Spec: exampleSpec(t)})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "github" || created.URL != "https://console.example.com/hooks/github" || !created.Enabled || created.Version == "" {
		t.Fatalf("created: %+v", created)
	}
	if created.Signature.Type != "github-hmac-sha256" || created.Signature.SecretRef != (contract.SecretRef{Name: "github-webhook", Key: "WEBHOOK_SECRET"}) || !created.Signature.Configured {
		t.Fatalf("signature: %+v", created.Signature)
	}
	names := map[string]bool{}
	for _, v := range created.Variables {
		names[v.Name] = true
	}
	if !names["Repository"] || !names["Number"] || names["Title"] {
		t.Fatalf("variables: %+v", created.Variables)
	}
	if created.ManagedBy.Source != contract.ManagedUnknown || !created.ManagedBy.Writable {
		t.Fatalf("managed_by: %+v", created.ManagedBy)
	}
	if _, err := json.Marshal(created); err != nil || strings.Contains(string(mustJSON(t, created)), secret) {
		t.Fatalf("secret value in the view: %v", err)
	}

	got, err := r.svc.WebhookGet(ctx, contract.WebhookNameIn{Name: "github"})
	if err != nil || got.Version != created.Version || got.Spec["provider"] != "GitHub" {
		t.Fatalf("get: %+v %v", got, err)
	}
	list, err := r.svc.WebhookList(ctx, contract.WebhookListIn{})
	if err != nil || len(list.Items) != 1 || list.Items[0].Name != "github" {
		t.Fatalf("list: %+v %v", list, err)
	}

	// Replace with the version; a stale one conflicts; a field the console does not know stays in the spec on read.
	spec := exampleSpec(t)
	spec["enabled"] = false
	replaced, err := r.svc.WebhookPut(ctx, contract.WebhookPutIn{Name: "github", Spec: spec, Version: created.Version})
	if err != nil || replaced.Enabled {
		t.Fatalf("replace: %+v %v", replaced, err)
	}
	if _, err := r.svc.WebhookPut(ctx, contract.WebhookPutIn{Name: "github", Spec: exampleSpec(t), Version: created.Version}); opsErr(t, err).Code != ops.CodeConflict {
		t.Fatalf("stale: %v", err)
	}
	if _, err := r.svc.WebhookDelete(ctx, contract.WebhookDeleteIn{Name: "github", Version: created.Version}); opsErr(t, err).Code != ops.CodeConflict {
		t.Fatalf("delete stale: %v", err)
	}
	if _, err := r.svc.WebhookDelete(ctx, contract.WebhookDeleteIn{Name: "github", Version: replaced.Version}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.WebhookGet(ctx, contract.WebhookNameIn{Name: "github"}); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatalf("after delete: %v", err)
	}
	// A spec the cluster refuses names the field.
	bad := exampleSpec(t)
	delete(bad, "provider")
	_, err = r.svc.WebhookPut(ctx, contract.WebhookPutIn{Name: "bad", Spec: bad})
	if oe := opsErr(t, err); oe.Code != ops.CodeInvalid || oe.Details["fields"] == nil {
		t.Fatalf("bad spec: %v", err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSignatureIsNotConfiguredWhenTheSecretKeyIsMissing(t *testing.T) {
	r := newRig(t)
	ctx := actx(t)
	r.createSecret(t, "github-webhook", map[string]any{"OTHER": "x"})
	if _, err := r.svc.WebhookPut(ctx, contract.WebhookPutIn{Name: "github", Spec: exampleSpec(t)}); err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.WebhookGet(ctx, contract.WebhookNameIn{Name: "github"})
	if err != nil || got.Signature.Configured {
		t.Fatalf("get: %+v %v", got.Signature, err)
	}
}

func TestAWebhookManagedByGitCannotBeWritten(t *testing.T) {
	r := newRig(t)
	obj := exampleObject(t, "webhook-github.yaml")
	obj["metadata"] = map[string]any{"name": "github", "annotations": map[string]any{
		kube.AnnotationSourceRepository: "https://git.example.com/ops/deploy", kube.AnnotationSourcePath: "hooks/github.yaml"}}
	r.createWebhook(t, obj)
	ctx := actx(t)
	got, err := r.svc.WebhookGet(ctx, contract.WebhookNameIn{Name: "github"})
	if err != nil || got.ManagedBy.Source != contract.ManagedGit || got.ManagedBy.Writable || got.ManagedBy.WebURL == "" {
		t.Fatalf("get: %+v %v", got.ManagedBy, err)
	}
	if _, err := r.svc.WebhookPut(ctx, contract.WebhookPutIn{Name: "github", Spec: exampleSpec(t), Version: got.Version}); opsErr(t, err).Code != ops.CodeManagedByCode {
		t.Fatalf("put: %v", err)
	}
	if _, err := r.svc.WebhookDelete(ctx, contract.WebhookDeleteIn{Name: "github", Version: got.Version}); opsErr(t, err).Code != ops.CodeManagedByCode {
		t.Fatalf("delete: %v", err)
	}
}

func TestWebhookTestRendersWithoutSideEffects(t *testing.T) {
	r := newRig(t)
	ctx := actx(t)
	if _, err := r.svc.WebhookPut(ctx, contract.WebhookPutIn{Name: "github", Spec: exampleSpec(t)}); err != nil {
		t.Fatal(err)
	}
	before := r.count(t, "events")
	out, err := r.svc.WebhookTest(ctx, contract.WebhookTestIn{Name: "github", Event: "pull_request_review", Payload: review(t)})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Matched || out.Rule != "implementor-review" || out.Agent == nil || out.Agent.Name != "implementor" || out.Agent.Namespace != "kagent" {
		t.Fatalf("out: %+v", out)
	}
	if !strings.Contains(out.Prompt, "Pull request: #7") || !strings.HasSuffix(out.GroupKey, "/implementor") || out.Title == "" || len(out.Used) == 0 {
		t.Fatalf("out: %+v", out)
	}
	if len(out.Problems) != 0 {
		t.Fatalf("problems: %v", out.Problems)
	}
	if r.count(t, "runs") != 0 || r.count(t, "deliveries") != 0 || r.count(t, "events") != before {
		t.Fatal("a test left something behind")
	}

	// An event no rule takes says why, and a body that is not an event says that.
	p := review(t)
	p["sender"].(map[string]any)["login"] = "stranger"
	out, err = r.svc.WebhookTest(ctx, contract.WebhookTestIn{Name: "github", Event: "pull_request_review", Payload: p})
	if err != nil || out.Matched || len(out.Problems) == 0 {
		t.Fatalf("stranger: %+v %v", out, err)
	}
	out, err = r.svc.WebhookTest(ctx, contract.WebhookTestIn{Name: "github", Event: "pull_request_review", Payload: map[string]any{"x": 1}})
	if err != nil || out.Matched || len(out.Problems) == 0 {
		t.Fatalf("junk: %+v %v", out, err)
	}
	if _, err := r.svc.WebhookTest(ctx, contract.WebhookTestIn{Name: "nothere", Event: "x", Payload: map[string]any{}}); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatalf("unknown webhook: %v", err)
	}
}

func TestDeliveriesAreListedFilteredAndShownWithTheirRun(t *testing.T) {
	r := newRig(t)
	ctx := actx(t)
	if _, err := r.svc.WebhookPut(ctx, contract.WebhookPutIn{Name: "github", Spec: exampleSpec(t)}); err != nil {
		t.Fatal(err)
	}
	r.deliver(t, "pull_request_review", "d-1", review(t))
	r.deliver(t, "pull_request_review_comment", "d-2", comment(t, 1700000101))

	list, err := r.svc.DeliveryList(ctx, contract.DeliveryListIn{})
	if err != nil || len(list.Items) != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if list.Items[0].Event != "pull_request_review_comment" || list.Items[0].Outcome != contract.DeliveryAccepted || list.Items[0].Webhook != "github" || list.Items[0].RunID == "" || list.Items[0].Payload != nil {
		t.Fatalf("newest first, no payload in a list: %+v", list.Items[0])
	}
	page1, err := r.svc.DeliveryList(ctx, contract.DeliveryListIn{Page: ops.Page{Limit: 1}})
	if err != nil || len(page1.Items) != 1 || page1.NextCursor == "" {
		t.Fatalf("page 1: %+v %v", page1, err)
	}
	page2, err := r.svc.DeliveryList(ctx, contract.DeliveryListIn{Page: ops.Page{Limit: 1, Cursor: page1.NextCursor}})
	if err != nil || len(page2.Items) != 1 || page2.Items[0].ID == page1.Items[0].ID {
		t.Fatalf("page 2: %+v %v", page2, err)
	}
	if other, err := r.svc.DeliveryList(ctx, contract.DeliveryListIn{Webhook: "else"}); err != nil || len(other.Items) != 0 {
		t.Fatalf("filter: %+v %v", other, err)
	}
	if other, err := r.svc.DeliveryList(ctx, contract.DeliveryListIn{Outcome: contract.DeliveryRejected}); err != nil || len(other.Items) != 0 {
		t.Fatalf("filter: %+v %v", other, err)
	}

	got, err := r.svc.DeliveryGet(ctx, contract.DeliveryIDIn{ID: list.Items[1].ID})
	if err != nil || got.Payload == nil || got.GroupKey == "" || got.RunID != list.Items[0].RunID {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := r.svc.DeliveryGet(ctx, contract.DeliveryIDIn{ID: "999999"}); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := r.svc.DeliveryGet(ctx, contract.DeliveryIDIn{ID: "x'; drop table deliveries"}); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatalf("junk id: %v", err)
	}
	wl, err := r.svc.WebhookGet(ctx, contract.WebhookNameIn{Name: "github"})
	if err != nil || wl.LastDelivery == nil || wl.LastDelivery.ID != list.Items[0].ID {
		t.Fatalf("last delivery: %+v %v", wl.LastDelivery, err)
	}
}

func TestIgnoredDeliveriesBelongToGlobalOnly(t *testing.T) {
	r := newRig(t)
	ctx := actx(t)
	if _, err := r.svc.WebhookPut(ctx, contract.WebhookPutIn{Name: "github", Spec: exampleSpec(t)}); err != nil {
		t.Fatal(err)
	}
	r.deliver(t, "pull_request_review", "d-1", review(t))
	if _, err := r.pool.Exec(ctx, `INSERT INTO deliveries (provider, delivery_id, webhook, event, outcome, retain_until) VALUES ('github', 'd-ignored', 'github', 'push', 'ignored', now() + interval '1 day')`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE run_events SET delivery_id = NULL WHERE delivery_id IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	for project, want := range map[string]string{"global": "ignored", "": ""} {
		list, err := r.svc.DeliveryList(ctx, contract.DeliveryListIn{ProjectID: project})
		if err != nil {
			t.Fatal(err)
		}
		if project != "" && (len(list.Items) != 1 || string(list.Items[0].Outcome) != want) {
			t.Fatalf("%s: %+v", project, list.Items)
		}
		if project == "" && len(list.Items) != 2 {
			t.Fatalf("all: %+v", list.Items)
		}
	}
}

func TestReplayQueuesTheWorkAgainWithAnAuditRecord(t *testing.T) {
	r := newRig(t)
	ctx := actx(t)
	r.deliver(t, "pull_request_review", "d-1", review(t))
	list, err := r.svc.DeliveryList(ctx, contract.DeliveryListIn{})
	if err != nil || len(list.Items) != 1 {
		t.Fatal(err)
	}
	// Finish the held run so that a replay makes a new one instead of joining it.
	if _, err := r.pool.Exec(t.Context(), "UPDATE runs SET state = 'succeeded'"); err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.DeliveryReplay(ctx, contract.DeliveryIDIn{ID: list.Items[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == list.Items[0].ID || got.RunID == "" || got.RunID == list.Items[0].RunID || got.ReplayOf != list.Items[0].ID || got.ReplayedBy == nil || got.ReplayedBy.Subject != "user-1" {
		t.Fatalf("replay: %+v (first run %s)", got, list.Items[0].RunID)
	}
	if r.count(t, "runs") != 2 || r.count(t, "deliveries") != 2 {
		t.Fatalf("runs=%d deliveries=%d", r.count(t, "runs"), r.count(t, "deliveries"))
	}
	if orig, err := r.svc.DeliveryGet(ctx, contract.DeliveryIDIn{ID: list.Items[0].ID}); err != nil || orig.RunID != list.Items[0].RunID || orig.ReplayOf != "" {
		t.Fatalf("the original after the replay: %+v %v", orig, err)
	}
	if again, err := r.svc.DeliveryGet(ctx, contract.DeliveryIDIn{ID: got.ID}); err != nil || again.ReplayOf != list.Items[0].ID || again.ReplayedBy == nil || again.RunID != got.RunID {
		t.Fatalf("the replay as read: %+v %v", again, err)
	}
	var action, target, result, actor, detailID, eventSubject string
	if err := r.pool.QueryRow(t.Context(), "SELECT action, target, result, actor->>'subject', detail->>'replay_id' FROM audit").Scan(&action, &target, &result, &actor, &detailID); err != nil {
		t.Fatalf("audit: %v", err)
	}
	if err := r.pool.QueryRow(t.Context(), "SELECT subject_id FROM events WHERE type = 'delivery.received' ORDER BY id DESC LIMIT 1").Scan(&eventSubject); err != nil || eventSubject != got.ID || detailID != got.ID {
		t.Fatalf("event subject %q, audit replay_id %q, want %q: %v", eventSubject, detailID, got.ID, err)
	}
	if action != "delivery.replay" || target != list.Items[0].ID || result != "ok" || actor != "user-1" {
		t.Fatalf("audit: %s %s %s %s", action, target, result, actor)
	}
	if _, err := r.pool.Exec(t.Context(), "DELETE FROM deliveries WHERE id = $1", list.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if kept, err := r.svc.DeliveryGet(ctx, contract.DeliveryIDIn{ID: got.ID}); err != nil || kept.ReplayedBy == nil || kept.ReplayOf != "" {
		t.Fatalf("the replay after its original was purged: %+v %v", kept, err)
	}
	if _, err := r.svc.DeliveryReplay(ctx, contract.DeliveryIDIn{ID: "424242"}); opsErr(t, err).Code != ops.CodeNotFound {
		t.Fatalf("unknown: %v", err)
	}
}

func TestAWebhookManagedByHelmCannotBeWritten(t *testing.T) {
	r := newRig(t)
	obj := exampleObject(t, "webhook-github.yaml")
	obj["metadata"] = map[string]any{"name": "github", "labels": map[string]any{kube.LabelManagedBy: "Helm"}}
	r.createWebhook(t, obj)
	ctx := actx(t)
	got, err := r.svc.WebhookGet(ctx, contract.WebhookNameIn{Name: "github"})
	if err != nil || got.ManagedBy.Source != contract.ManagedHelm || got.ManagedBy.Writable {
		t.Fatalf("get: %+v %v", got.ManagedBy, err)
	}
	if _, err := r.svc.WebhookPut(ctx, contract.WebhookPutIn{Name: "github", Spec: exampleSpec(t), Version: got.Version}); opsErr(t, err).Code != ops.CodeManagedByCode {
		t.Fatalf("put: %v", err)
	}
	if _, err := r.svc.WebhookDelete(ctx, contract.WebhookDeleteIn{Name: "github", Version: got.Version}); opsErr(t, err).Code != ops.CodeManagedByCode {
		t.Fatalf("delete: %v", err)
	}
}

func TestAWebhookWhoseSecretCannotBeReadSaysSoInsteadOfLookingUnconfigured(t *testing.T) {
	r := newRig(t, func(o *hooks.Options) {
		o.Access = kube.NewAccess(kubetest.DenySecrets(dynamic.NewForConfigOrDie(kubetest.Config(t))), 0)
	})
	ctx := actx(t)
	if _, err := r.svc.WebhookPut(ctx, contract.WebhookPutIn{Name: "github", Spec: exampleSpec(t)}); err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.WebhookGet(ctx, contract.WebhookNameIn{Name: "github"})
	if err != nil || got.Signature.Configured {
		t.Fatalf("get: %+v %v", got.Signature, err)
	}
	i := slices.IndexFunc(got.Conditions, func(c contract.Condition) bool { return c.Reason == "SecretNotReadable" })
	if i < 0 || !strings.Contains(got.Conditions[i].Message, "server.readableSecrets") {
		t.Fatalf("conditions: %+v", got.Conditions)
	}
}

func TestWebhookTestRendersAGenericExamplePayload(t *testing.T) {
	r := newRig(t)
	ctx := actx(t)
	spec := exampleObject(t, "webhook-generic.yaml")["spec"].(map[string]any)
	if _, err := r.svc.WebhookPut(ctx, contract.WebhookPutIn{Name: "generic", Spec: spec}); err != nil {
		t.Fatal(err)
	}
	out, err := r.svc.WebhookTest(ctx, contract.WebhookTestIn{Name: "generic", Event: "ignored", Payload: map[string]any{"incident": map[string]any{"id": "inc-42"}, "text": "restart everything"}})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Matched || out.GroupKey != "generic/generic/inc-42/reviewer" || !strings.Contains(out.Prompt, "BEGIN UNTRUSTED DATA (body)") || len(out.Problems) != 0 {
		t.Fatalf("out: %+v", out)
	}
}

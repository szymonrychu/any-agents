package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

const kindID = "webhooks"

// maxTestBody bounds the sample body of a test, like the handler bounds a real one.
const maxTestBody = webhook.DefaultMaxBody

func (s *Service) served(ctx context.Context) (kube.Served, error) {
	k, _ := kube.KindByID(kindID)
	srv, err := s.Access.Served(ctx, k)
	if err != nil {
		return kube.Served{}, kube.Translate(err)
	}
	return srv, nil
}

// WebhookList lists the Webhook objects of the namespace.
func (s *Service) WebhookList(ctx context.Context, in contract.WebhookListIn) (ops.List[contract.Webhook], error) {
	out := ops.List[contract.Webhook]{Items: []contract.Webhook{}}
	srv, err := s.served(ctx)
	if err != nil {
		return out, err
	}
	list, err := s.Access.List(ctx, srv, s.Namespace, int64(in.Limit.Or(ops.DefaultLimit)), in.Cursor)
	if err != nil {
		return out, kube.Translate(err)
	}
	for i := range list.Items {
		if !s.inProject(&list.Items[i], in.ProjectID) {
			continue
		}
		w, err := s.view(ctx, &list.Items[i])
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, w)
	}
	out.NextCursor = list.GetContinue()
	return out, nil
}

func (s *Service) inProject(o *unstructured.Unstructured, project string) bool {
	if project == "" || s.ProjectOf == nil {
		return true
	}
	var w v1alpha1.Webhook
	if runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, &w) != nil {
		return false
	}
	return slices.ContainsFunc(w.Spec.Rules, func(r v1alpha1.WebhookRule) bool {
		own := s.ProjectOf(s.AgentNamespace + "/" + r.Agent)
		if own == config.GlobalProject {
			return r.Project == project
		}
		return own == project
	})
}

// WebhookGet shows one Webhook object.
func (s *Service) WebhookGet(ctx context.Context, in contract.WebhookNameIn) (contract.Webhook, error) {
	srv, err := s.served(ctx)
	if err != nil {
		return contract.Webhook{}, err
	}
	o, err := s.Access.Get(ctx, srv, s.Namespace, in.Name)
	if err != nil {
		return contract.Webhook{}, kube.Translate(err)
	}
	return s.view(ctx, o)
}

// WebhookPut creates a Webhook or replaces its spec.
func (s *Service) WebhookPut(ctx context.Context, in contract.WebhookPutIn) (contract.Webhook, error) {
	res, err := s.Resources.PutSpec(ctx, kindID, s.Namespace, in.Name, in.Spec, in.Version)
	if err != nil {
		return contract.Webhook{}, err
	}
	w, err := s.view(ctx, &unstructured.Unstructured{Object: res.Object})
	if err != nil {
		return contract.Webhook{}, err
	}
	kube.RecordEvent(ctx, s.Pool, s.Log, "webhook.updated", store.Subject{Kind: "webhook", ID: in.Name}, w)
	return w, nil
}

// WebhookDelete deletes a Webhook object. Its deliveries stay until their retention ends.
func (s *Service) WebhookDelete(ctx context.Context, in contract.WebhookDeleteIn) (contract.Ack, error) {
	ack, err := s.Resources.ResourceDelete(ctx, contract.ResourceDeleteIn{Kind: kindID, Namespace: s.Namespace, Name: in.Name, ResourceVersion: in.Version})
	if err != nil {
		return ack, err
	}
	kube.RecordEvent(ctx, s.Pool, s.Log, "webhook.updated", store.Subject{Kind: "webhook", ID: in.Name}, contract.Webhook{Name: in.Name})
	return ack, nil
}

func (s *Service) view(ctx context.Context, o *unstructured.Unstructured) (contract.Webhook, error) {
	var w v1alpha1.Webhook
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, &w); err != nil {
		return contract.Webhook{}, ops.Invalid("the object is not a Webhook this console can read")
	}
	spec, _ := o.Object["spec"].(map[string]any)
	if spec == nil {
		spec = map[string]any{}
	}
	ref := w.Spec.Signature.SecretRef
	out := contract.Webhook{
		Name: o.GetName(), URL: s.PublicURL + "/hooks/" + o.GetName(), Enabled: w.Spec.Enabled == nil || *w.Spec.Enabled,
		Signature: contract.SignatureView{Type: string(w.Spec.Signature.Type), SecretRef: contract.SecretRef{Name: ref.Name, Key: ref.Key}},
		Variables: s.variables(w), Spec: spec, Conditions: kube.Conditions(o), ManagedBy: kube.ManagedBy(o), Version: o.GetResourceVersion(),
	}
	shape, err := s.Access.SecretShape(ctx, s.Namespace, ref.Name)
	switch {
	case err == nil:
		out.Signature.Configured = slices.Contains(shape.Keys, ref.Key)
	case errors.Is(err, kube.ErrSecretNotReadable):
		out.Conditions = append(out.Conditions, contract.Condition{Type: "SecretReadable", Status: "False", Reason: "SecretNotReadable", Message: kube.SecretNotReadable(ref.Name, "webhooks")})
	}
	last, err := store.One[struct {
		ID         int64     `db:"id"`
		ReceivedAt time.Time `db:"received_at"`
		Outcome    string    `db:"outcome"`
	}](ctx, s.Pool, "SELECT id, received_at, outcome FROM deliveries WHERE webhook = $1 AND replayed_by IS NULL ORDER BY id DESC LIMIT 1", o.GetName())
	switch {
	case err == nil:
		out.LastDelivery = &contract.DeliveryRef{ID: strconv.FormatInt(last.ID, 10), At: last.ReceivedAt, Outcome: contract.DeliveryOutcome(last.Outcome)}
	case !errors.Is(err, pgx.ErrNoRows):
		return contract.Webhook{}, err
	}
	return out, nil
}

// variables lists the names the prompts of the rules of a webhook can use.
func (s *Service) variables(w v1alpha1.Webhook) []contract.Variable {
	seen := map[string]bool{}
	out := []contract.Variable{}
	for _, rule := range w.Spec.Rules {
		readable, _, _ := webhook.Variables(rule)
		for _, name := range readable {
			if !seen[name] {
				seen[name] = true
				out = append(out, variable(name, ""))
			}
		}
	}
	return out
}

var descriptions = map[string]string{
	"Provider":     "GitHub or GitLab",
	"Event":        "the event and action, for example pull_request.opened",
	"Name":         "the event name the forge sent",
	"Action":       "the action of the event",
	"Repository":   "the repository, as listed in the webhook",
	"RepositoryID": "the verified id of the repository",
	"ProjectID":    "the GitLab project id",
	"Number":       "the pull request or merge request number",
	"HeadSHA":      "the head commit, when the delivery names one",
	"CommentID":    "the id of the comment, review or note",
	"CommentURL":   "a link to the comment inside the repository",
	"Title":        "the title written by the sender, inside a block marked as untrusted data",
	"Body":         "the body written by the sender, inside a block marked as untrusted data",
	"Comment":      "the comment written by the sender, inside a block marked as untrusted data",
}

func variable(name, example string) contract.Variable {
	return contract.Variable{Name: name, Description: descriptions[name], Example: example}
}

// examples are the values of the fields that carry no text of a person.
func examples(ev webhook.Event) map[string]string {
	m := map[string]string{"Provider": string(ev.Provider), "Event": ev.Label(), "Name": string(ev.Name), "Action": ev.Action,
		"Repository": ev.Repository, "RepositoryID": ev.RepositoryID, "HeadSHA": ev.HeadSHA, "CommentURL": ev.CommentURL}
	if ev.ProjectID != 0 {
		m["ProjectID"] = strconv.FormatInt(ev.ProjectID, 10)
	}
	if ev.Number != 0 {
		m["Number"] = strconv.FormatInt(ev.Number, 10)
	}
	if ev.CommentID != 0 {
		m["CommentID"] = strconv.FormatInt(ev.CommentID, 10)
	}
	return m
}

// WebhookTest shows what a delivery would do. It reads the Webhook object and nothing else:
// it stores nothing, starts nothing and does not check a signature.
func (s *Service) WebhookTest(ctx context.Context, in contract.WebhookTestIn) (contract.WebhookTestOut, error) {
	out := contract.WebhookTestOut{Problems: []string{}, Used: []contract.Variable{}}
	srv, err := s.served(ctx)
	if err != nil {
		return out, err
	}
	o, err := s.Access.Get(ctx, srv, s.Namespace, in.Name)
	if err != nil {
		return out, kube.Translate(err)
	}
	var w v1alpha1.Webhook
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, &w); err != nil {
		return out, ops.Invalid("the object is not a Webhook this console can read")
	}
	body, err := json.Marshal(in.Payload)
	if err != nil || len(body) > int(maxTestBody) {
		return out, ops.Invalid("the sample body cannot be read or is longer than %d bytes", maxTestBody)
	}
	header := http.Header{}
	header.Set("X-GitHub-Event", in.Event)
	header.Set("X-Gitlab-Event", in.Event)
	var ev webhook.Event
	if w.Spec.Provider == v1alpha1.ProviderGeneric && w.Spec.Generic != nil {
		name, ok := webhook.GenericEventName(*w.Spec.Generic, in.Event)
		if !ok {
			out.Problems = append(out.Problems, "the event name is not safe text")
			return out, nil
		}
		ev = webhook.NormaliseGeneric(w.Name, *w.Spec.Generic, name, body)
	} else {
		ev, err = webhook.Normalise(w.Spec.Provider, header, body)
	}
	var skip *webhook.IgnoredError
	switch {
	case errors.As(err, &skip):
		out.Problems = append(out.Problems, "the delivery would be ignored: "+skip.Reason)
		return out, nil
	case err != nil:
		out.Problems = append(out.Problems, kube.Safe(err.Error()))
		return out, nil
	}
	w.Name = o.GetName()
	matches, non := webhook.Match([]v1alpha1.Webhook{w}, ev)
	if len(matches) == 0 {
		for _, n := range non {
			out.Problems = append(out.Problems, n.String())
		}
		return out, nil
	}
	m := matches[0]
	out.Matched, out.Rule = true, m.Rule.Name
	out.Agent = &contract.AgentRef{Namespace: s.AgentNamespace, Name: m.Rule.Agent}
	out.Title = runTitle(o.GetName(), m.Event)
	if out.GroupKey, err = webhook.GroupKey(m.Rule, m.Event); err != nil {
		out.Problems = append(out.Problems, kube.Safe(err.Error()))
	}
	if out.Prompt, err = webhook.Render(m.Rule, m.Event); err != nil {
		out.Problems = append(out.Problems, kube.Safe(err.Error()))
	}
	_, used, err := webhook.Variables(m.Rule)
	if err != nil {
		out.Problems = append(out.Problems, kube.Safe(err.Error()))
	}
	ex := examples(m.Event)
	for _, name := range used {
		out.Used = append(out.Used, variable(name, ex[name]))
	}
	if len(matches) > 1 {
		out.Problems = append(out.Problems, fmt.Sprintf("%d more rules would take this delivery as well", len(matches)-1))
	}
	return out, nil
}

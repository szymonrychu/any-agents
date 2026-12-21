package controllers

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/repourl"
	"github.com/szymonrychu/any-agents/internal/schedule"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

// Reasons of the Ready condition.
const (
	ReasonReady             = "Ready"
	ReasonDisabled          = "Disabled"
	ReasonInvalidSpec       = "InvalidSpec"
	ReasonPolicyNotFound    = "PolicyNotFound"
	ReasonSecretNotFound    = "SecretNotFound"
	ReasonSecretTooShort    = "SecretTooShort"
	ReasonNoAgents          = "NoAgents"
	ReasonWrongProject      = "WrongProject"
	ReasonDuplicateURL      = "DuplicateURL"
	ReasonSecretNotReadable = "SecretNotReadable"
)

const maxMessage = 1000

func (c *Controllers) work(ctx context.Context, plural string) {
	q := c.queues[plural]
	for {
		key, shutdown := q.Get()
		if shutdown {
			return
		}
		if err := c.sync(ctx, plural, key); err != nil {
			switch {
			case ctx.Err() != nil:
			case apierrors.IsConflict(err):
				c.Log.Debug("reconcile again: the object moved on", "kind", plural, "key", key)
			default:
				c.Log.Warn("reconcile", "kind", plural, "key", key, "err", err.Error())
			}
			q.AddRateLimited(key)
		} else {
			q.Forget(key)
		}
		q.Done(key)
	}
}

// sync reconciles one object: it works out the conditions from the object and what it refers to,
// and writes them when they differ from what the object says.
func (c *Controllers) sync(ctx context.Context, plural, key string) error {
	if plural == "messagechannels" {
		return c.syncChannel(ctx, key)
	}
	raw, exists, err := c.informers[plural].GetStore().GetByKey(key)
	if err != nil || !exists {
		return err
	}
	u, ok := raw.(*unstructured.Unstructured)
	if !ok {
		return nil
	}
	o := u.DeepCopy()
	var wanted []metav1.Condition
	switch plural {
	case "webhooks":
		wanted, err = c.webhookConditions(ctx, o)
	case "schedules":
		wanted, err = c.scheduleConditions(o)
	case "runpolicies":
		wanted, err = c.policyConditions(o)
	case "repositories":
		wanted, err = c.repositoryConditions(ctx, o)
	}
	if err != nil {
		return err
	}
	return c.write(ctx, plural, o, wanted)
}

func ready(status metav1.ConditionStatus, reason, message string) metav1.Condition {
	if len(message) > maxMessage {
		message = message[:maxMessage]
	}
	return metav1.Condition{Type: v1alpha1.ConditionReady, Status: status, Reason: reason, Message: message}
}

func convert[T any](o *unstructured.Unstructured) (T, error) {
	var t T
	err := runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, &t)
	return t, err
}

func (c *Controllers) policyMissing(refs ...*v1alpha1.PolicyReference) []string {
	var missing []string
	for _, r := range refs {
		if r == nil {
			continue
		}
		if _, ok := c.RunPolicy(r.Name); !ok {
			missing = append(missing, r.Name)
		}
	}
	return missing
}

func (c *Controllers) webhookConditions(ctx context.Context, o *unstructured.Unstructured) ([]metav1.Condition, error) {
	w, err := convert[v1alpha1.Webhook](o)
	if err != nil {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonInvalidSpec, "the object cannot be read: "+err.Error())}, nil
	}
	if err := webhook.Validate(w.Spec); err != nil {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonInvalidSpec, err.Error())}, nil
	}
	var refs []*v1alpha1.PolicyReference
	for _, r := range w.Spec.Rules {
		refs = append(refs, r.PolicyRef)
		if problem := c.runProjectProblem(r.Agent, r.Project); problem != "" {
			return []metav1.Condition{ready(metav1.ConditionFalse, ReasonWrongProject, "rule "+r.Name+": "+problem)}, nil
		}
	}
	if missing := c.policyMissing(refs...); len(missing) > 0 {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonPolicyNotFound, "RunPolicy not found: "+strings.Join(missing, ", "))}, nil
	}
	if w.Spec.Enabled != nil && !*w.Spec.Enabled {
		return []metav1.Condition{ready(metav1.ConditionTrue, ReasonDisabled, "the webhook is disabled: deliveries to it are refused")}, nil
	}
	ref := w.Spec.Signature.SecretRef
	secret, _, err := c.secrets.Get(ctx, ref.Name, ref.Key)
	switch {
	case errors.Is(err, errSecretMissing):
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonSecretNotFound, fmt.Sprintf("Secret %s with key %s was not found in this namespace", ref.Name, ref.Key))}, nil
	case errors.Is(err, errSecretNotReadable):
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonSecretNotReadable, kube.SecretNotReadable(ref.Name, "webhooks"))}, nil
	case err != nil:
		return nil, err
	case len(secret) < webhook.SecretMinLength:
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonSecretTooShort, fmt.Sprintf("the shared secret must be at least %d bytes long", webhook.SecretMinLength))}, nil
	}
	return []metav1.Condition{ready(metav1.ConditionTrue, ReasonReady, "the webhook is served")}, nil
}

func (c *Controllers) scheduleConditions(o *unstructured.Unstructured) ([]metav1.Condition, error) {
	s, err := convert[v1alpha1.Schedule](o)
	if err != nil {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonInvalidSpec, "the object cannot be read: "+err.Error())}, nil
	}
	if err := schedule.Validate(s.Spec); err != nil {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonInvalidSpec, err.Error())}, nil
	}
	if problem := c.runProjectProblem(s.Spec.Agent, s.Spec.Project); problem != "" {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonWrongProject, problem)}, nil
	}
	if missing := c.policyMissing(s.Spec.PolicyRef); len(missing) > 0 {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonPolicyNotFound, "RunPolicy not found: "+strings.Join(missing, ", "))}, nil
	}
	return []metav1.Condition{ready(metav1.ConditionTrue, ReasonReady, "the schedule fires")}, nil
}

func (c *Controllers) policyConditions(o *unstructured.Unstructured) ([]metav1.Condition, error) {
	p, err := convert[v1alpha1.RunPolicy](o)
	if err != nil {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonInvalidSpec, "the object cannot be read: "+err.Error())}, nil
	}
	applied := metav1.Condition{Type: "Applied", Status: metav1.ConditionTrue, Reason: "Applied", Message: "the queue applies everything the policy sets"}
	if notes := notApplied(p.Name, p.Spec); len(notes) > 0 {
		applied.Status, applied.Reason, applied.Message = metav1.ConditionFalse, "PartlyApplied", strings.Join(notes, "; ")
	}
	return []metav1.Condition{ready(metav1.ConditionTrue, ReasonReady, "the policy is valid"), applied}, nil
}

func (c *Controllers) repositoryConditions(ctx context.Context, o *unstructured.Unstructured) ([]metav1.Condition, error) {
	r, err := convert[v1alpha1.Repository](o)
	if err != nil {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonInvalidSpec, "the object cannot be read: "+err.Error())}, nil
	}
	if u, err := url.Parse(r.Spec.URL); err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonInvalidSpec, "url must be an https address without credentials")}, nil
	}
	if twins := c.sameRepository(r); len(twins) > 0 {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonDuplicateURL, "the push gate serves none of the objects that describe one repository, the others are: "+strings.Join(twins, ", "))}, nil
	}
	if problem := c.projectProblem(r); problem != "" {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonWrongProject, problem)}, nil
	}
	if len(r.Spec.Agents) == 0 {
		return []metav1.Condition{ready(metav1.ConditionFalse, ReasonNoAgents, "agents is empty: no agent may fetch or push, name them as namespace/name or use \"*\"")}, nil
	}
	var refs []v1alpha1.SecretKeyReference
	if r.Spec.ReadCredentialRef != nil {
		refs = append(refs, *r.Spec.ReadCredentialRef)
	}
	if r.Spec.WriteCredentialRef != nil {
		refs = append(refs, *r.Spec.WriteCredentialRef)
	}
	for _, ref := range refs {
		if _, _, err := c.secrets.Get(ctx, ref.Name, ref.Key); errors.Is(err, errSecretMissing) {
			return []metav1.Condition{ready(metav1.ConditionFalse, ReasonSecretNotFound, fmt.Sprintf("Secret %s with key %s was not found in this namespace", ref.Name, ref.Key))}, nil
		} else if errors.Is(err, errSecretNotReadable) {
			return []metav1.Condition{ready(metav1.ConditionFalse, ReasonSecretNotReadable, kube.SecretNotReadable(ref.Name, "repositories"))}, nil
		} else if err != nil {
			return nil, err
		}
	}
	return []metav1.Condition{ready(metav1.ConditionTrue, ReasonReady, "the repository is usable")}, nil
}

func (c *Controllers) agentProject(agent string) string {
	if c.ProjectOf == nil {
		return config.DefaultProject
	}
	return c.ProjectOf(agent)
}

func (c *Controllers) runProjectProblem(agent, project string) string {
	own := c.agentProject(c.AgentNamespace + "/" + agent)
	if own != config.GlobalProject {
		if project != "" && project != own {
			return fmt.Sprintf("the agent %s belongs to the project %q: its runs cannot be bound to %q", agent, own, project)
		}
		return ""
	}
	if project == "" {
		return fmt.Sprintf("the agent %s is global: project says which project its runs are bound to", agent)
	}
	if project == config.GlobalProject {
		if c.CanBindGlobal == nil || !c.CanBindGlobal(c.AgentNamespace+"/"+agent) {
			return fmt.Sprintf("the agent %s holds no grant on every project: it cannot be bound to global", agent)
		}
		return ""
	}
	if _, ok := c.Options.Repositories()[project]; !ok {
		return fmt.Sprintf("the project %q is not declared", project)
	}
	return ""
}

func (c *Controllers) projectProblem(r v1alpha1.Repository) string {
	project := r.Spec.Project
	known := c.Options.Repositories()
	if _, ok := known[project]; !ok {
		return fmt.Sprintf("the project %q is not declared", project)
	}
	if !listedIn(known, project, r) {
		return fmt.Sprintf("the url is not one of the repositories of the project %q", project)
	}
	agents := slices.Clone(r.Spec.Agents)
	for _, rule := range r.Spec.Gate {
		agents = append(agents, rule.RequesterAgents...)
	}
	for _, a := range agents {
		if p := c.agentProject(a); a != "*" && p != project && p != config.GlobalProject {
			return fmt.Sprintf("the agent %s is not in the project %q", a, project)
		}
	}
	return ""
}

func listedIn(known map[string]config.ProjectRepositories, project string, r v1alpha1.Repository) bool {
	_, path, err := repourl.Canonical(r.Spec.URL)
	if err != nil {
		return false
	}
	entries := func(p config.ProjectRepositories) []string {
		if r.Spec.Forge == v1alpha1.ProviderGitLab {
			return p.GitLab
		}
		return p.GitHub
	}
	exact := func(list []string) bool {
		return slices.ContainsFunc(list, func(e string) bool { return strings.EqualFold(e, path) })
	}
	if exact(entries(known[project])) {
		return true
	}
	for other, p := range known {
		if other != project && exact(entries(p)) {
			return false
		}
	}
	return config.RepositoryListed(entries(known[project]), path)
}

// sameRepository names the other objects whose URL is the same repository.
func (c *Controllers) sameRepository(r v1alpha1.Repository) []string {
	key := repourl.Key(r.Spec.URL)
	var twins []string
	for _, o := range all[v1alpha1.Repository](c, "repositories") {
		if o.Name != r.Name && key != "" && repourl.Key(o.Spec.URL) == key {
			twins = append(twins, o.Name)
		}
	}
	slices.Sort(twins)
	return twins
}

// write stores the wanted conditions and observedGeneration, unless the object already says the
// same. A conflict is returned, and the object is reconciled again.
func (c *Controllers) write(ctx context.Context, plural string, o *unstructured.Unstructured, wanted []metav1.Condition) error {
	old := conditionsOf(o)
	merged := append([]metav1.Condition(nil), old...)
	for _, w := range wanted {
		w.ObservedGeneration = o.GetGeneration()
		meta.SetStatusCondition(&merged, w)
	}
	if c.Leads != nil && !c.Leads() {
		return nil
	}
	observed, _, _ := unstructured.NestedInt64(o.Object, "status", "observedGeneration")
	if observed == o.GetGeneration() && sameConditions(old, merged) {
		return nil
	}
	list := make([]any, 0, len(merged))
	for i := range merged {
		m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&merged[i])
		if err != nil {
			return err
		}
		list = append(list, m)
	}
	if err := unstructured.SetNestedField(o.Object, o.GetGeneration(), "status", "observedGeneration"); err != nil {
		return err
	}
	if err := unstructured.SetNestedSlice(o.Object, list, "status", "conditions"); err != nil {
		return err
	}
	_, err := c.Dyn.Resource(c.gvr(plural)).Namespace(c.Namespace).UpdateStatus(ctx, o, metav1.UpdateOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

func conditionsOf(o *unstructured.Unstructured) []metav1.Condition {
	list, _, _ := unstructured.NestedSlice(o.Object, "status", "conditions")
	var out []metav1.Condition
	for _, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		var c metav1.Condition
		if runtime.DefaultUnstructuredConverter.FromUnstructured(m, &c) == nil {
			out = append(out, c)
		}
	}
	return out
}

func sameConditions(a, b []metav1.Condition) bool {
	if len(a) != len(b) {
		return false
	}
	strip := func(c metav1.Condition) metav1.Condition { c.LastTransitionTime = metav1.Time{}; return c }
	for i := range a {
		if !reflect.DeepEqual(strip(a[i]), strip(b[i])) {
			return false
		}
	}
	return true
}

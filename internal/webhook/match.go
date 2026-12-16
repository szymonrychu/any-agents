package webhook

import (
	"fmt"
	"slices"
	"strings"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
)

// Matched is one rule that accepted an Event. Event is the event as the rule
// sees it: for GitLab its Repository is the configured path of the project.
type Matched struct {
	Webhook string
	Rule    v1alpha1.WebhookRule
	Event   Event
}

// NonMatch says why a webhook or one of its rules did not take an Event. Rule
// is empty when the whole webhook refused. A reason names what the object
// asked for and never repeats text of the delivery.
type NonMatch struct {
	Webhook string
	Rule    string
	Reason  string
}

func (n NonMatch) String() string {
	if n.Rule == "" {
		return fmt.Sprintf("webhook %s: %s", n.Webhook, n.Reason)
	}
	return fmt.Sprintf("webhook %s, rule %s: %s", n.Webhook, n.Rule, n.Reason)
}

// Match tests an event against the rules of every webhook. It returns the
// rules that take the event, each making one piece of work, and for every
// webhook or rule that does not, a reason a person can read.
func Match(webhooks []v1alpha1.Webhook, ev Event) ([]Matched, []NonMatch) {
	var matches []Matched
	var non []NonMatch
	for _, hook := range webhooks {
		resolved, reason := scope(hook.Spec, ev)
		if reason != "" {
			non = append(non, NonMatch{Webhook: hook.Name, Reason: reason})
			continue
		}
		for _, rule := range hook.Spec.Rules {
			if reason := ruleRefusal(rule, resolved); reason != "" {
				non = append(non, NonMatch{Webhook: hook.Name, Rule: rule.Name, Reason: reason})
				continue
			}
			matches = append(matches, Matched{Webhook: hook.Name, Rule: rule, Event: resolved})
		}
	}
	return matches, non
}

// scope checks what is true for the whole webhook and returns the event with
// the trusted label of its project.
func scope(spec v1alpha1.WebhookSpec, ev Event) (Event, string) {
	if spec.Enabled != nil && !*spec.Enabled {
		return ev, "the webhook is disabled"
	}
	if spec.Provider != ev.Provider {
		return ev, fmt.Sprintf("the delivery comes from %s and the webhook is for %s", ev.Provider, spec.Provider)
	}
	if spec.Provider == v1alpha1.ProviderGeneric {
		return ev, ""
	}
	switch spec.Provider {
	case v1alpha1.ProviderGitHub:
		if !slices.Contains(spec.Repositories, ev.Repository) {
			return ev, "the repository is not listed"
		}
	case v1alpha1.ProviderGitLab:
		i := slices.IndexFunc(spec.Projects, func(p v1alpha1.GitLabProject) bool { return ev.ProjectID != 0 && p.ID == ev.ProjectID })
		if i < 0 {
			return ev, "the project is not listed"
		}
		ev.Repository = ""
		if spec.Projects[i].Path != nil {
			ev.Repository = *spec.Projects[i].Path
		}
	}
	if !allowed(spec.Senders, ev.Sender) {
		return ev, "the sender is not allowed"
	}
	if !allowed(spec.Authors, ev.Author) {
		return ev, "the author is not allowed"
	}
	if spec.Commenters != nil && ev.carriesCommenter() && !allowed(*spec.Commenters, ev.Commenter) {
		return ev, "the commenter is not allowed"
	}
	return ev, ""
}

// allowed is true when the login or the numeric id of the actor is listed. An
// absent login or id never matches, and an empty list allows nobody.
func allowed(list v1alpha1.ActorList, a Actor) bool {
	return (a.Login != "" && slices.Contains(list.Logins, a.Login)) || (a.ID != 0 && slices.Contains(list.IDs, a.ID))
}

// ruleRefusal returns the reason a rule does not take the event, or "".
func ruleRefusal(r v1alpha1.WebhookRule, ev Event) string {
	if !slices.ContainsFunc(r.Events, func(s v1alpha1.EventSelector) bool {
		return s.Name == ev.Name && (len(s.Actions) == 0 || slices.Contains(s.Actions, ev.Action))
	}) {
		return "the event or action is not one the rule listens to"
	}
	if len(r.BaseBranches) > 0 && !matchesAny(r.BaseBranches, ev.BaseBranch) {
		return fmt.Sprintf("the base branch matches none of %v", r.BaseBranches)
	}
	if len(r.HeadBranches) > 0 && !matchesAny(r.HeadBranches, ev.HeadBranch) {
		return fmt.Sprintf("the head branch matches none of %v", r.HeadBranches)
	}
	if r.Draft != nil && (ev.Draft == nil || *ev.Draft != *r.Draft) {
		return fmt.Sprintf("the draft flag is not %t", *r.Draft)
	}
	if r.Fork != nil && (ev.Fork == nil || *ev.Fork != *r.Fork) {
		return fmt.Sprintf("the fork flag is not %t", *r.Fork)
	}
	if len(r.States) > 0 && !slices.Contains(r.States, ev.State) {
		return fmt.Sprintf("the state is not one of %v", r.States)
	}
	if len(r.ReviewStates) > 0 && !slices.Contains(r.ReviewStates, ev.ReviewState) {
		return fmt.Sprintf("the review state is not one of %v", r.ReviewStates)
	}
	if ev.ReviewState != "" && slices.Contains(r.ExcludeReviewStates, ev.ReviewState) {
		return fmt.Sprintf("the review state is excluded by the rule (%v)", r.ExcludeReviewStates)
	}
	if r.RequireBody != nil && *r.RequireBody && strings.TrimSpace(ev.Comment) == "" {
		return "the text is blank"
	}
	if r.Markers != nil && marked(*r.Markers, ev.Comment) {
		return "the text carries a marker the rule refuses"
	}
	return ""
}

// marked removes the exceptions first, then looks for the denied strings.
func marked(m v1alpha1.MarkerRules, s string) bool {
	for _, except := range m.Except {
		s = strings.ReplaceAll(s, except, "")
	}
	return slices.ContainsFunc(m.Deny, func(deny string) bool { return strings.Contains(s, deny) })
}

func matchesAny(patterns []string, s string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return glob(p, s) })
}

// glob matches s against a pattern in which a star stands for any run of
// characters, a slash included, and every other character stands for itself.
func glob(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	last := parts[len(parts)-1]
	for _, mid := range parts[1 : len(parts)-1] {
		i := strings.Index(s, mid)
		if i < 0 {
			return false
		}
		s = s[i+len(mid):]
	}
	return strings.HasSuffix(s, last)
}

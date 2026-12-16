package webhook

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
)

// SecretMinLength is the shortest shared secret the receiver accepts.
const SecretMinLength = 32

var eventsOf = map[v1alpha1.Provider][]v1alpha1.EventName{
	v1alpha1.ProviderGitHub: {v1alpha1.EventPullRequest, v1alpha1.EventPullRequestReviewComment, v1alpha1.EventPullRequestReview, v1alpha1.EventIssueComment},
	v1alpha1.ProviderGitLab: {v1alpha1.EventMergeRequest, v1alpha1.EventNote},
}

var signatureOf = map[v1alpha1.Provider]v1alpha1.SignatureType{
	v1alpha1.ProviderGitHub: v1alpha1.SignatureGitHubHMACSHA256,
	v1alpha1.ProviderGitLab: v1alpha1.SignatureGitLabToken,
}

// Validate reports every problem of a webhook spec that the schema cannot
// say: templates that read what they may not, events that the provider never
// sends, a signature that does not fit the provider, durations and patterns
// that do not parse. The problems come together, joined, so a person fixes
// them in one go.
func Validate(spec v1alpha1.WebhookSpec) error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	known, ok := eventsOf[spec.Provider]
	if !ok {
		add("provider %q is not GitHub or GitLab", spec.Provider)
	} else if spec.Signature.Type != signatureOf[spec.Provider] {
		add("signature type %q does not fit provider %s: use %s", spec.Signature.Type, spec.Provider, signatureOf[spec.Provider])
	}
	switch spec.Provider {
	case v1alpha1.ProviderGitHub:
		if len(spec.Repositories) == 0 {
			add("repositories: a GitHub webhook lists at least one repository")
		}
		if len(spec.Projects) > 0 {
			add("projects: a GitHub webhook lists repositories, not projects")
		}
	case v1alpha1.ProviderGitLab:
		if len(spec.Projects) == 0 {
			add("projects: a GitLab webhook lists at least one project")
		}
		if len(spec.Repositories) > 0 {
			add("repositories: a GitLab webhook lists projects, not repositories")
		}
	}
	for name, list := range map[string]*v1alpha1.ActorList{"senders": &spec.Senders, "authors": &spec.Authors, "commenters": spec.Commenters} {
		if list != nil && len(list.Logins)+len(list.IDs) == 0 {
			add("%s: list at least one login or id", name)
		}
	}
	if len(spec.Rules) == 0 {
		add("rules: a webhook has at least one rule")
	}
	seen := map[string]bool{}
	for i, rule := range spec.Rules {
		where := fmt.Sprintf("rules[%d] (%s)", i, rule.Name)
		if seen[rule.Name] {
			add("%s: duplicate rule name", where)
		}
		seen[rule.Name] = true
		if len(rule.Events) == 0 {
			add("%s: events: list at least one event", where)
		}
		for _, sel := range rule.Events {
			if ok && !slices.Contains(known, sel.Name) {
				add("%s: event %s is not sent by %s", where, sel.Name, spec.Provider)
			}
		}
		for _, e := range validateRule(rule) {
			errs = append(errs, fmt.Errorf("%s: %w", where, e))
		}
	}
	return errors.Join(errs...)
}

func validateRule(rule v1alpha1.WebhookRule) []error {
	var errs []error
	if rule.Agent == "" {
		errs = append(errs, errors.New("agent: name the agent"))
	}
	if _, err := parseTemplate("prompt", rule.Prompt, readableFields(rule)); err != nil {
		errs = append(errs, err)
	}
	for _, f := range rule.TextFields {
		if _, ok := textFields[f]; !ok {
			errs = append(errs, fmt.Errorf("textFields: unknown field %q", f))
		}
	}
	if rule.TextLimit != nil && (*rule.TextLimit < 100 || *rule.TextLimit > 20000) {
		errs = append(errs, fmt.Errorf("textLimit: %d is outside 100 to 20000", *rule.TextLimit))
	}
	for field, patterns := range map[string][]string{"baseBranches": rule.BaseBranches, "headBranches": rule.HeadBranches} {
		for _, p := range patterns {
			if p == "" || strings.ContainsAny(p, " \t\n") {
				errs = append(errs, fmt.Errorf("%s: %q is not a branch pattern", field, p))
			}
		}
	}
	if rule.Markers != nil && slices.Contains(rule.Markers.Deny, "") {
		errs = append(errs, errors.New("markers: an empty string would refuse every text"))
	}
	if rule.Grouping != nil {
		if _, err := groupKeyTemplate(rule); err != nil {
			errs = append(errs, err)
		}
		if rule.Grouping.Window != nil {
			if d, err := rule.Grouping.Window.Parse(); err != nil || d <= 0 {
				errs = append(errs, fmt.Errorf("grouping window: %q is not a positive duration", *rule.Grouping.Window))
			}
		}
	}
	return errs
}

// Window is how long the work of a match is held after the last delivery of
// its group; zero means the holdWindow of the policy decides.
func Window(rule v1alpha1.WebhookRule) (time.Duration, error) {
	if rule.Grouping == nil || rule.Grouping.Window == nil {
		return 0, nil
	}
	return rule.Grouping.Window.Parse()
}

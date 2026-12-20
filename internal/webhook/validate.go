package webhook

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
)

var (
	genericName = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)
	headerName  = regexp.MustCompile(`^[A-Za-z0-9-]{1,100}$`)
	keyPath     = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
)

// SecretMinLength is the shortest shared secret the receiver accepts.
const SecretMinLength = 32

var eventsOf = map[v1alpha1.Provider][]v1alpha1.EventName{
	v1alpha1.ProviderGitHub: {v1alpha1.EventPullRequest, v1alpha1.EventPullRequestReviewComment, v1alpha1.EventPullRequestReview, v1alpha1.EventIssueComment},
	v1alpha1.ProviderGitLab: {v1alpha1.EventMergeRequest, v1alpha1.EventNote},
}

var signatureOf = map[v1alpha1.Provider]v1alpha1.SignatureType{
	v1alpha1.ProviderGitHub:  v1alpha1.SignatureGitHubHMACSHA256,
	v1alpha1.ProviderGitLab:  v1alpha1.SignatureGitLabToken,
	v1alpha1.ProviderGeneric: v1alpha1.SignatureHMACSHA256,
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
	if _, listed := signatureOf[spec.Provider]; !listed {
		add("provider %q is not GitHub, GitLab or Generic", spec.Provider)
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
	case v1alpha1.ProviderGeneric:
		if len(spec.Repositories)+len(spec.Projects) > 0 {
			add("repositories, projects: a Generic webhook lists neither")
		}
		if spec.Commenters != nil || len(spec.Senders.Logins)+len(spec.Senders.IDs)+len(spec.Authors.Logins)+len(spec.Authors.IDs) > 0 {
			add("senders, authors, commenters: a Generic webhook has none")
		}
		errs = append(errs, validateGeneric(spec.Generic)...)
	}
	if spec.Provider != v1alpha1.ProviderGeneric {
		if spec.Generic != nil {
			add("generic: only a Generic webhook has a generic source")
		}
		for name, list := range map[string]*v1alpha1.ActorList{"senders": &spec.Senders, "authors": &spec.Authors, "commenters": spec.Commenters} {
			if list != nil && len(list.Logins)+len(list.IDs) == 0 {
				add("%s: list at least one login or id", name)
			}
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
			if spec.Provider == v1alpha1.ProviderGeneric && !genericName.MatchString(string(sel.Name)) {
				add("%s: event name %q is not safe text", where, sel.Name)
			}
		}
		for _, e := range validateRule(rule, spec.Provider) {
			errs = append(errs, fmt.Errorf("%s: %w", where, e))
		}
	}
	return errors.Join(errs...)
}

func validateGeneric(g *v1alpha1.GenericSource) []error {
	if g == nil {
		return []error{errors.New("generic: a Generic webhook needs its source")}
	}
	var errs []error
	if (g.EventHeader == nil) == (g.EventName == nil) {
		errs = append(errs, errors.New("generic: set exactly one of eventHeader and eventName"))
	}
	if g.EventName != nil && !genericName.MatchString(string(*g.EventName)) {
		errs = append(errs, fmt.Errorf("generic eventName: %q is not safe text", *g.EventName))
	}
	for name, h := range map[string]*string{"signatureHeader": g.SignatureHeader, "deliveryIdHeader": g.DeliveryIDHeader, "eventHeader": g.EventHeader} {
		if h != nil && !headerName.MatchString(*h) {
			errs = append(errs, fmt.Errorf("generic %s: %q is not a header name", name, *h))
		}
	}
	if g.GroupKeyPath != nil && !keyPath.MatchString(*g.GroupKeyPath) {
		errs = append(errs, fmt.Errorf("generic groupKeyPath: %q is not names joined by dots", *g.GroupKeyPath))
	}
	if g.StaleAfterPath != nil && !keyPath.MatchString(*g.StaleAfterPath) {
		errs = append(errs, fmt.Errorf("generic staleAfterPath: %q is not names joined by dots", *g.StaleAfterPath))
	}
	return errs
}

func validateRule(rule v1alpha1.WebhookRule, provider v1alpha1.Provider) []error {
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
		if provider == v1alpha1.ProviderGeneric {
			if rule.Grouping.Key != nil || rule.Grouping.AcrossRepositories != nil {
				errs = append(errs, errors.New("grouping: a Generic webhook groups by its groupKeyPath; set no key and no acrossRepositories"))
			}
		} else if _, err := groupKeyTemplate(rule); err != nil {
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

package webhook_test

import (
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

func githubWebhook(rules ...v1alpha1.WebhookRule) v1alpha1.Webhook {
	return v1alpha1.Webhook{
		ObjectMeta: metav1.ObjectMeta{Name: "github"},
		Spec: v1alpha1.WebhookSpec{
			Provider:     v1alpha1.ProviderGitHub,
			Signature:    v1alpha1.WebhookSignature{Type: v1alpha1.SignatureGitHubHMACSHA256, SecretRef: v1alpha1.SecretKeyReference{Name: "s", Key: "k"}},
			Repositories: []string{"example-owner/app-a"},
			Senders:      v1alpha1.ActorList{Logins: []string{"example-owner"}},
			Authors:      v1alpha1.ActorList{Logins: []string{"example-owner"}},
			Rules:        rules,
		},
	}
}

func gitlabWebhook(rules ...v1alpha1.WebhookRule) v1alpha1.Webhook {
	return v1alpha1.Webhook{
		ObjectMeta: metav1.ObjectMeta{Name: "gitlab"},
		Spec: v1alpha1.WebhookSpec{
			Provider:  v1alpha1.ProviderGitLab,
			Signature: v1alpha1.WebhookSignature{Type: v1alpha1.SignatureGitLabToken, SecretRef: v1alpha1.SecretKeyReference{Name: "s", Key: "k"}},
			Projects:  []v1alpha1.GitLabProject{{ID: 2001, Path: ptr("example-owner/gl-app-a")}},
			Senders:   v1alpha1.ActorList{IDs: []int64{ownerG}},
			Authors:   v1alpha1.ActorList{IDs: []int64{ownerG}},
			Rules:     rules,
		},
	}
}

func rule(name string, events ...v1alpha1.EventSelector) v1alpha1.WebhookRule {
	return v1alpha1.WebhookRule{Name: name, Events: events, Agent: "reviewer", Prompt: "hello"}
}

func prOpened() v1alpha1.EventSelector {
	return v1alpha1.EventSelector{Name: v1alpha1.EventPullRequest, Actions: []string{"opened"}}
}

func prEvent(t *testing.T, edit ...func(payload)) webhook.Event {
	t.Helper()
	p := fixture(t, "github_pull_request")
	for _, e := range edit {
		e(p)
	}
	ev, err := normaliseGitHub(t, "pull_request", p)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

// reasons runs one rule against one event and returns its non-match reason, or "" when it matched.
func reasonOf(t *testing.T, hook v1alpha1.Webhook, ev webhook.Event) string {
	t.Helper()
	matches, non := webhook.Match([]v1alpha1.Webhook{hook}, ev)
	if len(matches) > 0 {
		if len(non) != 0 {
			t.Fatalf("both matched and refused: %v", non)
		}
		return ""
	}
	if len(non) != 1 {
		t.Fatalf("want one non-match, got %v", non)
	}
	if strings.Contains(non[0].Reason, loud) {
		t.Fatalf("a reason carries payload text: %q", non[0].Reason)
	}
	return non[0].Reason
}

func TestMatchScope(t *testing.T) {
	base := githubWebhook(rule("r", prOpened()))
	for _, c := range []struct {
		name   string
		hook   func(v1alpha1.Webhook) v1alpha1.Webhook
		edit   func(payload)
		reason string
	}{
		{"everything fits", nil, nil, ""},
		{"a disabled webhook", func(h v1alpha1.Webhook) v1alpha1.Webhook { h.Spec.Enabled = ptr(false); return h }, nil, "disabled"},
		{"an explicit enabled", func(h v1alpha1.Webhook) v1alpha1.Webhook { h.Spec.Enabled = ptr(true); return h }, nil, ""},
		{"another repository", nil, func(p payload) { p.set(t, "repository.full_name", "example-owner/other") }, "repository is not listed"},
		{"another owner", nil, func(p payload) { p.set(t, "repository.full_name", "stranger/app-a") }, "repository is not listed"},
		{"a stranger sender", nil, func(p payload) { p.set(t, "sender.login", "stranger") }, "sender is not allowed"},
		{"a stranger author", nil, func(p payload) { p.set(t, "pull_request.user.login", "stranger") }, "author is not allowed"},
		{"a sender listed by id", func(h v1alpha1.Webhook) v1alpha1.Webhook {
			h.Spec.Senders = v1alpha1.ActorList{IDs: []int64{1111111}}
			return h
		}, func(p payload) { p.set(t, "sender.login", "renamed") }, ""},
		{"a sender whose id is not listed", func(h v1alpha1.Webhook) v1alpha1.Webhook {
			h.Spec.Senders = v1alpha1.ActorList{IDs: []int64{42}}
			return h
		}, nil, "sender is not allowed"},
		{"an empty sender list allows nobody", func(h v1alpha1.Webhook) v1alpha1.Webhook {
			h.Spec.Senders = v1alpha1.ActorList{}
			return h
		}, nil, "sender is not allowed"},
		{"an empty author list allows nobody", func(h v1alpha1.Webhook) v1alpha1.Webhook {
			h.Spec.Authors = v1alpha1.ActorList{}
			return h
		}, nil, "author is not allowed"},
		{"a login is compared exactly", nil, func(p payload) { p.set(t, "sender.login", "Szymonrychu") }, "sender is not allowed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			hook := base
			if c.hook != nil {
				hook = c.hook(base)
			}
			var edits []func(payload)
			if c.edit != nil {
				edits = append(edits, c.edit)
			}
			got := reasonOf(t, hook, prEvent(t, edits...))
			if (c.reason == "") != (got == "") || !strings.Contains(got, c.reason) {
				t.Fatalf("reason %q, want one with %q", got, c.reason)
			}
		})
	}
}

func TestMatchRefusesAnotherProvider(t *testing.T) {
	ev, err := normaliseGitLab(t, "Merge Request Hook", fixture(t, "gitlab_merge_request"))
	if err != nil {
		t.Fatal(err)
	}
	if got := reasonOf(t, githubWebhook(rule("r", prOpened())), ev); !strings.Contains(got, "GitLab") {
		t.Fatalf("reason %q", got)
	}
}

func TestMatchCommentersAreCheckedOnlyForEventsThatCarryOne(t *testing.T) {
	hook := githubWebhook(rule("r",
		v1alpha1.EventSelector{Name: v1alpha1.EventPullRequest},
		v1alpha1.EventSelector{Name: v1alpha1.EventPullRequestReviewComment}))
	hook.Spec.Commenters = &v1alpha1.ActorList{Logins: []string{"example-owner"}}
	if got := reasonOf(t, hook, prEvent(t)); got != "" {
		t.Errorf("a pull_request has no commenter: %q", got)
	}
	comment, err := normaliseGitHub(t, "pull_request_review_comment", fixture(t, "github_pull_request_review_comment"))
	if err != nil {
		t.Fatal(err)
	}
	if got := reasonOf(t, hook, comment); got != "" {
		t.Errorf("an allowed commenter: %q", got)
	}
	stranger, err := normaliseGitHub(t, "pull_request_review_comment", fixture(t, "github_pull_request_review_comment").set(t, "comment.user.login", "stranger"))
	if err != nil {
		t.Fatal(err)
	}
	if got := reasonOf(t, hook, stranger); !strings.Contains(got, "commenter is not allowed") {
		t.Errorf("a stranger commenter: %q", got)
	}
	hook.Spec.Commenters = nil
	if got := reasonOf(t, hook, stranger); got != "" {
		t.Errorf("without a commenter list only sender and author count: %q", got)
	}
}

func TestMatchAGitLabCommentWithoutACommenterIsRefused(t *testing.T) {
	hook := gitlabWebhook(rule("r", v1alpha1.EventSelector{Name: v1alpha1.EventNote}))
	hook.Spec.Commenters = &v1alpha1.ActorList{IDs: []int64{ownerG}}
	ev, err := normaliseGitLab(t, "Note Hook", fixture(t, "gitlab_note").del(t, "object_attributes.author_id"))
	if err != nil {
		t.Fatal(err)
	}
	if got := reasonOf(t, hook, ev); !strings.Contains(got, "commenter is not allowed") {
		t.Fatalf("reason %q", got)
	}
}

func TestMatchGitLabProjectsAreByIDAndTheConfiguredPathIsTheLabel(t *testing.T) {
	hook := gitlabWebhook(rule("r", v1alpha1.EventSelector{Name: v1alpha1.EventMergeRequest}))
	ev, err := normaliseGitLab(t, "Merge Request Hook", fixture(t, "gitlab_merge_request").
		set(t, "project.path_with_namespace", loud))
	if err != nil {
		t.Fatal(err)
	}
	matches, non := webhook.Match([]v1alpha1.Webhook{hook}, ev)
	if len(matches) != 1 || len(non) != 0 {
		t.Fatalf("%v %v", matches, non)
	}
	if matches[0].Event.Repository != "example-owner/gl-app-a" {
		t.Fatalf("Repository %q: only the configured path may label a project", matches[0].Event.Repository)
	}
	other, err := normaliseGitLab(t, "Merge Request Hook", fixture(t, "gitlab_merge_request").set(t, "project.id", 2000))
	if err != nil {
		t.Fatal(err)
	}
	if got := reasonOf(t, hook, other); !strings.Contains(got, "project is not listed") {
		t.Fatalf("reason %q", got)
	}
}

func TestMatchRuleFilters(t *testing.T) {
	type edit = func(payload)
	for _, c := range []struct {
		name   string
		rule   func(*v1alpha1.WebhookRule)
		edit   edit
		reason string
	}{
		{"no filters", func(r *v1alpha1.WebhookRule) {}, nil, ""},
		{"an action that is not listed", func(r *v1alpha1.WebhookRule) { r.Events[0].Actions = []string{"closed"} }, nil, "event or action"},
		{"every action when none are listed", func(r *v1alpha1.WebhookRule) { r.Events[0].Actions = nil }, func(p payload) { p.set(t, "action", "labeled") }, ""},
		{"another event", func(r *v1alpha1.WebhookRule) { r.Events[0].Name = v1alpha1.EventIssueComment }, nil, "event or action"},
		{"a second selector matches", func(r *v1alpha1.WebhookRule) {
			r.Events = []v1alpha1.EventSelector{{Name: v1alpha1.EventIssueComment}, {Name: v1alpha1.EventPullRequest, Actions: []string{"opened", "reopened"}}}
		}, nil, ""},
		{"base branch matches", func(r *v1alpha1.WebhookRule) { r.BaseBranches = []string{"main"} }, nil, ""},
		{"base branch differs", func(r *v1alpha1.WebhookRule) { r.BaseBranches = []string{"main"} }, func(p payload) { p.set(t, "pull_request.base.ref", "develop") }, "base branch"},
		{"base branch is a prefix only", func(r *v1alpha1.WebhookRule) { r.BaseBranches = []string{"main"} }, func(p payload) { p.set(t, "pull_request.base.ref", "main2") }, "base branch"},
		{"head branch pattern", func(r *v1alpha1.WebhookRule) { r.HeadBranches = []string{"kagent/*"} }, nil, ""},
		{"head branch outside the pattern", func(r *v1alpha1.WebhookRule) { r.HeadBranches = []string{"kagent/*"} }, func(p payload) { p.set(t, "pull_request.head.ref", "feature/x") }, "head branch"},
		{"head branch without the slash", func(r *v1alpha1.WebhookRule) { r.HeadBranches = []string{"kagent/*"} }, func(p payload) { p.set(t, "pull_request.head.ref", "kagent") }, "head branch"},
		{"head branch with a longer prefix", func(r *v1alpha1.WebhookRule) { r.HeadBranches = []string{"kagent/*"} }, func(p payload) { p.set(t, "pull_request.head.ref", "xkagent/x") }, "head branch"},
		{"head branch missing", func(r *v1alpha1.WebhookRule) { r.HeadBranches = []string{"kagent/*"} }, func(p payload) { p.set(t, "pull_request.head.ref", nil) }, "head branch"},
		{"a second head pattern", func(r *v1alpha1.WebhookRule) { r.HeadBranches = []string{"renovate/*", "kagent/*"} }, nil, ""},
		{"draft false required and met", func(r *v1alpha1.WebhookRule) { r.Draft = ptr(false) }, nil, ""},
		{"draft false required and draft true", func(r *v1alpha1.WebhookRule) { r.Draft = ptr(false) }, func(p payload) { p.set(t, "pull_request.draft", true) }, "draft"},
		{"draft false required and draft unknown", func(r *v1alpha1.WebhookRule) { r.Draft = ptr(false) }, func(p payload) { p.set(t, "pull_request.draft", nil) }, "draft"},
		{"draft true required", func(r *v1alpha1.WebhookRule) { r.Draft = ptr(true) }, func(p payload) { p.set(t, "pull_request.draft", true) }, ""},
		{"fork false required and met", func(r *v1alpha1.WebhookRule) { r.Fork = ptr(false) }, nil, ""},
		{"fork false required and a fork", func(r *v1alpha1.WebhookRule) { r.Fork = ptr(false) }, func(p payload) { p.set(t, "pull_request.head.repo.full_name", "stranger/app-a") }, "fork"},
		{"fork true required", func(r *v1alpha1.WebhookRule) { r.Fork = ptr(true) }, func(p payload) { p.set(t, "pull_request.head.repo.full_name", "stranger/app-a") }, ""},
		{"state open", func(r *v1alpha1.WebhookRule) { r.States = []v1alpha1.EventState{"open"} }, nil, ""},
		{"state closed", func(r *v1alpha1.WebhookRule) { r.States = []v1alpha1.EventState{"open"} }, func(p payload) { p.set(t, "pull_request.state", "closed") }, "state"},
		{"state unknown", func(r *v1alpha1.WebhookRule) { r.States = []v1alpha1.EventState{"open"} }, func(p payload) { p.del(t, "pull_request.state") }, "state"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := rule("r", prOpened())
			c.rule(&r)
			var edits []func(payload)
			if c.edit != nil {
				edits = append(edits, c.edit)
			}
			got := reasonOf(t, githubWebhook(r), prEvent(t, edits...))
			if (c.reason == "") != (got == "") || !strings.Contains(got, c.reason) {
				t.Fatalf("reason %q, want one with %q", got, c.reason)
			}
		})
	}
}

func review(t *testing.T, text, state any) webhook.Event {
	t.Helper()
	ev, err := normaliseGitHub(t, "pull_request_review", fixture(t, "github_pull_request_review").set(t, "review.body", text).set(t, "review.state", state))
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestMatchReviewStatesBodiesAndMarkers(t *testing.T) {
	reviewRule := func(edit func(*v1alpha1.WebhookRule)) v1alpha1.Webhook {
		r := rule("r", v1alpha1.EventSelector{Name: v1alpha1.EventPullRequestReview, Actions: []string{"submitted"}})
		edit(&r)
		return githubWebhook(r)
	}
	notApproved := func(r *v1alpha1.WebhookRule) {
		r.ExcludeReviewStates = []v1alpha1.ReviewState{"approved"}
		r.RequireBody = ptr(true)
		r.Markers = &v1alpha1.MarkerRules{Deny: []string{"<!-- kagent:implementor -->", "<!-- kagent:reviewer:clean -->"}}
	}
	for _, c := range []struct {
		name        string
		edit        func(*v1alpha1.WebhookRule)
		text, state any
		reason      string
	}{
		{"commented with text", notApproved, "see inline", "commented", ""},
		{"changes requested with text", notApproved, "see inline", "changes_requested", ""},
		{"a reviewer's findings marker is allowed", notApproved, "3 findings <!-- kagent:reviewer -->", "commented", ""},
		{"approved is excluded", notApproved, "ship it", "approved", "excluded"},
		{"a blank body", notApproved, "   ", "changes_requested", "blank"},
		{"an empty body", notApproved, "", "commented", "blank"},
		{"no body at all", notApproved, nil, "commented", "blank"},
		{"the clean verdict", notApproved, "fine <!-- kagent:reviewer:clean -->", "commented", "marker"},
		{"the implementor's own review", notApproved, "done <!-- kagent:implementor -->", "commented", "marker"},
		{"no state is not approved", notApproved, "x", nil, ""},
		{"an allowed review state", func(r *v1alpha1.WebhookRule) { r.ReviewStates = []v1alpha1.ReviewState{"changes_requested"} }, "x", "changes_requested", ""},
		{"a review state that is not allowed", func(r *v1alpha1.WebhookRule) { r.ReviewStates = []v1alpha1.ReviewState{"changes_requested"} }, "x", "commented", "review state"},
		{"an allow list needs a state", func(r *v1alpha1.WebhookRule) { r.ReviewStates = []v1alpha1.ReviewState{"commented"} }, "x", nil, "review state"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := reasonOf(t, reviewRule(c.edit), review(t, c.text, c.state))
			if (c.reason == "") != (got == "") || !strings.Contains(got, c.reason) {
				t.Fatalf("reason %q, want one with %q", got, c.reason)
			}
		})
	}
}

func TestMatchMarkersRemoveTheExceptionsFirst(t *testing.T) {
	const findings = "<!-- kagent:reviewer:findings -->"
	hook := gitlabWebhook(rule("r", v1alpha1.EventSelector{Name: v1alpha1.EventNote}))
	hook.Spec.Rules[0].Markers = &v1alpha1.MarkerRules{Deny: []string{"<!-- kagent:"}, Except: []string{findings}}
	for text, want := range map[string]bool{
		"please fix":                                  true,
		"3 findings\n\n" + findings:                   true,
		findings + findings:                           true,
		"<!-- kagent:implementor -->\n" + findings:    false,
		"<!-- kagent:reviewer:clean -->\n" + findings: false,
		"<!-- kagent:reviewer -->":                    false,
		"<!-- kagent:anything":                        false,
		"<!-- kagent" + findings + ":x":               false,
		findings + "<!-- kagent:":                     false,
	} {
		ev, err := normaliseGitLab(t, "Note Hook", fixture(t, "gitlab_note").set(t, "object_attributes.note", text))
		if err != nil {
			t.Fatal(err)
		}
		if got := reasonOf(t, hook, ev) == ""; got != want {
			t.Errorf("%q matched %v, want %v", text, got, want)
		}
	}
}

func TestMatchReturnsEveryMatchAndAReasonForEveryNonMatch(t *testing.T) {
	reviewer := rule("reviewer", prOpened())
	reviewer.Agent = "reviewer"
	implementor := rule("implementor", v1alpha1.EventSelector{Name: v1alpha1.EventPullRequestReview})
	both := rule("both", v1alpha1.EventSelector{Name: v1alpha1.EventPullRequest})
	both.Agent = "triage"
	other := githubWebhook(rule("other", prOpened()))
	other.Name = "second"
	other.Spec.Repositories = []string{"example-owner/different"}

	matches, non := webhook.Match([]v1alpha1.Webhook{githubWebhook(reviewer, implementor, both), other}, prEvent(t))
	if len(matches) != 2 || matches[0].Webhook != "github" || matches[0].Rule.Name != "reviewer" || matches[1].Rule.Name != "both" || matches[1].Rule.Agent != "triage" {
		t.Fatalf("matches: %+v", matches)
	}
	if len(non) != 2 {
		t.Fatalf("non-matches: %+v", non)
	}
	if non[0].Webhook != "github" || non[0].Rule != "implementor" || !strings.Contains(non[0].Reason, "event or action") {
		t.Errorf("first non-match: %+v", non[0])
	}
	if non[1].Webhook != "second" || non[1].Rule != "" || !strings.Contains(non[1].Reason, "repository is not listed") {
		t.Errorf("second non-match (the whole webhook): %+v", non[1])
	}
	if s := non[0].String(); !strings.Contains(s, "github") || !strings.Contains(s, "implementor") {
		t.Errorf("String() = %q", s)
	}
}

func TestMatchWithNoHooksMatchesNothing(t *testing.T) {
	matches, non := webhook.Match(nil, prEvent(t))
	if len(matches) != 0 || len(non) != 0 {
		t.Fatalf("%v %v", matches, non)
	}
}

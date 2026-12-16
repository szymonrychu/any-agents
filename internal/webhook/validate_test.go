package webhook_test

import (
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

func TestValidateAcceptsAWellFormedWebhook(t *testing.T) {
	r := rule("r", prOpened())
	r.BaseBranches = []string{"main"}
	r.HeadBranches = []string{"kagent/*"}
	r.TextFields = []v1alpha1.TextField{v1alpha1.TextComment}
	r.TextLimit = ptr(int32(500))
	r.Grouping = &v1alpha1.Grouping{Key: ptr("{{.RepositoryID}}/{{.Number}}"), Window: ptr(v1alpha1.Duration("90s"))}
	if err := webhook.Validate(githubWebhook(r).Spec); err != nil {
		t.Fatal(err)
	}
	if err := webhook.Validate(gitlabWebhook(rule("r", v1alpha1.EventSelector{Name: v1alpha1.EventMergeRequest})).Spec); err != nil {
		t.Fatal(err)
	}
}

func TestValidateReportsEveryProblemAtOnce(t *testing.T) {
	hook := githubWebhook(rule("r", v1alpha1.EventSelector{Name: v1alpha1.EventNote}), rule("r", prOpened()))
	hook.Spec.Rules[1].Prompt = "{{.Token}}"
	hook.Spec.Rules[1].Grouping = &v1alpha1.Grouping{Key: ptr("{{.Title}}"), Window: ptr(v1alpha1.Duration("soon"))}
	hook.Spec.Rules[1].TextLimit = ptr(int32(5))
	hook.Spec.Rules[1].BaseBranches = []string{""}
	hook.Spec.Signature.Type = v1alpha1.SignatureGitLabToken
	hook.Spec.Senders = v1alpha1.ActorList{}
	err := webhook.Validate(hook.Spec)
	if err == nil {
		t.Fatal("want errors")
	}
	for _, want := range []string{"signature type", "senders", "duplicate rule name", "event note", "Token", "grouping key", "window", "textLimit", "baseBranches"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("no problem mentions %q in:\n%v", want, err)
		}
	}
}

func TestValidateProviderScope(t *testing.T) {
	gh := githubWebhook(rule("r", prOpened()))
	gh.Spec.Repositories = nil
	if err := webhook.Validate(gh.Spec); err == nil || !strings.Contains(err.Error(), "repositories") {
		t.Errorf("GitHub without repositories: %v", err)
	}
	gh = githubWebhook(rule("r", prOpened()))
	gh.Spec.Projects = []v1alpha1.GitLabProject{{ID: 1}}
	if err := webhook.Validate(gh.Spec); err == nil || !strings.Contains(err.Error(), "projects") {
		t.Errorf("GitHub with projects: %v", err)
	}
	gl := gitlabWebhook(rule("r", v1alpha1.EventSelector{Name: v1alpha1.EventMergeRequest}))
	gl.Spec.Repositories = []string{"a/b"}
	if err := webhook.Validate(gl.Spec); err == nil || !strings.Contains(err.Error(), "repositories") {
		t.Errorf("GitLab with repositories: %v", err)
	}
	gl = gitlabWebhook(rule("r", prOpened()))
	if err := webhook.Validate(gl.Spec); err == nil || !strings.Contains(err.Error(), "event pull_request") {
		t.Errorf("GitLab listening to a GitHub event: %v", err)
	}
	empty := githubWebhook()
	if err := webhook.Validate(empty.Spec); err == nil || !strings.Contains(err.Error(), "rules") {
		t.Errorf("no rules: %v", err)
	}
	empty = githubWebhook(rule("r"))
	if err := webhook.Validate(empty.Spec); err == nil || !strings.Contains(err.Error(), "events") {
		t.Errorf("a rule without events: %v", err)
	}
}

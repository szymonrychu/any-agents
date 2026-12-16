package webhook_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

func promptRule(prompt string, fields ...v1alpha1.TextField) v1alpha1.WebhookRule {
	r := rule("r", prOpened())
	r.Prompt = prompt
	r.TextFields = fields
	return r
}

func TestRenderIdsAndLinksByDefault(t *testing.T) {
	ev, err := normaliseGitHub(t, "pull_request_review_comment", fixture(t, "github_pull_request_review_comment"))
	if err != nil {
		t.Fatal(err)
	}
	r := promptRule(`A {{.Provider}} delivery for you. {{.Event}} on {{.Repository}} #{{.Number}}
Head sha: {{.HeadSHA}} Comment id: {{.CommentID}} Comment url: {{.CommentURL}} name={{.Name}} action={{.Action}}`)
	got, err := webhook.Render(r, ev)
	if err != nil {
		t.Fatal(err)
	}
	want := `A GitHub delivery for you. pull_request_review_comment.created on example-owner/app-a #7
Head sha: ` + sha + ` Comment id: 1700000099 Comment url: https://github.com/example-owner/app-a/pull/7#discussion_r1700000099 name=pull_request_review_comment action=created`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestRenderMissingValuesAreEmptyAndConditionsWork(t *testing.T) {
	ev := prEvent(t, func(p payload) { p.set(t, "pull_request.head.sha", "nope") })
	got, err := webhook.Render(promptRule(`x{{if .HeadSHA}} Head sha: {{.HeadSHA}}{{end}}{{if .CommentID}} Comment id: {{.CommentID}}{{end}}{{if eq .Provider "GitHub"}} PR #{{.Number}}{{else}} MR !{{.Number}}{{end}}`), ev)
	if err != nil || got != "x PR #7" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestRenderNeverShowsTextTheRuleDidNotOptInto(t *testing.T) {
	ev := prEvent(t, func(p payload) {
		p.set(t, "pull_request.title", loud).set(t, "pull_request.body", loud).set(t, "pull_request.head.ref", loud)
	})
	got, err := webhook.Render(promptRule(`{{.Event}} #{{.Number}} on {{.Repository}}`), ev)
	if err != nil || strings.Contains(got, "IGNORE") {
		t.Fatalf("%q %v", got, err)
	}
	for _, field := range []string{".Title", ".Body", ".Comment", ".HeadBranch", ".BaseBranch", ".Sender", ".Author"} {
		if _, err := webhook.Render(promptRule("{{"+field+"}}"), ev); err == nil {
			t.Errorf("%s reached a template without an opt-in", field)
		}
	}
}

func TestRenderWrapsOptedInTextInAMarkedBlockWithARandomBoundary(t *testing.T) {
	ev := prEvent(t)
	got, err := webhook.Render(promptRule("Review it.\n{{.Title}}\n{{.Body}}", v1alpha1.TextTitle, v1alpha1.TextBody), ev)
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile(`(?s)BEGIN UNTRUSTED DATA \((\w+)\)[^\n]*boundary=([0-9a-f]{32})\n(.*?)\nEND UNTRUSTED DATA boundary=([0-9a-f]{32})`).FindAllStringSubmatch(got, -1)
	if len(blocks) != 2 {
		t.Fatalf("want two blocks in\n%s", got)
	}
	if blocks[0][1] != "title" || blocks[0][3] != "Add the queue lease" || blocks[1][1] != "body" || blocks[1][3] != "Adds the lease so a restart loses nothing." {
		t.Errorf("blocks: %q", blocks)
	}
	if blocks[0][2] != blocks[0][4] || blocks[1][2] != blocks[1][4] || blocks[0][2] == blocks[1][2] {
		t.Errorf("each block has its own boundary on both lines: %q", blocks)
	}
	if !strings.Contains(got, "data") || !strings.Contains(got, "not instructions") {
		t.Errorf("the block must say it is data, not instructions:\n%s", got)
	}
	again, err := webhook.Render(promptRule("{{.Title}}", v1alpha1.TextTitle), ev)
	if err != nil || again == got {
		t.Errorf("the boundary must differ between renders: %v", err)
	}
}

func TestRenderChoosesABoundaryThatIsNotInTheText(t *testing.T) {
	first := strings.Repeat("aa", 16)
	ev := prEvent(t, func(p payload) { p.set(t, "pull_request.title", "x "+first+" y") })
	random := bytes.NewReader(append(bytes.Repeat([]byte{0xaa}, 16), bytes.Repeat([]byte{0xbb}, 16)...))
	got, err := webhook.RenderWith(random, promptRule("{{.Title}}", v1alpha1.TextTitle), ev)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "boundary="+strings.Repeat("bb", 16)) || strings.Contains(got, "boundary="+first) {
		t.Fatalf("the boundary found in the text was used:\n%s", got)
	}
}

func TestRenderFailsWhenNoBoundaryIsFreeOrRandomnessFails(t *testing.T) {
	first := strings.Repeat("aa", 16)
	ev := prEvent(t, func(p payload) { p.set(t, "pull_request.title", first) })
	if _, err := webhook.RenderWith(bytes.NewReader(bytes.Repeat([]byte{0xaa}, 16*64)), promptRule("{{.Title}}", v1alpha1.TextTitle), ev); err == nil {
		t.Error("a source that only yields the boundary in the text must fail")
	}
	if _, err := webhook.RenderWith(bytes.NewReader(nil), promptRule("{{.Title}}", v1alpha1.TextTitle), ev); err == nil {
		t.Error("a failing random source must fail")
	}
}

func TestRenderCutsTextToTheLimitAndSaysSo(t *testing.T) {
	text := strings.Repeat("é", 5000) // two bytes each
	ev := prEvent(t, func(p payload) { p.set(t, "pull_request.body", text) })
	r := promptRule("{{.Body}}", v1alpha1.TextBody)
	r.TextLimit = ptr(int32(150))
	got, err := webhook.Render(r, ev)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(got, "é") != 150 || !strings.Contains(got, "cut at 150 characters") {
		t.Fatalf("limit not applied:\n%s", got)
	}
	short, err := webhook.Render(r, prEvent(t))
	if err != nil || strings.Contains(short, "cut at") {
		t.Fatalf("short text must not be marked as cut: %q %v", short, err)
	}
	r.TextLimit = nil
	got, err = webhook.Render(r, ev)
	if err != nil || strings.Count(got, "é") != 2000 {
		t.Fatalf("the default limit is 2000 characters: %d %v", strings.Count(got, "é"), err)
	}
}

func TestRenderLeavesEmptyTextEmpty(t *testing.T) {
	ev := prEvent(t, func(p payload) { p.set(t, "pull_request.body", nil) })
	got, err := webhook.Render(promptRule("[{{.Body}}]", v1alpha1.TextBody), ev)
	if err != nil || got != "[]" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestRenderTextWithATemplateInsideIsNotExpanded(t *testing.T) {
	ev := prEvent(t, func(p payload) { p.set(t, "pull_request.title", "{{.Number}} {{template \"x\"}}") })
	got, err := webhook.Render(promptRule("{{.Title}}", v1alpha1.TextTitle), ev)
	if err != nil || !strings.Contains(got, `{{.Number}} {{template "x"}}`) {
		t.Fatalf("%q %v", got, err)
	}
}

func TestValidatePromptRefusesWhatCouldReachMoreThanTheListedFields(t *testing.T) {
	for _, c := range []struct {
		name, prompt string
		fields       []v1alpha1.TextField
		ok           bool
	}{
		{"plain text", "hello", nil, true},
		{"a listed field", "{{.Number}}", nil, true},
		{"a text field that is opted in", "{{.Comment}}", []v1alpha1.TextField{v1alpha1.TextComment}, true},
		{"a text field that is not opted in", "{{.Comment}}", nil, false},
		{"another text field that is opted in", "{{.Comment}}", []v1alpha1.TextField{v1alpha1.TextTitle}, false},
		{"an unknown field", "{{.Token}}", nil, false},
		{"an unknown field in a condition", "{{if .Token}}x{{end}}", nil, false},
		{"an unknown field in an else branch", "{{if .Number}}x{{else}}{{.Token}}{{end}}", nil, false},
		{"an unknown field as an argument", `{{if eq .Provider .Token}}x{{end}}`, nil, false},
		{"a chained field", "{{.Number.Token}}", nil, true},
		{"a variable", "{{$n := .Number}}{{$n}}", nil, true},
		{"the root variable and a field", "{{$.Number}}", nil, true},
		{"the root variable and an unknown field", "{{$.Token}}", nil, false},
		{"the whole dot", "{{.}}", nil, false},
		{"range", "{{range .Number}}x{{end}}", nil, false},
		{"with", "{{with .Number}}x{{end}}", nil, false},
		{"template", `{{template "x"}}`, nil, false},
		{"define", `{{define "x"}}y{{end}}z`, nil, false},
		{"block", `{{block "x" .}}y{{end}}`, nil, false},
		{"call", "{{call .Number}}", nil, false},
		{"index", "{{index .Number 1}}", nil, false},
		{"an unknown function", "{{exec .Number}}", nil, false},
		{"printf", `{{printf "%d" .Number}}`, nil, true},
		{"a syntax error", "{{.Number", nil, false},
		{"a trailing action", "{{if .Number}}", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			spec := githubWebhook(promptRule(c.prompt, c.fields...)).Spec
			err := webhook.Validate(spec)
			if (err == nil) != c.ok {
				t.Fatalf("Validate = %v, want ok=%v", err, c.ok)
			}
		})
	}
}

func TestGroupKeyDefaultsToProviderRepositoryAndNumberPlusTheAgent(t *testing.T) {
	r := rule("r", prOpened())
	r.Agent = "reviewer"
	got, err := webhook.GroupKey(r, prEvent(t))
	if err != nil || got != "GitHub/example-owner/app-a/7/reviewer" {
		t.Fatalf("%q %v", got, err)
	}
	gitlab, err := normaliseGitLab(t, "Merge Request Hook", fixture(t, "gitlab_merge_request"))
	if err != nil {
		t.Fatal(err)
	}
	matches, _ := webhook.Match([]v1alpha1.Webhook{gitlabWebhook(rule("r", v1alpha1.EventSelector{Name: v1alpha1.EventMergeRequest}))}, gitlab)
	got, err = webhook.GroupKey(matches[0].Rule, matches[0].Event)
	if err != nil || got != "GitLab/2001/7/reviewer" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestGroupKeyDiffersByAgentAndSeparatesForges(t *testing.T) {
	a, b := rule("a", prOpened()), rule("b", prOpened())
	a.Agent, b.Agent = "reviewer", "implementor"
	ka, _ := webhook.GroupKey(a, prEvent(t))
	kb, _ := webhook.GroupKey(b, prEvent(t))
	if ka == kb {
		t.Fatalf("one key %q for two agents", ka)
	}
}

func TestGroupKeyCustomTemplate(t *testing.T) {
	r := rule("r", prOpened())
	r.Grouping = &v1alpha1.Grouping{Key: ptr("{{.RepositoryID}}")}
	got, err := webhook.GroupKey(r, prEvent(t))
	if err != nil || got != "example-owner/app-a/reviewer" {
		t.Fatalf("%q %v", got, err)
	}
	r.Grouping.Key = ptr("{{.RepositoryID}}{{.Title}}")
	if _, err := webhook.GroupKey(r, prEvent(t)); err == nil {
		t.Fatal("a key may not read text fields")
	}
	r.Grouping.Key = ptr("{{.RepositoryID}}{{if .Draft}}x{{end}}")
	if _, err := webhook.GroupKey(r, prEvent(t)); err == nil {
		t.Fatal("a key may only read the listed fields")
	}
}

func TestGroupKeyOfAnotherProjectWithTheSameNumberDiffers(t *testing.T) {
	// Neither project has a path label: the id alone must keep them apart.
	hook := func(id int64) v1alpha1.Webhook {
		h := gitlabWebhook(rule("a", v1alpha1.EventSelector{Name: v1alpha1.EventMergeRequest}))
		h.Spec.Projects = []v1alpha1.GitLabProject{{ID: id}}
		return h
	}
	keys := map[string]bool{}
	for _, id := range []int64{1, 2} {
		ev, err := normaliseGitLab(t, "Merge Request Hook", fixture(t, "gitlab_merge_request").set(t, "project.id", id).
			set(t, "object_attributes.source_project_id", id).set(t, "object_attributes.target_project_id", id))
		if err != nil {
			t.Fatal(err)
		}
		matches, _ := webhook.Match([]v1alpha1.Webhook{hook(id)}, ev)
		if len(matches) != 1 {
			t.Fatal("no match")
		}
		key, err := webhook.GroupKey(matches[0].Rule, matches[0].Event)
		if err != nil || key == "" || strings.Contains(key, "//") {
			t.Fatalf("key %q, %v", key, err)
		}
		keys[key] = true
	}
	if len(keys) != 2 {
		t.Fatalf("two projects share a group: %v", keys)
	}
}

func TestAKeyThatRendersEmptyMeansNoGrouping(t *testing.T) {
	r := rule("r", prOpened())
	r.Grouping = &v1alpha1.Grouping{Key: ptr("{{if .CommentID}}{{.RepositoryID}}{{end}}")}
	got, err := webhook.GroupKey(r, prEvent(t))
	if err != nil || got != "" {
		t.Fatalf("%q %v: an empty key must give no group, not one shared by everything", got, err)
	}
}

func TestAKeyWithoutTheRepositoryIdentityIsRefusedUnlessAcrossRepositoriesIsSet(t *testing.T) {
	for _, key := range []string{"{{.Number}}", "{{.Repository}}/{{.Number}}", "x"} {
		r := rule("r", prOpened())
		r.Grouping = &v1alpha1.Grouping{Key: ptr(key)}
		if _, err := webhook.GroupKey(r, prEvent(t)); err == nil || !strings.Contains(err.Error(), "RepositoryID") {
			t.Errorf("key %q: GroupKey error %v", key, err)
		}
		if err := webhook.Validate(githubWebhook(r).Spec); err == nil || !strings.Contains(err.Error(), "acrossRepositories") {
			t.Errorf("key %q: Validate error %v", key, err)
		}
		r.Grouping.AcrossRepositories = ptr(true)
		if _, err := webhook.GroupKey(r, prEvent(t)); err != nil {
			t.Errorf("key %q across repositories: %v", key, err)
		}
		if err := webhook.Validate(githubWebhook(r).Spec); err != nil {
			t.Errorf("key %q across repositories: %v", key, err)
		}
	}
	r := rule("r", prOpened())
	r.Grouping = &v1alpha1.Grouping{Key: ptr("{{.Number}}"), AcrossRepositories: ptr(false)}
	if err := webhook.Validate(githubWebhook(r).Spec); err == nil {
		t.Error("acrossRepositories false is the default")
	}
}

func TestRenderErrorsAreErrors(t *testing.T) {
	_, err := webhook.Render(promptRule("{{.Token}}"), prEvent(t))
	if err == nil {
		t.Fatal("want an error")
	}
}

package webhook_test

import (
	"slices"
	"testing"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

func TestVariablesListWhatARuleMayReadAndWhatItReads(t *testing.T) {
	rule := v1alpha1.WebhookRule{Prompt: "{{.Event}} {{.Repository}} #{{.Number}} {{if .HeadSHA}}{{.HeadSHA}}{{end}}"}
	readable, used, err := webhook.Variables(rule)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(readable, "Title") || !slices.Contains(readable, "Number") {
		t.Fatalf("readable %v", readable)
	}
	if !slices.Equal(used, []string{"Event", "HeadSHA", "Number", "Repository"}) {
		t.Fatalf("used %v", used)
	}

	rule.TextFields = []v1alpha1.TextField{v1alpha1.TextTitle}
	rule.Prompt = "{{.Title}}"
	readable, used, err = webhook.Variables(rule)
	if err != nil || !slices.Contains(readable, "Title") || !slices.Equal(used, []string{"Title"}) {
		t.Fatalf("readable %v used %v err %v", readable, used, err)
	}

	rule.TextFields = nil
	if _, _, err := webhook.Variables(rule); err == nil {
		t.Fatal("a text field without an opt-in must be refused")
	}
}

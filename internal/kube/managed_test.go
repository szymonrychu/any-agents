package kube_test

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
)

func obj(labels, annotations map[string]any) *unstructured.Unstructured {
	meta := map[string]any{"name": "x"}
	if labels != nil {
		meta["labels"] = labels
	}
	if annotations != nil {
		meta["annotations"] = annotations
	}
	return &unstructured.Unstructured{Object: map[string]any{"metadata": meta}}
}

func TestManagedByHelmLabelWinsOverAGitAnnotation(t *testing.T) {
	got := kube.ManagedBy(obj(
		map[string]any{kube.LabelManagedBy: "Helm"},
		map[string]any{kube.AnnotationSourceRepository: "https://git.example.com/a/b", kube.AnnotationSourcePath: "x.yaml", kube.AnnotationHelmRelease: "kagent"}))
	if got.Source != contract.ManagedHelm || got.Writable || got.Reason == "" {
		t.Fatalf("got %+v", got)
	}
}

func TestManagedByGitFromTheSourceAnnotationsWithALink(t *testing.T) {
	got := kube.ManagedBy(obj(nil, map[string]any{
		kube.AnnotationSourceRepository: "https://git.example.com/group/repo.git",
		kube.AnnotationSourcePath:       "helmfiles/ai/raw/agents.yaml"}))
	if got.Source != contract.ManagedGit || got.Writable {
		t.Fatalf("got %+v", got)
	}
	if got.Repository != "https://git.example.com/group/repo.git" || got.Path != "helmfiles/ai/raw/agents.yaml" {
		t.Fatalf("got %+v", got)
	}
	if want := "https://git.example.com/group/repo/blob/HEAD/helmfiles/ai/raw/agents.yaml"; got.WebURL != want {
		t.Fatalf("web url %q, want %q", got.WebURL, want)
	}
}

func TestManagedByUnknownIsWritable(t *testing.T) {
	for _, o := range []*unstructured.Unstructured{
		obj(nil, nil),
		obj(map[string]any{kube.LabelManagedBy: "kubectl"}, nil),
		obj(nil, map[string]any{"kubectl.kubernetes.io/last-applied-configuration": "{}"}),
	} {
		if got := kube.ManagedBy(o); got.Source != contract.ManagedUnknown || !got.Writable || got.WebURL != "" {
			t.Fatalf("got %+v", got)
		}
	}
}

func TestManagedByGitNeverLinksToAnUnsafeAddress(t *testing.T) {
	for _, repo := range []string{
		"javascript:alert(1)", "http://git.example.com/a/b", "https://user:pw@git.example.com/a/b", "git.example.com/a/b", "https://",
		"https://git.example.com/a b", "https://git.example.com/a/b?x=1",
	} {
		got := kube.ManagedBy(obj(nil, map[string]any{kube.AnnotationSourceRepository: repo, kube.AnnotationSourcePath: "f.yaml"}))
		if got.Source != contract.ManagedGit || got.Writable || got.WebURL != "" {
			t.Errorf("repo %q: got %+v", repo, got)
		}
	}
	for _, path := range []string{"../etc/passwd", "/abs", "a/../../b", "a\nb", "a?b", "a#b"} {
		got := kube.ManagedBy(obj(nil, map[string]any{kube.AnnotationSourceRepository: "https://git.example.com/a/b", kube.AnnotationSourcePath: path}))
		if got.Source != contract.ManagedGit || got.WebURL != "" {
			t.Errorf("path %q: got %+v", path, got)
		}
	}
}

func TestManagedByCutsLongAnnotations(t *testing.T) {
	long := make([]byte, 5000)
	for i := range long {
		long[i] = 'a'
	}
	got := kube.ManagedBy(obj(nil, map[string]any{kube.AnnotationSourceRepository: string(long)}))
	if len(got.Repository) > 300 {
		t.Fatalf("repository %d bytes", len(got.Repository))
	}
}

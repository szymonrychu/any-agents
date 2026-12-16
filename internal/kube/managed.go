package kube

import (
	"net/url"
	"strings"
	"unicode"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/szymonrychu/any-agents/internal/contract"
)

const maxAnnotationText = 300

// ManagedBy says where an object comes from. Helm labels come first, then the source annotations
// of git; anything else is unknown and writable. What it returns for git and helm is never
// writable here (owner decision 146): the UI offers copy as new instead.
func ManagedBy(o *unstructured.Unstructured) contract.ManagedBy {
	labels, annotations := o.GetLabels(), o.GetAnnotations()
	if labels[LabelManagedBy] == "Helm" {
		reason := "managed by Helm"
		if release := annotations[AnnotationHelmRelease]; release != "" {
			reason += " (release " + cut(release) + ")"
		}
		return contract.ManagedBy{Source: contract.ManagedHelm, Reason: reason + "; change the chart and deploy again, or copy the object as new"}
	}
	if repo := annotations[AnnotationSourceRepository]; repo != "" {
		path := annotations[AnnotationSourcePath]
		return contract.ManagedBy{
			Source: contract.ManagedGit, Repository: cut(repo), Path: cut(path), WebURL: webURL(repo, path),
			Reason: "managed from git; change the file and deploy again, or copy the object as new",
		}
	}
	return contract.ManagedBy{Source: contract.ManagedUnknown, Writable: true}
}

func cut(s string) string {
	if len(s) <= maxAnnotationText {
		return s
	}
	n := maxAnnotationText
	for n > 0 && !isRuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }

// webURL links to the file in the git host. Both annotations are written by whoever deploys the
// object, so the link is built only from an https address without credentials, query or fragment,
// and from a relative path without dot segments: it never becomes a javascript: or foreign link.
func webURL(repo, path string) string {
	u, err := url.Parse(repo)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return ""
	}
	if strings.IndexFunc(repo, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return ""
	}
	if path == "" || strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#\\") ||
		strings.IndexFunc(path, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return ""
	}
	parts := strings.Split(path, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return ""
		}
	}
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), ".git") + "/blob/HEAD/" + path
	u.RawPath = ""
	return u.String()
}

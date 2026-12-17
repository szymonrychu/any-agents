package gitgate

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
)

// protected asks the forge whether it protects the branch of ref. An answer
// that cannot be read is an error: a force push is never held on a guess. At
// GitHub a ruleset that forbids rewrites protects a branch too.
func (g *Gate) protected(ctx context.Context, t *target, ref string) (bool, error) {
	u, err := url.Parse(t.url)
	if err != nil {
		return false, err
	}
	cred, err := g.credential(ctx, t, t.object.Spec.ReadCredentialRef, "read")
	if err != nil {
		return false, err
	}
	branch := strings.TrimPrefix(ref, "refs/heads/")
	segments := strings.Split(branch, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	path := strings.Join(segments, "/")
	var answer struct {
		Protected *bool `json:"protected"`
	}
	endpoint := ""
	repo := ""
	if t.object.Spec.Forge == v1alpha1.ProviderGitLab {
		endpoint = "https://" + u.Host + "/api/v4/projects/" + url.PathEscape(t.name) + "/repository/branches/" + url.PathEscape(branch)
	} else {
		api := "https://" + u.Host + "/api/v3"
		if u.Host == "github.com" {
			api = "https://api.github.com"
		}
		repo = api + "/repos/" + t.name
		endpoint = repo + "/branches/" + path
	}
	if err := g.ask(ctx, cred, endpoint, &answer); err != nil {
		return false, err
	}
	if answer.Protected == nil {
		return false, errors.New("ask the forge about the branch: no answer about protection")
	}
	if *answer.Protected || repo == "" {
		return *answer.Protected, nil
	}
	var rules []struct {
		Type string `json:"type"`
	}
	if err := g.ask(ctx, cred, repo+"/rules/branches/"+path+"?per_page=100", &rules); err != nil {
		return false, err
	}
	return slices.ContainsFunc(rules, func(r struct {
		Type string `json:"type"`
	}) bool {
		return r.Type == "non_fast_forward"
	}), nil
}

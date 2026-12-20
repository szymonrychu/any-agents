package gitgate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/repourl"
)

type statusError struct{ status int }

func (e statusError) Error() string {
	return fmt.Sprintf("ask the forge about the branch: status %d", e.status)
}

// HeadIn asks for the head commit of a pull request or merge request (Number), or of a branch.
type HeadIn struct {
	Agent      string `json:"agent"`
	Provider   string `json:"provider"`
	Repository string `json:"repository"`
	Number     int64  `json:"number,omitempty"`
	Branch     string `json:"branch,omitempty"`
	Session    string `json:"session,omitempty"`
}

// Head is what the forge says. Found is false when it clearly says that there is no such branch or request.
type Head struct {
	Found bool   `json:"found"`
	SHA   string `json:"sha,omitempty"`
	Title string `json:"title,omitempty"`
	Link  string `json:"link,omitempty"`
	Base  string `json:"base,omitempty"`
	// Repository is the full path of the project, also when the call named a GitLab project by its number.
	Repository string `json:"repository,omitempty"`
	Project    string `json:"project,omitempty"`
}

// ForgeHeadGet reads a head at the forge with the read credential of the Repository object that the agent may use.
func (g *Gate) ForgeHeadGet(ctx context.Context, in HeadIn) (Head, error) {
	t, err := g.findForge(ctx, in)
	if err != nil {
		return Head{}, err
	}
	cred, err := g.credential(ctx, t, t.object.Spec.ReadCredentialRef, "read")
	if err != nil {
		return Head{}, ops.Unavailable("the gate cannot use the read credential of this repository")
	}
	u, err := url.Parse(t.url)
	if err != nil {
		return Head{}, err
	}
	var endpoint, link string
	var answer struct {
		Title  string               `json:"title"`
		SHA    string               `json:"sha"`
		Head   struct{ SHA string } `json:"head"`
		Base   struct{ Ref string } `json:"base"`
		Target string               `json:"target_branch"`
		Commit struct {
			SHA string `json:"sha"`
			ID  string `json:"id"`
		} `json:"commit"`
	}
	gitlab := t.object.Spec.Forge == v1alpha1.ProviderGitLab
	switch {
	case gitlab && in.Number > 0:
		endpoint = "https://" + u.Host + "/api/v4/projects/" + url.PathEscape(t.name) + "/merge_requests/" + strconv.FormatInt(in.Number, 10)
		link = t.url + "/-/merge_requests/" + strconv.FormatInt(in.Number, 10)
	case gitlab:
		endpoint = "https://" + u.Host + "/api/v4/projects/" + url.PathEscape(t.name) + "/repository/branches/" + url.PathEscape(in.Branch)
		link = t.url + "/-/tree/" + in.Branch
	default:
		api := "https://" + u.Host + "/api/v3"
		if u.Host == "github.com" {
			api = "https://api.github.com"
		}
		if in.Number > 0 {
			endpoint = api + "/repos/" + t.name + "/pulls/" + strconv.FormatInt(in.Number, 10)
			link = t.url + "/pull/" + strconv.FormatInt(in.Number, 10)
		} else {
			segments := strings.Split(in.Branch, "/")
			for i, s := range segments {
				segments[i] = url.PathEscape(s)
			}
			endpoint = api + "/repos/" + t.name + "/branches/" + strings.Join(segments, "/")
			link = t.url + "/tree/" + in.Branch
		}
	}
	err = g.ask(ctx, cred, endpoint, &answer)
	if se, ok := errors.AsType[statusError](err); ok && se.status == http.StatusNotFound {
		return Head{Project: t.object.Spec.Project}, nil
	}
	if err != nil {
		return Head{}, ops.Unavailable("%s", cleanText(err.Error(), cred, maxErrorText))
	}
	sha := firstOf(answer.SHA, answer.Head.SHA, answer.Commit.SHA, answer.Commit.ID)
	if sha == "" {
		return Head{}, ops.Unavailable("the forge named no head commit")
	}
	return Head{Found: true, SHA: sha, Title: cleanText(answer.Title, cred, 300), Link: link, Base: cleanText(firstOf(answer.Base.Ref, answer.Target), cred, 300), Repository: t.name, Project: t.object.Spec.Project}, nil
}

func firstOf(list ...string) string {
	for _, s := range list {
		if s != "" {
			return s
		}
	}
	return ""
}

// findForge returns the one Repository object of this forge and path that the agent may use.
func (g *Gate) findForge(ctx context.Context, in HeadIn) (*target, error) {
	list, err := g.o.Repositories.Repositories(ctx)
	if err != nil {
		return nil, ops.Unavailable("the list of repositories cannot be read, try again")
	}
	want := v1alpha1.ProviderGitHub
	if in.Provider == "gitlab" {
		want = v1alpha1.ProviderGitLab
	}
	if want == v1alpha1.ProviderGitLab && isNumber(in.Repository) {
		if in.Repository, err = g.projectPath(ctx, list, in); err != nil {
			return nil, err
		}
	}
	project, err := g.projectOf(ctx, in.Agent, in.Session)
	if err != nil {
		return nil, err
	}
	var found *target
	for _, r := range list {
		if r.Spec.Forge != want || !mayUseIn(r, in.Agent, project) {
			continue
		}
		full, path, err := repourl.Canonical(r.Spec.URL)
		if err != nil || !strings.EqualFold(path, in.Repository) {
			continue
		}
		if found != nil {
			return nil, ops.Unavailable("more than one Repository object describes %s", path)
		}
		found = &target{object: r, key: repourl.Key(r.Spec.URL), url: full, name: path}
	}
	if found == nil {
		return nil, ops.NotFound("no Repository object lets this agent use %s", in.Repository)
	}
	return found, nil
}

func isNumber(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// projectPath asks each GitLab host that has a Repository object of the agent for the path of the project
// with this number, with that object's read credential, and keeps one that is a Repository object too.
func (g *Gate) projectPath(ctx context.Context, list []v1alpha1.Repository, in HeadIn) (string, error) {
	project, err := g.projectOf(ctx, in.Agent, in.Session)
	if err != nil {
		return "", err
	}
	asked := map[string]bool{}
	for _, r := range list {
		if r.Spec.Forge != v1alpha1.ProviderGitLab || !mayUseIn(r, in.Agent, project) {
			continue
		}
		full, _, err := repourl.Canonical(r.Spec.URL)
		u, perr := url.Parse(full)
		if err != nil || perr != nil || asked[u.Host] {
			continue
		}
		asked[u.Host] = true
		cred, err := g.credential(ctx, &target{object: r, url: full}, r.Spec.ReadCredentialRef, "read")
		if err != nil {
			continue
		}
		var p struct {
			Path string `json:"path_with_namespace"`
		}
		if g.ask(ctx, cred, "https://"+u.Host+"/api/v4/projects/"+in.Repository, &p) != nil || p.Path == "" {
			continue
		}
		for _, o := range list {
			if _, path, err := repourl.Canonical(o.Spec.URL); err == nil && o.Spec.Forge == v1alpha1.ProviderGitLab && strings.HasPrefix(strings.ToLower(o.Spec.URL), "https://"+strings.ToLower(u.Host)+"/") && strings.EqualFold(path, p.Path) {
				return path, nil
			}
		}
	}
	return "", ops.NotFound("no Repository object lets this agent use project %s", in.Repository)
}

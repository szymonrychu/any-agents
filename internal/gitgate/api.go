package gitgate

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/repourl"
)

// newAPIClient talks to the API of a forge with the CA bundle of git. It follows
// no redirect, so a token never goes anywhere else.
func newAPIClient(caFile string) (*http.Client, error) {
	c := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if caFile == "" {
		return c, nil
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("%s holds no certificate", caFile)
	}
	c.Transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	return c, nil
}

type statusError struct{ status int }

func (e statusError) Error() string { return fmt.Sprintf("ask the forge: status %d", e.status) }

// ask reads the JSON answer of the API of a forge.
func (g *Gate) ask(ctx context.Context, cred *credential, endpoint string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	if cred != nil {
		req.Header.Set("Authorization", "Bearer "+cred.token)
	}
	req.Header.Set("Accept", "application/json")
	res, err := g.api.Do(req)
	if err != nil {
		return fmt.Errorf("ask the forge: %s", cleanText(err.Error(), cred, maxErrorText))
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return statusError{res.StatusCode}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(into); err != nil {
		return errors.New("ask the forge: the answer cannot be read")
	}
	return nil
}

// HeadIn asks for the head commit of a pull request or merge request (Number), or of a branch.
type HeadIn struct {
	Agent      string `json:"agent"`
	Provider   string `json:"provider"`
	Repository string `json:"repository"`
	Number     int64  `json:"number,omitempty"`
	Branch     string `json:"branch,omitempty"`
}

// Head is what the forge says. Found is false when it clearly says that there is no such branch or request.
type Head struct {
	Found bool   `json:"found"`
	SHA   string `json:"sha,omitempty"`
	Title string `json:"title,omitempty"`
	Link  string `json:"link,omitempty"`
	Base  string `json:"base,omitempty"`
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
		return Head{}, nil
	}
	if err != nil {
		return Head{}, ops.Unavailable("%s", cleanText(err.Error(), cred, maxErrorText))
	}
	sha := firstOf(answer.SHA, answer.Head.SHA, answer.Commit.SHA, answer.Commit.ID)
	if sha == "" {
		return Head{}, ops.Unavailable("the forge named no head commit")
	}
	return Head{Found: true, SHA: sha, Title: cleanText(answer.Title, cred, 300), Link: link, Base: cleanText(firstOf(answer.Base.Ref, answer.Target), cred, 300)}, nil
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
	var found *target
	for _, r := range list {
		if r.Spec.Forge != want || !mayUse(r.Spec.Agents, in.Agent) {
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

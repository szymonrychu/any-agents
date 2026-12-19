package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/repourl"
)

const (
	githubAPI   = "https://api.github.com"
	githubHost  = "https://github.com/"
	maxSkills   = 50
	scanTimeout = 10 * time.Second
	scanWorkers = 8
	maxFile     = 1 << 20
)

type Scanner struct {
	BaseURL string
	Client  *http.Client
}

type Scanned struct {
	Repo        string
	Ref         string
	Commit      string
	Path        string
	Name        string
	Description string
	Skills      []string
}

func (s *Scanner) Scan(ctx context.Context, repo, ref, path string) (Scanned, error) {
	full, slug, err := repourl.Canonical(repo)
	if err != nil || !strings.HasPrefix(full, githubHost) || strings.Count(slug, "/") != 1 {
		return Scanned{}, ops.Invalid("repo must be the https URL of a GitHub repository, like https://github.com/owner/name")
	}
	path = strings.Trim(path, "/")
	if ref == "" || strings.ContainsAny(ref, " \t\r\n") || slices.Contains(strings.Split(path, "/"), "..") {
		return Scanned{}, ops.Invalid("ref is required and path must stay inside the repository")
	}
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	g := &github{scanner: s, repo: slug}
	out := Scanned{Repo: full, Ref: ref, Path: path}
	sha, err := g.get(ctx, "/commits/"+escape(ref), "application/vnd.github.sha")
	if err != nil {
		return Scanned{}, err
	}
	out.Commit = strings.TrimSpace(string(sha))
	g.commit = out.Commit
	manifest, err := g.get(ctx, g.contents(path, ".claude-plugin/plugin.json"), "application/vnd.github.raw+json")
	if err != nil {
		return Scanned{}, err
	}
	var meta struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(manifest, &meta); err != nil || meta.Name == "" {
		return Scanned{}, ops.Invalid("plugin.json is not a plugin manifest with a name")
	}
	out.Name, out.Description = meta.Name, meta.Description
	out.Skills, err = g.skills(ctx, path)
	return out, err
}

type github struct {
	scanner *Scanner
	repo    string
	commit  string
}

func escape(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

func (g *github) contents(dir, file string) string {
	p := file
	if dir != "" {
		p = dir + "/" + file
	}
	return "/contents/" + escape(p) + "?ref=" + g.commit
}

func (g *github) get(ctx context.Context, rest, accept string) ([]byte, error) {
	base := g.scanner.BaseURL
	if base == "" {
		base = githubAPI
	}
	client := g.scanner.Client
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/repos/"+g.repo+rest, nil)
	if err != nil {
		return nil, ops.Internal()
	}
	req.Header.Set("Accept", accept)
	resp, err := client.Do(req)
	if err != nil {
		return nil, ops.Unavailable("GitHub did not answer in time")
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ops.NotFound("%s not found in %s", strings.SplitN(rest, "?", 2)[0], g.repo)
	case resp.StatusCode == http.StatusUnprocessableEntity:
		return nil, ops.NotFound("that ref does not exist in %s", g.repo)
	case resp.StatusCode != http.StatusOK:
		return nil, ops.Unavailable("GitHub answered %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxFile))
	if err != nil {
		return nil, ops.Unavailable("GitHub did not answer in time")
	}
	return b, nil
}

func (g *github) skills(ctx context.Context, path string) ([]string, error) {
	raw, err := g.get(ctx, g.contents(path, "skills"), "application/vnd.github+json")
	if ne, ok := err.(*ops.Error); ok && ne.Code == ops.CodeNotFound {
		return []string{}, nil
	} else if err != nil {
		return nil, err
	}
	var entries []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, ops.Unavailable("GitHub answered with something else than a directory listing")
	}
	var dirs []string
	for _, e := range entries {
		if e.Type == "dir" {
			dirs = append(dirs, e.Name)
		}
	}
	if len(dirs) > maxSkills {
		return nil, ops.Invalid("the plugin has %d skills; at most %d are supported", len(dirs), maxSkills)
	}
	names := make([]string, len(dirs))
	var group errgroup.Group
	group.SetLimit(scanWorkers)
	for i, d := range dirs {
		group.Go(func() error {
			doc, err := g.get(ctx, g.contents(path, "skills/"+d+"/SKILL.md"), "application/vnd.github.raw+json")
			if ne, ok := err.(*ops.Error); ok && ne.Code == ops.CodeNotFound {
				return nil
			} else if err != nil {
				return err
			}
			names[i] = skillName(doc, d)
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	out := []string{}
	for _, n := range names {
		if n != "" {
			out = append(out, n)
		}
	}
	return out, nil
}

func skillName(doc []byte, dir string) string {
	rest, ok := bytes.CutPrefix(doc, []byte("---\n"))
	if !ok {
		return dir
	}
	front, _, ok := bytes.Cut(rest, []byte("\n---"))
	if !ok {
		return dir
	}
	var meta struct {
		Name string `json:"name"`
	}
	if yaml.Unmarshal(front, &meta) != nil || meta.Name == "" {
		return dir
	}
	return meta.Name
}

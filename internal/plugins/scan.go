package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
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
	githubRaw   = "https://raw.githubusercontent.com"
	githubHost  = "https://github.com/"
	maxSkills   = 50
	scanTimeout = 10 * time.Second
	scanWorkers = 8
	maxFile     = 1 << 20
)

var commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

type Scanner struct {
	BaseURL string
	RawURL  string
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
	if ref == "" || strings.ContainsAny(ref, " \t\r\n") || slices.Contains(strings.Split(ref, "/"), "..") || slices.Contains(strings.Split(path, "/"), "..") {
		return Scanned{}, ops.Invalid("ref is required and ref and path must stay inside the repository")
	}
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	g := &github{scanner: s, repo: slug}
	out := Scanned{Repo: full, Ref: ref, Path: path}
	sha, err := g.get(ctx, g.api()+"/repos/"+slug+"/commits/"+escape(ref), "application/vnd.github.sha")
	if err != nil {
		return Scanned{}, err
	}
	out.Commit = strings.TrimSpace(string(sha))
	if !commitRE.MatchString(out.Commit) {
		return Scanned{}, ops.Unavailable("GitHub did not answer with a commit")
	}
	g.commit = out.Commit
	manifest, err := g.raw(ctx, path, ".claude-plugin/plugin.json")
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

func (g *github) api() string {
	if g.scanner.BaseURL != "" {
		return g.scanner.BaseURL
	}
	return githubAPI
}

func (g *github) raw(ctx context.Context, dir, file string) ([]byte, error) {
	base := g.scanner.RawURL
	if base == "" {
		base = githubRaw
	}
	p := file
	if dir != "" {
		p = dir + "/" + file
	}
	return g.get(ctx, base+"/"+g.repo+"/"+g.commit+"/"+escape(p), "")
}

func (g *github) get(ctx context.Context, target, accept string) ([]byte, error) {
	client := g.scanner.Client
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, ops.Internal()
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, ops.Unavailable("GitHub did not answer in time")
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ops.NotFound("not found in %s at that ref and path", g.repo)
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
	raw, err := g.get(ctx, g.api()+"/repos/"+g.repo+"/git/trees/"+g.commit+"?recursive=1", "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	var tree struct {
		Truncated bool `json:"truncated"`
		Tree      []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		} `json:"tree"`
	}
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, ops.Unavailable("GitHub answered with something else than a file tree")
	}
	if tree.Truncated {
		return nil, ops.Invalid("the repository is too large to scan")
	}
	prefix := "skills/"
	if path != "" {
		prefix = path + "/skills/"
	}
	var dirs []string
	for _, e := range tree.Tree {
		rest, ok := strings.CutPrefix(e.Path, prefix)
		if dir, file, found := strings.Cut(rest, "/"); ok && found && e.Type == "blob" && file == "SKILL.md" {
			dirs = append(dirs, dir)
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
			doc, err := g.raw(ctx, path, "skills/"+d+"/SKILL.md")
			if err != nil {
				return err
			}
			names[i] = skillName(doc, d)
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return append([]string{}, names...), nil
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

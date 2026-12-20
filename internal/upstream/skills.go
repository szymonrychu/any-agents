package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2/clientcredentials"
)

const tenantHeader = "X-Any-Skills-Tenant"

// ServiceClient is an HTTP client that sends a bearer token it gets by the client credentials grant; the token is renewed as it expires.
func ServiceClient(ctx context.Context, tokenURL, clientID, clientSecret string) *http.Client {
	return (&clientcredentials.Config{ClientID: clientID, ClientSecret: clientSecret, TokenURL: tokenURL}).Client(ctx)
}

// SkillsReader reads the current bundle of every skill of every tenant from any-skills.
type SkillsReader struct {
	URL    string
	Prefix string
	HTTP   *http.Client
	Log    *slog.Logger
}

// Pin is the bundle image holding the current version of a skill and the skill's directory in it;
// both are empty while the version is not exported yet.
type Pin struct {
	Ref  string
	Path string
}

// Current maps <tenant>/<skill> to the Pin of its current version. read lists the tenants whose
// skills were read: a skill that is missing from the map is gone only when its tenant is in read.
// An empty answer is an error: a read that shows nothing is not a reason to remove anything.
func (r SkillsReader) Current(ctx context.Context) (current map[string]Pin, read []string, err error) {
	var tenants struct {
		Tenants []string `json:"tenants"`
	}
	if err := r.get(ctx, "/api/v1/tenants", "", &tenants); err != nil {
		return nil, nil, err
	}
	out := map[string]Pin{}
	for _, tenant := range tenants.Tenants {
		var skills []struct {
			Name         string `json:"name"`
			Artifact     string `json:"artifact"`
			ArtifactPath string `json:"artifact_path"`
		}
		if err := r.get(ctx, "/api/v1/skills", tenant, &skills); err != nil {
			if r.Log != nil {
				r.Log.Warn("skills of a tenant were not read, its pins stay as they are", "tenant", tenant, "err", err)
			}
			continue
		}
		read = append(read, tenant)
		for _, s := range skills {
			out[tenant+"/"+s.Name] = Pin{Ref: s.Artifact, Path: s.ArtifactPath}
		}
	}
	if len(out) == 0 {
		return nil, nil, fmt.Errorf("any-skills lists no skill")
	}
	return out, read, nil
}

// StatusError is an answer of any-skills that is not 200; Body is the start of what it said.
type StatusError struct {
	Path   string
	Code   int
	Status string
	Body   string
}

func (e *StatusError) Error() string { return fmt.Sprintf("any-skills %s: %s", e.Path, e.Status) }

// ClosureSkill is one member of a closure: a skill with the skills it needs before it, as any-skills computes it.
// Tools are the "server/name" tools its published text references.
type ClosureSkill struct {
	Name         string   `json:"name"`
	Category     string   `json:"category"`
	Version      int      `json:"version"`
	Artifact     string   `json:"artifact"`
	ArtifactPath string   `json:"artifact_path"`
	Requested    bool     `json:"requested"`
	RequiredBy   []string `json:"required_by"`
	Tools        []string `json:"tools"`
}

// Closure asks any-skills for the skills the named ones need, dependencies first, in a tenant.
func (r SkillsReader) Closure(ctx context.Context, tenant string, names []string) ([]ClosureSkill, error) {
	q := url.Values{}
	for _, n := range names {
		q.Add("skill", n)
	}
	var out struct {
		Skills []ClosureSkill `json:"skills"`
	}
	if err := r.get(ctx, "/api/v1/closure?"+q.Encode(), tenant, &out); err != nil {
		return nil, err
	}
	return out.Skills, nil
}

// Published lists the names of the skills of a category that have a published version.
func (r SkillsReader) Published(ctx context.Context, tenant, category string) ([]string, error) {
	var skills []struct {
		Name    string `json:"name"`
		Version int    `json:"version"`
	}
	if err := r.get(ctx, "/api/v1/skills?"+url.Values{"category": {category}}.Encode(), tenant, &skills); err != nil {
		return nil, err
	}
	var out []string
	for _, s := range skills {
		if s.Version > 0 {
			out = append(out, s.Name)
		}
	}
	return out, nil
}

// ToolIn is one tool of a server as any-skills takes it: Formerly are the names it had before a rename.
type ToolIn struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Formerly    []string `json:"formerly,omitempty"`
}

// ToolSync replaces the tool set of one server in any-skills.
func (r SkillsReader) ToolSync(ctx context.Context, server string, tools []ToolIn) error {
	body, err := json.Marshal(map[string]any{"tools": tools})
	if err != nil {
		return err
	}
	path := "/api/v1/tools/" + url.PathEscape(server)
	u, err := url.JoinPath(r.URL, path)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := r.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("any-skills %s: %w", path, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 1000))
		return &StatusError{Path: path, Code: res.StatusCode, Status: res.Status, Body: strings.TrimSpace(string(msg))}
	}
	return nil
}

func (r SkillsReader) get(ctx context.Context, path, tenant string, into any) error {
	route, query, _ := strings.Cut(path, "?")
	u, err := url.JoinPath(r.URL, route)
	if err != nil {
		return err
	}
	if query != "" {
		u += "?" + query
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if tenant != "" {
		req.Header.Set(tenantHeader, tenant)
	}
	res, err := r.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("any-skills %s: %w", path, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 1000))
		return &StatusError{Path: path, Code: res.StatusCode, Status: res.Status, Body: strings.TrimSpace(string(body))}
	}
	return json.NewDecoder(res.Body).Decode(into)
}

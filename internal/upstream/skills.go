package upstream

import (
	"context"
	"encoding/json"
	"fmt"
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

// SkillsReader reads the current artifact of every skill of every tenant from any-skills.
type SkillsReader struct {
	URL    string
	Prefix string
	HTTP   *http.Client
	Log    *slog.Logger
}

// Current maps <Prefix>/<tenant>/<skill> to the artifact of its current version; the value is empty
// while the version is not exported yet. read lists the tenants whose skills were read: a skill
// that is missing from the map is gone only when its tenant is in read. An empty answer is an
// error: a read that shows nothing is not a reason to remove anything.
func (r SkillsReader) Current(ctx context.Context) (current map[string]string, read []string, err error) {
	var tenants struct {
		Tenants []string `json:"tenants"`
	}
	if err := r.get(ctx, "/api/v1/tenants", "", &tenants); err != nil {
		return nil, nil, err
	}
	out := map[string]string{}
	for _, tenant := range tenants.Tenants {
		var skills []struct {
			Name     string `json:"name"`
			Artifact string `json:"artifact"`
		}
		if err := r.get(ctx, "/api/v1/skills", tenant, &skills); err != nil {
			if r.Log != nil {
				r.Log.Warn("skills of a tenant were not read, its pins stay as they are", "tenant", tenant, "err", err)
			}
			continue
		}
		read = append(read, tenant)
		for _, s := range skills {
			out[strings.TrimSuffix(r.Prefix, "/")+"/"+tenant+"/"+s.Name] = s.Artifact
		}
	}
	if len(out) == 0 {
		return nil, nil, fmt.Errorf("any-skills lists no skill")
	}
	return out, read, nil
}

func (r SkillsReader) get(ctx context.Context, path, tenant string, into any) error {
	u, err := url.JoinPath(r.URL, path)
	if err != nil {
		return err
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
		return fmt.Errorf("any-skills %s: %s", path, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(into)
}

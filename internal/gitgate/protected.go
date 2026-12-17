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
	"slices"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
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
	if t.object.Spec.Forge == v1alpha1.ProviderGitLab {
		var answer struct {
			Protected *bool `json:"protected"`
		}
		if err := g.ask(ctx, cred, "https://"+u.Host+"/api/v4/projects/"+url.PathEscape(t.name)+"/repository/branches/"+url.PathEscape(branch), &answer); err != nil {
			return false, err
		}
		return answer.Protected != nil && *answer.Protected, nil
	}
	api := "https://" + u.Host + "/api/v3"
	if u.Host == "github.com" {
		api = "https://api.github.com"
	}
	segments := strings.Split(branch, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	repo := api + "/repos/" + t.name
	var answer struct {
		Protected *bool `json:"protected"`
	}
	if err := g.ask(ctx, cred, repo+"/branches/"+strings.Join(segments, "/"), &answer); err != nil {
		return false, err
	}
	if answer.Protected == nil {
		return false, errors.New("ask the forge about the branch: no answer about protection")
	}
	if *answer.Protected {
		return true, nil
	}
	var rules []struct {
		Type string `json:"type"`
	}
	if err := g.ask(ctx, cred, repo+"/rules/branches/"+strings.Join(segments, "/"), &rules); err != nil {
		return false, err
	}
	return slices.ContainsFunc(rules, func(r struct {
		Type string `json:"type"`
	}) bool {
		return r.Type == "non_fast_forward"
	}), nil
}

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
		return fmt.Errorf("ask the forge about the branch: %s", cleanText(err.Error(), cred, maxErrorText))
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("ask the forge about the branch: status %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(into); err != nil {
		return errors.New("ask the forge about the branch: the answer cannot be read")
	}
	return nil
}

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
// that cannot be read is an error: a force push is never held on a guess.
func (g *Gate) protected(ctx context.Context, t *target, ref string) (bool, error) {
	u, err := url.Parse(t.url)
	if err != nil {
		return false, err
	}
	branch := strings.TrimPrefix(ref, "refs/heads/")
	var endpoint string
	switch {
	case t.object.Spec.Forge == v1alpha1.ProviderGitLab:
		endpoint = "https://" + u.Host + "/api/v4/projects/" + url.PathEscape(t.name) + "/repository/branches/" + url.PathEscape(branch)
	case u.Host == "github.com":
		endpoint = "https://api.github.com/repos/" + t.name + "/branches/" + branch
	default:
		endpoint = "https://" + u.Host + "/api/v3/repos/" + t.name + "/branches/" + branch
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, err
	}
	cred, err := g.credential(ctx, t, t.object.Spec.ReadCredentialRef, "read")
	if err != nil {
		return false, err
	}
	if cred != nil {
		req.Header.Set("Authorization", "Bearer "+cred.token)
	}
	req.Header.Set("Accept", "application/json")
	res, err := g.api.Do(req)
	if err != nil {
		return false, fmt.Errorf("ask the forge about the branch: %s", cleanText(err.Error(), cred, maxErrorText))
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return false, fmt.Errorf("ask the forge about the branch: status %d", res.StatusCode)
	}
	var answer struct {
		Protected *bool `json:"protected"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&answer); err != nil || answer.Protected == nil {
		return false, errors.New("ask the forge about the branch: no answer about protection")
	}
	return *answer.Protected, nil
}

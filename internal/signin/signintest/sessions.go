package signintest

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/szymonrychu/any-agents/internal/signin"
)

type row struct {
	refresh string
	sess    signin.Session
	sub     string
	ended   bool
}

// Sessions is a test double of signin.SessionManager: it follows S-24 as far as
// the tests need (identity re-read on every refresh, an answer without an ID
// token or with a person that cannot be mapped ends the session, an issuer
// that is down does not) and keeps its rows in memory. It is not the reviewed
// package.
type Sessions struct {
	P           *Provider
	Auth        *signin.Auth
	ClientID    string
	Now         func() time.Time
	HTTPClient  *http.Client
	mu          sync.Mutex
	rows        map[string]*row
	RefreshHits int
}

// NewSessions returns a manager of the provider's logins for the client.
func NewSessions(p *Provider, a *signin.Auth, now func() time.Time) *Sessions {
	return &Sessions{P: p, Auth: a, ClientID: ClientID, Now: now, HTTPClient: http.DefaultClient, rows: map[string]*row{}}
}

type tokenAnswer struct {
	IDToken      string `json:"id_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	Error        string `json:"error"`
}

func (s *Sessions) token(ctx context.Context, form url.Values) (tokenAnswer, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.P.Issuer+"/token", strings.NewReader(form.Encode()))
	if err != nil {
		return tokenAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		return tokenAnswer{}, fmt.Errorf("%w: %w", signin.ErrUnreachable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var a tokenAnswer
	_ = json.NewDecoder(resp.Body).Decode(&a)
	switch {
	case resp.StatusCode >= 500:
		return a, signin.ErrUnreachable
	case resp.StatusCode != http.StatusOK && a.Error == "invalid_grant":
		return a, signin.ErrEnded
	case resp.StatusCode != http.StatusOK:
		return a, signin.ErrUnreachable
	}
	return a, nil
}

// read verifies an answer and builds the session of it.
func (s *Sessions) read(ctx context.Context, a tokenAnswer, nonce string) (signin.Session, error) {
	claims, err := s.Auth.VerifyID(ctx, a.IDToken, nonce)
	if err != nil {
		return signin.Session{}, err
	}
	p, err := s.Auth.MapClaims(claims)
	if err != nil {
		return signin.Session{}, err
	}
	now := s.Now()
	sess := signin.Session{Principal: p, IDToken: a.IDToken, IssuedAt: now}
	if a.ExpiresIn > 0 {
		sess.ExpiresAt = now.Add(time.Duration(a.ExpiresIn) * time.Second)
	}
	return sess, nil
}

// Open implements signin.SessionManager.
func (s *Sessions) Open(ctx context.Context, in signin.OpenInput) (string, signin.Session, error) {
	a, err := s.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {in.Code}, "code_verifier": {in.CodeVerifier},
		"redirect_uri": {in.RedirectURI}, "client_id": {s.ClientID}})
	if errors.Is(err, signin.ErrEnded) {
		return "", signin.Session{}, signin.ErrLoginRefused
	}
	if err != nil {
		return "", signin.Session{}, err
	}
	sess, err := s.read(ctx, a, in.Nonce)
	if err != nil {
		if errors.Is(err, signin.ErrInvalidToken) {
			return "", signin.Session{}, signin.ErrLoginRefused
		}
		return "", signin.Session{}, err
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	handle := base64.RawURLEncoding.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[handle] = &row{refresh: a.RefreshToken, sess: sess, sub: sess.Principal.Subject}
	return handle, sess, nil
}

func (s *Sessions) get(handle string) (*row, error) {
	r, ok := s.rows[handle]
	if !ok || r.ended {
		return nil, signin.ErrEnded
	}
	return r, nil
}

// Peek implements signin.SessionManager.
func (s *Sessions) Peek(_ context.Context, handle string) (signin.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.get(handle)
	if err != nil {
		return signin.Session{}, err
	}
	return r.sess, nil
}

// Refresh implements signin.SessionManager.
func (s *Sessions) Refresh(ctx context.Context, handle string) (signin.Session, error) {
	s.mu.Lock()
	r, err := s.get(handle)
	if err != nil {
		s.mu.Unlock()
		return signin.Session{}, err
	}
	refresh := r.refresh
	s.RefreshHits++
	s.mu.Unlock()

	end := func() (signin.Session, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		r.ended, r.refresh, r.sess.IDToken = true, "", ""
		return signin.Session{}, signin.ErrEnded
	}
	a, err := s.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {s.ClientID}})
	if errors.Is(err, signin.ErrEnded) {
		return end()
	}
	if err != nil {
		return signin.Session{}, err
	}
	sess, err := s.read(ctx, a, "")
	switch {
	case errors.Is(err, signin.ErrUnreachable):
		s.mu.Lock()
		r.refresh = a.RefreshToken // the new refresh token is kept, the identity stays as it was
		s.mu.Unlock()
		return signin.Session{}, err
	case err != nil || sess.Principal.Subject != r.sub: // no ID token, a stranger, or nobody the app can map
		return end()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r.refresh, r.sess = a.RefreshToken, sess
	return sess, nil
}

// End implements signin.SessionManager.
func (s *Sessions) End(_ context.Context, handle string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.P.Issuer + "/logout?client_id=" + url.QueryEscape(s.ClientID)
	if r, ok := s.rows[handle]; ok {
		if r.sess.IDToken != "" {
			u += "&id_token_hint=" + url.QueryEscape(r.sess.IDToken)
		}
		delete(s.rows, handle)
	}
	return u, nil
}

// Rows is how many sessions are kept.
func (s *Sessions) Rows() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rows)
}

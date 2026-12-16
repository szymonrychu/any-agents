// Package signintest holds the doubles of the sign-in tests: an OIDC provider
// that signs bearer tokens (the web login is tested against internal/auth/authtest),
// and a fake agent resolver. They stand in for Keycloak and for kagent, so the
// tests of the wiring can use them too.
package signintest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// ClientID is the client the provider issues ID tokens for.
const ClientID = "console-web"

// User is a person of the provider.
type User struct {
	Sub    string
	Name   string
	Groups []string
}

// Provider is a fake OIDC provider: discovery, keys and signed bearer tokens.
type Provider struct {
	Server *httptest.Server
	// Issuer is the URL of the provider.
	Issuer string
	// Lifetime is the life of an access and an ID token (5 minutes by default).
	Lifetime time.Duration
	// Now is the clock of the issued tokens (time.Now when nil); tests move it to pass lifetimes without waiting.
	Now func() time.Time

	key, foreign *rsa.PrivateKey
	ec           *ecdsa.PrivateKey
	kid          string

	mu    sync.Mutex
	down  bool
	users map[string]*User
}

// NewProvider starts the provider; it stops with the test.
func NewProvider(t testing.TB) *Provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p := &Provider{ec: ec, Lifetime: 5 * time.Minute, key: key, foreign: foreign, kid: "k1", users: map[string]*User{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /keys", p.keys)
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Server.Close)
	p.Issuer = p.Server.URL
	return p
}

// AddUser adds a person and returns it.
func (p *Provider) AddUser(sub, name string, groups ...string) *User {
	p.mu.Lock()
	defer p.mu.Unlock()
	u := &User{Sub: sub, Name: name, Groups: groups}
	p.users[sub] = u
	return u
}

// SetDown makes discovery, keys and tokens answer 503.
func (p *Provider) SetDown(down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = down
}

// Claims returns the claims of an access token of the person for the audience.
func (p *Provider) Claims(sub, aud, azp string) map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.claims(sub, aud, azp)
}

func (p *Provider) claims(sub, aud, azp string) map[string]any {
	now := time.Now()
	if p.Now != nil {
		now = p.Now()
	}
	c := map[string]any{"iss": p.Issuer, "sub": sub, "aud": aud, "azp": azp, "iat": now.Unix(), "exp": now.Add(p.Lifetime).Unix(), "typ": "Bearer"}
	if u := p.users[sub]; u != nil {
		c["name"], c["preferred_username"], c["groups"] = u.Name, u.Name, u.Groups
	}
	return c
}

// Sign signs the claims with the provider's key (RS256).
func (p *Provider) Sign(claims map[string]any) string {
	return p.sign(jwt.SigningMethodRS256, p.key, p.kid, claims)
}

// SignES256 signs with the provider's second key, an EC one (kid ec1).
func (p *Provider) SignES256(claims map[string]any) string {
	return p.sign(jwt.SigningMethodES256, p.ec, "ec1", claims)
}

// SignForeign signs with a key the provider does not publish, under the published kid.
func (p *Provider) SignForeign(claims map[string]any) string {
	return p.sign(jwt.SigningMethodRS256, p.foreign, p.kid, claims)
}

// SignNone returns an unsigned token (alg none).
func (p *Provider) SignNone(claims map[string]any) string {
	return p.sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, p.kid, claims)
}

// SignHS256 signs with a shared secret, the algorithm confusion attack.
func (p *Provider) SignHS256(claims map[string]any) string {
	return p.sign(jwt.SigningMethodHS256, []byte(p.Issuer), p.kid, claims)
}

func (p *Provider) sign(m jwt.SigningMethod, key any, kid string, claims map[string]any) string {
	tok := jwt.NewWithClaims(m, jwt.MapClaims(claims))
	tok.Header["kid"] = kid
	s, err := tok.SignedString(key)
	if err != nil {
		panic(err)
	}
	return s
}

func (p *Provider) isDown(w http.ResponseWriter) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.down {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}
	return p.down
}

func (p *Provider) discovery(w http.ResponseWriter, _ *http.Request) {
	if p.isDown(w) {
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{
		"issuer": p.Issuer, "authorization_endpoint": p.Issuer + "/authorize", "token_endpoint": p.Issuer + "/token",
		"jwks_uri": p.Issuer + "/keys", "end_session_endpoint": p.Issuer + "/logout", "revocation_endpoint": p.Issuer + "/revoke",
	})
}

func (p *Provider) keys(w http.ResponseWriter, _ *http.Request) {
	if p.isDown(w) {
		return
	}
	e := big.NewInt(int64(p.key.E)).Bytes()
	pub, _ := p.ec.PublicKey.Bytes() // 0x04 || X || Y
	half := (len(pub) - 1) / 2
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "alg": "RS256", "use": "sig", "kid": p.kid,
		"n": base64.RawURLEncoding.EncodeToString(p.key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(e),
	}, {
		"kty": "EC", "alg": "ES256", "use": "sig", "kid": "ec1", "crv": "P-256",
		"x": base64.RawURLEncoding.EncodeToString(pub[1 : 1+half]), "y": base64.RawURLEncoding.EncodeToString(pub[1+half:]),
	}}})
}

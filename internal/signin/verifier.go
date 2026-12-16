package signin

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Errors of the token checks.
var (
	// ErrInvalidToken is any token that does not prove an identity: unsigned,
	// wrongly signed, expired, for another issuer or audience.
	ErrInvalidToken = errors.New("signin: invalid token")
	// ErrUnreachable means the issuer could not be asked (network, timeout, 5xx).
	ErrUnreachable = errors.New("signin: the issuer cannot be reached")
)

const (
	// skew is the clock skew allowed on token times (S-24: not a lifetime).
	skew = 30 * time.Second
	// requestTimeout bounds each call to the issuer.
	requestTimeout = 5 * time.Second
	// minRefetch spaces the reads of the key set when a token names a key we do not know.
	minRefetch = 10 * time.Second
	maxBody    = 1 << 20
)

type metadata struct {
	Issuer      string `json:"issuer"`
	AuthURL     string `json:"authorization_endpoint"`
	JWKSURI     string `json:"jwks_uri"`
	EndSessions string `json:"end_session_endpoint"`
}

// verifier checks tokens of one issuer against its published keys.
type verifier struct {
	issuer string
	client *http.Client
	now    func() time.Time

	mu        sync.Mutex
	meta      *metadata
	keys      map[string]crypto.PublicKey
	fetchedAt time.Time
}

func newVerifier(issuer string, client *http.Client, now func() time.Time) *verifier {
	return &verifier{issuer: issuer, client: client, now: now}
}

func (v *verifier) getJSON(ctx context.Context, url string, into any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: %s answered %d", ErrUnreachable, url, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(into); err != nil {
		return fmt.Errorf("%w: %s did not answer JSON", ErrUnreachable, url)
	}
	return nil
}

// discover reads (once) the metadata of the issuer.
func (v *verifier) discover(ctx context.Context) (*metadata, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.meta != nil {
		return v.meta, nil
	}
	var m metadata
	if err := v.getJSON(ctx, v.issuer+"/.well-known/openid-configuration", &m); err != nil {
		return nil, err
	}
	if m.Issuer != v.issuer || m.AuthURL == "" || m.JWKSURI == "" {
		return nil, fmt.Errorf("%w: the metadata does not belong to this issuer", ErrUnreachable)
	}
	v.meta = &m
	return v.meta, nil
}

type jwk struct {
	Kty, Kid, Crv, N, E, X, Y string
}

func b64(s string) []byte {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil
	}
	return b
}

func (k jwk) public() (crypto.PublicKey, bool) {
	switch k.Kty {
	case "RSA":
		n, e := new(big.Int).SetBytes(b64(k.N)), new(big.Int).SetBytes(b64(k.E))
		if n.Sign() == 0 || !e.IsInt64() || e.Int64() < 3 || e.Int64() > 1<<31-1 {
			return nil, false
		}
		return &rsa.PublicKey{N: n, E: int(e.Int64())}, true
	case "EC":
		var c elliptic.Curve
		switch k.Crv {
		case "P-256":
			c = elliptic.P256()
		case "P-384":
			c = elliptic.P384()
		default:
			return nil, false
		}
		x, y := b64(k.X), b64(k.Y)
		size := (c.Params().BitSize + 7) / 8
		if len(x) != size || len(y) != size {
			return nil, false
		}
		pk, err := ecdsa.ParseUncompressedPublicKey(c, append(append([]byte{4}, x...), y...))
		return pk, err == nil
	}
	return nil, false
}

// key returns the public key of kid, reading the key set again when it is unknown.
func (v *verifier) key(ctx context.Context, kid string) (crypto.PublicKey, error) {
	if kid == "" {
		return nil, fmt.Errorf("%w: the token names no key", ErrInvalidToken)
	}
	meta, err := v.discover(ctx)
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	if v.keys != nil && v.now().Sub(v.fetchedAt) < minRefetch {
		return nil, fmt.Errorf("%w: unknown key", ErrInvalidToken)
	}
	var set struct{ Keys []jwk }
	if err := v.getJSON(ctx, meta.JWKSURI, &set); err != nil {
		return nil, err
	}
	keys := map[string]crypto.PublicKey{}
	for _, k := range set.Keys {
		if pk, ok := k.public(); ok && k.Kid != "" {
			keys[k.Kid] = pk
		}
	}
	v.keys, v.fetchedAt = keys, v.now()
	if k, ok := keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("%w: unknown key", ErrInvalidToken)
}

var methods = []string{"RS256", "RS384", "RS512", "PS256", "ES256", "ES384"}

// verify checks signature, issuer and times, and returns the claims.
func (v *verifier) verify(ctx context.Context, raw string) (Claims, error) {
	var mc jwt.MapClaims
	p := jwt.NewParser(jwt.WithValidMethods(methods), jwt.WithIssuer(v.issuer), jwt.WithExpirationRequired(),
		jwt.WithLeeway(skew), jwt.WithTimeFunc(v.now))
	_, err := p.ParseWithClaims(raw, &mc, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return v.key(ctx, kid)
	})
	if err != nil {
		if errors.Is(err, ErrUnreachable) {
			return nil, ErrUnreachable
		}
		return nil, ErrInvalidToken
	}
	c := Claims(mc)
	if c.str("sub") == "" {
		return nil, ErrInvalidToken
	}
	return c, nil
}

// access checks a bearer token: an access token whose audience or authorized party is on the lists.
func (v *verifier) access(ctx context.Context, raw string, audiences, clients []string) (Claims, error) {
	c, err := v.verify(ctx, raw)
	if err != nil {
		return nil, err
	}
	// Keycloak types an access token "Bearer"; ID, Refresh, Logout and Offline tokens are other things.
	if c.str("typ") != "Bearer" {
		return nil, ErrInvalidToken
	}
	ok := slices.Contains(clients, c.str("azp")) && c.str("azp") != ""
	for _, a := range c.strings("aud") {
		ok = ok || slices.Contains(audiences, a)
	}
	if !ok {
		return nil, ErrInvalidToken
	}
	return c, nil
}

// id checks an ID token of the web client, with the nonce of the login attempt
// (empty when there is none, as on a refresh).
func (v *verifier) id(ctx context.Context, raw, clientID, nonce string) (Claims, error) {
	c, err := v.verify(ctx, raw)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(c.strings("aud"), clientID) || (c.str("azp") != "" && c.str("azp") != clientID) {
		return nil, ErrInvalidToken
	}
	if nonce != "" && subtle.ConstantTimeCompare([]byte(c.str("nonce")), []byte(nonce)) != 1 {
		return nil, ErrInvalidToken
	}
	return c, nil
}

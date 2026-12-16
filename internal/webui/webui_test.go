package webui_test

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/szymonrychu/any-agents/internal/webui"
)

func serve(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	h, err := webui.New(fstest.MapFS{
		"index.html":       {Data: []byte(`<meta name="csp-nonce" content="__CSP_NONCE__"><style nonce="__CSP_NONCE__"></style>`)},
		"assets/app-1a.js": {Data: []byte("x")},
		"boot.js":          {Data: []byte("y")},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestUnknownPathsGetIndexWithTheNonceOfTheirPolicy(t *testing.T) {
	a, b := serve(t, "GET", "/agents/some-agent"), serve(t, "GET", "/agents/some-agent")
	if a.Code != 200 || a.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("%d %v", a.Code, a.Header())
	}
	csp := a.Header().Get("Content-Security-Policy")
	nonce := regexp.MustCompile(`style-src 'self' 'nonce-([^']+)'`).FindStringSubmatch(csp)
	if nonce == nil || strings.Contains(a.Body.String(), "__CSP_NONCE__") || strings.Count(a.Body.String(), nonce[1]) != 2 {
		t.Fatalf("nonce not in the page and the policy alike: %q %q", csp, a.Body.String())
	}
	if nonce[1] == regexp.MustCompile(`'nonce-([^']+)'`).FindStringSubmatch(b.Header().Get("Content-Security-Policy"))[1] {
		t.Fatal("two responses share a nonce")
	}
	for _, want := range []string{"script-src 'self'", "object-src 'none'", "frame-ancestors 'none'", "base-uri 'self'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("policy lacks %s: %s", want, csp)
		}
	}
	if a.Header().Get("X-Content-Type-Options") != "nosniff" || a.Header().Get("Referrer-Policy") == "" {
		t.Errorf("security headers missing: %v", a.Header())
	}
}

func TestApiAndTransportPathsAnswerJSON404NeverTheApp(t *testing.T) {
	for _, p := range []string{"/api", "/api/v1/nothing", "/mcp/x", "/auth/callback", "/hooks/github"} {
		rec := serve(t, "GET", p)
		if rec.Code != 404 || rec.Header().Get("Content-Type") != "application/json" || !strings.Contains(rec.Body.String(), `"not_found"`) {
			t.Errorf("%s: %d %q %q", p, rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
	}
	if rec := serve(t, "GET", "/apiary"); rec.Code != 200 {
		t.Errorf("/apiary is a page of the app: %d", rec.Code)
	}
	if rec := serve(t, "GET", "/missing.js"); rec.Code != 404 {
		t.Errorf("a missing file must not be answered with the app: %d", rec.Code)
	}
	if rec := serve(t, "POST", "/anything"); rec.Code != 405 {
		t.Errorf("POST: %d", rec.Code)
	}
}

func TestHashedAssetsAreCachedLongAndOthersRevalidate(t *testing.T) {
	if cc := serve(t, "GET", "/assets/app-1a.js").Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Errorf("asset: %q", cc)
	}
	if cc := serve(t, "GET", "/boot.js").Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("boot.js: %q", cc)
	}
}

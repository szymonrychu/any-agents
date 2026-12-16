package repourl

import "testing"

func TestCanonical(t *testing.T) {
	for raw, want := range map[string]string{
		"https://Example.com/Owner/app.git":    "https://example.com/Owner/app",
		"https://example.com:8443/g/sub/app":   "https://example.com:8443/g/sub/app",
		"https://Example.com:443/a/b":          "https://example.com/a/b",
		"https://user:pw@example.com/a/b":      "",
		"http://example.com/a/b":               "",
		"https://example.com/a/../b":           "",
		"https://example.com/a//b":             "",
		"https://example.com/a/b/":             "",
		"https://example.com/a/b?x=1":          "",
		"https://example.com/a%2fb":            "",
		"https://example.com/-o/b":             "https://example.com/-o/b",
		"https://example.com/.git":             "",
		"https://example.com/a/.hidden":        "",
		"https://exa mple.com/a/b":             "",
		"https://example.com/a/b#f":            "",
		"file:///etc/passwd":                   "",
		"https://example.com/a/b\nx: y":        "",
		"https://--upload-pack=x.example.com/": "",
	} {
		got, _, err := Canonical(raw)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("Canonical(%q) = %q, %v", raw, got, err)
		}
	}
}

// The forges do not look at the case of a path, so neither does the comparison.
func TestKey(t *testing.T) {
	for _, raw := range []string{"https://example.com/Owner/App.git", "https://EXAMPLE.com:443/owner/app"} {
		if got := Key(raw); got != "https://example.com/owner/app" {
			t.Errorf("Key(%q) = %q", raw, got)
		}
	}
	if got := Key("http://example.com/a"); got != "" {
		t.Errorf("the key of what is no repository: %q", got)
	}
}

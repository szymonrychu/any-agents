package gitgate

import "testing"

func TestMatches(t *testing.T) {
	for _, c := range []struct {
		pattern, name string
		want          bool
	}{
		{"refs/heads/*", "refs/heads/a/b", true},
		{"refs/heads/*", "refs/tags/a", false},
		{"refs/heads/a", "refs/heads/a", true},
		{"refs/heads/a", "refs/heads/ab", false},
		{"refs/heads/a", "xrefs/heads/a", false},
		{"refs/*/a*c", "refs/heads/abcabc", true},
		{"refs/*/a*c", "refs/heads/abcab", false},
		{"a*a", "a", false},
		{"*", "", true},
		{"**x", "x", true},
		{"refs/pull/*/head", "refs/pull/7/merge", false},
	} {
		if got := matches(c.pattern, c.name); got != c.want {
			t.Errorf("matches(%q, %q) = %v", c.pattern, c.name, got)
		}
	}
}

func TestCanonicalURL(t *testing.T) {
	for raw, want := range map[string]string{
		"https://Example.com/Owner/app.git":    "https://example.com/Owner/app",
		"https://example.com:8443/g/sub/app":   "https://example.com:8443/g/sub/app",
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
		got, _, err := canonicalURL(raw)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("canonicalURL(%q) = %q, %v", raw, got, err)
		}
	}
}

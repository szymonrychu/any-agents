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

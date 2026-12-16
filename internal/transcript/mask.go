package transcript

import "regexp"

// maskRule replaces what its pattern matches. keep is the number of the group that stays (the
// name of the header or variable in front of a value), 0 when the whole match goes.
type maskRule struct {
	re    *regexp.Regexp
	label string
	keep  bool
}

// The formats are those of GitHub, GitLab, AWS, Anthropic, OpenAI and Slack tokens, JWTs, private
// key blocks and Authorization headers. Order matters where one format contains another: an
// Authorization header goes first so that its scheme word goes with its credentials, and the
// Anthropic key goes before the OpenAI pattern that would also match it.
var maskRules = []maskRule{
	{regexp.MustCompile(`(?i)((?:proxy-)?authorization\\?["']?\s*[:=]\s*\\?["']?)(?:(?:bearer|basic|token|digest|negotiate)\s+)?[^\s"',;\\]+`), "authorization", true},
	{regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----[\s\S]*?(?:-----END (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----|\z)`), "private-key", false},
	{regexp.MustCompile(`github_pat_[A-Za-z0-9_]{22,255}`), "github", false},
	{regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,255}`), "github", false},
	{regexp.MustCompile(`gl(?:pat|dt|ptt|rt|rtr|cbt|imt|agent|oas|ffct|ft|soat)-[A-Za-z0-9_-]{20,}`), "gitlab", false},
	{regexp.MustCompile(`\b(?:AKIA|ASIA|AGPA|AIDA|AROA|AIPA|ANPA|ANVA)[A-Z0-9]{16}\b`), "aws", false},
	{regexp.MustCompile(`(?i)((?:aws_)?secret_access_key["']?\s*[:=]\s*\\?["']?)[A-Za-z0-9/+=]{40}`), "aws", true},
	{regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{20,}`), "anthropic", false},
	{regexp.MustCompile(`\bsk-(?:proj-|svcacct-|admin-)?[A-Za-z0-9_-]{32,}`), "openai", false},
	{regexp.MustCompile(`https://hooks\.slack\.com/services/[A-Za-z0-9/]{20,}`), "slack", false},
	{regexp.MustCompile(`xox[abprs]-[A-Za-z0-9-]{10,}`), "slack", false},
	{regexp.MustCompile(`xapp-[0-9]+-[A-Za-z0-9-]{10,}`), "slack", false},
	{regexp.MustCompile(`eyJ[A-Za-z0-9_-]{5,}\.eyJ[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]*`), "jwt", false},
}

// Mask replaces the secrets of the known formats in s with [REDACTED:<kind>]. Everything else is
// left as it is, and masking twice gives what masking once gives.
func Mask(s string) string {
	for _, r := range maskRules {
		label := "[REDACTED:" + r.label + "]"
		if r.keep {
			s = r.re.ReplaceAllString(s, "${1}"+label)
		} else {
			s = r.re.ReplaceAllString(s, label)
		}
	}
	return s
}

// tokenTail is the run of characters at the end of s that a secret is made of. While a text can
// still grow, that run may be the beginning of a secret that is not whole yet, so it is not shown.
func tokenTail(s string) string {
	i := len(s)
	for i > 0 && isTokenByte(s[i-1]) {
		i--
	}
	return s[i:]
}

func isTokenByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '_', '-', '.', '=', '+', '/', ':':
		return true
	}
	return false
}

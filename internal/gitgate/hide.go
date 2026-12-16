package gitgate

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

// What is hidden here is hidden from the person who decides, so these rules are
// narrower than those of transcript.Mask: only a run of token characters is ever
// replaced, everything around it is shown as it is, and the marker says how many
// characters it stands for. A blank, a quote or any character that a shell or a
// program gives a meaning can never disappear.

const token = `[A-Za-z0-9+/=_.-]`

var (
	keyBegin = regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)
	keyEnd   = regexp.MustCompile(`-----END (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)
	// keyLine is a line of a key: base64 alone, maybe in quotes or in a comment.
	// A shorter run can be a command; the few last bytes of a key say nothing.
	keyLine = regexp.MustCompile("^[\\s\"'`#*]*([A-Za-z0-9+/=]{16,})(?:\\\\+[rn])*[\\s\"'`,+\\\\]*$")
	// keyInline is what follows the marker in a key that is written on one line.
	keyInline = regexp.MustCompile(`^(?:\\+[rn])+([A-Za-z0-9+/=]{16,})`)

	tokenRun = regexp.MustCompile(token + `{16,}`)
	// authPrefix is shown: the rule about authorization is one of those below.
	authPrefix = regexp.MustCompile(`(?i)^.*authorization=`)
	maskLabel  = regexp.MustCompile(`\[REDACTED:([a-z-]+)\]`)

	// Secrets that are known by what stands before them; the group is the secret.
	afterName = []struct {
		label string
		re    *regexp.Regexp
	}{
		{"authorization", regexp.MustCompile(`(?i)authorization\\?["']?\s*[:=]\s*\\?["']?(?:(?:bearer|basic|token|digest|negotiate)\s+)?(` + token + `{8,})`)},
		{"aws", regexp.MustCompile(`(?i)secret_access_key["']?\s*[:=]\s*\\?["']?([A-Za-z0-9/+=]{40})`)},
		{"slack", regexp.MustCompile(`https://hooks\.slack\.com/services/([A-Za-z0-9/]{20,})`)},
	}
)

// span is a part of a line that is not shown.
type span struct {
	start, end int
	label      string
}

// masker hides secrets line by line, so that line numbers stay.
type masker struct {
	// inKey is set between the markers of a private key.
	inKey bool
	// maybe is set at the start of a hunk: it can begin in the middle of a key.
	maybe bool
}

// line returns a line as it is shown and what is hidden in it.
func (m *masker) line(s string) (string, []span) {
	hidden := m.spans(s)
	if len(hidden) == 0 {
		return s, nil
	}
	var b strings.Builder
	at := 0
	for _, h := range hidden {
		b.WriteString(s[at:h.start] + "[REDACTED:" + h.label + ":" + strconv.Itoa(h.end-h.start) + "]")
		at = h.end
	}
	return b.String() + s[at:], hidden
}

func (m *masker) spans(s string) []span {
	if m.inKey || m.maybe {
		if f := keyLine.FindStringSubmatchIndex(s); f != nil && (m.inKey || looksLikeKey(s[f[2]:f[3]])) {
			return []span{{f[2], f[3], "private-key"}}
		}
		m.maybe = false
		if strings.TrimSpace(s) != "" && !strings.Contains(s, ": ") { // the headers of a key have a colon
			m.inKey = false
		}
	}
	if transcript.Mask(s) == s { // its rules are wider
		return nil
	}
	var out []span
	if loc := keyBegin.FindStringIndex(s); loc != nil {
		m.inKey = !keyEnd.MatchString(s[loc[1]:])
		at := loc[1]
		for f := keyInline.FindStringSubmatchIndex(s[at:]); f != nil; f = keyInline.FindStringSubmatchIndex(s[at:]) {
			out = append(out, span{at + f[2], at + f[3], "private-key"})
			at += f[3]
		}
	}
	for _, r := range afterName {
		for _, f := range r.re.FindAllStringSubmatchIndex(s, -1) {
			if f[3] < len(s) && s[f[3]] == '(' { // the name of a function
				continue
			}
			out = addSpan(out, span{f[2], f[3], r.label})
		}
	}
	for _, run := range tokenRun.FindAllStringIndex(s, -1) {
		start, end := run[0], run[1]
		if p := authPrefix.FindStringIndex(s[start:end]); p != nil {
			start += p[1]
		}
		masked := transcript.Mask(s[start:end])
		marks := maskLabel.FindAllStringSubmatchIndex(masked, -1)
		if len(marks) == 0 {
			continue
		}
		first, last := marks[0], marks[len(marks)-1]
		out = addSpan(out, span{start + first[0], end - (len(masked) - last[1]), masked[first[2]:first[3]]})
	}
	slices.SortFunc(out, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	return out
}

// addSpan adds a span; one that touches others becomes one with them.
func addSpan(all []span, s span) []span {
	rest := all[:0]
	for _, o := range all {
		if o.end <= s.start || s.end <= o.start {
			rest = append(rest, o)
			continue
		}
		s = span{min(s.start, o.start), max(s.end, o.end), o.label}
	}
	return append(rest, s)
}

// looksLikeKey tells a line of a key from a hash when the marker is not in sight.
func looksLikeKey(s string) bool {
	return len(s) >= 64 && strings.ContainsAny(s, "ghijklmnopqrstuvwxyz") && strings.ContainsAny(s, "GHIJKLMNOPQRSTUVWXYZ")
}

// hiddenLine is a part of a text that is not shown.
type hiddenLine struct {
	line  int
	text  string // the whole line
	label string
	chars int
}

// hiddenLines lists what maskText hides.
func hiddenLines(text string) []hiddenLine {
	var out []hiddenLine
	var m masker
	n := 0
	for l := range strings.Lines(text) {
		n++
		l = strings.TrimRight(l, "\r\n")
		for _, s := range m.spans(l) {
			out = append(out, hiddenLine{n, l, s.label, s.end - s.start})
		}
	}
	return out
}

// maskText masks a whole text.
func maskText(text string) string {
	var m masker
	lines := strings.SplitAfter(text, "\n")
	for i, l := range lines {
		body := strings.TrimSuffix(l, "\n")
		shown, _ := m.line(body)
		lines[i] = shown + l[len(body):]
	}
	return strings.Join(lines, "")
}

// sides masks the two sides of a diff, each as the text it is.
type sides struct{ before, after masker }

// atTop is the header of a hunk that starts at the first line of both sides.
var atTop = regexp.MustCompile(`^@@+ -[01][ ,].*\+[01][ ,]`)

func startHunk(header string) *sides {
	m := masker{maybe: !atTop.MatchString(header)}
	return &sides{m, m}
}

func (d *sides) line(kind contract.LineKind, s string) string {
	switch kind {
	case contract.LineDel:
		shown, _ := d.before.line(s)
		return shown
	case contract.LineAdd:
		shown, _ := d.after.line(s)
		return shown
	}
	before, hidden := d.before.line(s)
	after, _ := d.after.line(s)
	if len(hidden) > 0 { // part of a key on one of the sides
		return before
	}
	return after
}

// maskHunks masks the lines of the hunks of a file.
func maskHunks(hunks []contract.Hunk) []contract.Hunk {
	for _, h := range hunks {
		d := startHunk(h.Header)
		for i, l := range h.Lines {
			h.Lines[i].Text = d.line(l.Kind, l.Text)
		}
	}
	return hunks
}

// maskPatch masks what git prints as a patch. The marks in front of the lines,
// one for each parent, are not part of them.
func maskPatch(patch string) string {
	var text masker // of what stands between the hunks
	var hunk *sides
	marks := 0
	lines := strings.SplitAfter(patch, "\n")
	for i, l := range lines {
		body := strings.TrimSuffix(l, "\n")
		eol := l[len(body):]
		if at := strings.TrimLeft(body, "@"); strings.HasPrefix(at, " -") && len(body)-len(at) >= 2 {
			hunk, marks, text = startHunk(body), len(body)-len(at)-1, masker{}
		} else if hunk != nil && strings.TrimLeft(body[:min(marks, len(body))], " +-") == "" {
			n := min(marks, len(body))
			kind := contract.LineContext
			switch {
			case strings.Contains(body[:n], "-"):
				kind = contract.LineDel
			case strings.Contains(body[:n], "+"):
				kind = contract.LineAdd
			}
			lines[i] = body[:n] + hunk.line(kind, body[n:]) + eol
			continue
		} else if !strings.HasPrefix(body, `\`) { // "\ No newline at end of file" ends nothing
			hunk = nil
		}
		shown, _ := text.line(body)
		lines[i] = shown + eol
	}
	return strings.Join(lines, "")
}

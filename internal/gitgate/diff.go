package gitgate

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

var hunkRE = regexp.MustCompile(`^@@ -([0-9]+)(?:,([0-9]+))? \+([0-9]+)(?:,([0-9]+))? @@`)

// parseHunks reads the hunks of one file out of a patch. The patch may hold more
// files (a path can also be a directory), so the file is found by its object ids.
func parseHunks(patch string, e entry) []contract.Hunk {
	hunks := []contract.Hunk{}
	index := "index " + e.oldSHA + ".." + e.newSHA
	wanted := false
	lines := strings.Split(patch, "\n")
	for i := 0; i < len(lines); i++ {
		m := hunkRE.FindStringSubmatch(lines[i])
		if m == nil {
			if strings.HasPrefix(lines[i], "diff --git ") {
				wanted = false
			} else if strings.HasPrefix(lines[i], index) {
				wanted = true
			}
			continue
		}
		h := contract.Hunk{Header: lines[i], OldStart: number(m[1], 0), OldLines: number(m[2], 1), NewStart: number(m[3], 0), NewLines: number(m[4], 1)}
		oldLine, newLine := h.OldStart, h.NewStart
		oldLeft, newLeft := h.OldLines, h.NewLines
		// The counts of the header say where the hunk ends, whatever its lines look like.
		for (oldLeft > 0 || newLeft > 0) && i+1 < len(lines) {
			i++
			mark, text := byte(' '), ""
			if lines[i] != "" {
				mark, text = lines[i][0], lines[i][1:]
			}
			l := contract.HunkLine{Text: validText(text)}
			switch mark {
			case '+':
				l.Kind, l.NewLine = contract.LineAdd, newLine
				newLine, newLeft = newLine+1, newLeft-1
			case '-':
				l.Kind, l.OldLine = contract.LineDel, oldLine
				oldLine, oldLeft = oldLine+1, oldLeft-1
			case '\\': // "\ No newline at end of file"
				continue
			default:
				l.Kind, l.OldLine, l.NewLine = contract.LineContext, oldLine, newLine
				oldLine, newLine, oldLeft, newLeft = oldLine+1, newLine+1, oldLeft-1, newLeft-1
			}
			h.Lines = append(h.Lines, l)
		}
		if wanted {
			hunks = append(hunks, h)
		}
	}
	return hunks
}

func number(s string, absent int) int {
	if s == "" {
		return absent
	}
	n := 0
	_, _ = fmt.Sscanf(s, "%d", &n)
	return n
}

// masker hides secrets line by line, so that line numbers stay. It hides as
// little as it can: what is hidden here is hidden from the person who decides,
// and findings warns about every line it changes.
type masker struct{ inKey bool }

var (
	keyBegin = regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)
	keyEnd   = regexp.MustCompile(`-----END (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)
	// keyBody is a line of a key: one long run of base64, maybe quoted or commented.
	keyBody = regexp.MustCompile(`^[\s"'#/+*-]*[A-Za-z0-9+/=]{16,}(?:\\n)?[\s"',;+\\]*$`)
	code    = regexp.MustCompile("[$(){}<>|&`;]")
)

const (
	hiddenKey           = "[REDACTED:private-key]"
	hiddenAuthorization = "[REDACTED:authorization]"
)

func (m *masker) line(s string) string {
	if m.inKey {
		if keyBody.MatchString(s) {
			return hiddenKey
		}
		if keyEnd.MatchString(s) || strings.TrimSpace(s) != "" && !strings.Contains(s, ": ") { // the headers of a key have a colon
			m.inKey = false
		}
	}
	if keyBegin.MatchString(s) && !keyEnd.MatchString(s) {
		m.inKey = true
		if loc := keyBegin.FindStringIndex(s); strings.Trim(s[loc[1]:], " \t\r\"'\\n+,") == "" {
			return s // only the marker: nothing to hide in it
		}
	}
	masked := transcript.Mask(s)
	// "authorization = run(x)" is code and not a credential: it has to be seen.
	if i := strings.Index(masked, hiddenAuthorization); i >= 0 && i <= len(s) {
		if tail := masked[i+len(hiddenAuthorization):]; strings.HasSuffix(s[i:], tail) && code.MatchString(strings.TrimSuffix(s[i:], tail)) {
			return s
		}
	}
	return masked
}

// maskText masks a whole text.
func maskText(text string) string {
	var m masker
	lines := strings.SplitAfter(text, "\n")
	for i, l := range lines {
		body := strings.TrimSuffix(l, "\n")
		lines[i] = m.line(body) + l[len(body):]
	}
	return strings.Join(lines, "")
}

// maskHunks masks each side of each hunk as the text it is.
func maskHunks(hunks []contract.Hunk) []contract.Hunk {
	for _, h := range hunks {
		var before, after masker
		for i, l := range h.Lines {
			switch l.Kind {
			case contract.LineDel:
				h.Lines[i].Text = before.line(l.Text)
			case contract.LineAdd:
				h.Lines[i].Text = after.line(l.Text)
			default:
				before.line(l.Text)
				h.Lines[i].Text = after.line(l.Text)
			}
		}
	}
	return hunks
}

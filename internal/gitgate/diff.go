package gitgate

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/szymonrychu/any-agents/internal/contract"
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

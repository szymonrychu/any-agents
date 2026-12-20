package rooms

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
)

const maxName = 64

var notAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// Name is the name of the seq-th room of a parent: spawn-<parent id>-<seq>, lowercased, and with the
// id replaced by the first 16 hex digits of its sha256 when the name would pass 64 characters.
func Name(parent string, seq int) string {
	suffix := "-" + strconv.Itoa(seq)
	if name := "spawn-" + notAlnum.ReplaceAllString(strings.ToLower(parent), "-") + suffix; len(name) <= maxName {
		return name
	}
	sum := sha256.Sum256([]byte(parent))
	return "spawn-" + hex.EncodeToString(sum[:8]) + suffix
}

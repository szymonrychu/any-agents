package gitgate

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
)

// maxCommandBytes bounds the list of refs in front of a pushed pack.
const maxCommandBytes = 256 << 10

// refUpdate is one ref of a push, as the client asks for it.
type refUpdate struct {
	Old string `json:"old"`
	New string `json:"new"`
	Ref string `json:"ref"`
}

// verdict is the answer to one ref.
type verdict struct {
	Ref    string `json:"ref"`
	OK     bool   `json:"ok"`
	Reason string `json:"reason"`
	// Note is shown to the agent as a line "remote: ...".
	Note string `json:"note,omitempty"`
	// kept is the change that keeps the pushed objects, 0 when nothing does.
	kept int64
}

func refused(ref, format string, args ...any) verdict {
	return verdict{Ref: ref, Reason: fmt.Sprintf(format, args...)}
}

func pkt(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }

// readPkt reads one pkt-line; flush is true for "0000".
func readPkt(r io.Reader) (line string, flush bool, err error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return "", false, err
	}
	n, err := strconv.ParseUint(string(head[:]), 16, 16)
	if err != nil || n == 1 || n == 2 || n == 3 || n == 4 {
		return "", false, errors.New("bad pkt-line")
	}
	if n == 0 {
		return "", true, nil
	}
	b := make([]byte, n-4)
	_, err = io.ReadFull(r, b)
	return string(b), false, err
}

// pushHead is what a push says before its pack.
type pushHead struct {
	raw     []byte // as it was read, to hand it on
	updates []refUpdate
	caps    []string
	objects uint32 // objects in the pack, 0 without one
}

// readPushHead reads the commands of a push and looks at the header of the pack.
func readPushHead(r *bufio.Reader) (*pushHead, error) {
	var h pushHead
	var raw strings.Builder
	in := io.TeeReader(io.LimitReader(r, maxCommandBytes), &raw)
	for {
		line, flush, err := readPkt(in)
		if err != nil {
			return nil, fmt.Errorf("the list of refs of the push cannot be read: %w", err)
		}
		if flush {
			break
		}
		line, caps, hasCaps := strings.Cut(strings.TrimSuffix(line, "\n"), "\x00")
		if hasCaps {
			h.caps = strings.Fields(caps)
		}
		if strings.HasPrefix(line, "shallow ") {
			continue
		}
		f := strings.SplitN(line, " ", 3)
		if len(f) != 3 || !isSHA(f[0]) || !isSHA(f[1]) || strings.ContainsFunc(f[2], unicode.IsControl) {
			return nil, errors.New("the list of refs of the push cannot be read")
		}
		h.updates = append(h.updates, refUpdate{Old: f[0], New: f[1], Ref: f[2]})
	}
	h.raw = []byte(raw.String())
	if len(h.updates) > 0 {
		if b, err := r.Peek(12); err == nil && string(b[:4]) == "PACK" {
			h.objects = binary.BigEndian.Uint32(b[8:])
		}
	}
	return &h, nil
}

func (h *pushHead) has(capability string) bool {
	for _, c := range h.caps {
		if c == capability {
			return true
		}
	}
	return false
}

// writeReport answers a push that git did not get to see, in the form the
// client asked for, so that git shows the reason at each ref.
func (h *pushHead) writeReport(w io.Writer, verdicts []verdict) error {
	if !h.has("report-status") && !h.has("report-status-v2") {
		return nil
	}
	var b strings.Builder
	b.WriteString(pkt("unpack ok\n"))
	for _, v := range verdicts {
		b.WriteString(pkt("ng " + v.Ref + " " + v.Reason + "\n"))
	}
	b.WriteString("0000")
	out := b.String()
	if h.has("side-band-64k") {
		const chunk = 65000
		var bands strings.Builder
		for rest := out; rest != ""; {
			n := min(len(rest), chunk)
			bands.WriteString(pkt("\x01" + rest[:n]))
			rest = rest[n:]
		}
		out = bands.String() + "0000"
	}
	_, err := io.WriteString(w, out)
	return err
}

func isSHA(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, c := range []byte(s) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

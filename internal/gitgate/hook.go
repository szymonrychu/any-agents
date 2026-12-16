package gitgate

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/szymonrychu/any-agents/internal/brand"
)

const (
	hookName  = "proc-receive"
	socketEnv = brand.EnvPrefix + "GATE_SOCKET"
)

// HookMain is the proc-receive hook when git runs this binary as one, and then
// does not return. Otherwise it does nothing. Call it first in main.
func HookMain() {
	if filepath.Base(os.Args[0]) != hookName {
		return
	}
	if err := runHook(os.Stdin, os.Stdout, os.Stderr, os.Getenv(socketEnv)); err != nil {
		fmt.Fprintln(os.Stderr, "the gate did not answer, try again later")
		os.Exit(1)
	}
	os.Exit(0)
}

// installHook makes this binary the only hook there is.
func (g *Gate) installHook() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	p := filepath.Join(g.hooks, hookName)
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Symlink(self, p)
}

// runHook speaks the protocol of proc-receive (githooks(5)) with git and asks
// the gate, at the socket, what to answer. It decides nothing itself.
func runHook(stdin io.Reader, stdout, stderr io.Writer, socket string) error {
	in := bufio.NewReader(stdin)
	if _, err := readSection(in); err != nil { // version and capabilities: none are needed
		return err
	}
	if _, err := io.WriteString(stdout, pkt("version=1\n")+"0000"); err != nil {
		return err
	}
	lines, err := readSection(in)
	if err != nil {
		return err
	}
	updates := make([]refUpdate, 0, len(lines))
	for _, l := range lines {
		f := strings.SplitN(strings.TrimSuffix(l, "\n"), " ", 3)
		if len(f) != 3 {
			return errors.New("bad command")
		}
		updates = append(updates, refUpdate{Old: f[0], New: f[1], Ref: f[2]})
	}
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if err := json.NewEncoder(conn).Encode(updates); err != nil {
		return err
	}
	var verdicts []verdict
	if err := json.NewDecoder(conn).Decode(&verdicts); err != nil {
		return err
	}
	var out strings.Builder
	for _, v := range verdicts {
		if v.Note != "" {
			_, _ = fmt.Fprintln(stderr, v.Note)
		}
		if v.OK {
			out.WriteString(pkt("ok " + v.Ref + "\n"))
		} else {
			out.WriteString(pkt("ng " + v.Ref + " " + v.Reason + "\n"))
		}
	}
	_, err = io.WriteString(stdout, out.String()+"0000")
	return err
}

// readSection reads the pkt-lines up to a flush.
func readSection(r io.Reader) ([]string, error) {
	var lines []string
	for {
		line, flush, err := readPkt(r)
		if err != nil || flush {
			return lines, err
		}
		lines = append(lines, line)
	}
}

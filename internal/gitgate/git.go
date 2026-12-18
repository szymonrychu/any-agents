package gitgate

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/szymonrychu/any-agents/internal/transcript"
)

const (
	zeroSHA = "0000000000000000000000000000000000000000"
	// emptyTree is the tree without any entry; git knows it without storing it.
	emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

	maxStderr    = 64 << 10
	maxOutput    = 128 << 20
	maxErrorText = 500
)

// gitEnv is the whole environment of git: nothing of the process, the user or
// the system gets through, and no attributes of a repository can hide a diff.
func gitEnv(home, caFile string) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "LC_ALL=C", "TZ=UTC",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_ATTR_NOSYSTEM=1", "GIT_ATTR_SOURCE=" + emptyTree,
		"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https", "GIT_PROTOCOL_FROM_USER=0",
		"GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1", "GIT_LITERAL_PATHSPECS=1",
	}
	if caFile != "" {
		env = append(env, "GIT_SSL_CAINFO="+caFile)
	}
	return env
}

// baseConfig applies to every git that runs here.
var baseConfig = [][2]string{
	{"protocol.allow", "never"},
	{"protocol.https.allow", "always"},
	{"credential.helper", ""},
	{"core.hooksPath", os.DevNull},
	{"core.attributesFile", os.DevNull},
	{"core.fsmonitor", "false"},
	{"core.bigFileThreshold", "16m"}, // larger files are never read into memory to compare them
	{"transfer.fsckObjects", "true"},
	{"http.followRedirects", "false"},
	{"http.lowSpeedLimit", "1000"},
	{"http.lowSpeedTime", "60"},
	{"gc.auto", "0"},
	{"maintenance.auto", "false"},
}

// credential is a token for one forge URL. It reaches git in the environment only.
type credential struct{ url, user, token string }

func (c *credential) basic() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(c.user+":"+c.token))
}

func (c *credential) header() string { return "Authorization: " + c.basic() }

// command is one run of git.
type command struct {
	dir    string
	args   []string
	config [][2]string
	env    []string
	cred   *credential
	stdin  io.Reader
	stdout io.Writer
}

// gitError is a git that failed. Its text is safe to show.
type gitError struct {
	args   string
	stderr string
	code   int // exit code, -1 when git was killed
}

func (e *gitError) Error() string {
	return "git " + e.args + ": exit code " + strconv.Itoa(e.code) + ": " + e.stderr
}

// git runs one command. When ctx ends, git and everything it started is ended:
// asked first, because a git that is killed leaves its lock files behind.
func (g *Gate) git(ctx context.Context, c command) error {
	cmd := exec.CommandContext(ctx, g.o.Git, c.args...)
	cmd.Dir = c.dir
	config := append(append([][2]string(nil), baseConfig...), c.config...)
	if c.cred != nil {
		config = append(config, [2]string{"http." + c.cred.url + ".extraHeader", c.cred.header()})
	}
	cmd.Env = append(append([]string(nil), g.env...), c.env...)
	if c.dir != "" {
		cmd.Env = append(cmd.Env, "GIT_DIR="+c.dir)
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT="+strconv.Itoa(len(config)))
	for i, kv := range config {
		n := strconv.Itoa(i)
		cmd.Env = append(cmd.Env, "GIT_CONFIG_KEY_"+n+"="+kv[0], "GIT_CONFIG_VALUE_"+n+"="+kv[1])
	}
	stderr := &cutWriter{left: maxStderr}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.stdin, c.stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	if ctx.Err() != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // what did not listen
	}
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	code := -1
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		code = exit.ExitCode()
	}
	text := stderr.String()
	if text == "" {
		text = err.Error()
	}
	return &gitError{args: c.args[0], stderr: cleanText(text, c.cred, maxErrorText), code: code}
}

// output runs git in dir and returns what it prints.
func (g *Gate) output(ctx context.Context, dir string, args ...string) (string, error) {
	return g.outputWith(ctx, command{dir: dir, args: args})
}

func (g *Gate) outputWith(ctx context.Context, c command) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	tooLong := false
	out := &cutWriter{left: maxOutput, full: func() { tooLong = true; cancel() }}
	c.stdout = out
	err := g.git(ctx, c)
	if tooLong {
		err = errors.New("git " + c.args[0] + ": the output is too long")
	}
	return strings.TrimSuffix(out.String(), "\n"), err
}

// yes runs a git that answers with its exit code: 0 is yes, 1 is no.
func (g *Gate) yes(ctx context.Context, dir string, args ...string) (bool, error) {
	err := g.git(ctx, command{dir: dir, args: args})
	if e, ok := errors.AsType[*gitError](err); ok && e.code == 1 {
		return false, nil
	}
	return err == nil, err
}

var versionRE = regexp.MustCompile(`^git version ([0-9]+)\.([0-9]+)`)

// CheckGit fails when a git binary is not good enough for the gate: 2.45 or
// newer, with the helper for https.
func CheckGit(ctx context.Context, git string) error {
	out, err := exec.CommandContext(ctx, git, "version").Output()
	if err != nil {
		return fmt.Errorf("gitgate: %s version: %w", git, err)
	}
	m := versionRE.FindStringSubmatch(string(out))
	if m == nil || number(m[1], 0) < 2 || number(m[1], 0) == 2 && number(m[2], 0) < 45 {
		return fmt.Errorf("gitgate: git 2.45 or newer is needed, this is %.60q", out)
	}
	// Without arguments the helper says how to use it, and git that it has none.
	if out, _ := exec.CommandContext(ctx, git, "remote-https").CombinedOutput(); !strings.Contains(string(out), "usage: git remote-curl") {
		return fmt.Errorf("gitgate: git-remote-https does not work: %.200q", out)
	}
	return nil
}

var linkRE = regexp.MustCompile(`https?://[^\s'"<>]+`)

// cleanText makes a text of git or a forge safe to store and show: without the
// token, without any other known secret, valid, and short.
func cleanText(s string, c *credential, limit int) string {
	if c != nil {
		s = strings.ReplaceAll(s, c.token, "[REDACTED]")
		s = strings.ReplaceAll(s, strings.TrimPrefix(c.header(), "Authorization: Basic "), "[REDACTED]")
	}
	s = linkRE.ReplaceAllString(s, "[link]")
	s = transcript.Mask(validText(strings.TrimSpace(s)))
	return cut(s, limit)
}

// validText is s as Postgres and JSON can hold it.
func validText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\ufffd"), "\x00", "\ufffd")
}

// cut shortens s to at most n bytes at a character boundary.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// cutWriter keeps the first bytes and drops the rest. full, when set, is called
// once something was dropped.
type cutWriter struct {
	bytes.Buffer
	left int
	full func()
}

func (w *cutWriter) Write(p []byte) (int, error) {
	n := len(p)
	if n > w.left {
		p = p[:w.left]
		if w.full != nil {
			w.full()
		}
	}
	w.left -= len(p)
	w.Buffer.Write(p)
	return n, nil
}

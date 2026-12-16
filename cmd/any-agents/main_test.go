package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The push gate links its git hook to this binary: under that name it must be
// the hook and not the command line. Without a gate to ask it refuses the push.
func TestTheBinaryIsTheHookOfThePushGate(t *testing.T) {
	hook := filepath.Join(t.TempDir(), "proc-receive")
	if out, err := exec.Command("go", "build", "-o", hook, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	cmd := exec.Command(hook)
	cmd.Stdin = strings.NewReader("000eversion=1\n00000000")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "version=1") || !strings.Contains(string(out), "the gate did not answer") {
		t.Fatalf("%v\n%s", err, out)
	}
}

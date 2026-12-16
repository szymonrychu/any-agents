package scripts_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The repository will probably be public: no private address or host name may
// be in a tracked file. Tests use the documentation ranges of RFC 5737
// (192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24) and example domains.
var private = map[string]*regexp.Regexp{
	"an RFC 1918 address": regexp.MustCompile(`(^|[^0-9.])(10\.[0-9]+\.[0-9]+\.[0-9]+|172\.(1[6-9]|2[0-9]|3[01])\.[0-9]+\.[0-9]+|192\.168\.[0-9]+\.[0-9]+)([^0-9]|$)`),
	"a .lan host":         regexp.MustCompile(`(?i)[a-z0-9-]+\.lan([^a-z0-9]|$)`),
}

func TestNoTrackedFileHoldsAPrivateIdentifier(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	checked := 0
	for _, rel := range strings.Split(string(out), "\x00") {
		if rel == "" || strings.HasSuffix(rel, ".sum") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil || bytes.IndexByte(b, 0) >= 0 {
			continue // deleted, or binary
		}
		checked++
		for i, line := range strings.Split(string(b), "\n") {
			for what, re := range private {
				if re.MatchString(line) {
					t.Errorf("%s:%d holds %s", rel, i+1, what)
				}
			}
		}
	}
	if checked < 50 {
		t.Fatalf("only %d files were checked", checked)
	}
}

func TestThePrivateIdentifierPatternsMatch(t *testing.T) {
	for what, samples := range map[string][]string{
		"an RFC 1918 address": {"host 10." + "1.2.3 up", "172." + "16.0.1", "x=172." + "31.255.254:80", "192." + "168.1.1"},
		"a .lan host":         {"ssh box" + ".lan", "http://nas" + ".lan:8080"},
	} {
		for _, s := range samples {
			if !private[what].MatchString(s) {
				t.Errorf("%q should match %s", s, what)
			}
		}
	}
	for _, s := range []string{"203.0.113.7", "192.0.2.1", "172.32.0.1", "172.15.0.1", "110.1.2.3", "example.com", "lan.example.com"} {
		for what, re := range private {
			if re.MatchString(s) {
				t.Errorf("%q must not match %s", s, what)
			}
		}
	}
}

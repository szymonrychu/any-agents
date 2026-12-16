package transcript_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/a2aproject/a2a-go/v2/a2a"

	kagenta2a "github.com/kagent-dev/kagent/go/api/a2a"

	"github.com/szymonrychu/any-agents/internal/transcript"
)

// The fixtures are assembled from pieces so that no scanner takes them for real secrets.
var secrets = map[string]string{
	"github classic":    "ghp" + "_" + strings.Repeat("a1B2c3", 6),
	"github oauth":      "gho" + "_" + strings.Repeat("Z9y8X7", 6),
	"github fine":       "github_pat" + "_" + strings.Repeat("Ab12Cd", 8),
	"gitlab pat":        "glpat" + "-" + strings.Repeat("xY12", 6),
	"gitlab runner":     "glrt" + "-" + strings.Repeat("q7W2", 6),
	"aws access key":    "AKIA" + "ABCDEFGHIJKLMNOP",
	"aws session key":   "ASIA" + "ABCDEFGHIJKLMNOP",
	"anthropic":         "sk-ant" + "-api03-" + strings.Repeat("kJ4_", 12),
	"openai":            "sk" + "-" + strings.Repeat("Qw3rTy", 9),
	"openai project":    "sk-proj" + "-" + strings.Repeat("Aa1_", 12),
	"slack bot":         "xoxb" + "-1234567890-" + strings.Repeat("abCD", 4),
	"slack app":         "xapp" + "-1-A0123456789-" + strings.Repeat("dEf9", 5),
	"slack webhook":     "https://hooks.slack.com/services/" + "T01234567/B01234567/" + strings.Repeat("aB3d", 6),
	"jwt":               "eyJhbGciOiJIUzI1NiJ9" + ".eyJzdWIiOiJvd25lciJ9" + "." + strings.Repeat("sig_", 5),
	"jwt without sig":   "eyJhbGciOiJub25lIn0" + ".eyJzdWIiOiJvd25lciJ9" + ".",
	"private key block": "-----BEGIN RSA PRIVATE" + " KEY-----\nMIIEowIBAAKCAQEA7\nabcdefghijklmnop\n-----END RSA PRIVATE" + " KEY-----",
	"openssh key":       "-----BEGIN OPENSSH PRIVATE" + " KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA\n-----END OPENSSH PRIVATE" + " KEY-----",
}

func TestMaskHidesEveryKnownFormat(t *testing.T) {
	for name, secret := range secrets {
		in := "before " + secret + " after"
		out := transcript.Mask(in)
		if strings.Contains(out, secret) || strings.Contains(out, secret[:min(len(secret), 24)]) {
			t.Errorf("%s: secret survived: %q", name, out)
		}
		if !strings.HasPrefix(out, "before ") || !strings.Contains(out, "[REDACTED") {
			t.Errorf("%s: output = %q", name, out)
		}
	}
}

func TestMaskHidesTheAuthorizationHeader(t *testing.T) {
	for _, in := range []string{
		"Authorization: Bearer abc.def-123",
		"authorization: basic dXNlcjpwYXNz",
		"curl -H '" + "Authorization: Token tok_12345' https://x",
		`{"Authorization": "Bearer abc123"}`,
		`{\"Authorization\": \"Bearer abc123\"}`,
		"Proxy-Authorization: Basic dXNlcjpwYXNz",
	} {
		out := transcript.Mask(in)
		for _, leak := range []string{"abc.def-123", "dXNlcjpwYXNz", "tok_12345", "abc123"} {
			if strings.Contains(out, leak) {
				t.Errorf("%q leaked %q: %q", in, leak, out)
			}
		}
		if !strings.Contains(strings.ToLower(out), "authorization") {
			t.Errorf("%q lost the header name: %q", in, out)
		}
	}
}

func TestMaskHidesAnAwsSecretKeyAssignment(t *testing.T) {
	secret := strings.Repeat("aB3/dE+9", 5)
	out := transcript.Mask("export AWS_SECRET_ACCESS_KEY=" + secret + "\n")
	if strings.Contains(out, secret) || !strings.Contains(out, "AWS_SECRET_ACCESS_KEY") {
		t.Fatalf("out = %q", out)
	}
}

func TestMaskHidesAPrivateKeyThatNeverEnds(t *testing.T) {
	in := "key:\n-----BEGIN PRIVATE" + " KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASC\nmore base64 that was cut"
	out := transcript.Mask(in)
	if strings.Contains(out, "MIIEvQ") || strings.Contains(out, "more base64") || !strings.HasPrefix(out, "key:\n") {
		t.Fatalf("out = %q", out)
	}
}

func TestMaskLeavesOrdinaryTextAlone(t *testing.T) {
	for _, in := range []string{
		"go test ./... passed in 1.2s",
		"ghp_short", "sk-learn is a python package", "the xoxb token format is documented",
		"eyJ is how base64 json starts", "Authorization is a header name", "AKIA is a prefix",
		"a PRIVATE KEY is something to keep safe", "glpat- alone",
	} {
		if out := transcript.Mask(in); out != in {
			t.Errorf("%q became %q", in, out)
		}
	}
}

func TestMaskIsIdempotent(t *testing.T) {
	for name, secret := range secrets {
		once := transcript.Mask("x " + secret + " y")
		if twice := transcript.Mask(once); twice != once {
			t.Errorf("%s: %q then %q", name, once, twice)
		}
	}
}

func TestItemsAreMaskedInTextAndInToolInputAndOutput(t *testing.T) {
	gh := secrets["github classic"]
	tk := task(a2a.TaskStateCompleted, []*a2a.Message{
		msg("u1", a2a.MessageRoleUser, 0, text("my token is "+gh)),
		msg("a1", a2a.MessageRoleAgent, 1, kagenta2a.NewToolCallPart("c1", "http", map[string]any{
			"headers": map[string]any{"Authorization": "Bearer hunter2-session", "x": []any{"keep", secrets["aws access key"]}},
			"url":     "https://example.com",
		})),
		msg("a2", a2a.MessageRoleAgent, 2, kagenta2a.NewToolResultPart("c1", "http", "body with "+secrets["jwt"])),
		msg("a3", a2a.MessageRoleAgent, 3, thought("I will use "+secrets["anthropic"])),
	}, artifact("reply", 4, text("done "+secrets["gitlab pat"])))
	for _, it := range transcript.FromTask(tk, transcript.Options{}) {
		blob := it.Text
		if it.Tool != nil {
			blob += it.Tool.Input + it.Tool.Output
		}
		for name, s := range secrets {
			if strings.Contains(blob, s) {
				t.Errorf("item %s/%s leaks %s", it.Role, it.Kind, name)
			}
		}
		if strings.Contains(blob, "hunter2-session") {
			t.Errorf("item %s/%s leaks the authorization header value: %s", it.Role, it.Kind, blob)
		}
	}
	items := transcript.FromTask(tk, transcript.Options{})
	if !strings.Contains(items[1].Tool.Input, `"url":"https://example.com"`) || !strings.Contains(items[1].Tool.Input, "keep") {
		t.Fatalf("the rest of the input was damaged: %s", items[1].Tool.Input)
	}
}

func TestSecretsAreMaskedBeforeTheTextIsCut(t *testing.T) {
	secret := secrets["github classic"] // 40 characters
	for _, pad := range []int{0, 10, 20, 39} {
		text := strings.Repeat("x", 100-pad) + secret + " " + strings.Repeat("y", 50)
		out := transcript.FromTask(task(a2a.TaskStateWorking, []*a2a.Message{msg("a1", a2a.MessageRoleAgent, 1, a2a.NewTextPart(text))}), transcript.Options{MaxText: 110})
		got := out[0]
		if strings.Contains(got.Text, "ghp_") || strings.Contains(got.Text, "ghp") && !strings.Contains(got.Text, "[REDACTED") {
			t.Errorf("pad %d: a piece of the secret survived the cut: %q", pad, got.Text)
		}
		if !got.Truncated {
			t.Errorf("pad %d: not flagged as cut", pad)
		}
	}
	// the same for the input and the output of a tool
	call := kagenta2a.NewToolCallPart("c", "bash", map[string]any{"command": strings.Repeat("x", 70) + " " + secret})
	res := kagenta2a.NewToolResultPart("c", "bash", strings.Repeat("y", 70)+" "+secret)
	items := transcript.FromTask(task(a2a.TaskStateWorking, []*a2a.Message{msg("a1", a2a.MessageRoleAgent, 1, call), msg("a2", a2a.MessageRoleAgent, 2, res)}), transcript.Options{MaxToolIO: 60})
	for _, it := range items[:2] {
		if strings.Contains(it.Tool.Input+it.Tool.Output, "ghp") || !it.Truncated {
			t.Errorf("tool item = %+v", it.Tool)
		}
	}
}

func TestLongOutputsAreCutWithAFlag(t *testing.T) {
	long := strings.Repeat("é", 500) // two bytes per rune
	items := transcript.FromTask(task(a2a.TaskStateWorking, []*a2a.Message{
		msg("a1", a2a.MessageRoleAgent, 1, text(long), text("short")),
		msg("a2", a2a.MessageRoleAgent, 2, kagenta2a.NewToolResultPart("c", "bash", long)),
	}), transcript.Options{MaxText: 100, MaxToolIO: 50})
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	if !items[0].Truncated || utf8.RuneCountInString(items[0].Text) != 100 || !utf8.ValidString(items[0].Text) {
		t.Fatalf("text = %d runes, valid %v, cut %v", utf8.RuneCountInString(items[0].Text), utf8.ValidString(items[0].Text), items[0].Truncated)
	}
	if !items[1].Truncated || utf8.RuneCountInString(items[1].Tool.Output) != 50 {
		t.Fatalf("tool = %+v", items[1].Tool)
	}
	whole := transcript.FromTask(task(a2a.TaskStateWorking, []*a2a.Message{msg("a1", a2a.MessageRoleAgent, 1, text("fits"))}), transcript.Options{MaxText: 100})
	if whole[0].Truncated || whole[0].Text != "fits" {
		t.Fatalf("whole = %+v", whole[0])
	}
}

func TestDefaultLimitsApply(t *testing.T) {
	items := transcript.FromTask(task(a2a.TaskStateWorking, []*a2a.Message{msg("a1", a2a.MessageRoleAgent, 1, text(strings.Repeat("a", 500000)))}), transcript.Options{})
	if !items[0].Truncated || len(items[0].Text) >= 500000 || len(items[0].Text) == 0 {
		t.Fatalf("default cut = %d bytes, flag %v", len(items[0].Text), items[0].Truncated)
	}
}

package webhook_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// payload is a decoded fixture that a test edits to make a variant.
type payload map[string]any

// fixture loads a realistic payload from testdata.
func fixture(t testing.TB, name string) payload {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var p payload
	if err := dec.Decode(&p); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return p
}

// set puts a value at a dotted path, creating no objects on the way.
func (p payload) set(t testing.TB, path string, value any) payload {
	t.Helper()
	parts := strings.Split(path, ".")
	cur := map[string]any(p)
	for _, part := range parts[:len(parts)-1] {
		next, ok := cur[part].(map[string]any)
		if !ok {
			t.Fatalf("no object at %q in %q", part, path)
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = value
	return p
}

// del removes the value at a dotted path.
func (p payload) del(t testing.TB, path string) payload {
	t.Helper()
	parts := strings.Split(path, ".")
	cur := map[string]any(p)
	for _, part := range parts[:len(parts)-1] {
		next, ok := cur[part].(map[string]any)
		if !ok {
			t.Fatalf("no object at %q in %q", part, path)
		}
		cur = next
	}
	delete(cur, parts[len(parts)-1])
	return p
}

func (p payload) bytes(t testing.TB) []byte {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func githubHeaders(event string) http.Header {
	return http.Header{"X-Github-Event": {event}, "X-Github-Delivery": {"d-1"}}
}

func gitlabHeaders(event string) http.Header {
	return http.Header{"X-Gitlab-Event": {event}, "Idempotency-Key": {"k-1"}}
}

func ptr[T any](v T) *T { return &v }

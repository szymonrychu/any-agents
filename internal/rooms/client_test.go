package rooms_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/szymonrychu/any-agents/internal/rooms"
)

func TestClientMapsEveryAnswerToOneIdempotentOutcome(t *testing.T) {
	status := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Any-Messages-Tenant") != "default" {
			t.Errorf("%s %s without the tenant", r.Method, r.URL.Path)
		}
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(status)
		_, _ = w.Write([]byte("because"))
	}))
	c := rooms.Client{URL: srv.URL, HTTP: srv.Client()}
	calls := map[string]func() (rooms.Outcome, string){
		"create":    func() (rooms.Outcome, string) { return c.Create(t.Context(), "default", "spawn-a-1", "topic", true) },
		"invite":    func() (rooms.Outcome, string) { return c.Invite(t.Context(), "default", "spawn-a-1", "s1", "all") },
		"remove":    func() (rooms.Outcome, string) { return c.Remove(t.Context(), "default", "spawn-a-1", "s1") },
		"unarchive": func() (rooms.Outcome, string) { return c.Unarchive(t.Context(), "default", "spawn-a-1") },
		"topic":     func() (rooms.Outcome, string) { return c.SetTopic(t.Context(), "default", "spawn-a-1", "t") },
		"post":      func() (rooms.Outcome, string) { return c.Post(t.Context(), "default", "spawn-a-1", "b", "k") },
		"archive":   func() (rooms.Outcome, string) { return c.Archive(t.Context(), "default", "spawn-a-1") },
	}
	for _, tc := range []struct {
		call   string
		status int
		want   rooms.Outcome
	}{
		{"create", 201, rooms.Done}, {"create", 200, rooms.Done}, {"create", 409, rooms.Taken}, {"create", 400, rooms.Failed},
		{"invite", 200, rooms.Done}, {"invite", 404, rooms.Gone}, {"invite", 403, rooms.Refused}, {"invite", 422, rooms.Failed},
		{"remove", 200, rooms.Done}, {"remove", 404, rooms.Done}, {"remove", 403, rooms.Failed},
		{"archive", 200, rooms.Done}, {"archive", 409, rooms.Done}, {"archive", 404, rooms.Failed},
		{"unarchive", 200, rooms.Done}, {"unarchive", 409, rooms.Done}, {"unarchive", 403, rooms.Failed}, {"topic", 200, rooms.Done}, {"topic", 404, rooms.Failed},
		{"post", 201, rooms.Done}, {"post", 403, rooms.Failed}, {"post", 503, rooms.Retry},
		{"create", 503, rooms.Retry}, {"archive", 500, rooms.Retry},
	} {
		status = tc.status
		if got, text := calls[tc.call](); got != tc.want || (got != rooms.Done && text == "") {
			t.Errorf("%s %d = %v %q, want %v", tc.call, tc.status, got, text, tc.want)
		}
	}
	srv.Close()
	if got, text := calls["invite"](); got != rooms.Retry || text == "" {
		t.Errorf("a closed server = %v %q", got, text)
	}
}

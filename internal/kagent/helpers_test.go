package kagent_test

import (
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
)

var agent = kagent.AgentRef{Namespace: "agents", Name: "chat"}

func newClient(t *testing.T, url string, opts ...kagent.Option) *kagent.Client {
	t.Helper()
	c, err := kagent.New(kagent.Config{
		URL: url, OwnerIssuer: "https://sso.example.com/realms/test", OwnerSubject: "owner-1",
		SendTimeout: 90 * time.Second, CallTimeout: 30 * time.Second,
	}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// fake returns a fake controller and a client of it that share a controllable clock.
func fake(t *testing.T, opts ...kagent.Option) (*fakekagent.Server, *kagent.Client, *fakekagent.Clock) {
	t.Helper()
	clk := fakekagent.NewClock(time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC))
	srv := fakekagent.New(t)
	srv.SetClock(clk)
	return srv, newClient(t, srv.URL, append([]kagent.Option{kagent.WithClock(clk)}, opts...)...), clk
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

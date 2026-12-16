package auth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/szymonrychu/any-agents/internal/auth"
	"github.com/szymonrychu/any-agents/internal/ops"
)

func TestLoopbackLetsLocalCallersIn(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:5555", "[::1]:5555"} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/system", nil)
		r.Host = "127.0.0.1:8080"
		r.RemoteAddr = addr
		a, err := auth.Loopback{}.Authenticate(r)
		if err != nil {
			t.Fatalf("%s: %v", addr, err)
		}
		if a.Kind != ops.ActorPerson || a.Via != ops.ViaAPI || a.Subject == "" || len(a.Roles) != 1 || a.Roles[0] != ops.RoleAdmin {
			t.Fatalf("actor = %+v", a)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	r.Host = "127.0.0.1:8080"
	r.RemoteAddr = "127.0.0.1:1"
	if a, _ := (auth.Loopback{}).Authenticate(r); a.Via != ops.ViaMCP {
		t.Fatalf("MCP calls come via mcp, got %q", a.Via)
	}
}

func TestLoopbackRefusesEveryoneElse(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/system", nil)
	r.Host = "127.0.0.1:8080"
	r.RemoteAddr = "203.0.113.7:5555"
	if _, err := (auth.Loopback{}).Authenticate(r); err == nil {
		t.Fatal("a remote caller got in")
	}
}

func TestCheckBind(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1:8080": true, "[::1]:8080": true, "localhost:8080": true,
		"0.0.0.0:8080": false, ":8080": false, "203.0.113.5:8080": false, "example.com:80": false,
	} {
		err := auth.CheckBind(addr, false)
		if ok && err != nil || !ok && err == nil {
			t.Errorf("%s: err = %v, want ok=%v", addr, err, ok)
		}
	}
	if err := auth.CheckBind("0.0.0.0:8080", true); err != nil {
		t.Errorf("with authentication configured any address is fine: %v", err)
	}
	if err := auth.CheckBind("nonsense", false); err == nil {
		t.Error("an address without a port is an error")
	}
}

func TestLoopbackIdentityNeverExpires(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
	r.Host = "127.0.0.1:8080"
	r.RemoteAddr = "127.0.0.1:1"
	id, err := auth.Loopback{}.Peek(r.Context(), r)
	if err != nil || !id.ExpiresAt.IsZero() || id.Actor.Subject == "" {
		t.Fatalf("identity = %+v, err %v", id, err)
	}
	r.RemoteAddr = "198.51.100.1:1"
	if _, err := (auth.Loopback{}).Peek(r.Context(), r); err == nil {
		t.Fatal("a remote caller has an identity")
	}
}

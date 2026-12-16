// Package auth holds the Authenticator implementations. Only the loopback
// development one exists yet.
package auth

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// Loopback accepts a request that comes from the local machine as one
// administrator. It is for development: pair it with CheckBind.
//
// A browser page must not be able to use it, so a request is refused unless its
// Host is a loopback literal or localhost (any port: DNS rebinding), its Origin,
// when it has one, is such a host too ("null" is not), Sec-Fetch-Site is not
// cross-site, and nothing says a proxy forwarded it.
type Loopback struct{}

// Authenticate implements httpapi.Authenticator.
func (Loopback) Authenticate(r *http.Request) (ops.Actor, error) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !isLoopback(host) {
		return ops.Actor{}, ops.Unauthenticated("only loopback callers are accepted without authentication")
	}
	if !localHost(r.Host) {
		return ops.Actor{}, ops.Unauthenticated("the Host of the request is not a loopback address")
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !isLoopback(u.Hostname()) {
			return ops.Actor{}, ops.Unauthenticated("the Origin of the request is not a loopback address")
		}
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return ops.Actor{}, ops.Unauthenticated("cross-site requests are not accepted")
	}
	for name := range r.Header {
		if n := strings.ToLower(name); n == "forwarded" || strings.HasPrefix(n, "x-forwarded-") {
			return ops.Actor{}, ops.Unauthenticated("forwarded requests are not accepted without authentication")
		}
	}
	via := ops.ViaAPI
	if r.URL.Path == "/mcp" {
		via = ops.ViaMCP
	}
	return ops.Actor{Subject: "dev", Name: "Local developer", Kind: ops.ActorPerson, Via: via, Roles: []ops.Role{ops.RoleAdmin}}, nil
}

// localHost reports whether a Host header names the local machine, with or without a port.
func localHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	return isLoopback(strings.Trim(host, "[]"))
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// CheckBind refuses a listen address reachable beyond the host unless
// authentication is configured: without it every client would be the developer.
func CheckBind(listen string, authConfigured bool) error {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("listen %q: %w", listen, err)
	}
	if authConfigured || isLoopback(strings.Trim(host, "[]")) {
		return nil
	}
	return fmt.Errorf("listen %q is not a loopback address and authentication is not configured", listen)
}

// Peek implements httpapi.IdentitySource: a loopback caller is the developer
// for ever, so the identity has no end.
func (l Loopback) Peek(_ context.Context, r *http.Request) (httpapi.Identity, error) {
	a, err := l.Authenticate(r)
	return httpapi.Identity{Actor: a}, err
}

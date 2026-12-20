package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/signin"
)

const (
	maxBody      = 64 << 20
	probeTimeout = 2 * time.Second
)

var known = []string{"rag", "sdd", "skills", "messages"}

type Options struct {
	Services  map[string]string
	Views     map[string]string
	PublicURL string
	Issuer    string
	Log       *slog.Logger
}

type Proxy struct {
	targets   map[string]*url.URL
	views     map[string]*url.URL
	publicURL string
	issuer    string
	log       *slog.Logger
}

func New(o Options) (*Proxy, error) {
	p := &Proxy{targets: map[string]*url.URL{}, views: map[string]*url.URL{}, publicURL: o.PublicURL, issuer: o.Issuer, log: o.Log}
	if p.log == nil {
		p.log = slog.New(slog.DiscardHandler)
	}
	if err := parseTargets(o.Services, p.targets); err != nil {
		return nil, err
	}
	if err := parseTargets(o.Views, p.views); err != nil {
		return nil, err
	}
	return p, nil
}

func parseTargets(in map[string]string, out map[string]*url.URL) error {
	for name, raw := range in {
		if !isKnown(name) {
			return fmt.Errorf("upstream: %q is not one of %s", name, strings.Join(known, ", "))
		}
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("upstream: %s URL %q is not an absolute http(s) URL", name, raw)
		}
		out[name] = u
	}
	return nil
}

func isKnown(name string) bool {
	for _, k := range known {
		if k == name {
			return true
		}
	}
	return false
}

func (p *Proxy) Mount(m *httpapi.Mux, a httpapi.Authenticator) {
	for name, target := range p.targets {
		m.Handle("", "/api/"+name+"/", httpapi.Authenticated(a, p.rest(name, target)))
		m.Handle("", "/mcp/"+name, httpapi.Authenticated(a, p.mcp(name, target)))
		if p.issuer != "" {
			m.Handle(http.MethodGet, signin.MetadataPath("/mcp/"+name), signin.ProtectedResource(p.publicURL, p.issuer, "/mcp/"+name))
		}
	}
	for name, target := range p.views {
		m.Handle("", "/api/"+name+"/views/", httpapi.Authenticated(a, p.viewsHandler(name, target)))
	}
}

func (p *Proxy) viewsHandler(name string, target *url.URL) http.Handler {
	prefix := "/api/" + name + "/views/"
	rp := p.reverse(target, func(escaped string) string {
		return "/views/" + strings.TrimPrefix(escaped, prefix)
	}, nil)
	return guarded(rp, func(r *http.Request) bool { return strings.HasPrefix(r.URL.EscapedPath(), prefix) })
}

func (p *Proxy) rest(name string, target *url.URL) http.Handler {
	prefix := "/api/" + name + "/v1/"
	rp := p.reverse(target, func(escaped string) string {
		return "/api/v1/" + strings.TrimPrefix(escaped, prefix)
	}, nil)
	return guarded(rp, func(r *http.Request) bool { return strings.HasPrefix(r.URL.EscapedPath(), prefix) })
}

func (p *Proxy) mcp(name string, target *url.URL) http.Handler {
	rp := p.reverse(target, func(string) string { return "/mcp" }, func(h http.Header) {
		challenge := signin.Challenge(p.publicURL, "/mcp/"+name)
		if strings.Contains(h.Get("WWW-Authenticate"), `error="invalid_token"`) {
			challenge += `, error="invalid_token"`
		}
		h.Set("WWW-Authenticate", challenge)
	})
	return guarded(rp, func(*http.Request) bool { return true })
}

func guarded(rp *httputil.ReverseProxy, routed func(*http.Request) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !routed(r) {
			writeError(w, http.StatusNotFound, ops.NotFound("no such route %s %s", r.Method, r.URL.Path))
			return
		}
		if err := check(r); err != nil {
			writeError(w, err.HTTPStatus(), err)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		rp.ServeHTTP(w, r)
	})
}

func check(r *http.Request) *ops.Error {
	a, ok := ops.ActorFrom(r.Context())
	switch {
	case !ok:
		return ops.Unauthenticated("no authenticated actor")
	case a.Kind != ops.ActorPerson && a.Kind != ops.ActorHelper:
		return ops.Forbidden("only people and their helpers may use the services")
	case a.Access.IsZero():
		return ops.Forbidden("this call carries no access token that a service could check")
	case a.Access.IsStale():
		return ops.Unavailable("the sign-in is being renewed, try again shortly")
	}
	return nil
}

func (p *Proxy) reverse(target *url.URL, mapPath func(escaped string) string, onUnauthorized func(http.Header)) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			joined := strings.TrimSuffix(target.EscapedPath(), "/") + mapPath(r.In.URL.EscapedPath())
			if path, err := url.PathUnescape(joined); err == nil {
				r.Out.URL.Path, r.Out.URL.RawPath = path, joined
			}
			r.Out.URL.RawQuery = r.In.URL.RawQuery
			for k := range r.Out.Header {
				if strings.HasPrefix(http.CanonicalHeaderKey(k), "X-Forwarded-") {
					r.Out.Header.Del(k)
				}
			}
			r.Out.Header.Del("Cookie")
			r.Out.Header.Del("Forwarded")
			a, _ := ops.ActorFrom(r.In.Context())
			r.Out.Header.Set("Authorization", "Bearer "+a.Access.Reveal())
		},
		FlushInterval: -1,
		ModifyResponse: func(res *http.Response) error {
			res.Header.Del("Set-Cookie")
			if res.StatusCode == http.StatusUnauthorized && onUnauthorized != nil {
				onUnauthorized(res.Header)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				writeError(w, http.StatusRequestEntityTooLarge, ops.Invalid("the request body is over %d bytes", maxBody))
				return
			}
			p.log.WarnContext(r.Context(), "an upstream did not answer", "path", r.URL.Path)
			writeError(w, http.StatusServiceUnavailable, ops.Unavailable("the service does not answer, try again shortly"))
		},
	}
}

func writeError(w http.ResponseWriter, status int, err *ops.Error) {
	if status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "5")
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ops.Envelope(err))
}

func (p *Proxy) Health(ctx context.Context) []contract.Health {
	var names []string
	for _, name := range known {
		if p.targets[name] != nil {
			names = append(names, name)
		}
	}
	out := make([]contract.Health, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = p.probe(ctx, name)
		}()
	}
	wg.Wait()
	return out
}

func (p *Proxy) probe(ctx context.Context, name string) contract.Health {
	component := "any-" + name
	h := contract.Health{Component: component, Status: contract.HealthDown, Message: component + " does not answer", CheckedAt: time.Now()}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.targets[name].JoinPath("/readyz").String(), nil)
	if err != nil {
		return h
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return h
	}
	_ = res.Body.Close()
	if res.StatusCode == http.StatusOK {
		h.Status, h.Message = contract.HealthOK, ""
	}
	return h
}

package upstream

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/ops"
)

const maxBody = 64 << 20

var known = []string{"rag", "sdd", "skills"}

type Options struct {
	Services  map[string]string
	PublicURL string
	Issuer    string
	Log       *slog.Logger
}

type Proxy struct {
	targets map[string]*url.URL
	log     *slog.Logger
}

func New(o Options) (*Proxy, error) {
	p := &Proxy{targets: map[string]*url.URL{}, log: o.Log}
	if p.log == nil {
		p.log = slog.New(slog.DiscardHandler)
	}
	for name, raw := range o.Services {
		if !isKnown(name) {
			return nil, fmt.Errorf("upstream: %q is not one of %s", name, strings.Join(known, ", "))
		}
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("upstream: %s URL %q is not an absolute http(s) URL", name, raw)
		}
		p.targets[name] = u
	}
	return p, nil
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
	}
}

func (p *Proxy) rest(name string, target *url.URL) http.Handler {
	prefix := "/api/" + name
	rp := p.reverse(target, func(escaped string) string {
		return "/api/v1/" + strings.TrimPrefix(escaped, prefix+"/v1/")
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.EscapedPath(), prefix+"/v1/") {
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

func (p *Proxy) reverse(target *url.URL, mapPath func(escaped string) string) *httputil.ReverseProxy {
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
		FlushInterval:  -1,
		ModifyResponse: func(res *http.Response) error { res.Header.Del("Set-Cookie"); return nil },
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

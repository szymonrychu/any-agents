// Package kagent is the client of the kagent controller: agent turns over A2A (JSON-RPC, version
// 1.0), sessions, agents, the substrate inventory and the version over gRPC on the same port.
package kagent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
)

const (
	hitlURI = "https://kagent.dev/extensions/hitl/v1"

	defaultSendTimeout = 90 * time.Second
	defaultCallTimeout = 30 * time.Second
	// maxAnswer is the largest answer to a call that is not a stream; it fits the 10 MB events of
	// the A2A SDK. A larger one is an error, not memory.
	maxAnswer = 10 << 20
	// maxRemembered bounds the in-memory maps of the client; a full map is emptied.
	maxRemembered = 4096
)

// Config is how the client reaches kagent.
type Config struct {
	// URL is the controller, http(s)://host:port; gRPC and A2A share it.
	URL string
	// OwnerIssuer and OwnerSubject are the claims of the owner login.
	OwnerIssuer  string
	OwnerSubject string
	// SendTimeout bounds a send; kagent waits for a free worker up to about 60 s. Default 90 s.
	SendTimeout time.Duration
	// CallTimeout bounds every other call. Default 30 s.
	CallTimeout time.Duration
	// RootCAs are the roots an https address is checked against; nil uses the system roots.
	RootCAs *x509.CertPool
}

// Option changes a Client.
type Option func(*Client)

// WithClock replaces the system clock, which times every timeout and backoff of the client.
func WithClock(c Clock) Option { return func(cl *Client) { cl.clock = c } }

// WithJitter replaces the random wait of the revert backoff: it returns a duration in [0, max].
func WithJitter(f func(max time.Duration) time.Duration) Option {
	return func(cl *Client) { cl.jitter = f }
}

// Client talks to kagent.
type Client struct {
	cfg      Config
	base     string // http(s)://host:port, no trailing slash
	hc       *http.Client
	conn     *grpc.ClientConn
	sessions apiv1.SessionServiceClient
	agents   apiv1.AgentServiceClient
	system   apiv1.SystemServiceClient
	clock    Clock
	jitter   func(time.Duration) time.Duration

	mu      sync.Mutex
	a2a     map[AgentRef]*a2aclient.Client
	agentOf map[string]AgentRef // session id -> agent, which a session never changes
}

// New returns a client for cfg.URL. It does not connect yet.
func New(cfg Config, opts ...Option) (*Client, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, fmt.Errorf("%w: the kagent URL must be an http or https address", ErrInvalid)
	}
	if cfg.SendTimeout <= 0 {
		cfg.SendTimeout = defaultSendTimeout
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = defaultCallTimeout
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	creds := credentials.TransportCredentials(insecure.NewCredentials()) // h2c
	if u.Scheme == "https" {
		creds = credentials.NewTLS(&tls.Config{RootCAs: cfg.RootCAs, MinVersion: tls.VersionTLS12})
	}
	conn, err := grpc.NewClient(net.JoinHostPort(u.Hostname(), port), grpc.WithTransportCredentials(creds), grpc.WithNoProxy())
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	c := &Client{
		cfg: cfg, base: strings.TrimRight(u.Scheme+"://"+u.Host, "/"), hc: newHTTPClient(cfg.RootCAs), conn: conn,
		sessions: apiv1.NewSessionServiceClient(conn), agents: apiv1.NewAgentServiceClient(conn), system: apiv1.NewSystemServiceClient(conn),
		clock: RealClock{}, jitter: func(max time.Duration) time.Duration { return rand.N(max + 1) },
		a2a: map[AgentRef]*a2aclient.Client{}, agentOf: map[string]AgentRef{},
	}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// Close releases the connections.
func (c *Client) Close() error {
	c.mu.Lock()
	for _, cl := range c.a2a {
		_ = cl.Destroy()
	}
	c.mu.Unlock()
	c.hc.CloseIdleConnections()
	return c.conn.Close()
}

// ---- HTTP ----

// newHTTPClient returns the client of the A2A calls. It has no total timeout (a stream can be
// silent for hours), follows no redirect (the owner login must not travel to another address),
// uses no proxy, reads at most maxAnswer bytes of an answer that is not a stream, and tells the
// call which HTTP status came back (the SDK hides it).
func newHTTPClient(roots *x509.CertPool) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return &http.Client{
		Transport:     noteTransport{tr},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// httpNote carries what a call learns about its HTTP answer.
type httpNote struct {
	status atomic.Int64
	big    atomic.Bool
}

type noteKey struct{}

type noteTransport struct{ next http.RoundTripper }

func (t noteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(r)
	if err != nil {
		return resp, err
	}
	note, _ := r.Context().Value(noteKey{}).(*httpNote)
	if note != nil {
		note.status.Store(int64(resp.StatusCode))
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		resp.Body = &limitedBody{ReadCloser: resp.Body, left: maxAnswer, note: note}
	}
	return resp, nil
}

var errTooLarge = errors.New("answer too large")

type limitedBody struct {
	io.ReadCloser
	left int64
	note *httpNote
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.left < 0 {
		return 0, errTooLarge
	}
	if int64(len(p)) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.ReadCloser.Read(p)
	b.left -= int64(n)
	if b.left < 0 {
		if b.note != nil {
			b.note.big.Store(true)
		}
		return n, errTooLarge
	}
	return n, err
}

// ---- time ----

var errTimeout = errors.New("timed out")

// withTimeout returns a context that ends with cause errTimeout after d on the client's clock.
func (c *Client) withTimeout(ctx context.Context, d time.Duration) (context.Context, func()) {
	ctx2, cancel := context.WithCancelCause(ctx)
	tm := c.clock.NewTimer(d)
	stop := make(chan struct{})
	go func() {
		select {
		case <-tm.C():
			cancel(errTimeout)
		case <-stop:
		case <-ctx2.Done():
		}
	}()
	return ctx2, func() {
		tm.Stop()
		close(stop)
		cancel(nil)
	}
}

// ---- gRPC ----

// rawRPC runs one gRPC call under the owner login and the call timeout. It returns the error as
// gRPC gave it, and timedOut when the call timeout (not the caller) ended it.
func rawRPC[T any](c *Client, ctx context.Context, f func(context.Context) (T, error)) (v T, err error, timedOut bool) {
	token := OwnerToken(c.cfg.OwnerIssuer, c.cfg.OwnerSubject, c.clock.Now())
	ctx, done := c.withTimeout(metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token), c.cfg.CallTimeout)
	defer done()
	v, err = f(ctx)
	return v, err, err != nil && errors.Is(context.Cause(ctx), errTimeout)
}

// rpc runs one gRPC call and maps its error to the typed errors.
func rpc[T any](c *Client, ctx context.Context, f func(context.Context) (T, error)) (T, error) {
	v, err, timedOut := rawRPC(c, ctx, f)
	switch {
	case err == nil:
		return v, nil
	case timedOut:
		return v, fmt.Errorf("%w: no answer in time", ErrUnavailable)
	case ctx.Err() != nil: // the caller's own context ended: its error, not a failure of kagent
		return v, ctx.Err()
	}
	return v, grpcErr(err)
}

// ---- A2A ----

// a2aErr maps an error of the SDK to the typed errors. Text of an error that is not the server's
// own is left out: the SDK can put the answer, which may hold a file, into it. send says that the
// call was a send, where HTTP 503 means the router has no room.
func a2aErr(ctx context.Context, note *httpNote, err error, send bool) error {
	if errors.Is(context.Cause(ctx), errTimeout) {
		return fmt.Errorf("%w: no answer in time", ErrUnavailable)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if note.big.Load() {
		return fmt.Errorf("%w: answer larger than %d bytes", ErrUnavailable, maxAnswer)
	}
	switch st := note.status.Load(); {
	case st == http.StatusServiceUnavailable && send:
		return fmt.Errorf("%w: the router answered 503", ErrSlotsFull)
	case st == http.StatusUnauthorized || st == http.StatusForbidden:
		return fmt.Errorf("%w: kagent refused the login (HTTP %d)", ErrInvalid, st)
	case st >= 400 && st < 500:
		return fmt.Errorf("%w: HTTP %d: %w", ErrUnavailable, st, errRefused)
	case st != 0 && st != http.StatusOK:
		return fmt.Errorf("%w: HTTP %d", ErrUnavailable, st)
	}
	var ae *a2a.Error
	if errors.As(err, &ae) {
		var base error
		switch {
		case errors.Is(err, a2a.ErrTaskNotFound):
			base = ErrSessionGone
		case errors.Is(err, a2a.ErrUnsupportedOperation):
			base = ErrBusy
			if errorInfoReason(ae) == reasonNotAccepted {
				base = ErrNotAccepted
			}
		case errorInfoReason(ae) == "RESOURCE_EXHAUSTED" || errorInfoStatus(ae) == "RESOURCE_EXHAUSTED":
			base = ErrSlotsFull
		case errors.Is(err, a2a.ErrInternalError), errors.Is(err, a2a.ErrServerError):
			base = ErrUnavailable
		default: // wrong agent, bad request, unsupported version
			base = ErrInvalid
		}
		return fmt.Errorf("%w: %s", base, ae.Message)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%w: %v", ErrUnavailable, ue)
	}
	return fmt.Errorf("%w: unreadable answer", ErrUnavailable)
}

// errRefused marks an HTTP answer that says the request, not the server, is at fault.
var errRefused = errors.New("refused")

// reasonNotAccepted is in error.data[0].metadata.reason; error.data[0].reason alone says
// UNSUPPORTED_OPERATION for both kinds of -32004.
const reasonNotAccepted = "KAGENT_SEND_NOT_ACCEPTED"

// errorInfoReason reads metadata.reason from any entry of error.data, with or without @type: an
// entry without it reaches us as Details.
func errorInfoReason(e *a2a.Error) string {
	for _, m := range errorInfos(e) {
		switch meta := m["metadata"].(type) {
		case map[string]string:
			if r := meta["reason"]; r != "" {
				return r
			}
		case map[string]any:
			if r, _ := meta["reason"].(string); r != "" {
				return r
			}
		}
	}
	return ""
}

func errorInfoStatus(e *a2a.Error) string {
	for _, m := range errorInfos(e) {
		if s, _ := m["status"].(string); s != "" {
			return s
		}
	}
	return ""
}

func errorInfos(e *a2a.Error) []map[string]any {
	out := []map[string]any{e.Details}
	for _, d := range e.TypedDetails {
		out = append(out, d.Value)
	}
	return out
}

// a2aClient returns the SDK client of an agent: JSON-RPC at /agents/<ns>/<name>, protocol 1.0,
// over the http.Client without a total timeout.
func (c *Client) a2aClient(ctx context.Context, a AgentRef) (*a2aclient.Client, error) {
	if err := a.validate(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cl := c.a2a[a]; cl != nil {
		return cl, nil
	}
	cl, err := a2aclient.NewFromEndpoints(ctx,
		[]*a2a.AgentInterface{a2a.NewAgentInterface(c.base+"/agents/"+a.Namespace+"/"+a.Name, a2a.TransportProtocolJSONRPC)},
		a2aclient.WithDefaultsDisabled(), a2aclient.WithJSONRPCTransport(c.hc))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	c.a2a[a] = cl
	return cl, nil
}

// callCtx adds the owner login and the hitl extension to a call; the SDK adds A2A-Version.
func (c *Client) callCtx(ctx context.Context, note *httpNote) context.Context {
	ctx = a2aclient.AttachServiceParams(ctx, a2aclient.ServiceParams{
		"Authorization":        {"Bearer " + OwnerToken(c.cfg.OwnerIssuer, c.cfg.OwnerSubject, c.clock.Now())},
		a2a.SvcParamExtensions: {hitlURI},
	})
	return context.WithValue(ctx, noteKey{}, note)
}

// call runs f against the SDK client of the agent, under the timeout.
func call[T any](c *Client, ctx context.Context, a AgentRef, timeout time.Duration, send bool, f func(context.Context, *a2aclient.Client) (T, error)) (T, error) {
	var zero T
	ctx, done := c.withTimeout(ctx, timeout)
	defer done()
	cl, err := c.a2aClient(ctx, a)
	if err != nil {
		return zero, err
	}
	note := &httpNote{}
	v, err := f(c.callCtx(ctx, note), cl)
	if err != nil {
		return zero, a2aErr(ctx, note, err, send)
	}
	return v, nil
}

// sleep waits d on the client's clock, or until ctx ends.
func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	tm := c.clock.NewTimer(d)
	defer tm.Stop()
	select {
	case <-tm.C():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

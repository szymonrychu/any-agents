package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
)

const (
	// DefaultMaxBody is the largest body the handler reads: 1 MiB.
	DefaultMaxBody int64 = 1 << 20
	// DefaultRequestTimeout is how long one request may take to arrive.
	DefaultRequestTimeout = 15 * time.Second
	// DefaultMaxConnections is how many connections are served at once.
	DefaultMaxConnections = 32

	maxReasonLength = 300
)

var (
	deliveryID = regexp.MustCompile(`^[0-9A-Za-z-]{1,64}$`)
	eventName  = regexp.MustCompile(`^[A-Za-z_ ]{1,40}$`)
	decimal    = regexp.MustCompile(`^[0-9]+$`)
)

// Hook is a Webhook object with the shared secret its signature needs, read by
// the caller from the Secret the object names.
type Hook struct {
	Webhook v1alpha1.Webhook
	Secret  []byte
	// Stale marks a Secret value that could not be refreshed: a signature that does not match it may be a
	// newer secret.
	Stale bool
}

// ErrUnknownHook is the answer of a Source that knows there is no such enabled hook.
var ErrUnknownHook = errors.New("webhook: no such hook")

// Source finds the enabled hook that serves /hooks/{name}. Any error but ErrUnknownHook means that
// it cannot tell now: the sender is told to come again.
type Source interface {
	Lookup(name string) (Hook, error)
}

// Registry is a Source over a fixed set of hooks.
type Registry struct{ hooks map[string]Hook }

// NewRegistry checks every hook and refuses the whole set when one is bad: a
// spec that does not validate, a name that is used twice, or, for an enabled
// hook, a secret under 32 bytes (an empty secret would accept any delivery).
// Disabled hooks are checked but not served.
func NewRegistry(hooks ...Hook) (*Registry, error) {
	r := &Registry{hooks: map[string]Hook{}}
	var errs []error
	seen := map[string]bool{}
	for _, h := range hooks {
		name := h.Webhook.Name
		if seen[name] {
			errs = append(errs, fmt.Errorf("webhook %s is listed twice", name))
			continue
		}
		seen[name] = true
		if err := Validate(h.Webhook.Spec); err != nil {
			errs = append(errs, fmt.Errorf("webhook %s: %w", name, err))
		}
		enabled := h.Webhook.Spec.Enabled == nil || *h.Webhook.Spec.Enabled
		if !enabled {
			continue
		}
		if len(h.Secret) < SecretMinLength {
			errs = append(errs, fmt.Errorf("webhook %s: the shared secret must be at least %d bytes long, it has %d", name, SecretMinLength, len(h.Secret)))
		}
		r.hooks[name] = h
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return r, nil
}

// Lookup returns the enabled hook of that name.
func (r *Registry) Lookup(name string) (Hook, error) {
	h, ok := r.hooks[name]
	if !ok {
		return Hook{}, ErrUnknownHook
	}
	return h, nil
}

// Work is one piece of agent work that a delivery makes: one per matching rule.
type Work struct {
	Rule   string
	Agent  string
	Group  string
	Prompt string
	// Project is the project the run is bound to; empty means the one of the agent.
	Project string
	// Policy is the name of the RunPolicy, empty for the service defaults.
	Policy string
	// Window is the hold window of the group; zero means the policy decides.
	Window time.Duration
	// NotAfter is the time after which the run is stale; nil means never.
	NotAfter *time.Time
}

// Delivery is an accepted delivery: authentic, well formed and taken by at
// least one rule.
type Delivery struct {
	// Hook is the name of the Webhook object.
	Hook string
	// ID is the delivery id of the forge (X-GitHub-Delivery or Idempotency-Key).
	// The id header is not covered by the signature, so it alone cannot tell a
	// redelivery from a replay: see IDKey and BodyKey.
	ID string
	// BodyDigest is the SHA-256 of the hook name, a zero byte and the raw
	// body, in hex. The body is covered by the signature, so a replay of a
	// captured delivery under a new id has the same digest.
	BodyDigest string
	// IDKey and BodyKey are the two keys to store, ready to use as unique keys:
	// "<hook>/id/<ID>" and "<hook>/body/<BodyDigest>".
	IDKey   string
	BodyKey string
	// EventName is the event header as the forge sent it.
	EventName  string
	Provider   v1alpha1.Provider
	Event      Event
	Work       []Work
	ReceivedAt time.Time
}

// Sink stores accepted deliveries. A delivery is a duplicate when its IDKey OR
// its BodyKey was already seen: the same id with another body is a duplicate
// (a forge redelivers with the same id) and the same body with another id is a
// duplicate (a replay with a forged header). Both keys of a stored delivery are
// remembered. Store returns nil only when the delivery is durable, and also nil
// for a duplicate, which it does not store again; Tracker implements the rule. The handler answers 202
// after that, and 503 on any error, so the forge sends the delivery again.
type Sink interface {
	Store(ctx context.Context, d Delivery) error
	// Ignore records a delivery that no rule took, with its reason. It makes no run and no key;
	// an error makes the handler answer 503.
	Ignore(ctx context.Context, i Ignored) error
}

// Ignored is an authentic delivery that was well formed but taken by no rule. Event is the zero
// value when the body could not be normalised.
type Ignored struct {
	Hook       string
	IDKey      string
	EventName  string
	Provider   v1alpha1.Provider
	Event      Event
	Reason     string
	ReceivedAt time.Time
}

// BodyKey is the key of a body digest for a hook.
func BodyKey(hook, digest string) string { return hook + "/body/" + digest }

// Tracker remembers the keys of deliveries in memory and applies the duplicate
// rule of Sink. The zero value is ready to use and safe for concurrent use.
type Tracker struct {
	mu   sync.Mutex
	seen map[string]struct{}
}

// Seen reports whether the id or the body of d was seen before, and remembers both.
func (t *Tracker) Seen(d Delivery) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.seen == nil {
		t.seen = map[string]struct{}{}
	}
	_, byID := t.seen[d.IDKey]
	_, byBody := t.seen[d.BodyKey]
	t.seen[d.IDKey], t.seen[d.BodyKey] = struct{}{}, struct{}{}
	return byID || byBody
}

// Options configures NewHandler.
type Options struct {
	Hooks Source
	Sink  Sink
	// Log receives one line per delivery: delivery, event and decision. Nil logs nothing.
	Log *slog.Logger
	// MaxBody is the largest body in bytes; zero means DefaultMaxBody.
	MaxBody int64
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

type handler struct {
	Options
	// nobody stands in for an unknown hook: it never authenticates anything.
	nobody Hook
}

// NewHandler returns the receiver: POST /hooks/{name} and GET /healthz.
//
// A delivery is judged in this order: path, method, Content-Length (411,
// 413), signature over the raw body in constant time (401), delivery id and
// event headers (400), then the body is parsed (an ignored delivery is 204).
// An accepted one is stored by the Sink before the answer, 202, or 503.
func NewHandler(o Options) (http.Handler, error) {
	if o.Hooks == nil || o.Sink == nil {
		return nil, errors.New("webhook handler needs hooks and a sink")
	}
	if o.MaxBody <= 0 {
		o.MaxBody = DefaultMaxBody
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	secret := make([]byte, SecretMinLength)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("random secret: %w", err)
	}
	nobody := Hook{Webhook: v1alpha1.Webhook{Spec: v1alpha1.WebhookSpec{Provider: v1alpha1.ProviderGitHub}}, Secret: secret}
	return &handler{Options: o, nobody: nobody}, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.fail(w, http.StatusMethodNotAllowed, "GET only")
			return
		}
		answer(w, http.StatusOK, []byte("{}"))
		return
	}
	name, ok := strings.CutPrefix(r.URL.Path, "/hooks/")
	if !ok || name == "" || strings.Contains(name, "/") {
		h.fail(w, http.StatusNotFound, "not found")
		return
	}
	// From here on a sender sees one answer, 401, for an unknown or disabled
	// hook, a wrong method and a bad signature alike, so hook names cannot be
	// probed. The real reason goes to the log. An unknown hook still runs the
	// whole path against a secret nobody has, so its timing and its 411 and
	// 413 answers are those of a known one.
	if r.Method != http.MethodPost {
		h.Log.Info("webhook", "decision", "refused: method not allowed")
		h.fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	hook, err := h.Hooks.Lookup(name)
	refusal := "bad signature"
	switch {
	case errors.Is(err, ErrUnknownHook):
		hook, refusal = h.nobody, "unknown hook"
	case err != nil:
		h.Log.Warn("webhook", "decision", "unavailable: the hook or its secret cannot be read now")
		h.tryAgain(w)
		return
	}
	h.receive(w, r, hook, refusal)
}

func (h *handler) receive(w http.ResponseWriter, r *http.Request, hook Hook, refusal string) {
	length := r.Header.Get("Content-Length")
	if len(r.TransferEncoding) > 0 || !decimal.MatchString(length) {
		h.fail(w, http.StatusLengthRequired, "Content-Length required")
		return
	}
	if n, err := strconv.ParseInt(length, 10, 64); err != nil || n > h.MaxBody {
		h.fail(w, http.StatusRequestEntityTooLarge, "too large")
		return
	}
	body := make([]byte, r.ContentLength)
	if _, err := io.ReadFull(r.Body, body); err != nil {
		h.fail(w, http.StatusBadRequest, "short body")
		return
	}

	provider := hook.Webhook.Spec.Provider
	if !authentic(hook, r.Header, body) {
		if hook.Stale {
			h.Log.Warn("webhook", "decision", "unavailable: the secret could not be refreshed")
			h.tryAgain(w)
			return
		}
		h.Log.Info("webhook", "decision", "refused: "+refusal)
		h.fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id, event, missing := headersOf(hook.Webhook.Spec, r.Header)
	if missing != "" {
		h.Log.Info("webhook", "decision", "refused: bad headers")
		h.fail(w, http.StatusBadRequest, missing+" required")
		return
	}
	decide := func(decision string) { h.Log.Info("webhook", "delivery", id, "event", event, "decision", decision) }

	var ev Event
	var err error
	if provider == v1alpha1.ProviderGeneric {
		ev = NormaliseGeneric(hook.Webhook.Name, *hook.Webhook.Spec.Generic, event, body)
	} else {
		ev, err = Normalise(provider, r.Header, body)
	}
	digest := sha256.Sum256(append([]byte(hook.Webhook.Name+"\x00"), body...))
	bodyDigest := hex.EncodeToString(digest[:])
	idKey := hook.Webhook.Name + "/id/" + id
	if id == "" {
		idKey = BodyKey(hook.Webhook.Name, bodyDigest)
	}
	skipped := func(reason string) {
		reason = truncate(reason)
		if err := h.Sink.Ignore(r.Context(), Ignored{Hook: hook.Webhook.Name, IDKey: idKey, EventName: event, Provider: provider, Event: ev, Reason: reason, ReceivedAt: h.Now()}); err != nil {
			decide("unavailable: the ignored delivery was not stored")
			h.tryAgain(w)
			return
		}
		decide("ignored: " + reason)
		answer(w, http.StatusNoContent, nil)
	}
	var skip *IgnoredError
	if errors.As(err, &skip) {
		skipped(skip.Reason)
		return
	}
	if err != nil {
		decide("failed: unusable delivery")
		h.fail(w, http.StatusInternalServerError, "internal error")
		return
	}
	matches, non := Match([]v1alpha1.Webhook{hook.Webhook}, ev)
	if len(matches) == 0 {
		reasons := make([]string, len(non))
		for i, n := range non {
			reasons[i] = n.String()
		}
		skipped(strings.Join(reasons, "; "))
		return
	}
	d := Delivery{Hook: hook.Webhook.Name, ID: id, BodyDigest: bodyDigest, IDKey: idKey, BodyKey: BodyKey(hook.Webhook.Name, bodyDigest), EventName: event, Provider: provider, Event: matches[0].Event, ReceivedAt: h.Now()}
	agents := make([]string, 0, len(matches))
	for _, m := range matches {
		work, err := workOf(m)
		if err != nil {
			decide("failed: a rule could not build its work")
			h.fail(w, http.StatusInternalServerError, "internal error")
			return
		}
		d.Work = append(d.Work, work)
		agents = append(agents, m.Rule.Agent)
	}
	if err := h.Sink.Store(r.Context(), d); err != nil {
		decide("unavailable: the delivery was not stored")
		h.tryAgain(w)
		return
	}
	decide("accepted: " + strings.Join(agents, ","))
	answer(w, http.StatusAccepted, nil)
}

// headersOf reads the delivery id and the event name. A Generic webhook may
// have no id header: the id is then empty and the body digest alone decides
// that a delivery counts once. The second result names the header that is
// missing or malformed, empty when all are right.
func headersOf(spec v1alpha1.WebhookSpec, header http.Header) (id, event, missing string) {
	switch spec.Provider {
	case v1alpha1.ProviderGeneric:
		g := spec.Generic
		if g == nil || (g.EventName == nil && g.EventHeader == nil) {
			return "", "", "event"
		}
		if g.DeliveryIDHeader != nil {
			if id = header.Get(*g.DeliveryIDHeader); !deliveryID.MatchString(id) {
				return "", "", *g.DeliveryIDHeader
			}
		}
		if g.EventName == nil {
			event = header.Get(*g.EventHeader)
		}
		if event, ok := GenericEventName(*g, event); ok {
			return id, event, ""
		}
		return "", "", "event"
	case v1alpha1.ProviderGitLab:
		// Idempotency-Key is the one id GitLab keeps across retries.
		return gitHeaders(header, "Idempotency-Key", "X-Gitlab-Event")
	}
	return gitHeaders(header, "X-GitHub-Delivery", "X-GitHub-Event")
}

// GenericEventName is the event of a Generic delivery: the fixed name of the
// webhook, or the header value when that is safe text.
func GenericEventName(g v1alpha1.GenericSource, fromHeader string) (string, bool) {
	if g.EventName != nil {
		return string(*g.EventName), true
	}
	return fromHeader, genericName.MatchString(fromHeader)
}

func gitHeaders(header http.Header, idHeader, eventHeader string) (id, event, missing string) {
	id, event = header.Get(idHeader), header.Get(eventHeader)
	if !deliveryID.MatchString(id) || !eventName.MatchString(event) {
		return "", "", idHeader + " and " + eventHeader
	}
	return id, event, ""
}

func workOf(m Matched) (Work, error) {
	group, err := GroupKey(m.Rule, m.Event)
	if err != nil {
		return Work{}, err
	}
	prompt, err := Render(m.Rule, m.Event)
	if err != nil {
		return Work{}, err
	}
	window, err := Window(m.Rule)
	if err != nil {
		return Work{}, err
	}
	w := Work{Rule: m.Rule.Name, Agent: m.Rule.Agent, Group: group, Prompt: prompt, Project: m.Rule.Project, Window: window, NotAfter: m.Event.StaleAfter}
	if m.Rule.PolicyRef != nil {
		w.Policy = m.Rule.PolicyRef.Name
	}
	return w, nil
}

func truncate(s string) string {
	if len(s) > maxReasonLength {
		return s[:maxReasonLength]
	}
	return s
}

// authentic checks the proof of origin over the raw body, before anything is
// parsed. Each provider has its own proof and its own secret: a hook never
// accepts the proof of the other forge.
func authentic(hook Hook, header http.Header, body []byte) bool {
	if len(hook.Secret) == 0 {
		return false
	}
	switch hook.Webhook.Spec.Provider {
	case v1alpha1.ProviderGitHub:
		mac := hmac.New(sha256.New, hook.Secret)
		mac.Write(body)
		return equal("sha256="+hex.EncodeToString(mac.Sum(nil)), header.Get("X-Hub-Signature-256"))
	case v1alpha1.ProviderGitLab:
		return equal(string(hook.Secret), header.Get("X-Gitlab-Token"))
	case v1alpha1.ProviderGeneric:
		mac := hmac.New(sha256.New, hook.Secret)
		mac.Write(body)
		sig := header.Get(signatureHeader(hook.Webhook.Spec.Generic))
		return equal(hex.EncodeToString(mac.Sum(nil)), strings.TrimPrefix(sig, "sha256="))
	}
	return false
}

func signatureHeader(g *v1alpha1.GenericSource) string {
	if g == nil || g.SignatureHeader == nil {
		return "X-Signature-256"
	}
	return *g.SignatureHeader
}

// equal compares in constant time, also for strings of different length: both
// are hashed first, so the comparison always sees 32 bytes.
func equal(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

func answer(w http.ResponseWriter, status int, body []byte) {
	if len(body) > 0 {
		w.Header().Set("Content-Type", "application/json")
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// fail answers with a short error and closes the connection, so a client that
// sent a bad request cannot keep it open.
func (h *handler) tryAgain(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "30")
	h.fail(w, http.StatusServiceUnavailable, "try again")
}

func (h *handler) fail(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Connection", "close")
	body, _ := json.Marshal(map[string]string{"error": text})
	answer(w, status, body)
}

const maxHeaderBytes = 64 << 10

// NewServer wraps a handler in a server that cuts a request that takes longer
// than the timeout to arrive, headers and body together. Zero means
// DefaultRequestTimeout.
func NewServer(h http.Handler, timeout time.Duration) *http.Server {
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	return &http.Server{
		Handler:           h,
		MaxHeaderBytes:    maxHeaderBytes,
		ReadHeaderTimeout: timeout,
		ReadTimeout:       timeout,
		WriteTimeout:      2 * timeout,
		IdleTimeout:       2 * timeout,
	}
}

// LimitListener closes a connection at once when max connections are already
// being served, so slow clients cannot take every slot.
func LimitListener(l net.Listener, max int) net.Listener {
	return &limited{Listener: l, slots: make(chan struct{}, max)}
}

type limited struct {
	net.Listener
	slots chan struct{}
}

func (l *limited) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		select {
		case l.slots <- struct{}{}:
			return &slotConn{Conn: c, release: func() { <-l.slots }}, nil
		default:
			_ = c.Close()
		}
	}
}

type slotConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *slotConn) Close() error {
	c.once.Do(c.release)
	return c.Conn.Close()
}

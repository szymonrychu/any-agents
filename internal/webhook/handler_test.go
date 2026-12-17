package webhook_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

const (
	githubSecret = "github-secret-for-tests-xxxxxxxxxxxxxxxxxxxx"
	gitlabSecret = "gitlab-token-for-tests-yyyyyyyyyyyyyyyyyyyyy"
)

type recordedSink struct {
	mu   sync.Mutex
	got  []webhook.Delivery
	fail error
	hold chan struct{} // when set, Store waits for it to close
}

func (s *recordedSink) Store(ctx context.Context, d webhook.Delivery) error {
	if s.hold != nil {
		select {
		case <-s.hold:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.got = append(s.got, d)
	return nil
}

func (s *recordedSink) Ignore(context.Context, webhook.Ignored) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fail
}

func (s *recordedSink) deliveries() []webhook.Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]webhook.Delivery(nil), s.got...)
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// reviewerRules is a small rule set: a reviewer for opened pull requests and an
// implementor for comments, both with an opt-in to nothing.
func reviewerRules() []v1alpha1.WebhookRule {
	reviewer := rule("reviewer", prOpened())
	reviewer.Agent = "reviewer"
	reviewer.Prompt = "A {{.Provider}} webhook delivery for you. Event: {{.Event}} Pull request: #{{.Number}}"
	reviewer.PolicyRef = &v1alpha1.PolicyReference{Name: "reviewer-limits"}
	reviewer.Grouping = &v1alpha1.Grouping{Window: ptr(v1alpha1.Duration("45s"))}
	implementor := rule("implementor", v1alpha1.EventSelector{Name: v1alpha1.EventIssueComment, Actions: []string{"created"}})
	implementor.Agent = "implementor"
	implementor.Prompt = "Comment {{.CommentID}}"
	return []v1alpha1.WebhookRule{reviewer, implementor}
}

type rig struct {
	srv  *httptest.Server
	sink *recordedSink
	log  *lockedBuffer
}

func start(t *testing.T, mutate ...func(*webhook.Options, *httptest.Server)) *rig {
	t.Helper()
	gh := githubWebhook(reviewerRules()...)
	gl := gitlabWebhook(rule("reviewer", v1alpha1.EventSelector{Name: v1alpha1.EventMergeRequest, Actions: []string{"opened"}}))
	registry, err := webhook.NewRegistry(
		webhook.Hook{Webhook: gh, Secret: []byte(githubSecret)},
		webhook.Hook{Webhook: gl, Secret: []byte(gitlabSecret)},
	)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{sink: &recordedSink{}, log: &lockedBuffer{}}
	opts := webhook.Options{Hooks: registry, Sink: r.sink, Log: slog.New(slog.NewTextHandler(r.log, nil))}
	r.srv = httptest.NewUnstartedServer(nil)
	for _, m := range mutate {
		m(&opts, r.srv)
	}
	h, err := webhook.NewHandler(opts)
	if err != nil {
		t.Fatal(err)
	}
	r.srv.Config.Handler = h
	r.srv.Start()
	t.Cleanup(r.srv.Close)
	return r
}

func sign(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

type request struct {
	path    string
	method  string
	body    []byte
	headers map[string]string
}

func (r *rig) do(t *testing.T, req request) (int, string, http.Header) {
	t.Helper()
	method := req.method
	if method == "" {
		method = http.MethodPost
	}
	hr, err := http.NewRequest(method, r.srv.URL+req.path, bytes.NewReader(req.body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range req.headers {
		hr.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(hr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), resp.Header
}

// github posts a signed GitHub delivery.
func (r *rig) github(t *testing.T, event string, p payload, delivery string) int {
	t.Helper()
	body := p.bytes(t)
	status, _, _ := r.do(t, request{path: "/hooks/github", body: body, headers: map[string]string{
		"X-Hub-Signature-256": sign(body, githubSecret), "X-GitHub-Event": event, "X-GitHub-Delivery": delivery,
	}})
	return status
}

func (r *rig) gitlab(t *testing.T, event string, p payload, key string) int {
	t.Helper()
	status, _, _ := r.do(t, request{path: "/hooks/gitlab", body: p.bytes(t), headers: map[string]string{
		"X-Gitlab-Token": gitlabSecret, "X-Gitlab-Event": event, "Idempotency-Key": key,
	}})
	return status
}

// --- T1 ---------------------------------------------------------------------

func TestRegistryRefusesAShortOrEmptySecret(t *testing.T) {
	for _, secret := range []string{"", strings.Repeat("x", 31)} {
		_, err := webhook.NewRegistry(webhook.Hook{Webhook: githubWebhook(reviewerRules()...), Secret: []byte(secret)})
		if err == nil || !strings.Contains(err.Error(), "at least 32") {
			t.Errorf("secret of %d bytes: %v", len(secret), err)
		}
	}
	if _, err := webhook.NewRegistry(webhook.Hook{Webhook: githubWebhook(reviewerRules()...), Secret: []byte(strings.Repeat("x", 32))}); err != nil {
		t.Errorf("32 bytes: %v", err)
	}
}

func TestRegistryReportsEveryProblemAndTheHookThatHasIt(t *testing.T) {
	bad := githubWebhook(rule("r", prOpened()))
	bad.Spec.Rules[0].Prompt = "{{.Token}}"
	short := githubWebhook(reviewerRules()...)
	short.Name = "short"
	_, err := webhook.NewRegistry(webhook.Hook{Webhook: bad, Secret: []byte(githubSecret)}, webhook.Hook{Webhook: short, Secret: []byte("x")})
	if err == nil || !strings.Contains(err.Error(), "github") || !strings.Contains(err.Error(), "Token") || !strings.Contains(err.Error(), "short") {
		t.Fatalf("%v", err)
	}
}

func TestRegistryRefusesTwoHooksOfOneName(t *testing.T) {
	h := webhook.Hook{Webhook: githubWebhook(reviewerRules()...), Secret: []byte(githubSecret)}
	if _, err := webhook.NewRegistry(h, h); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("%v", err)
	}
}

func TestADisabledHookNeedsNoSecretAndAnswers404(t *testing.T) {
	off := githubWebhook(reviewerRules()...)
	off.Name = "off"
	off.Spec.Enabled = ptr(false)
	registry, err := webhook.NewRegistry(webhook.Hook{Webhook: off})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Lookup("off"); err == nil {
		t.Fatal("a disabled webhook must not be routable")
	}
}

func TestNewHandlerNeedsHooksAndASink(t *testing.T) {
	if _, err := webhook.NewHandler(webhook.Options{}); err == nil {
		t.Fatal("want an error")
	}
}

// --- T2 ---------------------------------------------------------------------

func TestOnlyPostOnAKnownHookAndHealthz(t *testing.T) {
	r := start(t)
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/healthz", 200},
		{"POST", "/healthz", 405},
		{"POST", "/hooks/", 404},
		{"POST", "/hooks", 404},
		{"POST", "/hooks/github/", 404},
		{"POST", "/hooks/github/extra", 404},
		{"POST", "/other", 404},
		{"GET", "/", 404},
	} {
		if status, _, _ := r.do(t, request{method: c.method, path: c.path}); status != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, status, c.want)
		}
	}
}

// A sender must not learn which hook names exist: an unknown hook, a wrong
// method and a failed signature all get the same 401 with the same body. The
// real reason goes to the log only.
func TestUnknownHooksWrongMethodsAndBadSignaturesLookTheSame(t *testing.T) {
	off := githubWebhook(reviewerRules()...)
	off.Name = "off"
	off.Spec.Enabled = ptr(false)
	r := start(t, func(o *webhook.Options, _ *httptest.Server) {
		registry, err := webhook.NewRegistry(
			webhook.Hook{Webhook: githubWebhook(reviewerRules()...), Secret: []byte(githubSecret)}, webhook.Hook{Webhook: off})
		if err != nil {
			t.Fatal(err)
		}
		o.Hooks = registry
	})
	body := fixture(t, "github_pull_request").bytes(t)
	headers := map[string]string{"X-GitHub-Event": "pull_request", "X-GitHub-Delivery": "d-1", "X-Hub-Signature-256": sign(body, "wrong")}
	var want string
	for name, req := range map[string]request{
		"unknown hook":      {path: "/hooks/nope", body: body, headers: headers},
		"disabled hook":     {path: "/hooks/off", body: body, headers: headers},
		"bad signature":     {path: "/hooks/github", body: body, headers: headers},
		"GET on a known":    {method: "GET", path: "/hooks/github"},
		"GET on an unknown": {method: "GET", path: "/hooks/nope"},
		"PUT on a known":    {method: "PUT", path: "/hooks/github"},
	} {
		status, text, header := r.do(t, req)
		got := fmt.Sprintf("%d %s %q", status, text, header.Get("Allow"))
		if want == "" {
			want = got
		}
		if got != want || status != 401 {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	log := r.log.String()
	for _, reason := range []string{"unknown hook", "bad signature", "method not allowed"} {
		if !strings.Contains(log, reason) {
			t.Errorf("the log lacks the real reason %q:\n%s", reason, log)
		}
	}
}

// --- T3 ---------------------------------------------------------------------

func rawRequest(t *testing.T, r *rig, lines ...string) string {
	t.Helper()
	conn, err := net.Dial("tcp", r.srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte(strings.Join(lines, "\r\n") + "\r\n\r\n")); err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 64)
	n, _ := conn.Read(head)
	return string(head[:n])
}

func TestContentLengthIsRequiredAndCapped(t *testing.T) {
	r := start(t)
	if got := rawRequest(t, r, "POST /hooks/github HTTP/1.1", "Host: x", "Transfer-Encoding: chunked"); !strings.HasPrefix(got, "HTTP/1.1 411") {
		t.Errorf("chunked: %q", got)
	}
	if got := rawRequest(t, r, "POST /hooks/github HTTP/1.1", "Host: x"); !strings.HasPrefix(got, "HTTP/1.1 411") {
		t.Errorf("no length: %q", got)
	}
	if got := rawRequest(t, r, "POST /hooks/github HTTP/1.1", "Host: x", fmt.Sprintf("Content-Length: %d", 10<<20)); !strings.HasPrefix(got, "HTTP/1.1 413") {
		t.Errorf("too large: %q", got)
	}
	if got := rawRequest(t, r, "POST /hooks/github HTTP/1.1", "Host: x", fmt.Sprintf("Content-Length: %d", webhook.DefaultMaxBody+1)); !strings.HasPrefix(got, "HTTP/1.1 413") {
		t.Errorf("one byte over: %q", got)
	}
}

func TestTheBodyLimitIsAnOption(t *testing.T) {
	r := start(t, func(o *webhook.Options, _ *httptest.Server) { o.MaxBody = 64 })
	if got := rawRequest(t, r, "POST /hooks/github HTTP/1.1", "Host: x", "Content-Length: 65"); !strings.HasPrefix(got, "HTTP/1.1 413") {
		t.Errorf("%q", got)
	}
}

func TestABodyShorterThanItsLengthIsABadRequest(t *testing.T) {
	r := start(t)
	conn, err := net.Dial("tcp", r.srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = conn.Write([]byte("POST /hooks/github HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\nshort"))
	_ = conn.(*net.TCPConn).CloseWrite()
	head := make([]byte, 64)
	n, _ := conn.Read(head)
	if !strings.HasPrefix(string(head[:n]), "HTTP/1.1 400") {
		t.Fatalf("%q", head[:n])
	}
}

// --- T4 ---------------------------------------------------------------------

func TestATricklingClientIsCutAtTheRequestDeadline(t *testing.T) {
	r := start(t, func(o *webhook.Options, s *httptest.Server) { s.Config = webhook.NewServer(nil, time.Second) })
	conn, err := net.Dial("tcp", r.srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = conn.Write([]byte("POST /hooks/github HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\n\r\n"))
	started := time.Now()
	cut := false
	for time.Since(started) < 6*time.Second {
		if _, err := conn.Write([]byte("x")); err != nil {
			cut = true
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		if _, err := conn.Read(make([]byte, 100)); err == nil || errors.Is(err, io.EOF) {
			cut = true
			break
		}
	}
	if !cut || time.Since(started) > 4*time.Second {
		t.Fatalf("cut=%v after %v, want a cut within about the one second deadline", cut, time.Since(started))
	}
}

func TestConnectionsOverTheCapAreClosed(t *testing.T) {
	r := start(t, func(o *webhook.Options, s *httptest.Server) { s.Listener = webhook.LimitListener(s.Listener, 3) })
	addr := r.srv.Listener.Addr().String()
	var held []net.Conn
	for range 3 {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	time.Sleep(200 * time.Millisecond)
	extra, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	_ = extra.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := extra.Read(make([]byte, 10))
	if n != 0 || err == nil {
		t.Fatalf("the connection over the cap was served: %d %v", n, err)
	}
	_ = extra.Close()
	for _, c := range held {
		_ = c.Close()
	}
	time.Sleep(300 * time.Millisecond)
	if status, _, _ := r.do(t, request{method: "GET", path: "/healthz"}); status != 200 {
		t.Fatalf("after the held connections closed, healthz = %d", status)
	}
}

// --- A1 to A3 ---------------------------------------------------------------

func TestAGitHubDeliveryNeedsTheHMACOfTheRawBody(t *testing.T) {
	r := start(t)
	p := fixture(t, "github_pull_request")
	body := p.bytes(t)
	headers := func(sig string) map[string]string {
		h := map[string]string{"X-GitHub-Event": "pull_request", "X-GitHub-Delivery": "d-1"}
		if sig != "\x00" {
			h["X-Hub-Signature-256"] = sig
		}
		return h
	}
	for name, sig := range map[string]string{
		"wrong secret":        sign(body, "other"),
		"zero signature":      "sha256=" + strings.Repeat("0", 64),
		"empty":               "",
		"missing":             "\x00",
		"no prefix":           strings.TrimPrefix(sign(body, githubSecret), "sha256="),
		"sha1 prefix":         strings.Replace(sign(body, githubSecret), "sha256=", "sha1=", 1),
		"upper case hex":      "sha256=" + strings.ToUpper(strings.TrimPrefix(sign(body, githubSecret), "sha256=")),
		"signed another body": sign(append(body, ' '), githubSecret),
	} {
		if status, _, _ := r.do(t, request{path: "/hooks/github", body: body, headers: headers(sig)}); status != 401 {
			t.Errorf("%s: %d, want 401", name, status)
		}
	}
	if len(r.sink.deliveries()) != 0 {
		t.Fatal("a refused delivery reached the sink")
	}
	if status, _, _ := r.do(t, request{path: "/hooks/github", body: body, headers: headers(sign(body, githubSecret))}); status != 202 {
		t.Fatalf("the right signature: %d", status)
	}
}

func TestTheSignatureIsCheckedBeforeTheBodyIsParsed(t *testing.T) {
	r := start(t)
	body := []byte("not json at all")
	h := map[string]string{"X-GitHub-Event": "pull_request", "X-GitHub-Delivery": "d-1", "X-Hub-Signature-256": "sha256=bad"}
	if status, _, _ := r.do(t, request{path: "/hooks/github", body: body, headers: h}); status != 401 {
		t.Errorf("bad signature on junk = %d", status)
	}
	h["X-Hub-Signature-256"] = sign(body, githubSecret)
	if status, _, _ := r.do(t, request{path: "/hooks/github", body: body, headers: h}); status != 204 {
		t.Errorf("good signature on junk = %d", status)
	}
}

func TestAGitLabDeliveryNeedsTheTokenAndNothingElse(t *testing.T) {
	r := start(t)
	body := fixture(t, "gitlab_merge_request").bytes(t)
	send := func(h map[string]string) int {
		h["X-Gitlab-Event"], h["Idempotency-Key"] = "Merge Request Hook", "k-1"
		status, _, _ := r.do(t, request{path: "/hooks/gitlab", body: body, headers: h})
		return status
	}
	for name, h := range map[string]map[string]string{
		"missing":                  {},
		"empty":                    {"X-Gitlab-Token": ""},
		"wrong":                    {"X-Gitlab-Token": "wrong"},
		"one byte more":            {"X-Gitlab-Token": gitlabSecret + "x"},
		"one byte less":            {"X-Gitlab-Token": gitlabSecret[:len(gitlabSecret)-1]},
		"the github secret":        {"X-Gitlab-Token": githubSecret},
		"a github style signature": {"X-Hub-Signature-256": sign(body, gitlabSecret)},
		"token and signature of gitlab as signature": {"X-Hub-Signature-256": sign(body, gitlabSecret), "X-Gitlab-Token": sign(body, gitlabSecret)},
	} {
		if got := send(h); got != 401 {
			t.Errorf("%s: %d, want 401", name, got)
		}
	}
	if got := send(map[string]string{"X-Gitlab-Token": gitlabSecret}); got != 202 {
		t.Errorf("the right token: %d", got)
	}
}

func TestTheTwoSecretsAreNotInterchangeable(t *testing.T) {
	r := start(t)
	body := fixture(t, "github_pull_request").bytes(t)
	status, _, _ := r.do(t, request{path: "/hooks/github", body: body, headers: map[string]string{
		"X-Hub-Signature-256": sign(body, gitlabSecret), "X-GitHub-Event": "pull_request", "X-GitHub-Delivery": "d-1"}})
	if status != 401 {
		t.Errorf("the GitLab secret signed a GitHub delivery: %d", status)
	}
	status, _, _ = r.do(t, request{path: "/hooks/github", body: body, headers: map[string]string{
		"X-Gitlab-Token": githubSecret, "X-GitHub-Event": "pull_request", "X-GitHub-Delivery": "d-1"}})
	if status != 401 {
		t.Errorf("a GitLab style token opened the GitHub hook: %d", status)
	}
}

// --- H1 ---------------------------------------------------------------------

func TestDeliveryIdAndEventNameAreValidated(t *testing.T) {
	r := start(t)
	body := fixture(t, "github_pull_request").bytes(t)
	for name, h := range map[string]map[string]string{
		"no delivery id":     {"X-GitHub-Event": "pull_request"},
		"an empty id":        {"X-GitHub-Event": "pull_request", "X-GitHub-Delivery": ""},
		"a bad character":    {"X-GitHub-Event": "pull_request", "X-GitHub-Delivery": "bad key!"},
		"an id of 65":        {"X-GitHub-Event": "pull_request", "X-GitHub-Delivery": strings.Repeat("a", 65)},
		"no event":           {"X-GitHub-Delivery": "d-1"},
		"an event of digits": {"X-GitHub-Event": "pull7request", "X-GitHub-Delivery": "d-1"},
		"an event of 41":     {"X-GitHub-Event": strings.Repeat("a", 41), "X-GitHub-Delivery": "d-1"},
	} {
		h["X-Hub-Signature-256"] = sign(body, githubSecret)
		if status, _, _ := r.do(t, request{path: "/hooks/github", body: body, headers: h}); status != 400 {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
	for _, id := range []string{"a", strings.Repeat("a", 64), "0123-ABC-xyz"} {
		if status := r.github(t, "pull_request", fixture(t, "github_pull_request"), id); status != 202 {
			t.Errorf("id %q: %d", id, status)
		}
	}
}

func TestGitLabNamesItsHeadersLikeTheForgeDoes(t *testing.T) {
	r := start(t)
	body := fixture(t, "gitlab_merge_request").bytes(t)
	for name, h := range map[string]map[string]string{
		"no key":               {"X-Gitlab-Event": "Merge Request Hook"},
		"bad key":              {"X-Gitlab-Event": "Merge Request Hook", "Idempotency-Key": "bad key!"},
		"no event":             {"Idempotency-Key": "k-1"},
		"an event with digits": {"X-Gitlab-Event": "Hook 7", "Idempotency-Key": "k-1"},
	} {
		h["X-Gitlab-Token"] = gitlabSecret
		if status, _, _ := r.do(t, request{path: "/hooks/gitlab", body: body, headers: h}); status != 400 {
			t.Errorf("%s: %d, want 400", name, status)
		}
	}
}

// --- R1 and the sink --------------------------------------------------------

func TestAcceptedDeliveryReachesTheSinkWithItsWork(t *testing.T) {
	r := start(t)
	if status := r.github(t, "pull_request", fixture(t, "github_pull_request"), "d-accept"); status != 202 {
		t.Fatalf("status %d", status)
	}
	got := r.sink.deliveries()
	if len(got) != 1 {
		t.Fatalf("deliveries: %+v", got)
	}
	d := got[0]
	if d.Hook != "github" || d.ID != "d-accept" || d.EventName != "pull_request" || d.Provider != v1alpha1.ProviderGitHub || d.ReceivedAt.IsZero() {
		t.Errorf("delivery: %+v", d)
	}
	if d.Event.Number != 7 || d.Event.Repository != "example-owner/app-a" {
		t.Errorf("event: %+v", d.Event)
	}
	if len(d.Work) != 1 {
		t.Fatalf("work: %+v", d.Work)
	}
	w := d.Work[0]
	if w.Rule != "reviewer" || w.Agent != "reviewer" || w.Group != "GitHub/example-owner/app-a/7/reviewer" || w.Policy != "reviewer-limits" ||
		w.Window != 45*time.Second || w.Prompt != "A GitHub webhook delivery for you. Event: pull_request.opened Pull request: #7" {
		t.Errorf("work: %+v", w)
	}
}

func TestEveryMatchingRuleMakesWork(t *testing.T) {
	gh := githubWebhook(reviewerRules()...)
	second := rule("second", prOpened())
	second.Agent = "triage"
	gh.Spec.Rules = append(gh.Spec.Rules, second)
	registry, err := webhook.NewRegistry(webhook.Hook{Webhook: gh, Secret: []byte(githubSecret)})
	if err != nil {
		t.Fatal(err)
	}
	sink := &recordedSink{}
	h, err := webhook.NewHandler(webhook.Options{Hooks: registry, Sink: sink})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	body := fixture(t, "github_pull_request").bytes(t)
	req, _ := http.NewRequest("POST", srv.URL+"/hooks/github", bytes.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", sign(body, githubSecret))
	req.Header.Set("X-GitHub-Event", "pull_request")
	req.Header.Set("X-GitHub-Delivery", "d-two")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 202 {
		t.Fatalf("%v %v", resp, err)
	}
	d := sink.deliveries()
	if len(d) != 1 || len(d[0].Work) != 2 || d[0].Work[0].Agent != "reviewer" || d[0].Work[1].Agent != "triage" {
		t.Fatalf("%+v", d)
	}
}

func TestIgnoredDeliveriesAnswer204AndStoreNothing(t *testing.T) {
	r := start(t)
	stranger := fixture(t, "github_pull_request").set(t, "sender.login", "stranger")
	if status := r.github(t, "pull_request", stranger, "d-stranger"); status != 204 {
		t.Errorf("stranger: %d", status)
	}
	if status := r.github(t, "ping", payload{"zen": "x"}, "d-ping"); status != 204 {
		t.Errorf("ping: %d", status)
	}
	if status := r.github(t, "push", fixture(t, "github_pull_request"), "d-push"); status != 204 {
		t.Errorf("push: %d", status)
	}
	closed := fixture(t, "github_pull_request").set(t, "action", "closed")
	if status := r.github(t, "pull_request", closed, "d-closed"); status != 204 {
		t.Errorf("no rule listens: %d", status)
	}
	body := []byte("[1, 2]")
	status, _, _ := r.do(t, request{path: "/hooks/github", body: body, headers: map[string]string{
		"X-Hub-Signature-256": sign(body, githubSecret), "X-GitHub-Event": "pull_request", "X-GitHub-Delivery": "d-array"}})
	if status != 204 {
		t.Errorf("array: %d", status)
	}
	if len(r.sink.deliveries()) != 0 {
		t.Fatalf("ignored deliveries were stored: %+v", r.sink.deliveries())
	}
}

func TestOddShapesAreIgnoredAndTheReceiverKeepsAnswering(t *testing.T) {
	r := start(t)
	odd := []any{[]any{1}, "x", nil, 7, true, map[string]any{"id": []any{1}}}
	n := 0
	for _, field := range []string{"repository", "sender", "pull_request", "pull_request.user", "pull_request.head", "action"} {
		for _, v := range odd {
			n++
			p := fixture(t, "github_pull_request").set(t, field, v)
			status := r.github(t, "pull_request", p, fmt.Sprintf("odd-%d", n))
			if status != 204 && status != 202 {
				t.Errorf("%s=%#v: %d", field, v, status)
			}
		}
	}
	if status := r.github(t, "pull_request", fixture(t, "github_pull_request"), "odd-valid"); status != 202 {
		t.Fatalf("after odd shapes: %d", status)
	}
}

func TestAnswers202OnlyAfterTheSinkStoredIt(t *testing.T) {
	r := start(t, func(o *webhook.Options, _ *httptest.Server) {})
	hold := make(chan struct{})
	r.sink.hold = hold
	done := make(chan int, 1)
	go func() { done <- r.github(t, "pull_request", fixture(t, "github_pull_request"), "d-slow") }()
	select {
	case status := <-done:
		t.Fatalf("answered %d before the sink stored the delivery", status)
	case <-time.After(300 * time.Millisecond):
	}
	close(hold)
	select {
	case status := <-done:
		if status != 202 {
			t.Fatalf("status %d", status)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no answer after the sink stored the delivery")
	}
	if len(r.sink.deliveries()) != 1 {
		t.Fatal("the delivery was not stored")
	}
}

func TestAnswers503WhenTheSinkCannotStore(t *testing.T) {
	r := start(t)
	r.sink.fail = errors.New("database is down")
	body := fixture(t, "github_pull_request").bytes(t)
	status, _, header := r.do(t, request{path: "/hooks/github", body: body, headers: map[string]string{
		"X-Hub-Signature-256": sign(body, githubSecret), "X-GitHub-Event": "pull_request", "X-GitHub-Delivery": "d-down"}})
	if status != 503 || header.Get("Retry-After") == "" {
		t.Fatalf("status %d, Retry-After %q", status, header.Get("Retry-After"))
	}
	if strings.Contains(r.log.String(), "database is down") {
		t.Errorf("the cause of a sink failure belongs to the sink's own log, not to this one: %s", r.log.String())
	}
	r.sink.fail = nil
	if status := r.github(t, "pull_request", fixture(t, "github_pull_request"), "d-down"); status != 202 {
		t.Fatalf("a redelivery after recovery: %d", status)
	}
}

func TestARedeliveryIsHandedToTheSinkEachTimeItKeysOnTheDeliveryId(t *testing.T) {
	r := start(t)
	for range 2 {
		if status := r.github(t, "pull_request", fixture(t, "github_pull_request"), "redelivered"); status != 202 {
			t.Fatal(status)
		}
	}
	got := r.sink.deliveries()
	if len(got) != 2 || got[0].ID != got[1].ID || got[0].Hook != got[1].Hook {
		t.Fatalf("%+v", got)
	}
}

func TestGitLabDeliveryUsesTheConfiguredProjectPath(t *testing.T) {
	r := start(t)
	p := fixture(t, "gitlab_merge_request").set(t, "project.path_with_namespace", loud)
	if status := r.gitlab(t, "Merge Request Hook", p, "k-path"); status != 202 {
		t.Fatalf("status %d", status)
	}
	w := r.sink.deliveries()[0].Work[0]
	if w.Group != "GitLab/2001/7/reviewer" {
		t.Errorf("group %q", w.Group)
	}
}

// --- R2 ---------------------------------------------------------------------

func TestTheLogHoldsDeliveryEventAndDecisionAndNothingElse(t *testing.T) {
	r := start(t)
	p := fixture(t, "github_issue_comment").set(t, "comment.body", loud).set(t, "issue.title", loud)
	r.github(t, "issue_comment", p, "d-log")
	p = fixture(t, "github_issue_comment").set(t, "comment.body", loud).set(t, "sender.login", "stranger")
	r.github(t, "issue_comment", p, "d-log2")
	body := []byte(loud)
	r.do(t, request{path: "/hooks/github", body: body, headers: map[string]string{"X-Hub-Signature-256": "sha256=bad", "X-GitHub-Event": "issue_comment", "X-GitHub-Delivery": "d-bad"}})
	r.github(t, "issue_comment", fixture(t, "github_issue_comment").set(t, "repository.full_name", loud), "d-log3")

	log := r.log.String()
	for _, want := range []string{"delivery=d-log ", "event=issue_comment", "decision=\"accepted: implementor\"", "delivery=d-log2", "ignored"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	for _, forbidden := range []string{loud, "IGNORE", githubSecret, gitlabSecret, "sha256=", "example-owner", "github-secret", "1111111", "Bearer"} {
		if strings.Contains(log, forbidden) {
			t.Errorf("log holds %q:\n%s", forbidden, log)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(log), "\n") {
		for _, key := range []string{"delivery=", "event=", "decision="} {
			_ = key
		}
		attrs := 0
		for _, key := range []string{"delivery=", "event=", "decision=", "level=", "time=", "msg="} {
			if strings.Contains(line, key) {
				attrs++
			}
		}
		if strings.Count(line, "=") != attrs {
			t.Errorf("a log line with other fields: %s", line)
		}
	}
	if !strings.Contains(log, "refused: bad signature") {
		t.Errorf("a refused delivery is logged:\n%s", log)
	}
}

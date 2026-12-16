// Package matrix is the Matrix area of the contract: a client of the Matrix
// connector's API (api-contract of kagent-matrix-connector). The console stores
// nothing of what it passes through, because names of chats and people are
// chosen by strangers.
//
// Wiring: matrix.New(matrix.Options{...}) returns a *Client that implements
// contract.Matrix. Its values:
//
//   - BaseURL: the connector's API, e.g. http://kagent-matrix-connector.kagent.svc.cluster.local:8082/api/v1.
//   - Token: the service's own credential, a projected ServiceAccount token with
//     the audience kagent-matrix-connector-api (matrix.TokenFile reads the file on every call).
//   - Origins: our records of how a session began, for X-Actor-Started-By. Needed
//     for agents only; without it every agent is refused.
//   - Agents: "namespace/name" of the kagent agents that may use the matrix_*
//     operations (owner decision 140). It starts EMPTY: no agent may until it is listed.
//
// Who is asking is proved by the actor's own token (X-Actor-Token), which the
// connector checks itself; the console sends no name, kind or session of the
// actor. There are no background loops.
package matrix

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/signin"
)

// ErrOriginUnknown is what Origins answers for a session whose beginning is not
// in our records. The call is then refused: "unknown" must never look like "none".
var ErrOriginUnknown = errors.New("matrix: the origin of the session is not known")

// Origins tells how a kagent session began, from the console's own records.
type Origins interface {
	// StartedBy returns the ids of all sessions that led to the session, nearest
	// first; empty (and no error) for a session we know to have been started by a
	// person or a trigger. ErrOriginUnknown when we do not know.
	StartedBy(ctx context.Context, session string) ([]string, error)
}

// Options configure New.
type Options struct {
	BaseURL string
	// Token returns the ServiceAccount token of the console for the connector.
	Token func(ctx context.Context) (string, error)
	// Origins is nil when there are no records: every agent is then refused.
	Origins Origins
	// Agents is the list of agents that may use the Matrix operations, as "namespace/name".
	Agents []string
	// HTTPClient is the client used (a client with a timeout of 15 s when nil).
	HTTPClient *http.Client
	Logger     *slog.Logger
}

// Client implements contract.Matrix.
type Client struct {
	base    string
	token   func(ctx context.Context) (string, error)
	origins Origins
	agents  map[string]bool
	hc      *http.Client
	log     *slog.Logger
}

var _ contract.Matrix = (*Client)(nil)

const (
	maxResponse = 1 << 20
	// requestTimeout bounds one call to the connector.
	requestTimeout = 15 * time.Second
)

var (
	agentRef  = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*/[a-z0-9][a-z0-9.-]*$`)
	sessionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
)

// New checks the options and returns the client. It does not contact the connector.
func New(o Options) (*Client, error) {
	u, err := url.Parse(o.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("matrix: base URL %q is not an absolute http(s) URL", o.BaseURL)
	}
	if o.Token == nil {
		return nil, errors.New("matrix: no ServiceAccount token source")
	}
	c := &Client{base: strings.TrimSuffix(o.BaseURL, "/"), token: o.Token, origins: o.Origins, agents: map[string]bool{}, log: o.Logger}
	for _, a := range o.Agents {
		if !agentRef.MatchString(a) {
			return nil, fmt.Errorf("matrix: agent %q is not namespace/name", a)
		}
		c.agents[a] = true
	}
	if c.log == nil {
		c.log = slog.New(slog.DiscardHandler)
	}
	hc := &http.Client{Timeout: requestTimeout}
	if o.HTTPClient != nil {
		copied := *o.HTTPClient
		hc = &copied
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.hc = hc
	return c, nil
}

// TokenFile returns a token source that reads a projected ServiceAccount token
// from the file on every call, so a rotated token is picked up.
func TokenFile(path string) func(context.Context) (string, error) {
	return func(context.Context) (string, error) {
		b, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("matrix: reading the ServiceAccount token: %w", err)
		}
		return strings.TrimSpace(string(b)), nil
	}
}

// proof decides whether the actor may reach the connector and returns the
// headers that prove who it is: its own token, and for a session where it came from.
func (c *Client) proof(ctx context.Context) (http.Header, error) {
	a, ok := ops.ActorFrom(ctx)
	if !ok {
		return nil, ops.Unauthenticated("no authenticated actor")
	}
	h := http.Header{}
	switch a.Kind {
	case ops.ActorPerson, ops.ActorHelper:
	case ops.ActorAgent:
		if !c.agents[signin.AgentOf(a)] {
			return nil, ops.Forbidden("this agent is not allowed to use the Matrix operations")
		}
		started, err := c.startedBy(ctx, a)
		if err != nil {
			return nil, err
		}
		h.Set("X-Actor-Started-By", started)
	default:
		return nil, ops.Forbidden("only people, their helpers and listed agents may use the Matrix operations")
	}
	if a.Credential.IsZero() {
		return nil, ops.Forbidden("this call carries no credential that the Matrix connector could check")
	}
	if a.Credential.IsStale() {
		return nil, ops.Unavailable("the sign-in is being renewed, try again shortly")
	}
	h.Set("X-Actor-Token", a.Credential.Reveal())
	return h, nil
}

func (c *Client) startedBy(ctx context.Context, a ops.Actor) (string, error) {
	refused := ops.Forbidden("the origin of this session is not known, so the Matrix connector cannot be asked")
	session, ok := signin.SessionOf(a)
	if !ok || c.origins == nil {
		return "", refused
	}
	ids, err := c.origins.StartedBy(ctx, session)
	switch {
	case errors.Is(err, ErrOriginUnknown):
		return "", refused
	case err != nil:
		c.log.ErrorContext(ctx, "reading the origin of a session failed")
		return "", ops.Unavailable("the records of the sessions cannot be read")
	}
	for _, id := range ids {
		if !sessionID.MatchString(id) {
			return "", refused
		}
	}
	if len(ids) == 0 {
		return "none", nil
	}
	return strings.Join(ids, ","), nil
}

// call sends one request on behalf of the actor and decodes the answer into out.
func (c *Client) call(ctx context.Context, method, path string, query url.Values, in, out any) error {
	proof, err := c.proof(ctx)
	if err != nil {
		return err
	}
	return c.do(ctx, method, path, query, proof, in, out, false)
}

// do sends one request with the given headers and the ServiceAccount token. Only an alert
// gets the 429 as RateLimitedError.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, header http.Header, in, out any, alert bool) error {
	sa, err := c.token(ctx)
	if err != nil || sa == "" {
		c.log.ErrorContext(ctx, "no ServiceAccount token for the Matrix connector")
		return ops.Unavailable("the Matrix connector cannot be reached: no credential of the service")
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return ops.Internal()
		}
		body = bytes.NewReader(b)
	}
	target := c.base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return ops.Internal()
	}
	req.Header = header
	req.Header.Set("Authorization", "Bearer "+sa)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		// The error text may quote the request: log that it failed, nothing more.
		c.log.WarnContext(ctx, "the Matrix connector cannot be reached", "method", method)
		return ops.Unavailable("the Matrix connector cannot be reached")
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse {
		return ops.Unavailable("the Matrix connector gave an answer that could not be read")
	}
	if alert && resp.StatusCode == http.StatusTooManyRequests {
		return &RateLimitedError{After: retryAfter(resp.Header.Get("Retry-After"))}
	}
	if resp.StatusCode != http.StatusOK {
		return c.refusal(ctx, resp.StatusCode, raw)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return ops.Unavailable("the Matrix connector gave an answer that could not be read")
	}
	return nil
}

// refusal maps an error of the connector to ours. Its words are never passed on:
// they may carry names, so each case has a sentence of its own.
func (c *Client) refusal(ctx context.Context, status int, raw []byte) error {
	var e struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(raw, &e)
	switch e.Code {
	case "origin_required":
		return ops.Forbidden("the Matrix connector wants to know where this session came from")
	case "bad_request":
		return ops.Invalid("the Matrix connector did not accept the request")
	case "unauthenticated", "caller_not_allowed":
		c.log.ErrorContext(ctx, "the Matrix connector does not accept this service", "status", status, "code", e.Code)
		return ops.Unavailable("the Matrix connector does not accept this service")
	case "actor_unproven":
		return ops.Forbidden("the Matrix connector could not check who is asking")
	case "actor_not_allowed":
		return ops.Forbidden("the Matrix connector does not let this actor do this")
	case "chat_unknown":
		return ops.NotFound("no such chat")
	case "request_unknown":
		return ops.NotFound("no such request")
	case "changed":
		return ops.Conflict("it changed since it was shown; read it again and send its new seen value", nil)
	case "already_decided":
		return ops.Conflict("the request was decided already", nil)
	case "chat_never":
		return ops.Conflict("this chat can never be allowed", nil)
	case "managed_in_git":
		return ops.ManagedByCode("this is managed in git")
	case "no_agent":
		return ops.Invalid("no agent is named by the call, the chat or the connector")
	case "agent_missing":
		return ops.Invalid("the named agent does not exist")
	case "bad_pick":
		return ops.Invalid("the pick does not name a candidate")
	case "rate_limited":
		return ops.LimitReached("the Matrix connector is busy, try again later")
	case "owner_room_unset":
		return ErrOwnerRoomUnset
	case "owner_room_unusable":
		return ErrOwnerRoomUnusable
	case "key_reused":
		return ops.Conflict("the idempotency key was used for another message", nil)
	}
	if status >= 500 {
		return ops.Unavailable("the Matrix connector is not available")
	}
	c.log.ErrorContext(ctx, "the Matrix connector gave an answer we do not know", "status", status, "code", e.Code)
	return ops.Internal()
}

func roomPath(room string) (string, error) {
	if len(room) < 2 || len(room) > 255 || room[0] != '!' || strings.ContainsAny(room, "/\\ \x00\r\n") {
		return "", ops.Invalid("room_id must be a Matrix room id such as !abc:example.com")
	}
	return "/chats/" + url.PathEscape(room), nil
}

func requestPath(id int) (string, error) {
	if id < 1 {
		return "", ops.Invalid("id must be a request id")
	}
	return "/requests/" + strconv.Itoa(id), nil
}

func pageQuery(p ops.Page, state string) url.Values {
	q := url.Values{}
	if state != "" {
		q.Set("state", state)
	}
	if p.Limit != 0 {
		q.Set("limit", strconv.Itoa(int(p.Limit)))
	}
	if p.Cursor != "" {
		q.Set("cursor", p.Cursor)
	}
	return q
}

// MatrixChatList implements contract.Matrix.
func (c *Client) MatrixChatList(ctx context.Context, in contract.MatrixChatListIn) (ops.List[contract.MatrixChat], error) {
	var out struct {
		Items      []chatDTO `json:"items"`
		NextCursor string    `json:"nextCursor"`
	}
	if err := c.call(ctx, http.MethodGet, "/chats", pageQuery(in.Page, string(in.State)), nil, &out); err != nil {
		return ops.List[contract.MatrixChat]{}, err
	}
	items := make([]contract.MatrixChat, 0, len(out.Items))
	for _, d := range out.Items {
		items = append(items, d.chat())
	}
	return ops.List[contract.MatrixChat]{Items: items, NextCursor: out.NextCursor}, nil
}

// MatrixChatGet implements contract.Matrix.
func (c *Client) MatrixChatGet(ctx context.Context, in contract.MatrixChatIn) (contract.MatrixChat, error) {
	p, err := roomPath(in.RoomID)
	if err != nil {
		return contract.MatrixChat{}, err
	}
	var d chatDTO
	if err := c.call(ctx, http.MethodGet, p, nil, nil, &d); err != nil {
		return contract.MatrixChat{}, err
	}
	return d.chat(), nil
}

// MatrixChatAllow implements contract.Matrix.
func (c *Client) MatrixChatAllow(ctx context.Context, in contract.MatrixChatAllowIn) (contract.MatrixChatResult, error) {
	p, err := roomPath(in.RoomID)
	if err != nil {
		return contract.MatrixChatResult{}, err
	}
	body := allowBody{Seen: in.Seen, Trigger: string(in.Trigger)}
	if in.AgentRef != nil {
		body.AgentRef = &agentRefDTO{Namespace: in.AgentRef.Namespace, Name: in.AgentRef.Name}
	}
	var out chatResultDTO
	if err := c.call(ctx, http.MethodPost, p+"/allow", nil, body, &out); err != nil {
		return contract.MatrixChatResult{}, err
	}
	return contract.MatrixChatResult{Result: contract.MatrixResult(out.Result), Item: out.Item.chat()}, nil
}

// MatrixChatBlock implements contract.Matrix.
func (c *Client) MatrixChatBlock(ctx context.Context, in contract.MatrixChatBlockIn) (contract.MatrixChatResult, error) {
	p, err := roomPath(in.RoomID)
	if err != nil {
		return contract.MatrixChatResult{}, err
	}
	var out chatResultDTO
	if err := c.call(ctx, http.MethodPost, p+"/block", nil, seenBody{Seen: in.Seen}, &out); err != nil {
		return contract.MatrixChatResult{}, err
	}
	return contract.MatrixChatResult{Result: contract.MatrixResult(out.Result), Item: out.Item.chat()}, nil
}

// MatrixRequestList implements contract.Matrix.
func (c *Client) MatrixRequestList(ctx context.Context, in contract.MatrixRequestListIn) (ops.List[contract.MatrixRequest], error) {
	var out struct {
		Items      []requestDTO `json:"items"`
		NextCursor string       `json:"nextCursor"`
	}
	if err := c.call(ctx, http.MethodGet, "/requests", pageQuery(in.Page, string(in.State)), nil, &out); err != nil {
		return ops.List[contract.MatrixRequest]{}, err
	}
	items := make([]contract.MatrixRequest, 0, len(out.Items))
	for _, d := range out.Items {
		items = append(items, d.request())
	}
	return ops.List[contract.MatrixRequest]{Items: items, NextCursor: out.NextCursor}, nil
}

// MatrixRequestGet implements contract.Matrix.
func (c *Client) MatrixRequestGet(ctx context.Context, in contract.MatrixRequestIn) (contract.MatrixRequest, error) {
	p, err := requestPath(in.ID)
	if err != nil {
		return contract.MatrixRequest{}, err
	}
	var d requestDTO
	if err := c.call(ctx, http.MethodGet, p, nil, nil, &d); err != nil {
		return contract.MatrixRequest{}, err
	}
	return d.request(), nil
}

// MatrixRequestApprove implements contract.Matrix.
func (c *Client) MatrixRequestApprove(ctx context.Context, in contract.MatrixRequestApproveIn) (contract.MatrixRequestResult, error) {
	p, err := requestPath(in.ID)
	if err != nil {
		return contract.MatrixRequestResult{}, err
	}
	var out requestResultDTO
	if err := c.call(ctx, http.MethodPost, p+"/approve", nil, approveBody{Seen: in.Seen, Pick: in.Pick}, &out); err != nil {
		return contract.MatrixRequestResult{}, err
	}
	return contract.MatrixRequestResult{Result: contract.MatrixResult(out.Result), Item: out.Item.request()}, nil
}

// MatrixRequestReject implements contract.Matrix.
func (c *Client) MatrixRequestReject(ctx context.Context, in contract.MatrixRequestRejectIn) (contract.MatrixRequestResult, error) {
	p, err := requestPath(in.ID)
	if err != nil {
		return contract.MatrixRequestResult{}, err
	}
	var out requestResultDTO
	if err := c.call(ctx, http.MethodPost, p+"/reject", nil, seenBody{Seen: in.Seen}, &out); err != nil {
		return contract.MatrixRequestResult{}, err
	}
	return contract.MatrixRequestResult{Result: contract.MatrixResult(out.Result), Item: out.Item.request()}, nil
}

// The refusals of POST /alerts that no retry cures until a setting of the connector changes.
var (
	ErrOwnerRoomUnset    = errors.New("matrix: the connector has no owner room")
	ErrOwnerRoomUnusable = errors.New("matrix: the owner room cannot be used by the connector")
)

// RateLimitedError is the 429 of the connector; After is its Retry-After.
type RateLimitedError struct{ After time.Duration }

func (e *RateLimitedError) Error() string { return "matrix: the connector's alert limit is reached" }

func retryAfter(v string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 1 {
		return time.Minute
	}
	return time.Duration(n) * time.Second
}

// The states POST /alerts answers with.
const (
	AlertQueued = "Queued"
	AlertSent   = "Sent"
	AlertFailed = "Failed"
)

// SendAlert posts one alert into the owner room with the ServiceAccount token alone. It is no
// operation and has no way to carry an actor token. The same key and body post nothing again and
// answer with the present state.
func (c *Client) SendAlert(ctx context.Context, key, text, link string) (string, error) {
	h := http.Header{}
	h.Set("Idempotency-Key", key)
	var out struct {
		State string `json:"state"`
	}
	body := struct {
		Text string `json:"text"`
		Link string `json:"link"`
	}{text, link}
	if err := c.do(ctx, http.MethodPost, "/alerts", nil, h, body, &out, true); err != nil {
		return "", err
	}
	return out.State, nil
}

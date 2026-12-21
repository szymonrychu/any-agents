package rooms

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Outcome is what an any-messages call means for the row that asked for it.
type Outcome int

// The outcomes: Done and Taken settle the row, Gone and Refused end a member, Failed is terminal with
// an error, and Retry leaves the row for the next pass.
const (
	Done Outcome = iota
	Taken
	Gone
	Refused
	Failed
	Retry
)

const tenantHeader = "X-Any-Messages-Tenant"

// Client calls the HTTP API of any-messages; HTTP carries the bearer token of the service identity.
type Client struct {
	URL  string
	HTTP *http.Client
}

func (c Client) do(ctx context.Context, tenant, method, path string, body any, special map[int]Outcome) (Outcome, string) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.URL, "/")+path, rd)
	if err != nil {
		return Failed, err.Error()
	}
	req.Header.Set(tenantHeader, tenant)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Retry, err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	text, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
	code := resp.StatusCode
	if o, ok := special[code]; ok && code >= 300 {
		return o, string(text)
	}
	switch {
	case code >= 200 && code < 300:
		return Done, ""
	case code >= 500:
		return Retry, string(text)
	default:
		return Failed, resp.Status + ": " + string(text)
	}
}

func channelPath(name string, rest ...string) string {
	return "/api/v1/channels/" + url.PathEscape(name) + strings.Join(rest, "")
}

// Create makes the channel, or finds the one this service made before; a name someone else holds is Taken.
func (c Client) Create(ctx context.Context, tenant, name, topic string, membersOnly bool) (Outcome, string) {
	return c.do(ctx, tenant, http.MethodPost, "/api/v1/channels", map[string]any{"name": name, "topic": topic, "members_only": membersOnly},
		map[int]Outcome{http.StatusConflict: Taken})
}

// SetTopic replaces the topic of a channel of this service.
func (c Client) SetTopic(ctx context.Context, tenant, name, topic string) (Outcome, string) {
	return c.do(ctx, tenant, http.MethodPatch, channelPath(name), map[string]string{"topic": topic}, nil)
}

// Unarchive opens an archived channel of this service again; one that is open is Done.
func (c Client) Unarchive(ctx context.Context, tenant, name string) (Outcome, string) {
	return c.do(ctx, tenant, http.MethodPost, channelPath(name, "/unarchive"), nil, map[int]Outcome{http.StatusConflict: Done})
}

// Post posts body on a channel of this service; a repeated key returns the first message.
func (c Client) Post(ctx context.Context, tenant, name, body, key string) (Outcome, string) {
	return c.do(ctx, tenant, http.MethodPost, channelPath(name, "/messages"), map[string]string{"body": body, "idempotency_key": key}, nil)
}

// Invite adds a session to the channel; an unknown session is Gone and one the channel refuses is Refused.
func (c Client) Invite(ctx context.Context, tenant, name, session, trigger string) (Outcome, string) {
	return c.do(ctx, tenant, http.MethodPost, channelPath(name, "/members"), map[string]string{"session": session, "trigger": trigger},
		map[int]Outcome{http.StatusNotFound: Gone, http.StatusForbidden: Refused})
}

// Remove takes a session out of the channel; one that is not in it is Done.
func (c Client) Remove(ctx context.Context, tenant, name, session string) (Outcome, string) {
	return c.do(ctx, tenant, http.MethodDelete, channelPath(name, "/members/", url.PathEscape("session:"+session)), nil,
		map[int]Outcome{http.StatusNotFound: Done})
}

// Archive archives the channel; one that is archived is Done.
func (c Client) Archive(ctx context.Context, tenant, name string) (Outcome, string) {
	return c.do(ctx, tenant, http.MethodPost, channelPath(name, "/archive"), nil, map[int]Outcome{http.StatusConflict: Done})
}

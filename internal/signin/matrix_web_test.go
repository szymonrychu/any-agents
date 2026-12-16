package signin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/matrix"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// connector is a Matrix connector that keeps the tokens it was shown.
type connector struct {
	srv    *httptest.Server
	mu     sync.Mutex
	tokens []string
}

func newConnector(t *testing.T) *connector {
	c := &connector{}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.tokens = append(c.tokens, r.Header.Get("X-Actor-Token"))
		c.mu.Unlock()
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *connector) client(t *testing.T) *matrix.Client {
	m, err := matrix.New(matrix.Options{BaseURL: c.srv.URL, Token: func(context.Context) (string, error) { return "service", nil }})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func (c *connector) seen() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string{}, c.tokens...)
}

type matrixOnly struct {
	contract.Unimplemented
	client *matrix.Client
}

func (m matrixOnly) MatrixChatList(ctx context.Context, in contract.MatrixChatListIn) (ops.List[contract.MatrixChat], error) {
	return m.client.MatrixChatList(ctx, in)
}

func TestAWebLoginReachesMatrixWithItsIDTokenAndAnEndedOneIsToldToTryAgain(t *testing.T) {
	w := newWeb(t)
	w.login(t, "/")
	resp, body := w.do(t, "GET", "/api/v1/matrix/chats", nil)
	tokens := w.Matrix.seen()
	if resp.StatusCode != 200 || len(tokens) != 1 {
		t.Fatalf("matrix_chat_list = %d %s, the connector saw %d tokens", resp.StatusCode, body, len(tokens))
	}
	var claims jwt.MapClaims
	if _, _, err := jwt.NewParser().ParseUnverified(tokens[0], &claims); err != nil {
		t.Fatalf("the connector got %q", tokens[0])
	}
	if iss, _ := claims.GetIssuer(); iss != w.Iss.URL {
		t.Fatalf("the token is not the ID token of the login: %v", claims)
	}
	if strings.Contains(body, tokens[0]) || strings.Contains(w.Logs.String(), tokens[0]) {
		t.Fatal("the ID token leaked into an answer or the log")
	}

	w.Iss.SetDown(true)
	w.Clock.Advance(75 * time.Second) // past the end of the ID token, within the skew
	resp, body = w.do(t, "GET", "/api/v1/matrix/chats", nil)
	if resp.StatusCode != 503 || resp.Header.Get("Retry-After") == "" || len(w.Matrix.seen()) != 1 {
		t.Fatalf("past the end = %d %v %s, the connector saw %d tokens", resp.StatusCode, resp.Header, body, len(w.Matrix.seen()))
	}
}

package gatelink

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

const (
	TimeHeader      = "X-Gate-Time"
	SignatureHeader = "X-Gate-Signature"
	MinKey          = 32

	window      = 60 * time.Second
	readTimeout = 70 * time.Second
	maxRequest  = 64 << 10
	maxAnswer   = 64 << 20

	fileGet  = "/change_file_get"
	blobGet  = "/change_blob_get"
	patchGet = "/change_patch_get"
	headGet  = "/forge_head_get"
	forgeNew = "/forge_change_make"
)

type Reads interface {
	ChangeFileGet(context.Context, contract.ChangeFileIn) (contract.FileDiff, error)
	ChangeBlobGet(context.Context, contract.ChangeBlobIn) (contract.Blob, error)
	ChangePatchGet(context.Context, contract.ChangePatchIn) (contract.Patch, error)
	ForgeHeadGet(context.Context, gitgate.HeadIn) (gitgate.Head, error)
	ForgeChange(context.Context, gitgate.ForgeChangeIn) (gitgate.ForgeChangeOut, error)
}

func Sign(r *http.Request, key string, body []byte, at time.Time) {
	sec := strconv.FormatInt(at.Unix(), 10)
	r.Header.Set(TimeHeader, sec)
	r.Header.Set(SignatureHeader, hex.EncodeToString(mac(key, r.Method, r.URL.RequestURI(), sec, body)))
}

func mac(key, method, uri, sec string, body []byte) []byte {
	sum := sha256.Sum256(body)
	h := hmac.New(sha256.New, []byte(key))
	h.Write([]byte(strings.Join([]string{method, uri, hex.EncodeToString(sum[:]), sec}, "\n")))
	return h.Sum(nil)
}

func signed(r *http.Request, key string, body []byte) bool {
	sec := r.Header.Get(TimeHeader)
	unix, err := strconv.ParseInt(sec, 10, 64)
	if err != nil || len(key) < MinKey || time.Since(time.Unix(unix, 0)).Abs() > window {
		return false
	}
	sent, err := hex.DecodeString(r.Header.Get(SignatureHeader))
	return err == nil && hmac.Equal(sent, mac(key, r.Method, r.RequestURI, sec, body))
}

func Handler(key string, reads Reads, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("POST "+fileGet, answer(reads.ChangeFileGet, log))
	mux.Handle("POST "+blobGet, answer(reads.ChangeBlobGet, log))
	mux.Handle("POST "+patchGet, answer(reads.ChangePatchGet, log))
	mux.Handle("POST "+headGet, answer(reads.ForgeHeadGet, log))
	mux.Handle("POST "+forgeNew, answer(reads.ForgeChange, log))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
		if err != nil || !signed(r, key, body) {
			write(w, http.StatusUnauthorized, ops.Envelope(ops.Unauthenticated("the request is not signed by the service")))
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		mux.ServeHTTP(w, r)
	})
}

func answer[In, Out any](read func(context.Context, In) (Out, error), log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in In
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			write(w, http.StatusBadRequest, ops.Envelope(ops.Invalid("the request cannot be read")))
			return
		}
		out, err := read(r.Context(), in)
		if err != nil {
			e, cause := ops.FromError(err)
			if cause != nil {
				log.Error("read of a change", "path", r.URL.Path, "err", transcript.Mask(cause.Error()))
			}
			write(w, e.HTTPStatus(), ops.Envelope(e))
			return
		}
		write(w, http.StatusOK, out)
	})
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type Client struct{ URL, Key string }

var direct = &http.Client{Timeout: readTimeout,
	Transport:     &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext, MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func call[Out any](ctx context.Context, c *Client, path string, in any) (Out, error) {
	var out Out
	if c == nil {
		return out, ops.Unavailable("no push gate is configured, so the content of changes cannot be shown")
	}
	away := ops.Unavailable("the push gate does not answer, so the content of changes cannot be shown; the list of changes and decisions still work")
	body, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return out, away
	}
	Sign(r, c.Key, body, time.Now())
	resp, err := direct.Do(r)
	if err != nil {
		return out, away
	}
	defer func() { _ = resp.Body.Close() }()
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer))
	switch resp.StatusCode {
	case http.StatusOK:
		if dec.Decode(&out) != nil {
			return out, away
		}
		return out, nil
	case http.StatusUnauthorized:
		return out, ops.Unavailable("the push gate does not accept the requests of this service: check that both have the same key and time")
	}
	var e ops.ErrorBody
	if dec.Decode(&e) != nil || e.Error == nil {
		return out, away
	}
	return out, e.Error
}

type Changes struct {
	*gitgate.Records
	Gate *Client
}

var _ contract.Changes = Changes{}

func (c Changes) ChangeFileGet(ctx context.Context, in contract.ChangeFileIn) (contract.FileDiff, error) {
	return call[contract.FileDiff](ctx, c.Gate, fileGet, in)
}

func (c Changes) ChangeBlobGet(ctx context.Context, in contract.ChangeBlobIn) (contract.Blob, error) {
	return call[contract.Blob](ctx, c.Gate, blobGet, in)
}

func (c Changes) ChangePatchGet(ctx context.Context, in contract.ChangePatchIn) (contract.Patch, error) {
	return call[contract.Patch](ctx, c.Gate, patchGet, in)
}

// ForgeHeadGet asks the gate, which holds the credentials, for a head at the forge.
func (c *Client) ForgeHeadGet(ctx context.Context, in gitgate.HeadIn) (gitgate.Head, error) {
	return call[gitgate.Head](ctx, c, headGet, in)
}

// ForgeChange asks the gate to hold the content of a pull request or merge request for an approval.
func (c *Client) ForgeChange(ctx context.Context, in gitgate.ForgeChangeIn) (gitgate.ForgeChangeOut, error) {
	return call[gitgate.ForgeChangeOut](ctx, c, forgeNew, in)
}

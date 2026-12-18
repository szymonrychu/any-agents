package gatelink_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/gatelink"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store/storetest"
)

type reads struct{}

func (reads) ChangeFileGet(_ context.Context, in contract.ChangeFileIn) (contract.FileDiff, error) {
	if in.ID != "1" {
		return contract.FileDiff{}, ops.NotFound("change %s does not exist", in.ID)
	}
	return contract.FileDiff{File: contract.ChangeFile{Path: in.Path}}, nil
}

func (reads) ChangeBlobGet(_ context.Context, in contract.ChangeBlobIn) (contract.Blob, error) {
	return contract.Blob{Path: in.Path, Side: in.Side}, nil
}

func (reads) ChangePatchGet(context.Context, contract.ChangePatchIn) (contract.Patch, error) {
	return contract.Patch{}, io.ErrUnexpectedEOF
}

func (reads) ForgeHeadGet(context.Context, gitgate.HeadIn) (gitgate.Head, error) {
	return gitgate.Head{}, nil
}

func (reads) ForgeChange(context.Context, gitgate.ForgeChangeIn) (gitgate.ForgeChangeOut, error) {
	return gitgate.ForgeChangeOut{}, nil
}

func TestTheGateAnswersOnlySignedReadsAndTheListWorksWithoutIt(t *testing.T) {
	key, quiet := strings.Repeat("k", 32), slog.New(slog.DiscardHandler)
	var sent *http.Request
	var body string
	h := gatelink.Handler(key, reads{}, quiet)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		sent, body = r.Clone(context.Background()), string(b)
		r.Body = io.NopCloser(strings.NewReader(body))
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()
	records := gitgate.NewRecords(storetest.New(t), nil)
	changes := gatelink.Changes{Records: records, Gate: &gatelink.Client{URL: srv.URL, Key: key}}
	ctx := t.Context()
	if f, err := changes.ChangeFileGet(ctx, contract.ChangeFileIn{ID: "1", Path: "a b/ä?.go"}); err != nil || f.File.Path != "a b/ä?.go" {
		t.Fatalf("file = %+v, err %v", f, err)
	}
	good, goodBody := sent, body
	if _, err := changes.ChangeFileGet(ctx, contract.ChangeFileIn{ID: "2"}); codeOf(err) != ops.CodeNotFound {
		t.Errorf("an unknown change: %v", err)
	}
	if b, err := changes.ChangeBlobGet(ctx, contract.ChangeBlobIn{ID: "1", Path: "x", Side: contract.SideOld}); err != nil || b.Side != contract.SideOld {
		t.Errorf("blob = %+v, err %v", b, err)
	}
	if _, err := changes.ChangePatchGet(ctx, contract.ChangePatchIn{ID: "1"}); codeOf(err) != ops.CodeInternal || strings.Contains(err.Error(), "EOF") {
		t.Errorf("a failure inside the gate: %v", err)
	}

	try := func(change func(*http.Request), body string) int {
		r := httptest.NewRequest(good.Method, good.RequestURI, strings.NewReader(body))
		r.Header = good.Header.Clone()
		change(r)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if got := try(func(*http.Request) {}, goodBody); got != 200 {
		t.Fatalf("the request as it was sent = %d", got)
	}
	for name, got := range map[string]int{
		"no signature":    try(func(r *http.Request) { r.Header.Del(gatelink.SignatureHeader) }, goodBody),
		"another time":    try(func(r *http.Request) { r.Header.Set(gatelink.TimeHeader, "1") }, goodBody),
		"another body":    try(func(*http.Request) {}, strings.Replace(goodBody, "1", "2", 1)),
		"another method":  try(func(r *http.Request) { r.Method = "PUT" }, goodBody),
		"another path":    try(func(r *http.Request) { r.RequestURI = "/change_blob_get"; r.URL.Path = "/change_blob_get" }, goodBody),
		"another query":   try(func(r *http.Request) { r.RequestURI += "?x=1"; r.URL.RawQuery = "x=1" }, goodBody),
		"another key":     try(func(r *http.Request) { gatelink.Sign(r, strings.Repeat("x", 32), []byte(goodBody), time.Now()) }, goodBody),
		"older than 60 s": try(func(r *http.Request) { gatelink.Sign(r, key, []byte(goodBody), time.Now().Add(-61*time.Second)) }, goodBody),
		"from the future": try(func(r *http.Request) { gatelink.Sign(r, key, []byte(goodBody), time.Now().Add(62*time.Second)) }, goodBody),
	} {
		if got != http.StatusUnauthorized {
			t.Errorf("%s = %d", name, got)
		}
	}
	for _, path := range []string{"/approval_decide", "/change_comment_add", "/change_list", "/", "/metrics"} {
		r := httptest.NewRequest("POST", path, strings.NewReader("{}"))
		gatelink.Sign(r, key, []byte("{}"), time.Now())
		w := httptest.NewRecorder()
		if h.ServeHTTP(w, r); w.Code != http.StatusNotFound {
			t.Errorf("a signed %s = %d", path, w.Code)
		}
	}

	foreign := gatelink.Changes{Records: records, Gate: &gatelink.Client{URL: srv.URL, Key: strings.Repeat("x", 32)}}
	if _, err := foreign.ChangeFileGet(ctx, contract.ChangeFileIn{ID: "1"}); codeOf(err) != ops.CodeUnavailable {
		t.Errorf("with the wrong key the person is told to sign in: %v", err)
	}
	srv.Close()
	if _, err := changes.ChangeFileGet(ctx, contract.ChangeFileIn{ID: "1"}); codeOf(err) != ops.CodeUnavailable || !strings.Contains(err.Error(), "gate") {
		t.Errorf("the gate is away: %v", err)
	}
	if _, err := changes.ChangeList(ctx, contract.ChangeListIn{}); err != nil {
		t.Errorf("the list without the gate: %v", err)
	}
}

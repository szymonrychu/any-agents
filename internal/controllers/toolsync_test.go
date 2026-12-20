package controllers_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/upstream"
)

func TestToolSyncPushesOnePutPerServerAndAFailedServerDoesNotStopTheOthers(t *testing.T) {
	var mu sync.Mutex
	got := map[string]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var in map[string]any
		_ = json.Unmarshal(body, &in)
		mu.Lock()
		got[r.Method+" "+r.URL.Path] = in
		mu.Unlock()
		if r.URL.Path == "/api/v1/tools/broken" {
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)
	reader := upstream.SkillsReader{URL: srv.URL, HTTP: &http.Client{Transport: bearer{}}}
	push := controllers.NewToolSync(controllers.ToolSyncOptions{
		Catalogue: func(context.Context) ([]contract.CatalogueTool, error) {
			return []contract.CatalogueTool{
				{Server: "any-agents", Name: "run_get", Description: "Get a run", Formerly: []string{"run_fetch"}},
				{Server: "any-agents", Name: "run_list", Description: "List runs", Formerly: []string{}},
				{Server: "broken", Name: "x"},
				{Server: "sdd", Name: "spec_get", Description: "reads"},
			}, nil
		},
		Sync: reader.ToolSync,
		Log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err := push.Pass(t.Context()); err == nil {
		t.Fatal("the failed server was not reported")
	}
	if len(got) != 3 {
		t.Fatalf("calls = %v", got)
	}
	tools := got["PUT /api/v1/tools/any-agents"]["tools"].([]any)
	first := tools[0].(map[string]any)
	if len(tools) != 2 || first["name"] != "run_get" || first["description"] != "Get a run" || first["formerly"].([]any)[0] != "run_fetch" {
		t.Errorf("any-agents body = %v", got["PUT /api/v1/tools/any-agents"])
	}
	if got["PUT /api/v1/tools/sdd"] == nil {
		t.Error("sdd was not synced after the broken server")
	}
}

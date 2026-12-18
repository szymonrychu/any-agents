package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/gitgate"
)

func TestMain(m *testing.M) {
	gitgate.HookMain()
	os.Exit(m.Run())
}

func TestTheDevelopmentServiceHasSomethingInEachArea(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() { err := run(ctx, "127.0.0.1:0", "127.0.0.1:0", pw); _ = pw.CloseWithError(io.EOF); done <- err }()
	buf := make([]byte, 500)
	n, err := pr.Read(buf)
	if err != nil {
		t.Fatalf("it did not start: %v", <-done)
	}
	base := regexp.MustCompile(`http://[0-9.:]+`).FindString(string(buf[:n]))
	for path, least := range map[string]int{"/runs": 8, "/sessions": 5, "/agents": 3, "/webhooks": 1, "/deliveries": 3, "/schedules": 1} {
		resp, err := http.Get(base + "/api/v1" + path)
		if err != nil {
			t.Fatal(err)
		}
		var out struct{ Items []any }
		_ = json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		if len(out.Items) < least {
			t.Errorf("%s has %d items, want %d or more", path, len(out.Items), least)
		}
	}
	get := func(path string) (out map[string]any) {
		resp, err := http.Get(base + "/api/v1" + path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s = %d %v", path, resp.StatusCode, out)
		}
		return out
	}
	kinds, forced := map[any]int{}, 0
	for _, v := range get("/approvals?state=pending")["items"].([]any) {
		a := v.(map[string]any)
		if kinds[a["kind"]]++; a["kind"] == "forge" {
			c := get("/changes/" + a["change_id"].(string))
			if len(c["commits"].([]any)) != 2 || len(c["files"].([]any)) != 2 {
				t.Errorf("the held forge call = %v", c)
			}
			continue
		}
		if a["kind"] != "push" {
			continue
		}
		c := get("/changes/" + a["change_id"].(string))
		if c["force"] == true {
			lost := c["lost"].(map[string]any)
			if lost["count"] != 2.0 || lost["foreign"] != 1.0 {
				t.Errorf("the held force push = %v", c)
			}
			if r := get("/changes/" + a["change_id"].(string) + "/patch?range=true"); r["patch"] == "" {
				t.Errorf("the range diff = %v", r)
			}
			forced++
			continue
		}
		warnings, _ := c["warnings"].([]any)
		hidden := c["hidden"].(map[string]any)["places"].([]any)
		if len(c["files"].([]any)) != 5 || len(warnings) == 0 || len(hidden) != 1 {
			t.Errorf("the held push = %v", c)
		}
		lfs, unchecked := false, false
		for _, f := range c["files"].([]any) {
			if l, ok := f.(map[string]any)["lfs"].(map[string]any); ok && l["old_size"] != nil && l["new_size"] != nil {
				lfs = true
			}
		}
		for _, w := range warnings {
			unchecked = unchecked || w.(map[string]any)["code"] == "not_scanned" && w.(map[string]any)["path"] == "assets/shared.txt"
		}
		if !lfs || !unchecked {
			t.Errorf("the held push shows no LFS file with both sizes (%v) or no unchecked object (%v): %v", lfs, unchecked, c)
		}
		if d := get("/changes/" + a["change_id"].(string) + "/file?path=queue/lease.go"); len(d["hunks"].([]any)) == 0 {
			t.Errorf("the diff = %v", d)
		}
	}
	if kinds["push"] != 2 || kinds["tool"] != 1 || forced != 1 || kinds["forge"] != 2 {
		t.Errorf("approvals = %v", kinds)
	}
	old := get("/approvals?state=superseded")["items"].([]any)
	if len(old) != 1 || old[0].(map[string]any)["kind"] != "push" {
		t.Fatalf("superseded = %v", old)
	}
	resp, err := http.Post(base+"/api/v1/approvals/"+old[0].(map[string]any)["id"].(string)+"/decision", "application/json", strings.NewReader(`{"decision":"approve","expected_head":"x","acknowledge_hidden":true}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode == 200 {
		t.Error("the superseded push could be approved")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

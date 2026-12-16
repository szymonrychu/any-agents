package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"testing"
	"time"
)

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
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

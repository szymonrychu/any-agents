package app_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestTheMetricsServerRefusesHugeHeaders(t *testing.T) {
	r := newWorld(t, 4).start(t, nil)
	req, _ := http.NewRequest("GET", "http://"+r.MetricsAddr().String()+"/metrics", nil)
	req.Header.Set("X-Pad", strings.Repeat("a", 70<<10))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
		t.Fatalf("70 KiB of header = %d", resp.StatusCode)
	}
}

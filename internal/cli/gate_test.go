package cli_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/cli"
)

func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

func gateCommand(t *testing.T, ctx context.Context) (git, internal, metrics string, done chan error) {
	t.Helper()
	kubeconfig := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(kubeconfig, []byte("apiVersion: v1\nkind: Config\nclusters: [{name: c, cluster: {server: 'http://127.0.0.1:1'}}]\ncontexts: [{name: c, context: {cluster: c}}]\ncurrent-context: c\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	internal, metrics = freePort(t), freePort(t)
	for k, v := range map[string]string{"KUBECONFIG": kubeconfig, "GATE_KEY": strings.Repeat("k", 32), "GATE_DIR": t.TempDir(), "GATE_LISTEN": "127.0.0.1:0",
		"GATE_INTERNAL_LISTEN": internal, "METRICS_LISTEN": metrics, "OWNER_ISSUER": "", "OWNER_SUBJECT": ""} {
		t.Setenv(brand.EnvPrefix+k, v)
	}
	addr := make(chan net.Addr, 1)
	cmd := cli.NewRootCmd(cli.WithOnListen(func(a net.Addr) { addr <- a }))
	cmd.SetArgs([]string{"gate"})
	cmd.SetErr(io.Discard)
	done = make(chan error, 1)
	go func() { done <- cmd.ExecuteContext(ctx) }()
	select {
	case a := <-addr:
		return a.String(), internal, metrics, done
	case err := <-done:
		done <- err
		return "", "", "", done
	case <-time.After(time.Minute):
		t.Fatal("the gate does not listen")
	}
	return
}

func TestTheGateCommandIsAloneAndEndsWithAnErrorWhenAnotherTakesOver(t *testing.T) {
	configure(t)
	ctx, stop := context.WithCancel(t.Context())
	git, internal, metrics, done := gateCommand(t, ctx)
	if git == "" {
		t.Fatal(<-done)
	}
	get := func(url string) (int, string) {
		resp, err := http.Get("http://" + url)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	for url, want := range map[string]int{git + "/forge.example.com/o/a/info/refs?service=git-upload-pack": 401, git + "/metrics": 404, internal + "/change_file_get": 401,
		internal + "/metrics": 401, metrics + "/healthz": 200, metrics + "/readyz": 200} {
		if code, _ := get(url); code != want {
			t.Errorf("%s = %d, want %d", url, code, want)
		}
	}
	if code, text := get(metrics + "/metrics"); code != 200 || !strings.Contains(text, "any_agents_gate_refresh_failures_total") {
		t.Errorf("metrics = %d %s", code, text)
	}
	if _, _, _, second := gateCommand(t, ctx); true {
		if err := <-second; cli.ExitCode(err) != 1 || !strings.Contains(fmt.Sprint(err), "another gate") {
			t.Fatalf("a second gate: %v", err)
		}
	}
	stop()
	if err := <-done; err != nil {
		t.Fatalf("a stop is no error: %v", err)
	}

	git, _, _, done = gateCommand(t, t.Context())
	if git == "" {
		t.Fatal(<-done)
	}
	other, err := pgx.Connect(t.Context(), os.Getenv(brand.EnvPrefix+"DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close(context.Background()) }()
	killer, err := pgx.Connect(t.Context(), os.Getenv(brand.EnvPrefix+"DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = killer.Close(context.Background()) }()
	taken := make(chan error, 1)
	go func() {
		_, err := other.Exec(t.Context(), "SELECT pg_advisory_lock(hashtextextended($1, 0))", brand.Name+":git-gate")
		taken <- err
	}()
	time.Sleep(200 * time.Millisecond)
	if _, err := killer.Exec(t.Context(), "SELECT pg_terminate_backend(pid) FROM pg_locks WHERE locktype = 'advisory' AND granted AND database = (SELECT oid FROM pg_database WHERE datname = current_database())"); err != nil {
		t.Fatal(err)
	}
	if err := <-taken; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if cli.ExitCode(err) != 1 || !strings.Contains(fmt.Sprint(err), "another gate") {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(40 * time.Second):
		t.Fatal("the gate goes on next to another one")
	}
}

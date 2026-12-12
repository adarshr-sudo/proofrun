package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/adarshr-sudo/proofrun/internal/api"
	"github.com/adarshr-sudo/proofrun/internal/repo"
	"github.com/adarshr-sudo/proofrun/internal/runner"
	"github.com/adarshr-sudo/proofrun/internal/store"
)

func newServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	srv := &api.Server{
		Store:      st,
		Cache:      &repo.Cache{Root: filepath.Join(dir, "cache")},
		DefaultTTL: 5 * time.Second,
		RunnerFor: func(backend, image string) (runner.Runner, error) {
			return runner.Host{}, nil
		},
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, st
}

func post(t *testing.T, ts *httptest.Server, body map[string]any) (*http.Response, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	resp, err := http.Post(ts.URL+"/v1/sessions", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	b, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("decode %q: %v", b, err)
	}
	return resp, out
}

func TestRunSucceeds(t *testing.T) {
	ts, _ := newServer(t)
	resp, out := post(t, ts, map[string]any{
		"repo": t.TempDir(), "task": "echo hello", "backend": "host",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %v", resp.StatusCode, out)
	}
	if out["status"] != "succeeded" {
		t.Fatalf("status = %v, want succeeded", out["status"])
	}
	if out["exit_code"].(float64) != 0 {
		t.Fatalf("exit = %v, want 0", out["exit_code"])
	}

	logResp, err := http.Get(ts.URL + "/v1/sessions/" + out["id"].(string) + "/logs")
	if err != nil {
		t.Fatalf("logs: %v", err)
	}
	defer logResp.Body.Close()
	logs, _ := io.ReadAll(logResp.Body)
	if !bytes.Contains(logs, []byte("hello")) {
		t.Fatalf("log missing output: %q", logs)
	}
}

func TestRunFailsWithNonZeroExit(t *testing.T) {
	ts, _ := newServer(t)
	resp, out := post(t, ts, map[string]any{
		"repo": t.TempDir(), "task": "exit 3", "backend": "host",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if out["status"] != "failed" {
		t.Fatalf("status = %v, want failed", out["status"])
	}
	if out["exit_code"].(float64) != 3 {
		t.Fatalf("exit = %v, want 3", out["exit_code"])
	}
}

func TestTTLKillsLongTask(t *testing.T) {
	ts, _ := newServer(t)
	start := time.Now()
	_, out := post(t, ts, map[string]any{
		"repo": t.TempDir(), "task": "sleep 30", "backend": "host", "ttl_seconds": 1,
	})
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("ttl did not apply: took %s", elapsed)
	}
	if out["status"] != "killed" {
		t.Fatalf("status = %v, want killed", out["status"])
	}
}

func TestMissingTaskIsRejected(t *testing.T) {
	ts, _ := newServer(t)
	resp, _ := post(t, ts, map[string]any{"repo": t.TempDir()})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestUnknownBackendIsRejected(t *testing.T) {
	ts, _ := newServer(t)
	srv := &api.Server{
		Store:      mustStore(t),
		Cache:      &repo.Cache{Root: filepath.Join(t.TempDir(), "cache")},
		DefaultTTL: time.Second,
		RunnerFor: func(backend, image string) (runner.Runner, error) {
			return nil, os.ErrInvalid
		},
	}
	ts2 := httptest.NewServer(srv.Handler())
	defer ts2.Close()

	resp, _ := post(t, ts2, map[string]any{"repo": t.TempDir(), "task": "true", "backend": "nope"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	_ = ts
}

func mustStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

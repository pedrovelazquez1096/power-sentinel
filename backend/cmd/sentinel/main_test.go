package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunServesHealthzAndWritesUPSFiles(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{
		"DRY_RUN_EMAIL":     "true",
		"PUBLIC_URL":        "http://localhost",
		"HTTP_PORT":         "0",
		"STATE_FILE":        filepath.Join(dir, "data", "state.json"),
		"UPS_DIR":           filepath.Join(dir, "ups"),
		"STORAGE_WAITS_FOR": "127.0.0.1:9", // nothing listens: refused at once
	}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- run(ctx, lookup, ready) }()

	var addr string
	select {
	case addr = <-ready:
	case err := <-done:
		t.Fatalf("run exited early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("not ready")
	}
	resp, err := http.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("healthz status %d", resp.StatusCode)
	}
	for _, n := range []string{"compute.dev", "storage.dev"} {
		b, err := os.ReadFile(filepath.Join(dir, "ups", n))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "ups.status: OL") {
			t.Fatalf("%s: %q", n, b)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return")
	}
}

// A restored overdue shutdown must not publish LB before a heartbeat can
// arrive, and the used grace is written to disk at once (crash loops).
func TestRunRestoredShutdownPublishesOnBatteryAndPersistsGrace(t *testing.T) {
	dir := t.TempDir()
	stateFile := filepath.Join(dir, "data", "state.json")
	if err := os.MkdirAll(filepath.Dir(stateFile), 0o700); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	released := time.Now().Add(-50 * time.Minute).UTC().Format(time.RFC3339)
	saved := `{"version":1,"state":"SHUTDOWN_STORAGE","outage_started_at":"` + start + `","compute_released_at":"` + released + `"}`
	if err := os.WriteFile(stateFile, []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"DRY_RUN_EMAIL":     "true",
		"PUBLIC_URL":        "http://localhost",
		"HTTP_PORT":         "0",
		"STATE_FILE":        stateFile,
		"UPS_DIR":           filepath.Join(dir, "ups"),
		"STORAGE_WAITS_FOR": "127.0.0.1:9", // nothing listens: refused at once
	}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- run(ctx, lookup, ready) }()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("run exited early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("not ready")
	}
	for _, n := range []string{"compute.dev", "storage.dev"} {
		b, err := os.ReadFile(filepath.Join(dir, "ups", n))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "ups.status: OB\n") {
			t.Fatalf("%s during restore grace: %q", n, b)
		}
	}
	b, err := os.ReadFile(stateFile)
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		State            string `json:"state"`
		RestoreGraceUsed bool   `json:"restore_grace_used"`
	}
	if err := json.Unmarshal(b, &p); err != nil || p.State != "SHUTDOWN_STORAGE" || !p.RestoreGraceUsed {
		t.Fatalf("state file %s (err %v)", b, err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return")
	}
}

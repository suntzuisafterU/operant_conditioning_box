package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"box_server/internal/handlers"
	"box_server/internal/hwlock"
	"box_server/internal/runner"
)

func newTestMux(t *testing.T) *http.ServeMux {
	t.Helper()
	rm := runner.NewRunManager(t.TempDir(), "", nil, "", nil)
	lock := hwlock.New()
	h := handlers.New(rm, lock, "", "", "", "", nil)
	return buildMux(h)
}

func TestBuildMuxRoutesRegistered(t *testing.T) {
	mux := newTestMux(t)

	tests := []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/identity"},
		{method: http.MethodPost, path: "/run"},
		{method: http.MethodPost, path: "/script"},
		{method: http.MethodGet, path: "/status"},
		{method: http.MethodDelete, path: "/run"},
		{method: http.MethodPost, path: "/prime"},
		{method: http.MethodPost, path: "/update"},
		{method: http.MethodGet, path: "/health"},
		{method: http.MethodGet, path: "/videos"},
		{method: http.MethodGet, path: "/videos/abc123"},
	}

	for _, tc := range tests {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		_, pattern := mux.Handler(req)
		if pattern == "" {
			t.Fatalf("expected route %s %s to be registered", tc.method, tc.path)
		}
	}
}

func TestBuildMuxMethodGuards(t *testing.T) {
	mux := newTestMux(t)

	tests := []struct {
		method string
		path   string
	}{
		{method: http.MethodPut, path: "/identity"},
		{method: http.MethodGet, path: "/run"},
		{method: http.MethodPost, path: "/status"},
		{method: http.MethodPatch, path: "/health"},
	}

	for _, tc := range tests {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected 405 for %s %s, got %d", tc.method, tc.path, rec.Code)
		}
	}
}

func TestParseConfigDefaults(t *testing.T) {
	cfg := parseConfig(nil)

	if cfg.port != 8000 {
		t.Fatalf("expected default port 8000, got %d", cfg.port)
	}
	if cfg.host != "0.0.0.0" {
		t.Fatalf("expected default host 0.0.0.0, got %q", cfg.host)
	}
	if cfg.iface == "" {
		t.Fatal("expected non-empty default interface")
	}
	if cfg.videoCapBytes != 10*1024*1024*1024 {
		t.Fatalf("expected default video cap 10 GiB, got %d", cfg.videoCapBytes)
	}
}

func TestParseConfigVideoCapAcceptsSuffixes(t *testing.T) {
	cases := []struct {
		arg  string
		want int64
	}{
		{"500M", 500 * 1024 * 1024},
		{"2G", 2 * 1024 * 1024 * 1024},
		{"5GiB", 5 * 1024 * 1024 * 1024},
		{"1024", 1024},
	}
	for _, tc := range cases {
		t.Run(tc.arg, func(t *testing.T) {
			cfg := parseConfig([]string{"--video-cap-bytes", tc.arg})
			if cfg.videoCapBytes != tc.want {
				t.Errorf("got %d, want %d", cfg.videoCapBytes, tc.want)
			}
		})
	}
}

func TestParseConfigOverrides(t *testing.T) {
	cfg := parseConfig([]string{
		"--port", "9090",
		"--host", "127.0.0.1",
		"--script-path", "/tmp/test.py",
		"--data-dir", "/tmp/data",
		"--interface", "wlan0",
	})

	if cfg.port != 9090 {
		t.Fatalf("expected port 9090, got %d", cfg.port)
	}
	if cfg.host != "127.0.0.1" {
		t.Fatalf("expected host override, got %q", cfg.host)
	}
	if cfg.scriptPath != "/tmp/test.py" {
		t.Fatalf("expected script path override, got %q", cfg.scriptPath)
	}
	if cfg.dataDir != "/tmp/data" {
		t.Fatalf("expected data dir override, got %q", cfg.dataDir)
	}
	if cfg.iface != "wlan0" {
		t.Fatalf("expected interface override, got %q", cfg.iface)
	}
}

func TestResolveScriptPathPicksFirstExisting(t *testing.T) {
	tmpDir := t.TempDir()
	first := filepath.Join(tmpDir, "missing.py")
	second := filepath.Join(tmpDir, "main_box_control.py")

	if err := os.WriteFile(second, []byte("print('ok')"), 0644); err != nil {
		t.Fatalf("failed to write temp script: %v", err)
	}

	got := resolveScriptPath([]string{first, second})
	want, err := filepath.Abs(second)
	if err != nil {
		t.Fatalf("failed to get abs path: %v", err)
	}

	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestResolveScriptPathNoMatches(t *testing.T) {
	got := resolveScriptPath([]string{"/definitely/not/found.py"})
	if got != "" {
		t.Fatalf("expected empty path when no candidates exist, got %q", got)
	}
}

func TestDeriveRepoRoot(t *testing.T) {
	got := deriveRepoRoot("/home/pi/RATS/src/main_box_control.py")
	if got != "/home/pi/RATS" {
		t.Fatalf("expected repo root /home/pi/RATS, got %q", got)
	}
}

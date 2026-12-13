package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"box_server/internal/config"
	"box_server/internal/hwlock"
	"box_server/internal/runner"
	"box_server/internal/updater"
	"box_server/internal/videos"
)

// newTestHandlers creates a Handlers with a fresh HWLock for use in tests.
func newTestHandlers(t *testing.T, iface string) (*Handlers, *runner.RunManager, *hwlock.HWLock) {
	t.Helper()
	tmpDir := t.TempDir()
	rm := runner.NewRunManager(tmpDir, "", nil, "", nil)
	lock := hwlock.New()
	h := New(rm, lock, iface, "", "", "", nil)
	return h, rm, lock
}

type fakeUpdater struct {
	result *updater.Result
	err    error
}

func (f fakeUpdater) Update(branch string) (*updater.Result, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.result, nil
}

func TestHealthCheck(t *testing.T) {
	h, _, _ := newTestHandlers(t, "")

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	h.HealthCheck(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}

	var resp map[string]string
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp["status"] != "ok" {
		t.Errorf("expected status 'ok', got '%s'", resp["status"])
	}
}

func TestGetIdentity(t *testing.T) {
	if _, err := os.Stat("/sys/class/net/eth0/address"); os.IsNotExist(err) {
		t.Skip("eth0 interface not available")
	}

	tmpDir := t.TempDir()
	rm := runner.NewRunManager(tmpDir, "", nil, "", nil)
	lock := hwlock.New()
	h := New(rm, lock, "eth0", "", "", "", nil)

	req := httptest.NewRequest(http.MethodGet, "/identity", nil)
	rec := httptest.NewRecorder()

	h.GetIdentity(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp config.Identity
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp.MAC == "" {
		t.Error("expected non-empty MAC address")
	}
	// Name is the OS hostname; should be non-empty on a configured box.
	if want, _ := os.Hostname(); want != "" && resp.Name == "" {
		t.Errorf("expected non-empty Name (hostname)")
	}
}

func TestGetStatusNotRunning(t *testing.T) {
	h, _, _ := newTestHandlers(t, "")

	req := httptest.NewRequest(http.MethodGet, "/status", nil)
	rec := httptest.NewRecorder()

	h.GetStatus(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}

	var resp runner.StatusResult
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp.Running {
		t.Error("expected running to be false")
	}
}

func TestStopRunNotRunning(t *testing.T) {
	h, _, _ := newTestHandlers(t, "")

	req := httptest.NewRequest(http.MethodDelete, "/run", nil)
	rec := httptest.NewRecorder()

	h.StopRun(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", rec.Code)
	}
}

func TestStartRun(t *testing.T) {
	h, rm, _ := newTestHandlers(t, "")

	body := bytes.NewBufferString(`{"command": "sleep 10"}`)
	req := httptest.NewRequest(http.MethodPost, "/run", body)
	rec := httptest.NewRecorder()

	h.StartRun(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp RunResponse
	json.NewDecoder(rec.Body).Decode(&resp)
	if !resp.Success {
		t.Error("expected success to be true")
	}
	if resp.PID == 0 {
		t.Error("expected non-zero PID")
	}

	// Clean up - stop the running process
	rm.Stop()
}

func TestRunScript(t *testing.T) {
	tmpDir := t.TempDir()
	srcRoot := filepath.Join(tmpDir, "src")
	if err := os.MkdirAll(srcRoot, 0o755); err != nil {
		t.Fatalf("failed to create src root: %v", err)
	}
	scriptPath := filepath.Join(srcRoot, "hardware_sanity.py")
	if err := os.WriteFile(scriptPath, []byte("print('ok')"), 0o644); err != nil {
		t.Fatalf("failed to write script: %v", err)
	}

	rm := runner.NewRunManager(tmpDir, "", nil, "", nil)
	lock := hwlock.New()
	h := New(rm, lock, "eth0", "", srcRoot, "", nil)

	body := bytes.NewBufferString(`{"script":"hardware_sanity.py","args":"--quick"}`)
	req := httptest.NewRequest(http.MethodPost, "/script", body)
	rec := httptest.NewRecorder()

	h.RunScript(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp RunResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if !strings.Contains(resp.FullCommand, "hardware_sanity.py") {
		t.Fatalf("expected script path in full command, got %q", resp.FullCommand)
	}
	if !strings.Contains(resp.FullCommand, "--quick") {
		t.Fatalf("expected args in full command, got %q", resp.FullCommand)
	}

	rm.Stop()
}

func TestRunScriptRejectsTraversal(t *testing.T) {
	tmpDir := t.TempDir()
	srcRoot := filepath.Join(tmpDir, "src")
	if err := os.MkdirAll(srcRoot, 0o755); err != nil {
		t.Fatalf("failed to create src root: %v", err)
	}

	rm := runner.NewRunManager(tmpDir, "", nil, "", nil)
	lock := hwlock.New()
	h := New(rm, lock, "eth0", "", srcRoot, "", nil)

	body := bytes.NewBufferString(`{"script":"../secrets.py","args":""}`)
	req := httptest.NewRequest(http.MethodPost, "/script", body)
	rec := httptest.NewRecorder()

	h.RunScript(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestStartRunReturnsErrorWhenControlScriptExitsImmediately(t *testing.T) {
	tmpDir := t.TempDir()
	scriptPath := filepath.Join(tmpDir, "main_box_control.py")
	script := "#!/usr/bin/env python3\nimport sys\nprint('usage: bad args')\nsys.exit(2)\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("failed to write script: %v", err)
	}

	rm := runner.NewRunManager(tmpDir, scriptPath, nil, "", nil)
	lock := hwlock.New()
	h := New(rm, lock, "eth0", "", tmpDir, "", nil)

	body := bytes.NewBufferString(`{"command": "five_choice broken"}`)
	req := httptest.NewRequest(http.MethodPost, "/run", body)
	rec := httptest.NewRecorder()

	h.StartRun(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "exited immediately") {
		t.Fatalf("expected immediate exit error, got %s", rec.Body.String())
	}
}

func TestStartRunAlreadyRunning(t *testing.T) {
	h, rm, _ := newTestHandlers(t, "")

	// Start first run
	body1 := bytes.NewBufferString(`{"command": "sleep 10"}`)
	req1 := httptest.NewRequest(http.MethodPost, "/run", body1)
	rec1 := httptest.NewRecorder()
	h.StartRun(rec1, req1)

	if rec1.Code != http.StatusOK {
		t.Fatalf("first run failed: %s", rec1.Body.String())
	}

	// Try to start second run — should be blocked by hardware lock
	body2 := bytes.NewBufferString(`{"command": "sleep 5"}`)
	req2 := httptest.NewRequest(http.MethodPost, "/run", body2)
	rec2 := httptest.NewRecorder()
	h.StartRun(rec2, req2)

	if rec2.Code != http.StatusConflict {
		t.Errorf("expected status 409, got %d", rec2.Code)
	}

	// Clean up
	rm.Stop()
}

// --- Hardware lock contention tests ---

func TestStartRunBlockedByExternalLockHolder(t *testing.T) {
	h, _, lock := newTestHandlers(t, "")

	// Simulate another endpoint holding the hardware lock
	if err := lock.TryAcquire("flash LEDs"); err != nil {
		t.Fatalf("pre-acquire failed: %v", err)
	}

	body := bytes.NewBufferString(`{"command": "sleep 5"}`)
	req := httptest.NewRequest(http.MethodPost, "/run", body)
	rec := httptest.NewRecorder()

	h.StartRun(rec, req)

	if rec.Code != http.StatusConflict {
		t.Errorf("expected status 409 when hardware is locked, got %d", rec.Code)
	}

	var resp map[string]string
	json.NewDecoder(rec.Body).Decode(&resp)
	if !strings.Contains(resp["detail"], "hardware is busy") {
		t.Errorf("expected 'hardware is busy' in error detail, got: %s", resp["detail"])
	}
	if !strings.Contains(resp["detail"], "flash LEDs") {
		t.Errorf("expected error to mention holder 'flash LEDs', got: %s", resp["detail"])
	}

	lock.Release()
}

func TestHWLockReleasedAfterProcessExits(t *testing.T) {
	h, _, lock := newTestHandlers(t, "")

	// Start a short-lived process
	body := bytes.NewBufferString(`{"command": "sleep 1"}`)
	req := httptest.NewRequest(http.MethodPost, "/run", body)
	rec := httptest.NewRecorder()
	h.StartRun(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("start run failed: %s", rec.Body.String())
	}

	// Lock should be held immediately after start
	held, _, _ := lock.Status()
	if !held {
		t.Error("expected hardware lock to be held while process runs")
	}

	// Wait for the short process to exit and the background goroutine to release the lock
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		held, _, _ = lock.Status()
		if !held {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	held, _, _ = lock.Status()
	if held {
		t.Error("expected hardware lock to be released after process exits")
	}
}

func TestHWLockReleasedAfterStop(t *testing.T) {
	h, _, lock := newTestHandlers(t, "")

	// Start a long-lived process
	body := bytes.NewBufferString(`{"command": "sleep 60"}`)
	req := httptest.NewRequest(http.MethodPost, "/run", body)
	rec := httptest.NewRecorder()
	h.StartRun(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("start run failed: %s", rec.Body.String())
	}

	// Lock should be held
	held, _, _ := lock.Status()
	if !held {
		t.Error("expected hardware lock to be held")
	}

	// Stop the run
	stopReq := httptest.NewRequest(http.MethodDelete, "/run", nil)
	stopRec := httptest.NewRecorder()
	h.StopRun(stopRec, stopReq)

	if stopRec.Code != http.StatusOK {
		t.Errorf("expected status 200 for stop, got %d", stopRec.Code)
	}

	// Wait a moment for the background goroutine to release the lock
	time.Sleep(100 * time.Millisecond)

	held, _, _ = lock.Status()
	if held {
		t.Error("expected hardware lock to be released after stop")
	}
}

func TestUpdateServer(t *testing.T) {
	h, _, _ := newTestHandlers(t, "")
	h.updater = fakeUpdater{
		result: &updater.Result{
			Success:       true,
			Message:       "Repository updated; Go server binary changed and restart has been scheduled",
			RepoChanged:   true,
			ServerChanged: true,
			Restarting:    true,
			CommitBefore:  "old",
			CommitAfter:   "new",
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/update", nil)
	rec := httptest.NewRecorder()
	h.UpdateServer(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp UpdateResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if !resp.Success || !resp.ServerChanged || !resp.Restarting {
		t.Fatalf("unexpected update response: %+v", resp)
	}
}

func TestUpdateServerError(t *testing.T) {
	h, _, _ := newTestHandlers(t, "")
	h.updater = fakeUpdater{err: errors.New("pull failed")}

	req := httptest.NewRequest(http.MethodPost, "/update", nil)
	rec := httptest.NewRecorder()
	h.UpdateServer(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d", rec.Code)
	}
}

func TestRunScriptUploadRunsContentAndCleansUp(t *testing.T) {
	tmpDir := t.TempDir()
	srcRoot := filepath.Join(tmpDir, "src")
	if err := os.MkdirAll(srcRoot, 0o755); err != nil {
		t.Fatalf("failed to create src root: %v", err)
	}

	rm := runner.NewRunManager(tmpDir, "", nil, "", nil)
	lock := hwlock.New()
	h := New(rm, lock, "eth0", "", srcRoot, "", nil)

	body := bytes.NewBufferString(`{"script":"temp_diag.py","args":"","script_content":"print('diag')"}`)
	req := httptest.NewRequest(http.MethodPost, "/script", body)
	rec := httptest.NewRecorder()

	h.RunScript(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp RunResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if !resp.Success {
		t.Fatal("expected success true")
	}
	if !strings.Contains(resp.FullCommand, "temp_diag.py") {
		t.Fatalf("expected script name in full command, got %q", resp.FullCommand)
	}

	// Wait for cleanup: file should be removed after process exits (signaled by lock release)
	destPath := filepath.Join(srcRoot, "temp_diag.py")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		held, _, _ := lock.Status()
		if !held {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if _, err := os.Stat(destPath); !os.IsNotExist(err) {
		t.Fatalf("expected uploaded script to be cleaned up after run, but file still exists")
	}
}

func TestRunScriptUploadRejectsInvalidName(t *testing.T) {
	tmpDir := t.TempDir()
	srcRoot := filepath.Join(tmpDir, "src")
	os.MkdirAll(srcRoot, 0o755)

	rm := runner.NewRunManager(tmpDir, "", nil, "", nil)
	lock := hwlock.New()
	h := New(rm, lock, "eth0", "", srcRoot, "", nil)

	cases := []struct {
		name    string
		script  string
		content string
	}{
		{"path separator", "sub/foo.py", "print('x')"},
		{"not py", "foo.sh", "echo hi"},
		{"empty name", "", "print('x')"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(map[string]string{
				"script":         tc.script,
				"args":           "",
				"script_content": tc.content,
			})
			req := httptest.NewRequest(http.MethodPost, "/script", bytes.NewReader(body))
			rec := httptest.NewRecorder()
			h.RunScript(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

// stubVideoStore is a tiny in-memory VideoStore for handler tests so
// we don't have to spin up the real videos.Manager worker goroutine.
type stubVideoStore struct {
	dir     string
	entries []videos.Entry
}

func (s *stubVideoStore) List() []videos.Entry { return append([]videos.Entry{}, s.entries...) }
func (s *stubVideoStore) Get(hash string) (videos.Entry, bool) {
	for _, e := range s.entries {
		if e.Hash == hash {
			return e, true
		}
	}
	return videos.Entry{}, false
}
func (s *stubVideoStore) VideoDir() string { return s.dir }

func TestListVideosEmptyWhenUnconfigured(t *testing.T) {
	h, _, _ := newTestHandlers(t, "")

	req := httptest.NewRequest(http.MethodGet, "/videos", nil)
	rec := httptest.NewRecorder()
	h.ListVideos(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}
	var list []videos.Entry
	if err := json.NewDecoder(rec.Body).Decode(&list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("expected empty list when videos unconfigured, got %+v", list)
	}
}

func TestListVideosReturnsEntries(t *testing.T) {
	h, _, _ := newTestHandlers(t, "")
	store := &stubVideoStore{
		dir: t.TempDir(),
		entries: []videos.Entry{
			{Hash: "aaa", Filename: "00001_a.mp4", Index: 1},
			{Hash: "bbb", Filename: "00002_b.mp4", Index: 2},
		},
	}
	h.SetVideoStore(store)

	req := httptest.NewRequest(http.MethodGet, "/videos", nil)
	rec := httptest.NewRecorder()
	h.ListVideos(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}
	var list []videos.Entry
	if err := json.NewDecoder(rec.Body).Decode(&list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(list) != 2 || list[0].Hash != "aaa" || list[1].Hash != "bbb" {
		t.Errorf("unexpected list: %+v", list)
	}
}

func TestGetVideo404OnUnknownHash(t *testing.T) {
	h, _, _ := newTestHandlers(t, "")
	store := &stubVideoStore{dir: t.TempDir()}
	h.SetVideoStore(store)

	req := httptest.NewRequest(http.MethodGet, "/videos/deadbeef", nil)
	req.SetPathValue("hash", "deadbeef")
	rec := httptest.NewRecorder()
	h.GetVideo(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status: got %d, want 404", rec.Code)
	}
}

func TestGetVideoStreamsFile(t *testing.T) {
	h, _, _ := newTestHandlers(t, "")

	dir := t.TempDir()
	body := bytes.Repeat([]byte("RATS"), 256)
	filename := "00001_test.mp4"
	if err := os.WriteFile(filepath.Join(dir, filename), body, 0o644); err != nil {
		t.Fatal(err)
	}
	store := &stubVideoStore{
		dir: dir,
		entries: []videos.Entry{
			{Hash: "abc123", Filename: filename, SizeBytes: int64(len(body)), Index: 1},
		},
	}
	h.SetVideoStore(store)

	req := httptest.NewRequest(http.MethodGet, "/videos/abc123", nil)
	req.SetPathValue("hash", "abc123")
	rec := httptest.NewRecorder()
	h.GetVideo(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}
	if rec.Header().Get("ETag") != `"abc123"` {
		t.Errorf("ETag: got %q want %q", rec.Header().Get("ETag"), `"abc123"`)
	}
	if rec.Header().Get("Content-Type") != "video/mp4" {
		t.Errorf("Content-Type: got %q", rec.Header().Get("Content-Type"))
	}
	if !bytes.Equal(rec.Body.Bytes(), body) {
		t.Errorf("body mismatch: len got %d want %d", rec.Body.Len(), len(body))
	}
}

func TestGetVideoSupportsRangeRequests(t *testing.T) {
	h, _, _ := newTestHandlers(t, "")

	dir := t.TempDir()
	body := bytes.Repeat([]byte("ABCD"), 256) // 1024 bytes
	filename := "00001_range.mp4"
	if err := os.WriteFile(filepath.Join(dir, filename), body, 0o644); err != nil {
		t.Fatal(err)
	}
	store := &stubVideoStore{
		dir: dir,
		entries: []videos.Entry{
			{Hash: "rangehash", Filename: filename, SizeBytes: 1024, Index: 1},
		},
	}
	h.SetVideoStore(store)

	req := httptest.NewRequest(http.MethodGet, "/videos/rangehash", nil)
	req.SetPathValue("hash", "rangehash")
	req.Header.Set("Range", "bytes=512-")
	rec := httptest.NewRecorder()
	h.GetVideo(rec, req)

	if rec.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d", rec.Code)
	}
	if got, want := rec.Body.Len(), 512; got != want {
		t.Errorf("partial body length: got %d want %d", got, want)
	}
	if !bytes.Equal(rec.Body.Bytes(), body[512:]) {
		t.Error("partial body content mismatch")
	}

	cr := rec.Header().Get("Content-Range")
	if !strings.HasPrefix(cr, "bytes 512-1023/1024") {
		t.Errorf("Content-Range: got %q", cr)
	}
}

func TestGetVideo404WhenFileEvicted(t *testing.T) {
	h, _, _ := newTestHandlers(t, "")

	store := &stubVideoStore{
		dir: t.TempDir(),
		entries: []videos.Entry{
			{Hash: "ghosthash", Filename: "00001_ghost.mp4", SizeBytes: 1024, Index: 1},
		},
	}
	h.SetVideoStore(store)

	req := httptest.NewRequest(http.MethodGet, "/videos/ghosthash", nil)
	req.SetPathValue("hash", "ghosthash")
	rec := httptest.NewRecorder()
	h.GetVideo(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for evicted file, got %d", rec.Code)
	}
}

func TestGetVideoBadRequestOnEmptyHash(t *testing.T) {
	h, _, _ := newTestHandlers(t, "")

	req := httptest.NewRequest(http.MethodGet, "/videos/", nil)
	req.SetPathValue("hash", "")
	rec := httptest.NewRecorder()
	h.GetVideo(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestValidateUploadedScriptName(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantErr string
	}{
		{"empty", "", "script name is required when uploading content"},
		{"whitespace only", "   ", "script name is required when uploading content"},
		{"forward slash", "sub/foo.py", "uploaded script name must be a plain filename"},
		{"backslash", `sub\foo.py`, "uploaded script name must be a plain filename"},
		{"double dot component", "../foo.py", "uploaded script name must be a plain filename"},
		{"double dot in name", "foo..bar.py", ""},
		{"not a .py file", "foo.sh", "script must be a .py file"},
		{"valid", "my_diag.py", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateUploadedScriptName(tc.input)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
			} else {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("expected error %q, got %v", tc.wantErr, err)
				}
			}
		})
	}
}

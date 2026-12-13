package runner

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"box_server/internal/recorder"
	"box_server/internal/videos"
)

// captureNotifier records every NotifyClosed call so tests can assert
// that the runner correctly hands MP4s off to the videos manager.
type captureNotifier struct {
	mu    sync.Mutex
	calls []captureCall
}

type captureCall struct {
	path string
	meta videos.RunMeta
}

func (c *captureNotifier) NotifyClosed(path string, meta videos.RunMeta) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, captureCall{path: path, meta: meta})
}

func (c *captureNotifier) Calls() []captureCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]captureCall, len(c.calls))
	copy(out, c.calls)
	return out
}

func TestNewRunManager(t *testing.T) {
	// Test with custom data dir
	rm := NewRunManager("/tmp/test_data", "/path/to/script.py", nil, "", nil)
	if rm.baseDataDir != "/tmp/test_data" {
		t.Errorf("expected baseDataDir '/tmp/test_data', got: %s", rm.baseDataDir)
	}
	if rm.scriptPath != "/path/to/script.py" {
		t.Errorf("expected scriptPath '/path/to/script.py', got: %s", rm.scriptPath)
	}

	// Test with empty data dir (should use default)
	rm = NewRunManager("", "", nil, "", nil)
	homeDir, _ := os.UserHomeDir()
	expected := filepath.Join(homeDir, "rats_data")
	if rm.baseDataDir != expected {
		t.Errorf("expected baseDataDir '%s', got: %s", expected, rm.baseDataDir)
	}
}

func TestIsRunning(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	// Initially not running
	if rm.IsRunning() {
		t.Error("expected IsRunning() to be false initially")
	}

	// Start a process
	_, err := rm.Start("sleep 10", "")
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}

	// Now should be running
	if !rm.IsRunning() {
		t.Error("expected IsRunning() to be true after start")
	}

	// Clean up
	rm.Stop()
}

func TestStartAndStop(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	// Start a simple command
	result, err := rm.Start("sleep 30", "")
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}

	if result.PID == 0 {
		t.Error("expected non-zero PID")
	}
	if result.RunDir == "" {
		t.Error("expected non-empty RunDir")
	}
	if result.LogPath == "" {
		t.Error("expected non-empty LogPath")
	}

	// Verify run directory was created
	if _, err := os.Stat(result.RunDir); os.IsNotExist(err) {
		t.Errorf("run directory was not created: %s", result.RunDir)
	}

	// Verify log file was created
	if _, err := os.Stat(result.LogPath); os.IsNotExist(err) {
		t.Errorf("log file was not created: %s", result.LogPath)
	}

	// Stop the process
	stopResult, err := rm.Stop()
	if err != nil {
		t.Fatalf("failed to stop: %v", err)
	}

	if !stopResult.Stopped {
		t.Error("expected Stopped to be true")
	}
	if stopResult.RunDir != result.RunDir {
		t.Errorf("expected RunDir '%s', got: %s", result.RunDir, stopResult.RunDir)
	}

	// Should no longer be running
	if rm.IsRunning() {
		t.Error("expected IsRunning() to be false after stop")
	}
}

func TestStartWithBoxName(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	boxName := "test_box_123"
	result, err := rm.Start("sleep 5", boxName)
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}
	defer rm.Stop()

	// Run directory should contain box name
	if !strings.Contains(result.RunDir, "test_box_123") {
		t.Errorf("expected RunDir to contain box name, got: %s", result.RunDir)
	}
}

func TestStartWithoutBoxName(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	result, err := rm.Start("sleep 5", "")
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}
	defer rm.Stop()

	// With no box name and no --mouse-id flag, both fields default to "unknown".
	base := filepath.Base(result.RunDir)
	if !strings.HasSuffix(base, "_unknown_unknown") {
		t.Errorf("expected RunDir to end with '_unknown_unknown', got: %s", result.RunDir)
	}
}

func TestStartUsesCanonicalNaming(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	boxName := "boxA"
	// In script-path-less test mode, the runner execs the first token,
	// so use `sleep` and pass the canonical flags as ignored extra args
	// (mouse-id extraction works on the raw command string regardless).
	result, err := rm.Start("sleep 10 --mouse-id M042 --num-trials 30", boxName)
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}
	defer rm.Stop()

	base := filepath.Base(result.RunDir)
	// First run in a fresh data dir should be index 1.
	if !strings.HasPrefix(base, "00001_") {
		t.Errorf("expected RunDir basename to start with '00001_', got: %s", base)
	}
	if !strings.HasSuffix(base, "_boxA_M042") {
		t.Errorf("expected RunDir basename to end with '_boxA_M042', got: %s", base)
	}
	// Log file should share the same stem (no more session.log).
	wantLog := filepath.Join(result.RunDir, base+".log")
	if result.LogPath != wantLog {
		t.Errorf("expected LogPath %q, got %q", wantLog, result.LogPath)
	}
}

func TestStartIndexIncrements(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	// First run.
	r1, err := rm.Start("echo first", "")
	if err != nil {
		t.Fatalf("first start failed: %v", err)
	}
	// Wait for the short echo to exit so we can start a second run.
	time.Sleep(200 * time.Millisecond)

	// Second run should pick up index 2.
	r2, err := rm.Start("echo second", "")
	if err != nil {
		t.Fatalf("second start failed: %v", err)
	}
	defer rm.Stop()

	if !strings.HasPrefix(filepath.Base(r1.RunDir), "00001_") {
		t.Errorf("first run should be 00001, got: %s", r1.RunDir)
	}
	if !strings.HasPrefix(filepath.Base(r2.RunDir), "00002_") {
		t.Errorf("second run should be 00002, got: %s", r2.RunDir)
	}
}

func TestStartAlreadyRunning(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	// Start first process
	_, err := rm.Start("sleep 10", "")
	if err != nil {
		t.Fatalf("failed to start first: %v", err)
	}
	defer rm.Stop()

	// Try to start second process
	_, err = rm.Start("sleep 5", "")
	if err == nil {
		t.Error("expected error when starting second process")
	}
	if err != nil && !strings.Contains(err.Error(), "already in progress") {
		t.Errorf("expected 'already in progress' error, got: %v", err)
	}
}

func TestStartEmptyCommand(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	_, err := rm.Start("", "")
	if err == nil {
		t.Error("expected error for empty command")
	}
}

func TestStartScriptNotFound(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "/nonexistent/script.py", nil, "", nil)

	_, err := rm.Start("some_command", "")
	if err == nil {
		t.Error("expected error for non-existent script")
	}
	if err != nil && !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected 'not found' error, got: %v", err)
	}
}

func TestStopNotRunning(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	_, err := rm.Stop()
	if err != ErrNotRunning {
		t.Errorf("expected ErrNotRunning, got: %v", err)
	}
}

func TestGetStatusNotRunning(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	status := rm.GetStatus()
	if status.Running {
		t.Error("expected Running to be false")
	}
	if status.LogContent != nil {
		t.Error("expected nil LogContent when not running")
	}
}

func TestGetStatusRunning(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	// Start a long-running process
	_, err := rm.Start("sleep 10", "")
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}
	defer rm.Stop()

	// Small delay to ensure process is running
	time.Sleep(50 * time.Millisecond)

	status := rm.GetStatus()
	if !status.Running {
		t.Error("expected Running to be true")
	}
	if status.LogPath == nil {
		t.Error("expected non-nil LogPath")
	}
	if status.RunDir == nil {
		t.Error("expected non-nil RunDir")
	}
	if status.Command == nil {
		t.Error("expected non-nil Command")
	}
	if status.StartedAt == nil {
		t.Error("expected non-nil StartedAt")
	}
}

func TestLogContent(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	// Start a process that outputs something
	result, err := rm.Start("echo test_output_12345", "")
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}

	// Wait for the echo to complete
	time.Sleep(200 * time.Millisecond)

	// Process may have exited, read log file directly
	logData, err := os.ReadFile(result.LogPath)
	if err != nil {
		t.Fatalf("failed to read log file: %v", err)
	}
	logContent := string(logData)

	if !strings.Contains(logContent, "test_output_12345") {
		t.Errorf("expected log to contain 'test_output_12345', got: %s", logContent)
	}

	// Clean up if still running
	rm.Stop()
}

func TestGracefulShutdown(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	// Start a process that traps SIGTERM
	// Using bash -c to handle the signal
	_, err := rm.Start("sleep 30", "")
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}

	// Stop should complete within reasonable time
	start := time.Now()
	result, err := rm.Stop()
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("failed to stop: %v", err)
	}
	if !result.Stopped {
		t.Error("expected Stopped to be true")
	}

	// Should be relatively quick for sleep (responds to SIGTERM)
	if elapsed > 6*time.Second {
		t.Errorf("stop took too long: %v", elapsed)
	}
}

func TestProcessExitDetection(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	// Start a short-lived process
	_, err := rm.Start("echo done", "")
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}

	// Wait for it to complete naturally
	time.Sleep(200 * time.Millisecond)

	// IsRunning should detect it's finished
	if rm.IsRunning() {
		t.Error("expected IsRunning() to detect finished process")
	}
}

func TestGetStatusRetainsLastCompletedRun(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	result, err := rm.Start("echo done", "")
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}

	time.Sleep(200 * time.Millisecond)

	status := rm.GetStatus()
	if status.Running {
		t.Fatal("expected running to be false after completion")
	}
	if status.LogContent == nil || !strings.Contains(*status.LogContent, "done") {
		t.Fatalf("expected retained log content, got %#v", status.LogContent)
	}
	if status.ExitCode == nil || *status.ExitCode != 0 {
		t.Fatalf("expected exit code 0, got %#v", status.ExitCode)
	}
	if status.RunDir == nil || *status.RunDir != result.RunDir {
		t.Fatalf("expected retained run dir %q, got %#v", result.RunDir, status.RunDir)
	}
}

func TestErrorTypes(t *testing.T) {
	if ErrAlreadyRunning.Error() == "" {
		t.Error("ErrAlreadyRunning should have message")
	}
	if ErrNotRunning.Error() == "" {
		t.Error("ErrNotRunning should have message")
	}
	if ErrScriptNotFound.Error() == "" {
		t.Error("ErrScriptNotFound should have message")
	}
}

func TestEnvironmentVariables(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	// Start a process that echoes environment variables
	result, err := rm.Start("env", "")
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}

	// Wait for output
	time.Sleep(200 * time.Millisecond)

	// Process may have exited, read log file directly
	logData, err := os.ReadFile(result.LogPath)
	if err != nil {
		t.Fatalf("failed to read log file: %v", err)
	}
	logContent := string(logData)

	if !strings.Contains(logContent, "RATS_DATA_DIR=") {
		t.Errorf("expected RATS_DATA_DIR in environment, got: %s", logContent)
	}
	if !strings.Contains(logContent, "RATS_LOG_PATH=") {
		t.Errorf("expected RATS_LOG_PATH in environment, got: %s", logContent)
	}

	rm.Stop()
}

func TestStartTriggersRecording(t *testing.T) {
	dataDir := t.TempDir()
	videoDir := t.TempDir()
	starter := &recorder.MockStarter{}
	rm := NewRunManager(dataDir, "", starter, videoDir, nil)

	result, err := rm.Start("echo hello", "")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer rm.Stop()

	// A video file matching the run name should exist immediately
	// because Start blocks until the recorder is up.
	base := filepath.Base(result.RunDir)
	videoPath := filepath.Join(videoDir, base+".mp4")
	if _, err := os.Stat(videoPath); err != nil {
		t.Fatalf("expected video file at %s, got: %v", videoPath, err)
	}

	// Status should surface a Recording block while running.
	status := rm.GetStatus()
	if status.Recording == nil {
		t.Fatalf("expected status.Recording to be set during recording run")
	}
	if !status.Recording.Active || status.Recording.Failed {
		t.Errorf("expected Active=true Failed=false, got %+v", *status.Recording)
	}
}

func TestStartScriptDoesNotRecord(t *testing.T) {
	dataDir := t.TempDir()
	videoDir := t.TempDir()
	starter := &recorder.MockStarter{}
	rm := NewRunManager(dataDir, "", starter, videoDir, nil)

	result, err := rm.StartScript("", "echo hello", "")
	if err != nil {
		t.Fatalf("start script: %v", err)
	}
	defer rm.Stop()

	base := filepath.Base(result.RunDir)
	videoPath := filepath.Join(videoDir, base+".mp4")
	if _, err := os.Stat(videoPath); !os.IsNotExist(err) {
		t.Fatalf("expected no video file for /script path, but got: %v", err)
	}

	status := rm.GetStatus()
	if status.Recording != nil {
		t.Errorf("expected status.Recording to be nil when recording wasn't attempted, got %+v", *status.Recording)
	}
}

func TestStartContinuesWhenRecorderFails(t *testing.T) {
	dataDir := t.TempDir()
	videoDir := t.TempDir()
	starter := &recorder.MockStarter{StartErr: errors.New("camera unplugged")}
	rm := NewRunManager(dataDir, "", starter, videoDir, nil)

	_, err := rm.Start("echo hello", "")
	if err != nil {
		t.Fatalf("start should succeed even when recorder fails: %v", err)
	}
	defer rm.Stop()

	status := rm.GetStatus()
	if status.Recording == nil {
		t.Fatalf("expected Recording status surfaced when recorder failed to start")
	}
	if !status.Recording.Failed || status.Recording.Reason == "" {
		t.Errorf("expected Failed=true with reason, got %+v", *status.Recording)
	}
	if !strings.Contains(status.Recording.Reason, "camera unplugged") {
		t.Errorf("expected reason to contain underlying error, got %q", status.Recording.Reason)
	}
}

func TestRecorderHealthSurfacesWhenIdle(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	// No probe failure -> no Recording field on idle /status.
	if got := rm.GetStatus().Recording; got != nil {
		t.Fatalf("expected nil Recording on idle clean boot, got %+v", got)
	}

	rm.SetRecorderHealth("ffmpeg binary not found")
	st := rm.GetStatus()
	if st.Recording == nil {
		t.Fatal("expected Recording surfaced after SetRecorderHealth")
	}
	if !st.Recording.Failed {
		t.Errorf("want Failed=true, got %+v", *st.Recording)
	}
	if st.Recording.Active {
		t.Errorf("idle probe failure should not show Active=true, got %+v", *st.Recording)
	}
	if !strings.Contains(st.Recording.Reason, "ffmpeg binary not found") {
		t.Errorf("want reason to contain probe message, got %q", st.Recording.Reason)
	}

	// Clearing health should hide the field again.
	rm.SetRecorderHealth("")
	if got := rm.GetStatus().Recording; got != nil {
		t.Fatalf("expected nil Recording after clearing health, got %+v", got)
	}
}

func TestRecorderHealthDoesNotMaskActiveRunStatus(t *testing.T) {
	dataDir := t.TempDir()
	videoDir := t.TempDir()
	starter := &recorder.MockStarter{}
	rm := NewRunManager(dataDir, "", starter, videoDir, nil)
	rm.SetRecorderHealth("stale boot-time error")

	if _, err := rm.Start("sleep 5", ""); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer rm.Stop()
	time.Sleep(50 * time.Millisecond)

	st := rm.GetStatus()
	if st.Recording == nil {
		t.Fatal("expected Recording surfaced for active run")
	}
	// Active recording -> live status wins, not the boot-time health.
	if st.Recording.Failed {
		t.Errorf("active mock recording should override stale health, got %+v", *st.Recording)
	}
}

func TestStartNotifiesVideosManagerOnClose(t *testing.T) {
	dataDir := t.TempDir()
	videoDir := t.TempDir()
	starter := &recorder.MockStarter{}
	notifier := &captureNotifier{}
	rm := NewRunManager(dataDir, "", starter, videoDir, notifier)

	if _, err := rm.Start("echo done --mouse-id M042", ""); err != nil {
		t.Fatalf("start: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(notifier.Calls()) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	calls := notifier.Calls()
	if len(calls) != 1 {
		t.Fatalf("expected 1 NotifyClosed call, got %d", len(calls))
	}
	c := calls[0]
	if !strings.HasSuffix(c.path, ".mp4") {
		t.Errorf("expected .mp4 path, got %q", c.path)
	}
	if c.meta.Index != 1 || c.meta.MouseID != "M042" {
		t.Errorf("meta wrong: %+v", c.meta)
	}
	if c.meta.Command == "" {
		t.Errorf("expected command in meta")
	}
}

func TestStartScriptDoesNotNotifyVideosManager(t *testing.T) {
	dataDir := t.TempDir()
	videoDir := t.TempDir()
	starter := &recorder.MockStarter{}
	notifier := &captureNotifier{}
	rm := NewRunManager(dataDir, "", starter, videoDir, notifier)

	if _, err := rm.StartScript("", "echo done", ""); err != nil {
		t.Fatalf("startscript: %v", err)
	}
	time.Sleep(300 * time.Millisecond)

	if calls := notifier.Calls(); len(calls) != 0 {
		t.Fatalf("expected 0 NotifyClosed calls for /script path, got %d", len(calls))
	}
}

func TestStartDoesNotNotifyOnRecorderFailure(t *testing.T) {
	dataDir := t.TempDir()
	videoDir := t.TempDir()
	starter := &recorder.MockStarter{StartErr: errors.New("camera unplugged")}
	notifier := &captureNotifier{}
	rm := NewRunManager(dataDir, "", starter, videoDir, notifier)

	if _, err := rm.Start("echo done", ""); err != nil {
		t.Fatalf("start: %v", err)
	}
	time.Sleep(300 * time.Millisecond)

	// recorder.Start failed before any frame, so no video file exists
	// for the notifier to act on; the runner should not call it.
	if calls := notifier.Calls(); len(calls) != 0 {
		t.Fatalf("expected no NotifyClosed when recorder failed, got %+v", calls)
	}
}

func TestStopFinalizesRecording(t *testing.T) {
	dataDir := t.TempDir()
	videoDir := t.TempDir()
	starter := &recorder.MockStarter{}
	rm := NewRunManager(dataDir, "", starter, videoDir, nil)

	if _, err := rm.Start("sleep 30", ""); err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := rm.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}

	// After stop, Recording should be present in retained status with
	// Active=false (clean stop).
	status := rm.GetStatus()
	if status.Running {
		t.Fatal("expected Running=false after stop")
	}
	if status.Recording == nil {
		t.Fatal("expected Recording in retained status after stop")
	}
	if status.Recording.Active {
		t.Errorf("expected Active=false after stop, got %+v", *status.Recording)
	}
}

func TestConcurrentAccess(t *testing.T) {
	tmpDir := t.TempDir()
	rm := NewRunManager(tmpDir, "", nil, "", nil)

	// Start a process
	_, err := rm.Start("sleep 5", "")
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}
	defer rm.Stop()

	// Concurrent status checks should not panic or deadlock
	done := make(chan bool, 10)
	for range 10 {
		go func() {
			rm.GetStatus()
			rm.IsRunning()
			done <- true
		}()
	}

	// Wait for all goroutines with timeout
	for range 10 {
		select { // Select statement waits on each of n channels
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("concurrent access timed out - possible deadlock")
		}
	}
}

// Package runner manages subprocess lifecycle for running control scripts.
// Fail-fast: no retries, single subprocess at a time, errors propagate immediately.
package runner

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"box_server/internal/recdebug"
	"box_server/internal/recorder"
	"box_server/internal/videos"
)

var (
	ErrAlreadyRunning = errors.New("a run is already in progress")
	ErrNotRunning     = errors.New("no run is currently in progress")
	ErrScriptNotFound = errors.New("main_box_control.py not found")
)

// Runner is the interface for run management (real or mock).
type Runner interface {
	IsRunning() bool
	Start(command, boxName string) (*StartResult, error)
	StartScript(scriptPath, command, boxName string) (*StartResult, error)
	GetStatus() *StatusResult
	Stop() (*StopResult, error)
}

// RunState holds the state of a running subprocess.
type RunState struct {
	Cmd       *exec.Cmd
	RunDir    string
	LogPath   string
	LogFile   *os.File
	Command   string
	StartedAt time.Time
	done      chan struct{} // closed when process exits AND recorder has been stopped

	// recording is the live ffmpeg session for this run. Always non-nil:
	// recorder.NilRecording is used when recording wasn't attempted
	// (no camera configured, or /script / /prime opted out).
	recording recorder.Recording
	// recordingTried distinguishes "we never tried to record" from "we
	// tried and it succeeded/failed", so /status only surfaces the
	// recording field when it's meaningful.
	recordingTried bool
	// recordingStartErr is set when recorder.Start returned an error
	// before the subprocess began. The run continues without recording
	// per the roadmap; this string is what we surface as the reason.
	recordingStartErr string
}

type CompletedRun struct {
	RunDir          string
	LogPath         string
	Command         string
	StartedAt       time.Time
	LogContent      *string
	ExitCode        int
	RecordingStatus *recorder.Status // nil if recording wasn't attempted
}

// StartResult is returned when a run is started.
type StartResult struct {
	RunDir     string          `json:"run_dir"`
	LogPath    string          `json:"log_path"`
	PID        int             `json:"pid"`
	FullCommand string         `json:"full_command"`
	Done       <-chan struct{} `json:"-"` // closed when process exits
}

// StatusResult is returned when status is queried.
type StatusResult struct {
	Running    bool             `json:"running"`
	LogContent *string          `json:"log_content"`
	LogPath    *string          `json:"log_path,omitempty"`
	RunDir     *string          `json:"run_dir,omitempty"`
	Command    *string          `json:"command,omitempty"`
	StartedAt  *string          `json:"started_at,omitempty"`
	ExitCode   *int             `json:"exit_code,omitempty"`
	Recording  *recorder.Status `json:"recording,omitempty"`
}

// StopResult is returned when a run is stopped.
type StopResult struct {
	Stopped    bool    `json:"stopped"`
	LogContent *string `json:"log_content"`
	LogPath    string  `json:"log_path"`
	RunDir     string  `json:"run_dir"`
	ExitCode   int     `json:"exit_code"`
}

// RunManager manages a single subprocess for running control scripts.
type RunManager struct {
	mu           sync.Mutex
	baseDataDir  string
	scriptPath   string
	recorder     recorder.Starter // nil disables recording
	videoDir     string           // empty disables recording
	notifier     videos.Notifier  // nil = no post-run finalization (tests, dev w/o camera)
	current      *RunState
	lastFinished *CompletedRun
	// recorderHealth, when non-empty, is the boot-time probe failure
	// reason (e.g. "ffmpeg not installed"). Surfaced via /status so
	// operators don't have to start a run to discover the recorder is
	// broken. Cleared on successful probe.
	recorderHealth string
}

// NewRunManager creates a new RunManager. Pass a nil recorder (or empty
// videoDir) to disable video recording — handy for tests and for
// development boxes without a camera. Pass a nil notifier to skip the
// hand-off to the videos manager (e.g., when recording is disabled).
func NewRunManager(baseDataDir, scriptPath string, rec recorder.Starter, videoDir string, notifier videos.Notifier) *RunManager {
	if baseDataDir == "" {
		homeDir, _ := os.UserHomeDir()
		baseDataDir = filepath.Join(homeDir, "rats_data")
	}
	return &RunManager{
		baseDataDir: baseDataDir,
		scriptPath:  scriptPath,
		recorder:    rec,
		videoDir:    videoDir,
		notifier:    notifier,
	}
}

// SetRecorderHealth records a boot-time recorder probe result. Pass an
// empty string when the probe succeeds; pass a one-line reason when it
// fails. The reason is surfaced via /status when no run is active so
// the GUI / operator can see "recording is broken" without firing a run.
func (rm *RunManager) SetRecorderHealth(reason string) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	rm.recorderHealth = reason
}

// IsRunning checks if a subprocess is currently running.
func (rm *RunManager) IsRunning() bool {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	return rm.isRunningLocked()
}

func (rm *RunManager) isRunningLocked() bool {
	if rm.current == nil {
		return false
	}

	// Check if process has exited via the done channel
	select {
	case <-rm.current.done:
		rm.finalizeCurrentLocked()
		return false
	default:
		return true
	}
}

// Start starts a new subprocess using the configured script path.
// Recording is enabled (subject to recorder/videoDir being configured).
func (rm *RunManager) Start(command, boxName string) (*StartResult, error) {
	return rm.startScript(rm.scriptPath, command, boxName, true)
}

// StartScript starts a new subprocess with the given script path.
// Recording is NOT enabled — /script and /prime use this path and the
// roadmap restricts recording to /run only.
func (rm *RunManager) StartScript(scriptPath, command, boxName string) (*StartResult, error) {
	return rm.startScript(scriptPath, command, boxName, false)
}

func (rm *RunManager) startScript(scriptPath, command, boxName string, record bool) (*StartResult, error) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	if rm.isRunningLocked() {
		return nil, fmt.Errorf("%w (started at %s). Stop it first with DELETE /run",
			ErrAlreadyRunning, rm.current.StartedAt.Format(time.RFC3339))
	}

	// Check script exists
	if scriptPath != "" {
		if _, err := os.Stat(scriptPath); os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", ErrScriptNotFound, scriptPath)
		}
	}

	// Build the canonical run name. The same string is used for the run-dir
	// basename and the log filename stem so the GUI can correlate them.
	// Index is derived live from existing run dirs so it survives restarts.
	boxLabel := boxName
	mouseID := extractMouseID(command)
	startedAt := time.Now()
	index := resolveNextIndex(rm.baseDataDir)
	runName := buildRunName(startedAt, boxLabel, mouseID, index)
	runDir := filepath.Join(rm.baseDataDir, runName)

	if err := os.MkdirAll(runDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create run directory: %w", err)
	}

	logPath := filepath.Join(runDir, runName+".log")
	logFile, err := os.Create(logPath)
	if err != nil {
		return nil, fmt.Errorf("failed to create log file: %w", err)
	}

	// Start ffmpeg before the subprocess so frame 0 captures the
	// experiment start. If recording fails (no camera, ffmpeg missing,
	// first-frame timeout) the run continues without video; the failure
	// is surfaced via /status.
	rec, recordingTried, recordingStartErr := rm.startRecorderLocked(record, runName)

	// Build the command
	var cmd *exec.Cmd
	if scriptPath != "" {
		args := append([]string{scriptPath}, shellSplit(command)...)
		cmd = exec.Command("python3", args...)
	} else {
		// For testing without a real script
		args := shellSplit(command)
		if len(args) == 0 {
			logFile.Close()
			_ = rec.Stop()
			return nil, errors.New("empty command")
		}
		cmd = exec.Command(args[0], args[1:]...)
	}

	cmd.Dir = runDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = append(os.Environ(),
		"RATS_DATA_DIR="+runDir,
		"RATS_LOG_PATH="+logPath,
	)

	if err := cmd.Start(); err != nil {
		logFile.Close()
		_ = rec.Stop()
		return nil, fmt.Errorf("failed to start subprocess: %w", err)
	}

	done := make(chan struct{})
	rm.lastFinished = nil
	rm.current = &RunState{
		Cmd:               cmd,
		RunDir:            runDir,
		LogPath:           logPath,
		LogFile:           logFile,
		Command:           command,
		StartedAt:         startedAt,
		done:              done,
		recording:         rec,
		recordingTried:    recordingTried,
		recordingStartErr: recordingStartErr,
	}

	// Capture meta the worker goroutine needs so we don't have to take
	// the runner lock again at notify time.
	videoMeta := videos.RunMeta{
		Index:     index,
		BoxName:   boxLabel,
		MouseID:   mouseID,
		StartedAt: startedAt,
		Command:   command,
	}
	videoPath := ""
	if recordingTried && recordingStartErr == "" && rm.videoDir != "" {
		videoPath = filepath.Join(rm.videoDir, runName+".mp4")
	}
	notifier := rm.notifier

	// Monitor process exit in background. Stop the recorder before
	// closing done so the hwlock isn't released until the MP4 trailer
	// has been flushed (or the grace period expires). Hand the closed
	// MP4 to the videos manager AFTER done is closed so the manager
	// can hash and index without blocking the next /run.
	recdebug.Logf("exitWatcher: spawned for runName=%q videoPath=%q notifier=%T recordingTried=%v recordingStartErr=%q",
		runName, videoPath, notifier, recordingTried, recordingStartErr)
	go func() {
		cmd.Wait()
		recdebug.Logf("exitWatcher: subprocess Wait returned, calling rec.Stop() rec=%T", rec)
		_ = rec.Stop()
		recdebug.Logf("exitWatcher: rec.Stop returned, closing done channel")
		close(done)
		if notifier == nil {
			recdebug.Logf("exitWatcher: notifier nil, skipping NotifyClosed")
			return
		}
		if videoPath == "" {
			recdebug.Logf("exitWatcher: videoPath empty, skipping NotifyClosed")
			return
		}
		info, err := os.Stat(videoPath)
		if err != nil {
			recdebug.Logf("exitWatcher: os.Stat(%q) FAILED err=%v -> NOT notifying videos manager", videoPath, err)
			return
		}
		recdebug.Logf("exitWatcher: os.Stat(%q) ok size=%d -> calling notifier.NotifyClosed", videoPath, info.Size())
		notifier.NotifyClosed(videoPath, videoMeta)
		recdebug.Logf("exitWatcher: NotifyClosed returned for %q", videoPath)
	}()

	fullCmd := strings.Join(cmd.Args, " ")

	return &StartResult{
		RunDir:      runDir,
		LogPath:     logPath,
		PID:         cmd.Process.Pid,
		FullCommand: fullCmd,
		Done:        done,
	}, nil
}

// GetStatus returns the current run status.
func (rm *RunManager) GetStatus() *StatusResult {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	running := rm.isRunningLocked()

	if rm.current == nil {
		if rm.lastFinished == nil {
			return &StatusResult{
				Running:    false,
				LogContent: nil,
				Recording:  rm.recorderHealthStatusLocked(),
			}
		}

		startedAt := rm.lastFinished.StartedAt.Format(time.RFC3339)
		exitCode := rm.lastFinished.ExitCode
		recStatus := rm.lastFinished.RecordingStatus
		if recStatus == nil {
			recStatus = rm.recorderHealthStatusLocked()
		}
		return &StatusResult{
			Running:    false,
			LogContent: rm.lastFinished.LogContent,
			LogPath:    &rm.lastFinished.LogPath,
			RunDir:     &rm.lastFinished.RunDir,
			Command:    &rm.lastFinished.Command,
			StartedAt:  &startedAt,
			ExitCode:   &exitCode,
			Recording:  recStatus,
		}
	}

	// Read log content
	var logContent *string
	if data, err := os.ReadFile(rm.current.LogPath); err == nil {
		s := string(data)
		logContent = &s
	}

	startedAt := rm.current.StartedAt.Format(time.RFC3339)

	return &StatusResult{
		Running:    running,
		LogContent: logContent,
		LogPath:    &rm.current.LogPath,
		RunDir:     &rm.current.RunDir,
		Command:    &rm.current.Command,
		StartedAt:  &startedAt,
		Recording:  recordingStatusForRun(rm.current),
	}
}

// recorderHealthStatusLocked returns a Status describing the boot-time
// recorder probe failure, or nil if the probe succeeded (or was never
// run, e.g. recording disabled). Caller holds rm.mu.
func (rm *RunManager) recorderHealthStatusLocked() *recorder.Status {
	if rm.recorderHealth == "" {
		return nil
	}
	return &recorder.Status{
		Active: false,
		Failed: true,
		Reason: rm.recorderHealth,
	}
}

// recordingStatusForRun returns the live recording status for /status
// to surface, or nil when recording wasn't attempted on this run. If
// recorder.Start failed before the subprocess began, the status carries
// the original error reason so the GUI can display it.
func recordingStatusForRun(state *RunState) *recorder.Status {
	if !state.recordingTried {
		return nil
	}
	st := state.recording.Status()
	if state.recordingStartErr != "" && !st.Failed {
		st.Failed = true
		st.Reason = state.recordingStartErr
	}
	return &st
}

// Stop stops the current subprocess and returns the final log content.
func (rm *RunManager) Stop() (*StopResult, error) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	if !rm.isRunningLocked() {
		return nil, ErrNotRunning
	}

	state := rm.current

	// Send SIGTERM for graceful shutdown
	state.Cmd.Process.Signal(syscall.SIGTERM)

	// Wait for process to exit (background goroutine closes done channel)
	select {
	case <-state.done:
		// Process exited gracefully
	case <-time.After(5 * time.Second):
		// Force kill
		state.Cmd.Process.Kill()
		<-state.done
	}

	completed := rm.finalizeCurrentLocked()
	result := &StopResult{
		Stopped:    true,
		LogContent: completed.LogContent,
		LogPath:    completed.LogPath,
		RunDir:     completed.RunDir,
		ExitCode:   completed.ExitCode,
	}
	return result, nil
}

// startRecorderLocked spawns ffmpeg for the run, or returns a no-op
// NilRecording if recording was opted out, the runner has no recorder,
// or no video dir is configured. When ffmpeg.Start itself fails (camera
// missing, no first frame within 1.5 s, etc.) the run continues without
// recording and the error is captured for /status surfacing.
//
// Caller holds rm.mu.
func (rm *RunManager) startRecorderLocked(record bool, runName string) (recorder.Recording, bool, string) {
	recdebug.Logf("startRecorderLocked: record=%v rm.recorder=%T rm.videoDir=%q runName=%q",
		record, rm.recorder, rm.videoDir, runName)
	if !record || rm.recorder == nil || rm.videoDir == "" {
		recdebug.Logf("startRecorderLocked: skipping (record=%v recorderNil=%v videoDirEmpty=%v)",
			record, rm.recorder == nil, rm.videoDir == "")
		return recorder.NilRecording(), false, ""
	}
	if err := os.MkdirAll(rm.videoDir, 0755); err != nil {
		recdebug.Logf("startRecorderLocked: MkdirAll(%q) FAILED err=%v", rm.videoDir, err)
		return recorder.NilRecording(), true, fmt.Sprintf("create video dir: %v", err)
	}
	videoPath := filepath.Join(rm.videoDir, runName+".mp4")
	recdebug.Logf("startRecorderLocked: calling recorder.Start videoPath=%q", videoPath)
	rec, err := rm.recorder.Start(videoPath)
	if err != nil {
		recdebug.Logf("startRecorderLocked: recorder.Start FAILED err=%v", err)
		return recorder.NilRecording(), true, err.Error()
	}
	recdebug.Logf("startRecorderLocked: recorder.Start ok rec=%T videoPath=%q", rec, videoPath)
	return rec, true, ""
}

// shellSplit splits a command string into tokens, respecting single and
// double quotes so that values like --name "Five Choice Task" survive as
// one argument. Unquoted input behaves identically to strings.Fields.
func shellSplit(s string) []string {
	var args []string
	var current strings.Builder
	var quote rune
	for _, c := range s {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				current.WriteRune(c)
			}
		case c == '"' || c == '\'':
			quote = c
		case c == ' ' || c == '\t':
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(c)
		}
	}
	if current.Len() > 0 {
		args = append(args, current.String())
	}
	return args
}

func (rm *RunManager) finalizeCurrentLocked() *CompletedRun {
	if rm.current == nil {
		return rm.lastFinished
	}

	state := rm.current
	state.LogFile.Close()

	var logContent *string
	if data, err := os.ReadFile(state.LogPath); err == nil {
		s := string(data)
		logContent = &s
	}

	exitCode := -1
	if state.Cmd.ProcessState != nil {
		exitCode = state.Cmd.ProcessState.ExitCode()
	}

	completed := &CompletedRun{
		RunDir:          state.RunDir,
		LogPath:         state.LogPath,
		Command:         state.Command,
		StartedAt:       state.StartedAt,
		LogContent:      logContent,
		ExitCode:        exitCode,
		RecordingStatus: recordingStatusForRun(state),
	}
	rm.lastFinished = completed
	rm.current = nil
	return completed
}

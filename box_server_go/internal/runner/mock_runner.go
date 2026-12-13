// Package runner - mock implementation for testing without real hardware.
package runner

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// MockRunManager simulates runs using sample log files.
// It streams the log content gradually to simulate a real session.
type MockRunManager struct {
	mu            sync.Mutex
	baseDataDir   string
	sampleLogPath string
	current       *MockRunState
	lastFinished  *CompletedRun
	streamRate    time.Duration // How fast to stream log lines
}

// MockRunState holds the state of a mock run.
type MockRunState struct {
	RunDir       string
	LogPath      string
	Command      string
	StartedAt    time.Time
	done         chan struct{}
	stopRequested bool
	linesWritten int
	totalLines   int
}

// NewMockRunManager creates a new MockRunManager.
// sampleLogPath is the path to a sample log file to use for mock runs.
func NewMockRunManager(baseDataDir, sampleLogPath string) *MockRunManager {
	if baseDataDir == "" {
		homeDir, _ := os.UserHomeDir()
		baseDataDir = filepath.Join(homeDir, "rats_data")
	}
	return &MockRunManager{
		baseDataDir:   baseDataDir,
		sampleLogPath: sampleLogPath,
		streamRate:    50 * time.Millisecond, // ~20 lines per second
	}
}

// IsRunning checks if a mock run is in progress.
func (m *MockRunManager) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.isRunningLocked()
}

func (m *MockRunManager) isRunningLocked() bool {
	if m.current == nil {
		return false
	}
	select {
	case <-m.current.done:
		m.finalizeCurrentLocked(0)
		return false
	default:
		return true
	}
}

// StartScript starts a mock run, ignoring the script path.
func (m *MockRunManager) StartScript(scriptPath, command, boxName string) (*StartResult, error) {
	return m.Start(command, boxName)
}

// Start starts a mock run that streams the sample log file.
func (m *MockRunManager) Start(command, boxName string) (*StartResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.isRunningLocked() {
		return nil, fmt.Errorf("%w (started at %s). Stop it first with DELETE /run",
			ErrAlreadyRunning, m.current.StartedAt.Format(time.RFC3339))
	}

	// Read sample log file
	sampleContent, err := os.ReadFile(m.sampleLogPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read sample log: %w", err)
	}

	// Build the canonical run name. Same convention as RunManager so the
	// mock and real path produce indistinguishable filenames.
	runName := buildRunName(
		time.Now(),
		boxName,
		extractMouseID(command),
		resolveNextIndex(m.baseDataDir),
	)
	runDir := filepath.Join(m.baseDataDir, runName)

	if err := os.MkdirAll(runDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create run directory: %w", err)
	}

	logPath := filepath.Join(runDir, runName+".log")
	
	// Create empty log file
	logFile, err := os.Create(logPath)
	if err != nil {
		return nil, fmt.Errorf("failed to create log file: %w", err)
	}
	logFile.Close()

	// Count lines in sample
	lines := splitLines(sampleContent)
	totalLines := len(lines)

	done := make(chan struct{})
	m.lastFinished = nil
	m.current = &MockRunState{
		RunDir:     runDir,
		LogPath:    logPath,
		Command:    command,
		StartedAt:  time.Now(),
		done:       done,
		totalLines: totalLines,
	}

	// Stream log content in background
	go m.streamLog(lines, logPath, done)

	return &StartResult{
		RunDir:      runDir,
		LogPath:     logPath,
		PID:         99999, // Fake PID for mock
		FullCommand: "mock: " + command,
		Done:        done,
	}, nil
}

// streamLog writes log lines gradually to simulate a running session.
func (m *MockRunManager) streamLog(lines [][]byte, logPath string, done chan struct{}) {
	defer close(done)

	file, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer file.Close()

	for i, line := range lines {
		// Check if stop was requested
		m.mu.Lock()
		if m.current != nil && m.current.stopRequested {
			m.mu.Unlock()
			return
		}
		if m.current != nil {
			m.current.linesWritten = i + 1
		}
		m.mu.Unlock()

		// Write line
		file.Write(line)
		file.Write([]byte("\n"))

		// Wait before next line
		time.Sleep(m.streamRate)
	}
}

// GetStatus returns the current mock run status.
func (m *MockRunManager) GetStatus() *StatusResult {
	m.mu.Lock()
	defer m.mu.Unlock()

	running := m.isRunningLocked()

	if m.current == nil {
		if m.lastFinished == nil {
			return &StatusResult{
				Running:    false,
				LogContent: nil,
			}
		}

		startedAt := m.lastFinished.StartedAt.Format(time.RFC3339)
		exitCode := m.lastFinished.ExitCode
		return &StatusResult{
			Running:    false,
			LogContent: m.lastFinished.LogContent,
			LogPath:    &m.lastFinished.LogPath,
			RunDir:     &m.lastFinished.RunDir,
			Command:    &m.lastFinished.Command,
			StartedAt:  &startedAt,
			ExitCode:   &exitCode,
		}
	}

	// Read current log content
	var logContent *string
	if data, err := os.ReadFile(m.current.LogPath); err == nil {
		s := string(data)
		logContent = &s
	}

	startedAt := m.current.StartedAt.Format(time.RFC3339)

	return &StatusResult{
		Running:    running,
		LogContent: logContent,
		LogPath:    &m.current.LogPath,
		RunDir:     &m.current.RunDir,
		Command:    &m.current.Command,
		StartedAt:  &startedAt,
	}
}

// Stop stops the mock run.
func (m *MockRunManager) Stop() (*StopResult, error) {
	m.mu.Lock()

	if !m.isRunningLocked() {
		m.mu.Unlock()
		return nil, ErrNotRunning
	}

	state := m.current
	state.stopRequested = true
	m.mu.Unlock()

	// Wait for streamer to finish
	<-state.done

	m.mu.Lock()
	completed := m.finalizeCurrentLocked(0)
	m.mu.Unlock()

	return &StopResult{
		Stopped:    true,
		LogContent: completed.LogContent,
		LogPath:    completed.LogPath,
		RunDir:     completed.RunDir,
		ExitCode:   completed.ExitCode,
	}, nil
}

func (m *MockRunManager) finalizeCurrentLocked(exitCode int) *CompletedRun {
	if m.current == nil {
		return m.lastFinished
	}

	state := m.current
	var logContent *string
	if data, err := os.ReadFile(state.LogPath); err == nil {
		s := string(data)
		logContent = &s
	}

	completed := &CompletedRun{
		RunDir:     state.RunDir,
		LogPath:    state.LogPath,
		Command:    state.Command,
		StartedAt:  state.StartedAt,
		LogContent: logContent,
		ExitCode:   exitCode,
	}
	m.lastFinished = completed
	m.current = nil
	return completed
}

// splitLines splits content into lines, preserving line content.
func splitLines(content []byte) [][]byte {
	var lines [][]byte
	start := 0
	for i, b := range content {
		if b == '\n' {
			lines = append(lines, content[start:i])
			start = i + 1
		}
	}
	if start < len(content) {
		lines = append(lines, content[start:])
	}
	return lines
}

// SetStreamRate sets how fast log lines are written (for testing).
func (m *MockRunManager) SetStreamRate(rate time.Duration) {
	m.streamRate = rate
}

// CopyFullLog copies the entire sample log immediately (no streaming).
func (m *MockRunManager) CopyFullLog() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.current == nil {
		return ErrNotRunning
	}

	src, err := os.Open(m.sampleLogPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dst, err := os.Create(m.current.LogPath)
	if err != nil {
		return err
	}
	defer dst.Close()

	_, err = io.Copy(dst, src)
	return err
}

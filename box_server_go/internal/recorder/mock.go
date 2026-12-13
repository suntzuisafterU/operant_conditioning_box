package recorder

import (
	"os"
	"sync"
)

// MockStarter lets tests exercise the recorder integration without
// spawning ffmpeg. A new Recording is returned for each Start unless
// StartErr is set, in which case Start returns that error and creates
// no file.
type MockStarter struct {
	// StartErr, if non-nil, is returned from Start. The video file is
	// not created.
	StartErr error

	// FailAfterStart, if non-nil, causes the returned Recording to
	// report Failed=true with this reason as soon as it is created.
	// Used to simulate ffmpeg dying mid-recording.
	FailAfterStart string

	// ProbeErr, if non-nil, is returned from Probe. Lets tests cover
	// the boot-time recorder-health surfacing path.
	ProbeErr error
}

// Probe returns ProbeErr (or nil). Mock never touches a real binary.
func (m *MockStarter) Probe() error { return m.ProbeErr }

// Start records a stub MP4 file (zero-byte) and returns a MockRecording.
func (m *MockStarter) Start(videoPath string) (Recording, error) {
	if m.StartErr != nil {
		return nil, m.StartErr
	}
	f, err := os.Create(videoPath)
	if err != nil {
		return nil, err
	}
	f.Close()
	rec := &MockRecording{active: true, path: videoPath}
	if m.FailAfterStart != "" {
		rec.failed = true
		rec.reason = m.FailAfterStart
	}
	return rec, nil
}

// MockRecording is the Recording returned by MockStarter.
type MockRecording struct {
	mu      sync.Mutex
	active  bool
	failed  bool
	reason  string
	stopped bool
	path    string
}

// MarkFailed flips the recording into the failed state mid-run. Tests
// use this to simulate ffmpeg dying after recording started.
func (r *MockRecording) MarkFailed(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.active = false
	r.failed = true
	r.reason = reason
}

func (r *MockRecording) Stop() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return nil
	}
	r.stopped = true
	r.active = false
	return nil
}

func (r *MockRecording) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return Status{Active: r.active, Failed: r.failed, Reason: r.reason}
}

// nilRecording is used as a sentinel when recording is disabled (no
// camera configured or recording opt-out). Its Status reports neither
// active nor failed; Stop is a no-op.
type nilRecording struct{}

// NilRecording returns a Recording that is permanently inactive. Used by
// the runner when recording is opted out (e.g., /script, /prime) so
// status surfacing logic doesn't have to nil-check everywhere.
func NilRecording() Recording { return nilRecording{} }

func (nilRecording) Stop() error    { return nil }
func (nilRecording) Status() Status { return Status{} }

// Compile-time check that the interface is satisfied.
var _ Recording = (*MockRecording)(nil)
var _ Starter = (*MockStarter)(nil)

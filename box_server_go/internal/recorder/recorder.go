// Package recorder owns the ffmpeg subprocess that records one MP4
// file per behavioral run. It is decoupled from the runner so the
// runner can be tested without ffmpeg or a camera.
//
// The lifecycle is:
//
//	rec, err := starter.Start(videoPath)   // blocks until first frame or fails
//	defer rec.Stop()                        // safe to call multiple times
//	rec.Status()                            // active/failed/reason at any time
//
// A failed Start returns an error and writes nothing to videoPath. The
// caller is expected to log and continue without recording (the run
// itself is not aborted), then surface the failure via /status.
package recorder

import "errors"

// ErrAlreadyStarted is returned if Start is called on a Starter that is
// already managing a live Recording. Callers should create a fresh
// Starter per concurrent recording, or use one Starter sequentially.
var ErrAlreadyStarted = errors.New("recorder already started")

// Status describes the current state of one recording. Fields are valid
// both during and after the recording — after Stop, Active is false and
// Failed reflects whether anything went wrong while recording was alive.
type Status struct {
	Active bool   `json:"active"`
	Failed bool   `json:"failed"`
	Reason string `json:"reason,omitempty"`
}

// Recording is the handle returned by Starter.Start. The caller owns it
// and must call Stop when the corresponding run ends.
type Recording interface {
	// Stop ends the recording cleanly: SIGINT first so ffmpeg writes the
	// MP4 trailer, then SIGKILL after a grace period if it hasn't exited.
	// Safe to call multiple times; subsequent calls are no-ops.
	Stop() error

	// Status reports the current recording state. Cheap; safe to poll.
	Status() Status
}

// Starter creates Recordings. One Starter instance is constructed at
// server boot and reused across runs; each Start spawns a fresh ffmpeg.
type Starter interface {
	// Start begins recording to videoPath. It blocks until ffmpeg has
	// emitted its first frame OR a timeout elapses; on timeout it kills
	// ffmpeg and returns an error. On success, the returned Recording is
	// already in the Active state.
	Start(videoPath string) (Recording, error)

	// Probe verifies the underlying recorder dependencies (binary present,
	// required encoder available, etc.) without spawning a recording.
	// Called once at server boot so a missing dependency surfaces in
	// /status and the server log instead of being discovered per-run.
	// Returns nil if the recorder is ready to record.
	Probe() error
}

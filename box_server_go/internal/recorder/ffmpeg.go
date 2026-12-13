package recorder

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"box_server/internal/recdebug"
)

// Defaults tuned for the Arducam B0506 (USB UVC, MJPEG-only) on a Pi
// 3B+/4 with hardware H.264 (h264_v4l2m2m) at 4 Mbps. See the video
// storage roadmap for rationale.
const (
	DefaultFirstFrameTimeout = 1500 * time.Millisecond
	DefaultStopGrace         = 10 * time.Second
	defaultPollInterval      = 50 * time.Millisecond

	DefaultWidth       = 1920
	DefaultHeight      = 1080
	DefaultFramerate   = 30
	DefaultBitrateBps  = 4_000_000
	DefaultEncoder     = "h264_v4l2m2m"
	DefaultInputFormat = "mjpeg"
)

// FFmpegStarter spawns ffmpeg processes that record fragmented MP4 to
// disk. Construct one and reuse it across runs; Start spawns a fresh
// process per call.
type FFmpegStarter struct {
	// DevicePath is the V4L2 device, e.g. /dev/video0.
	DevicePath string

	Width       int
	Height      int
	Framerate   int
	BitrateBps  int
	Encoder     string
	InputFormat string

	FirstFrameTimeout time.Duration
	StopGracePeriod   time.Duration

	// InputArgsOverride, when non-nil, replaces the default V4L2 input
	// args. Tests use this to feed ffmpeg from `-f lavfi -i testsrc`
	// instead of a camera.
	InputArgsOverride []string

	// FFmpegPath, when set, overrides the default "ffmpeg" lookup.
	FFmpegPath string
}

// NewFFmpegStarter returns a Starter pre-filled with sensible defaults.
func NewFFmpegStarter(devicePath string) *FFmpegStarter {
	return &FFmpegStarter{
		DevicePath:        devicePath,
		Width:             DefaultWidth,
		Height:            DefaultHeight,
		Framerate:         DefaultFramerate,
		BitrateBps:        DefaultBitrateBps,
		Encoder:           DefaultEncoder,
		InputFormat:       DefaultInputFormat,
		FirstFrameTimeout: DefaultFirstFrameTimeout,
		StopGracePeriod:   DefaultStopGrace,
	}
}

// Start spawns ffmpeg, waits for it to produce its first frame at
// videoPath, and returns the live Recording. On timeout or early exit
// it kills ffmpeg, removes any partial file, and returns an error.
func (s *FFmpegStarter) Start(videoPath string) (Recording, error) {
	args := s.buildArgs(videoPath)
	bin := s.ffmpegBinary()
	recdebug.Logf("ffmpeg.Start: bin=%s videoPath=%s", bin, videoPath)
	recdebug.Logf("ffmpeg.Start: full cmdline = %s %s", bin, strings.Join(args, " "))
	cmd := exec.Command(bin, args...)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		recdebug.Logf("ffmpeg.Start: cmd.Start FAILED err=%v", err)
		return nil, fmt.Errorf("ffmpeg start: %w", err)
	}
	recdebug.Logf("ffmpeg.Start: cmd.Start ok pid=%d", cmd.Process.Pid)

	rec := &ffmpegRecording{
		cmd:       cmd,
		videoPath: videoPath,
		stopGrace: s.stopGrace(),
		stderr:    &stderr,
		done:      make(chan struct{}),
	}
	rec.active.Store(true)

	go func() {
		err := cmd.Wait()
		recdebug.Logf("ffmpeg Wait returned: pid=%d err=%v stopRequested=%v stderrTail=%q",
			cmd.Process.Pid, err, rec.stopRequested.Load(), tail(stderr.String(), 400))
		close(rec.done)
		// If Stop wasn't called, ffmpeg died on its own — surface it.
		if !rec.stopRequested.Load() {
			rec.markFailed(unexpectedExitReason(err, stderr.String()))
		}
	}()

	timeout := s.firstFrameTimeout()
	recdebug.Logf("ffmpeg.Start: waiting for first frame, timeout=%s", timeout)
	if err := waitForFirstFrame(videoPath, rec.done, timeout); err != nil {
		recdebug.Logf("ffmpeg.Start: waitForFirstFrame FAILED err=%v stderrTail=%q",
			err, tail(stderr.String(), 400))
		// Kill before returning so we don't leak a process. Stop also
		// drains the done channel.
		_ = rec.Stop()
		// Clean up the partial file so the videos dir doesn't accumulate
		// header-only stubs from failed starts.
		_ = os.Remove(videoPath)
		return nil, fmt.Errorf("%w: %s", err, tail(stderr.String(), 200))
	}
	recdebug.Logf("ffmpeg.Start: first frame seen, recording active pid=%d", cmd.Process.Pid)

	return rec, nil
}

func (s *FFmpegStarter) ffmpegBinary() string {
	if s.FFmpegPath != "" {
		return s.FFmpegPath
	}
	return "ffmpeg"
}

// defaultProbeTimeout caps the `ffmpeg -encoders` invocation done by
// Probe. The command is local and should return in well under a second
// on healthy hardware; the timeout exists only to keep server boot from
// hanging if ffmpeg ever wedges.
const defaultProbeTimeout = 5 * time.Second

// Probe verifies that the ffmpeg binary is on PATH (or at FFmpegPath)
// and that the configured encoder is compiled in. Returns nil on
// success; otherwise returns a one-line error suitable for surfacing to
// the operator via logs and /status. Probe never spawns a recording.
func (s *FFmpegStarter) Probe() error {
	bin := s.ffmpegBinary()
	resolved, err := exec.LookPath(bin)
	if err != nil {
		return fmt.Errorf("ffmpeg binary %q not found on PATH: install with `apt install ffmpeg`", bin)
	}

	encoder := nonEmpty(s.Encoder, DefaultEncoder)
	ctx, cancel := context.WithTimeout(context.Background(), defaultProbeTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, resolved, "-hide_banner", "-encoders")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg -encoders failed: %v: %s", err, tail(string(out), 200))
	}
	if !encoderListed(string(out), encoder) {
		return fmt.Errorf("ffmpeg encoder %q not available (run `ffmpeg -encoders | grep %s`)", encoder, encoder)
	}
	return nil
}

// encoderListed scans `ffmpeg -encoders` output for the named encoder.
// The encoder list is whitespace-formatted with the codec name in the
// second column; we match on a whole-word boundary so e.g. "h264" does
// not falsely match "h264_v4l2m2m" when the caller asked for "h264".
func encoderListed(output, encoder string) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[1] == encoder {
			return true
		}
	}
	return false
}

func (s *FFmpegStarter) firstFrameTimeout() time.Duration {
	if s.FirstFrameTimeout > 0 {
		return s.FirstFrameTimeout
	}
	return DefaultFirstFrameTimeout
}

func (s *FFmpegStarter) stopGrace() time.Duration {
	if s.StopGracePeriod > 0 {
		return s.StopGracePeriod
	}
	return DefaultStopGrace
}

func (s *FFmpegStarter) buildArgs(videoPath string) []string {
	args := []string{
		"-hide_banner",
		"-loglevel", "warning",
		"-nostats",
	}

	if len(s.InputArgsOverride) > 0 {
		args = append(args, s.InputArgsOverride...)
	} else {
		args = append(args,
			"-f", "v4l2",
			"-input_format", nonEmpty(s.InputFormat, DefaultInputFormat),
			"-video_size", fmt.Sprintf("%dx%d", nonZero(s.Width, DefaultWidth), nonZero(s.Height, DefaultHeight)),
			"-framerate", fmt.Sprintf("%d", nonZero(s.Framerate, DefaultFramerate)),
			"-i", s.DevicePath,
		)
	}

	args = append(args,
		"-c:v", nonEmpty(s.Encoder, DefaultEncoder),
		"-b:v", fmt.Sprintf("%d", nonZero(s.BitrateBps, DefaultBitrateBps)),
		"-pix_fmt", "yuv420p",
		"-movflags", "+frag_keyframe+empty_moov+default_base_moof",
		"-f", "mp4",
		"-y", // overwrite if exists; runner names are unique per index
		videoPath,
	)

	return args
}

// ffmpegRecording is the live Recording returned by FFmpegStarter.Start.
type ffmpegRecording struct {
	cmd       *exec.Cmd
	videoPath string
	stopGrace time.Duration
	stderr    *bytes.Buffer
	done      chan struct{}

	active        atomic.Bool
	stopRequested atomic.Bool

	failedMu sync.Mutex
	failed   bool
	reason   string
}

func (r *ffmpegRecording) Stop() error {
	if !r.stopRequested.CompareAndSwap(false, true) {
		// Already stopping; just wait for the watcher to finish.
		<-r.done
		return nil
	}

	// SIGINT lets ffmpeg flush the MP4 trailer. SIGTERM works too but
	// SIGINT is what ffmpeg's docs recommend.
	if r.cmd.Process != nil {
		_ = r.cmd.Process.Signal(syscall.SIGINT)
	}

	select {
	case <-r.done:
	case <-time.After(r.stopGrace):
		if r.cmd.Process != nil {
			_ = r.cmd.Process.Kill()
		}
		<-r.done
	}

	r.active.Store(false)
	return nil
}

func (r *ffmpegRecording) Status() Status {
	r.failedMu.Lock()
	defer r.failedMu.Unlock()
	return Status{
		Active: r.active.Load() && !r.failed,
		Failed: r.failed,
		Reason: r.reason,
	}
}

func (r *ffmpegRecording) markFailed(reason string) {
	r.failedMu.Lock()
	defer r.failedMu.Unlock()
	if r.failed {
		return
	}
	r.failed = true
	r.reason = reason
	r.active.Store(false)
}

// waitForFirstFrame polls videoPath for evidence ffmpeg has started
// writing frames. We capture the file's first-observed size, then look
// for any subsequent poll that shows it has grown. This tolerates the
// brief stalls between frames at low frame rates better than a strict
// adjacent-poll comparison. Aborts early if ffmpeg dies first.
func waitForFirstFrame(videoPath string, exitCh <-chan struct{}, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var firstSize int64 = -1
	var ticks int

	for {
		select {
		case <-exitCh:
			recdebug.Logf("waitForFirstFrame: ffmpeg exited (tick=%d, firstSize=%d)", ticks, firstSize)
			return fmt.Errorf("ffmpeg exited before producing a frame")
		default:
		}

		if info, err := os.Stat(videoPath); err == nil {
			switch {
			case firstSize < 0:
				firstSize = info.Size()
				recdebug.Logf("waitForFirstFrame: first stat tick=%d size=%d", ticks, firstSize)
			case info.Size() > firstSize:
				recdebug.Logf("waitForFirstFrame: file grew tick=%d %d -> %d", ticks, firstSize, info.Size())
				return nil
			}
		} else if ticks%10 == 0 {
			recdebug.Logf("waitForFirstFrame: stat err tick=%d err=%v", ticks, err)
		}

		if time.Now().After(deadline) {
			recdebug.Logf("waitForFirstFrame: TIMEOUT after %s ticks=%d firstSize=%d", timeout, ticks, firstSize)
			return fmt.Errorf("ffmpeg did not produce a frame within %s", timeout)
		}

		ticks++
		select {
		case <-exitCh:
			recdebug.Logf("waitForFirstFrame: ffmpeg exited mid-sleep (tick=%d)", ticks)
			return fmt.Errorf("ffmpeg exited before producing a frame")
		case <-time.After(defaultPollInterval):
		}
	}
}

// unexpectedExitReason builds a one-line description of an ffmpeg crash
// for status surfacing. The stderr tail helps users diagnose missing
// /dev/video0, missing encoder, busy device, etc.
func unexpectedExitReason(waitErr error, stderr string) string {
	tail := tail(stderr, 200)
	if waitErr == nil {
		return fmt.Sprintf("ffmpeg exited unexpectedly (no error): %s", tail)
	}
	return fmt.Sprintf("ffmpeg exited unexpectedly: %v: %s", waitErr, tail)
}

// tail returns the last n characters of s, with leading/trailing
// whitespace and embedded newlines collapsed for one-line presentation.
func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = s[len(s)-n:]
	}
	return strings.Join(strings.Fields(s), " ")
}

func nonEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func nonZero(n, fallback int) int {
	if n == 0 {
		return fallback
	}
	return n
}

var _ Starter = (*FFmpegStarter)(nil)

// processForTest is exported only within the package and lets tests
// reach the underlying ffmpeg process to simulate a crash via signal.
// Returns nil for non-ffmpeg recordings (e.g., MockRecording).
func processForTest(rec Recording) *os.Process {
	r, ok := rec.(*ffmpegRecording)
	if !ok || r.cmd == nil {
		return nil
	}
	return r.cmd.Process
}

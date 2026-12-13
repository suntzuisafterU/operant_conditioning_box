package recorder

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// requireFFmpeg skips the test if ffmpeg is not on PATH. Lets CI without
// ffmpeg installed still run the rest of the suite.
func requireFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
}

// testStarter returns a starter wired to lavfi testsrc so we don't need
// a real V4L2 camera. libx264 is used because Pi-only h264_v4l2m2m
// won't be present on a dev box.
func testStarter() *FFmpegStarter {
	return &FFmpegStarter{
		FirstFrameTimeout: 3 * time.Second,
		StopGracePeriod:   2 * time.Second,
		Encoder:           "libx264",
		BitrateBps:        500_000,
		InputArgsOverride: []string{
			"-f", "lavfi",
			"-i", "testsrc=size=320x240:rate=30",
		},
	}
}

func TestFFmpegStartProducesGrowingFile(t *testing.T) {
	requireFFmpeg(t)

	dir := t.TempDir()
	path := filepath.Join(dir, "video.mp4")

	rec, err := testStarter().Start(path)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() { _ = rec.Stop() })

	st := rec.Status()
	if !st.Active || st.Failed {
		t.Fatalf("after Start: want Active=true Failed=false, got %+v", st)
	}

	// Stop should write the trailer cleanly so the file is playable.
	if err := rec.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Size() < 4096 {
		t.Fatalf("expected video to have content, got %d bytes", info.Size())
	}

	st = rec.Status()
	if st.Active {
		t.Fatalf("after Stop: want Active=false, got %+v", st)
	}
	if st.Failed {
		t.Fatalf("clean stop should not be marked failed, got %+v", st)
	}
}

func TestFFmpegStartFailsWhenBinaryMissing(t *testing.T) {
	dir := t.TempDir()

	starter := testStarter()
	starter.FFmpegPath = filepath.Join(dir, "no_such_ffmpeg")

	_, err := starter.Start(filepath.Join(dir, "video.mp4"))
	if err == nil {
		t.Fatal("expected start to fail with missing binary")
	}
	if !strings.Contains(err.Error(), "ffmpeg") {
		t.Fatalf("expected error to mention ffmpeg, got %v", err)
	}
}

func TestProbeSucceedsWithDefaultEncoderOnDevBox(t *testing.T) {
	requireFFmpeg(t)

	// libx264 is what ffmpeg ships with on a typical dev box (Linux/Mac
	// homebrew). h264_v4l2m2m is Pi-only so we don't test for it here.
	starter := &FFmpegStarter{Encoder: "libx264"}
	if err := starter.Probe(); err != nil {
		t.Fatalf("probe with libx264 should succeed on a box with ffmpeg: %v", err)
	}
}

func TestProbeFailsWhenBinaryMissing(t *testing.T) {
	dir := t.TempDir()
	starter := &FFmpegStarter{
		FFmpegPath: filepath.Join(dir, "no_such_ffmpeg"),
		Encoder:    "libx264",
	}
	err := starter.Probe()
	if err == nil {
		t.Fatal("expected probe to fail with missing binary")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected error to mention 'not found', got %v", err)
	}
	if !strings.Contains(err.Error(), "apt install ffmpeg") {
		t.Fatalf("expected install hint in error, got %v", err)
	}
}

func TestProbeFailsWhenEncoderMissing(t *testing.T) {
	requireFFmpeg(t)
	starter := &FFmpegStarter{Encoder: "no_such_encoder_xyz"}
	err := starter.Probe()
	if err == nil {
		t.Fatal("expected probe to fail with bogus encoder")
	}
	if !strings.Contains(err.Error(), "no_such_encoder_xyz") {
		t.Fatalf("expected error to mention encoder name, got %v", err)
	}
}

func TestEncoderListedMatchesWholeWord(t *testing.T) {
	// Sample copied from real `ffmpeg -encoders` output.
	sample := strings.Join([]string{
		" V..... libx264              libx264 H.264 / AVC / MPEG-4 AVC / MPEG-4 part 10 (codec h264)",
		" V..... h264_v4l2m2m         V4L2 mem2mem H.264 encoder wrapper (codec h264)",
		" A..... aac                  AAC (Advanced Audio Coding)",
	}, "\n")
	cases := map[string]bool{
		"libx264":      true,
		"h264_v4l2m2m": true,
		"aac":          true,
		"h264":         false, // appears only in description, not as the codec name column
		"missing":      false,
	}
	for enc, want := range cases {
		if got := encoderListed(sample, enc); got != want {
			t.Errorf("encoderListed(%q): got %v, want %v", enc, got, want)
		}
	}
}

func TestFFmpegStartFailsWhenNoFramesProduced(t *testing.T) {
	requireFFmpeg(t)

	dir := t.TempDir()
	path := filepath.Join(dir, "video.mp4")

	// Bogus input args make ffmpeg exit immediately.
	starter := &FFmpegStarter{
		FirstFrameTimeout: 1 * time.Second,
		StopGracePeriod:   2 * time.Second,
		Encoder:           "libx264",
		InputArgsOverride: []string{
			"-f", "lavfi",
			"-i", "thisIsNotAValidSource",
		},
	}

	_, err := starter.Start(path)
	if err == nil {
		t.Fatal("expected start to fail")
	}

	// The partial file (if any) should be cleaned up.
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected no leftover file, got: %v", err)
	}
}

func TestFFmpegRecordingDetectsUnexpectedExit(t *testing.T) {
	requireFFmpeg(t)

	dir := t.TempDir()
	path := filepath.Join(dir, "video.mp4")

	// Long-running input so Start returns cleanly. We then SIGKILL the
	// ffmpeg process from outside to simulate a crash and verify Status
	// flips to Failed=true. Using a signal instead of relying on lavfi
	// duration/rate timing keeps the test deterministic.
	rec, err := testStarter().Start(path)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() { _ = rec.Stop() })

	proc := processForTest(rec)
	if proc == nil {
		t.Fatal("expected an underlying ffmpeg process")
	}
	if err := proc.Signal(syscall.SIGKILL); err != nil {
		t.Fatalf("kill: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if rec.Status().Failed {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	st := rec.Status()
	if !st.Failed {
		t.Fatalf("expected Failed=true after SIGKILL, got %+v", st)
	}
	if st.Active {
		t.Fatalf("expected Active=false after SIGKILL, got %+v", st)
	}
	if st.Reason == "" {
		t.Fatalf("expected non-empty Reason on failure")
	}
}

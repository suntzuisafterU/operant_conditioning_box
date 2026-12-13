package recorder

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMockStarterStartCreatesFile(t *testing.T) {
	dir := t.TempDir()
	starter := &MockStarter{}

	path := filepath.Join(dir, "video.mp4")
	rec, err := starter.Start(path)
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected file at %s, got: %v", path, err)
	}

	st := rec.Status()
	if !st.Active || st.Failed {
		t.Fatalf("fresh recording: want Active=true Failed=false, got %+v", st)
	}

	if err := rec.Stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}

	st = rec.Status()
	if st.Active {
		t.Fatalf("after stop: want Active=false, got %+v", st)
	}
}

func TestMockStarterStartErr(t *testing.T) {
	dir := t.TempDir()
	want := errors.New("camera unplugged")
	starter := &MockStarter{StartErr: want}

	path := filepath.Join(dir, "video.mp4")
	rec, err := starter.Start(path)
	if !errors.Is(err, want) {
		t.Fatalf("expected %v, got %v", want, err)
	}
	if rec != nil {
		t.Fatalf("expected nil recording, got %v", rec)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected no file at %s, got %v", path, err)
	}
}

func TestMockRecordingMarkFailed(t *testing.T) {
	dir := t.TempDir()
	starter := &MockStarter{}

	rec, err := starter.Start(filepath.Join(dir, "video.mp4"))
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	mr := rec.(*MockRecording)
	mr.MarkFailed("ffmpeg died")

	st := rec.Status()
	if st.Active || !st.Failed || st.Reason != "ffmpeg died" {
		t.Fatalf("want failed=true reason='ffmpeg died', got %+v", st)
	}
}

func TestStopIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	starter := &MockStarter{}

	rec, err := starter.Start(filepath.Join(dir, "video.mp4"))
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := rec.Stop(); err != nil {
		t.Fatalf("stop 1: %v", err)
	}
	if err := rec.Stop(); err != nil {
		t.Fatalf("stop 2: %v", err)
	}
}

func TestNilRecording(t *testing.T) {
	rec := NilRecording()
	st := rec.Status()
	if st.Active || st.Failed {
		t.Fatalf("nil recording status should be zero, got %+v", st)
	}
	if err := rec.Stop(); err != nil {
		t.Fatalf("nil stop: %v", err)
	}
}

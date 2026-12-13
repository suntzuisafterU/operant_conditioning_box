package videodownloader

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rats_gui_client/internal/apiclient"
	"rats_gui_client/internal/videocache"
)

// fakeBox stands up a fake box server that serves /videos and
// /videos/{hash} for one or more in-memory videos. It uses
// http.ServeContent so Range requests are honored, which lets us
// exercise resume in tests.
type fakeBox struct {
	t      *testing.T
	server *httptest.Server
	mu     sync.Mutex // guards Videos
	Videos map[string][]byte // hash -> bytes
	Names  map[string]string // hash -> filename
	Sizes  map[string]int64  // hash -> declared size
	Stats  fakeStats
}

type fakeStats struct {
	listCalls     int
	downloadCalls int
	rangeCalls    int
}

func newFakeBox(t *testing.T) *fakeBox {
	t.Helper()
	fb := &fakeBox{
		t:      t,
		Videos: make(map[string][]byte),
		Names:  make(map[string]string),
		Sizes:  make(map[string]int64),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /videos", func(w http.ResponseWriter, r *http.Request) {
		fb.mu.Lock()
		defer fb.mu.Unlock()
		fb.Stats.listCalls++
		var out []apiclient.Video
		for h, body := range fb.Videos {
			size := int64(len(body))
			if s, ok := fb.Sizes[h]; ok {
				size = s
			}
			out = append(out, apiclient.Video{
				Hash:      h,
				Filename:  fb.Names[h],
				SizeBytes: size,
				Index:     1,
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("GET /videos/{hash}", func(w http.ResponseWriter, r *http.Request) {
		hash := r.PathValue("hash")
		fb.mu.Lock()
		body, ok := fb.Videos[hash]
		name := fb.Names[hash]
		fb.Stats.downloadCalls++
		if r.Header.Get("Range") != "" {
			fb.Stats.rangeCalls++
		}
		fb.mu.Unlock()
		if !ok {
			http.Error(w, "no such hash", http.StatusNotFound)
			return
		}
		w.Header().Set("ETag", `"`+hash+`"`)
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, name, time.Now(), bytes.NewReader(body))
	})
	fb.server = httptest.NewServer(mux)
	t.Cleanup(fb.server.Close)
	return fb
}

func (fb *fakeBox) addVideo(name string, body []byte) string {
	sum := sha256.Sum256(body)
	h := hex.EncodeToString(sum[:])
	fb.mu.Lock()
	defer fb.mu.Unlock()
	fb.Videos[h] = body
	fb.Names[h] = name
	return h
}

func (fb *fakeBox) URL() string { return fb.server.URL }

func newManager(t *testing.T) (*Manager, *videocache.Cache, string) {
	t.Helper()
	saveDir := t.TempDir()
	cacheDir := t.TempDir()
	cache := videocache.New(filepath.Join(cacheDir, "video_cache.json"), saveDir)
	api := apiclient.New()
	mgr := New(api, cache, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(mgr.Stop)
	return mgr, cache, saveDir
}

// waitFor polls cond up to deadline and fails the test on timeout.
func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", msg)
}

func TestRefreshDownloadsMissingVideos(t *testing.T) {
	fb := newFakeBox(t)
	body := []byte("HELLO RATS VIDEO BYTES " + strings.Repeat("xx", 200))
	hash := fb.addVideo("00001_test.mp4", body)

	mgr, cache, saveDir := newManager(t)

	if err := mgr.RefreshBox(context.Background(), fb.URL()); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	waitFor(t, func() bool { return cache.Has(hash) }, "download never recorded")

	got, err := os.ReadFile(filepath.Join(saveDir, "00001_test.mp4"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(got) != string(body) {
		t.Errorf("downloaded bytes mismatch")
	}

	// Status should be Done.
	states := mgr.StatesFor(fb.URL())
	if len(states) != 1 || states[0].State != StateDone {
		t.Errorf("expected one Done state, got %+v", states)
	}
}

func TestRefreshSkipsAlreadyCachedVideos(t *testing.T) {
	fb := newFakeBox(t)
	body := []byte("already-have-this")
	hash := fb.addVideo("00001_existing.mp4", body)

	mgr, cache, saveDir := newManager(t)
	// Pre-populate the cache as if a prior session downloaded it.
	if err := os.WriteFile(filepath.Join(saveDir, "00001_existing.mp4"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cache.Record(hash, "00001_existing.mp4"); err != nil {
		t.Fatal(err)
	}

	if err := mgr.RefreshBox(context.Background(), fb.URL()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	time.Sleep(150 * time.Millisecond)

	if fb.Stats.downloadCalls != 0 {
		t.Errorf("expected no download calls for cached video, got %d", fb.Stats.downloadCalls)
	}
	states := mgr.StatesFor(fb.URL())
	if len(states) != 1 || states[0].State != StateDone {
		t.Errorf("expected Done state for cached video, got %+v", states)
	}
}

func TestRefreshFailsWithoutSaveDir(t *testing.T) {
	cacheDir := t.TempDir()
	cache := videocache.New(filepath.Join(cacheDir, "video_cache.json"), "")
	mgr := New(apiclient.New(), cache, nil)
	t.Cleanup(mgr.Stop)

	err := mgr.RefreshBox(context.Background(), "http://localhost:1")
	if !errors.Is(err, ErrNoSaveDir) {
		t.Errorf("expected ErrNoSaveDir, got %v", err)
	}
}

func TestResumeUsesRangeRequest(t *testing.T) {
	fb := newFakeBox(t)
	body := []byte(strings.Repeat("R", 4096))
	hash := fb.addVideo("00001_resume.mp4", body)

	mgr, _, saveDir := newManager(t)

	// Pre-stage a partial download so the manager picks up where it
	// left off.
	partPath := filepath.Join(saveDir, "00001_resume.mp4.part")
	if err := os.WriteFile(partPath, body[:1024], 0o644); err != nil {
		t.Fatal(err)
	}

	if err := mgr.RefreshBox(context.Background(), fb.URL()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	waitFor(t, func() bool {
		_, err := os.Stat(filepath.Join(saveDir, "00001_resume.mp4"))
		return err == nil
	}, "resumed file not finalized")

	if fb.Stats.rangeCalls == 0 {
		t.Errorf("expected at least one Range request to fetch resumed bytes")
	}
	got, err := os.ReadFile(filepath.Join(saveDir, "00001_resume.mp4"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(got) != string(body) {
		t.Errorf("resumed file content mismatch")
	}
	gotHash := sha256.Sum256(got)
	if hex.EncodeToString(gotHash[:]) != hash {
		t.Errorf("hash mismatch after resume")
	}
}

func TestHashMismatchRemovesPartial(t *testing.T) {
	fb := newFakeBox(t)
	// Advertise a hash that doesn't match the bytes the server serves.
	fb.mu.Lock()
	fb.Videos["pretendhash"] = []byte("MISMATCHING BODY")
	fb.Names["pretendhash"] = "00001_bad.mp4"
	fb.Sizes["pretendhash"] = int64(len("MISMATCHING BODY"))
	fb.mu.Unlock()

	mgr, _, saveDir := newManager(t)
	if err := mgr.RefreshBox(context.Background(), fb.URL()); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	// Wait for the fail state.
	waitFor(t, func() bool {
		for _, s := range mgr.StatesFor(fb.URL()) {
			if s.State == StateFailed {
				return true
			}
		}
		return false
	}, "expected failed state on hash mismatch")

	if _, err := os.Stat(filepath.Join(saveDir, "00001_bad.mp4.part")); !os.IsNotExist(err) {
		t.Errorf("expected .part removed on hash mismatch, got: %v", err)
	}

	failures := 0
	for _, s := range mgr.StatesFor(fb.URL()) {
		if s.State == StateFailed {
			failures++
			if !strings.Contains(s.Reason, "hash mismatch") {
				t.Errorf("expected hash-mismatch reason, got %q", s.Reason)
			}
		}
	}
	if failures != 1 {
		t.Errorf("expected 1 failed entry, got %d", failures)
	}
}

func TestActiveCount(t *testing.T) {
	fb := newFakeBox(t)
	hash := fb.addVideo("00001_count.mp4", []byte("x"))
	mgr, _, _ := newManager(t)

	if err := mgr.RefreshBox(context.Background(), fb.URL()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	waitFor(t, func() bool {
		active, total := mgr.ActiveCount(fb.URL())
		_ = hash
		return total == 1 && active == 0
	}, "active count never settled to 0/1")
}

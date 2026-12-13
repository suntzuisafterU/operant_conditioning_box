package videos

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeFakeVideo creates a fake .mp4 of the given size in dir under
// the canonical name shape. Returns the full path and the SHA-256 of
// the bytes written.
func writeFakeVideo(t *testing.T, dir string, idx int, sizeBytes int) (string, string) {
	t.Helper()
	name := fmt.Sprintf("%05d_20260503_120000_boxA_M%03d.mp4", idx, idx)
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, sizeBytes)
	for i := range data {
		// Mix idx in so each file gets a unique hash even at the same
		// size; otherwise all entries collide on one map key.
		data[i] = byte((i + idx*7) % 251)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return path, hex.EncodeToString(sum[:])
}

func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", msg)
}

func TestNotifyClosedHashesAndIndexes(t *testing.T) {
	dir := t.TempDir()
	mgr, err := New(dir, 0)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	mgr.Start()
	t.Cleanup(mgr.Stop)

	path, want := writeFakeVideo(t, dir, 1, 8192)
	mgr.NotifyClosed(path, RunMeta{
		Index:     1,
		BoxName:   "boxA",
		MouseID:   "M001",
		StartedAt: time.Date(2026, 5, 3, 12, 0, 0, 0, time.UTC),
		Command:   "five_choice --mouse-id M001",
	})

	waitFor(t, func() bool {
		_, ok := mgr.Get(want)
		return ok
	}, "entry never appeared in index")

	got, ok := mgr.Get(want)
	if !ok {
		t.Fatal("hash not in index")
	}
	if got.Hash != want {
		t.Errorf("hash: got %s want %s", got.Hash, want)
	}
	if got.SizeBytes != 8192 {
		t.Errorf("size: got %d want 8192", got.SizeBytes)
	}
	if got.Index != 1 || got.BoxName != "boxA" || got.MouseID != "M001" {
		t.Errorf("metadata mismatch: %+v", got)
	}

	// Sidecar should exist with the same content.
	side, err := os.ReadFile(sidecarPath(path))
	if err != nil {
		t.Fatalf("sidecar: %v", err)
	}
	var entry Entry
	if err := json.Unmarshal(side, &entry); err != nil {
		t.Fatalf("parse sidecar: %v", err)
	}
	if entry.Hash != want {
		t.Errorf("sidecar hash mismatch")
	}

	// index.json should exist with one entry.
	idx, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	var entries []Entry
	if err := json.Unmarshal(idx, &entries); err != nil {
		t.Fatalf("parse index: %v", err)
	}
	if len(entries) != 1 || entries[0].Hash != want {
		t.Errorf("index unexpected: %+v", entries)
	}
}

func TestEvictionRespectsCapAndKeepsMax(t *testing.T) {
	dir := t.TempDir()
	// Cap is 3 KB; each video is 1 KB. We'll create 5 videos and
	// expect eviction to leave 3 (the budget) with the highest index
	// preserved.
	mgr, err := New(dir, 3*1024)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	mgr.Start()
	t.Cleanup(mgr.Stop)

	for i := 1; i <= 5; i++ {
		path, _ := writeFakeVideo(t, dir, i, 1024)
		mgr.NotifyClosed(path, RunMeta{
			Index:     i,
			BoxName:   "boxA",
			MouseID:   fmt.Sprintf("M%03d", i),
			StartedAt: time.Date(2026, 5, 3, 12, 0, 0, 0, time.UTC),
		})
	}

	// Wait for all 5 jobs to be processed (highest index reaches 5) AND
	// eviction to have settled to the cap. Just waiting on len==3 is
	// racy: under -race the worker is slow enough that 3 entries
	// briefly exists during the climb (after job 3, before jobs 4–5),
	// and the test would assert against the pre-eviction state.
	waitFor(t, func() bool {
		entries := mgr.List()
		if len(entries) != 3 {
			return false
		}
		// Highest index present means jobs 4 and 5 have finalized.
		return entries[len(entries)-1].Index == 5
	}, fmt.Sprintf("eviction did not settle to entries [3,4,5]; current=%+v", mgr.List()))

	got := mgr.List()
	if len(got) != 3 {
		t.Fatalf("len: got %d want 3", len(got))
	}
	// Should be 3, 4, 5 (lowest evicted first).
	for i, e := range got {
		want := i + 3
		if e.Index != want {
			t.Errorf("entry[%d].Index = %d, want %d", i, e.Index, want)
		}
	}

	// Highest-indexed file must still exist on disk.
	last := filepath.Join(dir, fmt.Sprintf("%05d_20260503_120000_boxA_M%03d.mp4", 5, 5))
	if _, err := os.Stat(last); err != nil {
		t.Errorf("highest-index video should not be evicted: %v", err)
	}
	// Lowest two must be gone.
	for i := 1; i <= 2; i++ {
		victim := filepath.Join(dir, fmt.Sprintf("%05d_20260503_120000_boxA_M%03d.mp4", i, i))
		if _, err := os.Stat(victim); !os.IsNotExist(err) {
			t.Errorf("expected eviction of index %d, file still present", i)
		}
		// Sidecar must also be gone.
		if _, err := os.Stat(victim + sidecarSuffix); !os.IsNotExist(err) {
			t.Errorf("sidecar for evicted index %d still present", i)
		}
	}
}

func TestBootRescanFinalizesOrphans(t *testing.T) {
	dir := t.TempDir()
	// Stage a "crashed before finalize" state: one MP4 on disk, no sidecar.
	path, want := writeFakeVideo(t, dir, 7, 4096)

	mgr, err := New(dir, 0)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	mgr.Start()
	t.Cleanup(mgr.Stop)

	waitFor(t, func() bool {
		_, ok := mgr.Get(want)
		return ok
	}, "orphan never finalized")

	got, ok := mgr.Get(want)
	if !ok {
		t.Fatal("orphan not in index")
	}
	if got.Hash != want {
		t.Errorf("hash mismatch after rescan: got %s want %s", got.Hash, want)
	}
	// Best-effort filename parse should fill index/box/mouse.
	if got.Index != 7 {
		t.Errorf("index: got %d want 7", got.Index)
	}
	if got.BoxName != "boxA" || got.MouseID != "M007" {
		t.Errorf("filename-parsed metadata wrong: box=%q mouse=%q", got.BoxName, got.MouseID)
	}
	// Sidecar should now exist.
	if _, err := os.Stat(sidecarPath(path)); err != nil {
		t.Errorf("sidecar not written by rescan: %v", err)
	}
}

func TestRebuildFromExistingSidecars(t *testing.T) {
	dir := t.TempDir()
	path, hash := writeFakeVideo(t, dir, 3, 2048)
	// Manually create a valid sidecar so rebuild picks it up without
	// requiring the worker.
	entry := Entry{
		Hash:      hash,
		Filename:  filepath.Base(path),
		SizeBytes: 2048,
		Index:     3,
		BoxName:   "boxA",
		MouseID:   "M003",
	}
	side, _ := json.Marshal(entry)
	if err := os.WriteFile(sidecarPath(path), side, 0o644); err != nil {
		t.Fatal(err)
	}

	mgr, err := New(dir, 0)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	t.Cleanup(func() {
		mgr.Start() // start so Stop has something to drain
		mgr.Stop()
	})

	got, ok := mgr.Get(hash)
	if !ok {
		t.Fatal("rebuild didn't pick up sidecar")
	}
	if got.Filename != filepath.Base(path) {
		t.Errorf("filename mismatch: got %s want %s", got.Filename, filepath.Base(path))
	}
}

func TestRebuildDropsOrphanSidecar(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Sidecar referencing an MP4 that doesn't exist.
	side, _ := json.Marshal(Entry{
		Hash:     "deadbeef",
		Filename: "00099_20260503_120000_boxA_M099.mp4",
	})
	sidePath := filepath.Join(dir, "00099_20260503_120000_boxA_M099.mp4"+sidecarSuffix)
	if err := os.WriteFile(sidePath, side, 0o644); err != nil {
		t.Fatal(err)
	}

	mgr, err := New(dir, 0)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	defer func() {
		mgr.Start()
		mgr.Stop()
	}()

	if _, ok := mgr.Get("deadbeef"); ok {
		t.Error("orphan sidecar should not appear in index")
	}
	if _, err := os.Stat(sidePath); !os.IsNotExist(err) {
		t.Errorf("expected orphan sidecar to be removed, still present")
	}
}

func TestParseFilename(t *testing.T) {
	cases := []struct {
		name      string
		wantOK    bool
		wantIdx   int
		wantBox   string
		wantMouse string
	}{
		{"00001_20260503_120000_boxA_M042.mp4", true, 1, "boxA", "M042"},
		{"00042_20260503_120000_box_with_underscore_M042.mp4", true, 42, "box_with_underscore", "M042"},
		{"weird_name.mp4", false, 0, "", ""},
		{"00001_xxxxxxxx_120000_boxA_M042.mp4", false, 0, "", ""},
		{"00001_20260503_120000_singletoken.mp4", true, 1, "singletoken", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseFilename(tc.name)
			if ok != tc.wantOK {
				t.Fatalf("ok: got %v want %v", ok, tc.wantOK)
			}
			if !ok {
				return
			}
			if got.Index != tc.wantIdx {
				t.Errorf("idx: got %d want %d", got.Index, tc.wantIdx)
			}
			if got.BoxName != tc.wantBox {
				t.Errorf("box: got %q want %q", got.BoxName, tc.wantBox)
			}
			if got.MouseID != tc.wantMouse {
				t.Errorf("mouse: got %q want %q", got.MouseID, tc.wantMouse)
			}
		})
	}
}

func TestNoEvictionWhenSingleFile(t *testing.T) {
	dir := t.TempDir()
	mgr, err := New(dir, 100) // tiny cap
	if err != nil {
		t.Fatal(err)
	}
	mgr.Start()
	t.Cleanup(mgr.Stop)

	// One large file, larger than the cap, but the only one — must be preserved.
	path, hash := writeFakeVideo(t, dir, 1, 4096)
	mgr.NotifyClosed(path, RunMeta{Index: 1, BoxName: "boxA", MouseID: "M001"})

	waitFor(t, func() bool {
		_, ok := mgr.Get(hash)
		return ok
	}, "entry never finalized")

	if _, err := os.Stat(path); err != nil {
		t.Errorf("only file should never be evicted, but got: %v", err)
	}
}

func TestSidecarPathSuffix(t *testing.T) {
	if !strings.HasSuffix(sidecarPath("/tmp/x.mp4"), sidecarSuffix) {
		t.Error("sidecar path missing suffix")
	}
}

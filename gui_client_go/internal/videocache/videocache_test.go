package videocache

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func newCache(t *testing.T) (*Cache, string, string) {
	t.Helper()
	cacheDir := t.TempDir()
	saveDir := t.TempDir()
	indexPath := filepath.Join(cacheDir, "video_cache.json")
	return New(indexPath, saveDir), cacheDir, saveDir
}

func TestHasReturnsFalseInitially(t *testing.T) {
	c, _, _ := newCache(t)
	if c.Has("anything") {
		t.Error("fresh cache should not report Has")
	}
}

func TestRecordWritesSidecarAndIndex(t *testing.T) {
	c, _, saveDir := newCache(t)

	// Pretend the GUI just downloaded a video.
	if err := os.WriteFile(filepath.Join(saveDir, "00001_test.mp4"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.Record("hash123", "00001_test.mp4"); err != nil {
		t.Fatalf("record: %v", err)
	}

	if !c.Has("hash123") {
		t.Error("Has should be true after Record")
	}
	if name, ok := c.FilenameFor("hash123"); !ok || name != "00001_test.mp4" {
		t.Errorf("FilenameFor: got %q ok=%v", name, ok)
	}

	// Sidecar exists with the hash.
	side, err := os.ReadFile(filepath.Join(saveDir, "00001_test.mp4"+SidecarSuffix))
	if err != nil {
		t.Fatalf("sidecar: %v", err)
	}
	if want := "hash123\n"; string(side) != want {
		t.Errorf("sidecar contents: got %q want %q", string(side), want)
	}

	// Index file persists across Cache instances.
	c2 := New(c.IndexPath(), saveDir)
	if !c2.Has("hash123") {
		t.Error("fresh cache should pick up persisted index")
	}
}

func TestRecordRequiresSaveDir(t *testing.T) {
	c := New(filepath.Join(t.TempDir(), "video_cache.json"), "")
	err := c.Record("h", "x.mp4")
	if !errors.Is(err, ErrNoSaveDir) {
		t.Errorf("expected ErrNoSaveDir, got %v", err)
	}
}

func TestRecordRejectsPathTraversal(t *testing.T) {
	c, _, _ := newCache(t)
	for _, bad := range []string{"../escape.mp4", "sub/foo.mp4", `back\slash.mp4`} {
		if err := c.Record("h", bad); err == nil {
			t.Errorf("expected error for filename %q", bad)
		}
	}
}

func TestRescanFromSidecars(t *testing.T) {
	c, _, saveDir := newCache(t)

	// Drop a sidecar + MP4 the cache has never seen.
	mp4 := filepath.Join(saveDir, "00007_external.mp4")
	if err := os.WriteFile(mp4, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mp4+SidecarSuffix, []byte("externalhash\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := c.Rescan(); err != nil {
		t.Fatalf("rescan: %v", err)
	}
	if !c.Has("externalhash") {
		t.Error("Rescan should pick up sidecar from disk")
	}
}

func TestRescanIgnoresOrphanSidecar(t *testing.T) {
	c, _, saveDir := newCache(t)

	// Sidecar with no matching MP4 — could be a partial/aborted move.
	if err := os.WriteFile(filepath.Join(saveDir, "00099_ghost.mp4"+SidecarSuffix), []byte("ghosthash\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := c.Rescan(); err != nil {
		t.Fatalf("rescan: %v", err)
	}
	if c.Has("ghosthash") {
		t.Error("Rescan should skip orphan sidecars")
	}
}

func TestForgetRemovesEntryAndFiles(t *testing.T) {
	c, _, saveDir := newCache(t)
	mp4 := filepath.Join(saveDir, "00001_test.mp4")
	if err := os.WriteFile(mp4, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.Record("hashY", "00001_test.mp4"); err != nil {
		t.Fatal(err)
	}
	if err := c.Forget("hashY"); err != nil {
		t.Fatal(err)
	}
	if c.Has("hashY") {
		t.Error("Has should be false after Forget")
	}
	if _, err := os.Stat(mp4); !os.IsNotExist(err) {
		t.Errorf("expected mp4 deleted, stat err: %v", err)
	}
	if _, err := os.Stat(mp4 + SidecarSuffix); !os.IsNotExist(err) {
		t.Errorf("expected sidecar deleted, stat err: %v", err)
	}
}

func TestSetSaveDirRescansFromNewLocation(t *testing.T) {
	c, _, saveDir := newCache(t)
	if err := os.WriteFile(filepath.Join(saveDir, "00001_a.mp4"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.Record("hashA", "00001_a.mp4"); err != nil {
		t.Fatal(err)
	}

	// User picks a new folder; old hash should disappear from the
	// cache, new folder's sidecars take over.
	newDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(newDir, "00002_b.mp4"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "00002_b.mp4"+SidecarSuffix), []byte("hashB\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := c.SetSaveDir(newDir); err != nil {
		t.Fatal(err)
	}
	if c.Has("hashA") {
		t.Error("hashA from old save dir should not appear after SetSaveDir")
	}
	if !c.Has("hashB") {
		t.Error("hashB from new save dir should be picked up by SetSaveDir's rescan")
	}
}

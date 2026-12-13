package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	t.Setenv("RATS_CACHE_DIR", t.TempDir())
	s, err := New()
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return s
}

func TestGetEmptyOnFirstRun(t *testing.T) {
	s := newTestStore(t)
	got, err := s.Get()
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.VideoSaveDir != "" {
		t.Errorf("expected empty VideoSaveDir, got %q", got.VideoSaveDir)
	}
}

func TestUpdatePersistsAtomically(t *testing.T) {
	s := newTestStore(t)
	want := "/some/path"
	updated, err := s.Update(func(cur Settings) Settings {
		cur.VideoSaveDir = want
		return cur
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.VideoSaveDir != want {
		t.Errorf("returned settings: got %q want %q", updated.VideoSaveDir, want)
	}

	// File on disk has it too.
	data, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !contains(data, want) {
		t.Errorf("file does not contain %q: %s", want, string(data))
	}

	// Re-instantiate and confirm round-trip.
	s2, err := New()
	if err != nil {
		t.Fatalf("re-new: %v", err)
	}
	got, err := s2.Get()
	if err != nil {
		t.Fatalf("re-get: %v", err)
	}
	if got.VideoSaveDir != want {
		t.Errorf("after reload: got %q want %q", got.VideoSaveDir, want)
	}
}

func TestNoTempFilesLeftBehind(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Update(func(cur Settings) Settings {
		cur.VideoSaveDir = "/x"
		return cur
	}); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Dir(s.Path())
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if name == "settings.json" {
			continue
		}
		if filepath.Ext(name) == ".tmp" || contains([]byte(name), ".tmp.") {
			t.Errorf("leftover temp file: %s", name)
		}
	}
}

func contains(haystack []byte, needle string) bool {
	if len(needle) == 0 {
		return true
	}
	n := []byte(needle)
	for i := 0; i+len(n) <= len(haystack); i++ {
		if string(haystack[i:i+len(n)]) == needle {
			return true
		}
	}
	return false
}

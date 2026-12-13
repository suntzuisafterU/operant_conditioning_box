// Package settings persists GUI-only configuration that lives across
// runs. Today the only field is the global video save folder; future
// preferences (theme, default box, etc.) belong here.
//
// The file is GUI-private — neither the CLI nor the box server reads
// or writes it — so the schema can evolve without coordinating with
// the other components.
//
// Path convention follows boxstore: $RATS_CACHE_DIR/settings.json,
// falling back to <UserCacheDir>/rats_client/settings.json.
package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Settings is the persisted shape. Add new fields with `omitempty` so
// older files (without the field) round-trip cleanly.
type Settings struct {
	// VideoSaveDir is the folder the GUI downloads recorded MP4s into.
	// Empty means "not yet configured"; callers should prompt the user
	// before downloads can run.
	VideoSaveDir string `json:"video_save_dir,omitempty"`
}

// Store provides thread-safe load/update of settings.json. The struct
// caches the most recent disk read so reads don't hit disk every poll;
// writes go through Update which handles atomic file replace.
type Store struct {
	path string

	mu      sync.RWMutex
	current Settings
	loaded  bool
}

// New returns a Store pointing at the configured settings path. It
// does not read the file; call Load (or Get, which loads lazily).
func New() (*Store, error) {
	path, err := settingsPath()
	if err != nil {
		return nil, err
	}
	return &Store{path: path}, nil
}

// Path returns the on-disk file path, useful for diagnostic logging.
func (s *Store) Path() string { return s.path }

// Get returns a copy of the current settings, loading lazily on first
// call. A missing file yields the zero value (no error) so first-run
// UX is "everything blank, prompt the user".
func (s *Store) Get() (Settings, error) {
	s.mu.RLock()
	if s.loaded {
		out := s.current
		s.mu.RUnlock()
		return out, nil
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded {
		return s.current, nil
	}
	if err := s.loadLocked(); err != nil {
		return Settings{}, err
	}
	return s.current, nil
}

// Update applies fn to the current settings and persists the result
// atomically. fn receives a copy and returns the new value, so
// callers can't accidentally hold onto the internal pointer.
func (s *Store) Update(fn func(Settings) Settings) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		if err := s.loadLocked(); err != nil {
			return Settings{}, err
		}
	}
	updated := fn(s.current)
	if err := s.saveLocked(updated); err != nil {
		return Settings{}, err
	}
	s.current = updated
	return updated, nil
}

func (s *Store) loadLocked() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			s.current = Settings{}
			s.loaded = true
			return nil
		}
		return fmt.Errorf("read %s: %w", s.path, err)
	}
	if len(data) == 0 {
		s.current = Settings{}
		s.loaded = true
		return nil
	}
	var out Settings
	if err := json.Unmarshal(data, &out); err != nil {
		return fmt.Errorf("parse %s: %w", s.path, err)
	}
	s.current = out
	s.loaded = true
	return nil
}

func (s *Store) saveLocked(settings Settings) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create cache dir: %w", err)
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "settings-*.json.tmp")
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("write temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("close temp: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("rename temp to %s: %w", s.path, err)
	}
	return nil
}

func settingsPath() (string, error) {
	dir := strings.TrimSpace(os.Getenv("RATS_CACHE_DIR"))
	if dir == "" {
		userCache, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("resolve user cache dir: %w", err)
		}
		dir = filepath.Join(userCache, "rats_client")
	}
	return filepath.Join(dir, "settings.json"), nil
}

// Package history persists a local record of commands dispatched via
// the GUI. File is kept alongside the shared boxes.json, but is
// GUI-private — the CLI does not read or write it.
package history

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Endpoint classifies the server endpoint that was invoked.
type Endpoint string

const (
	EndpointRun    Endpoint = "run"
	EndpointScript Endpoint = "script"
	EndpointPrime  Endpoint = "prime"
)

// Entry is one row of command history.
type Entry struct {
	ID        string    `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	BoxName   string    `json:"box_name"`
	BoxIP     string    `json:"box_ip"`
	Endpoint  Endpoint  `json:"endpoint"`
	Command   string    `json:"command"`
	LogPath   string    `json:"log_path,omitempty"`
	ExitCode  *int      `json:"exit_code,omitempty"`
}

type Store struct {
	path string
	mu   sync.Mutex
}

func New() (*Store, error) {
	path, err := historyPath()
	if err != nil {
		return nil, err
	}
	return &Store{path: path}, nil
}

func (s *Store) Path() string { return s.path }

// Append records a new entry and returns the stored copy with its
// generated ID. The poller can later find the entry by ID to update
// the exit code.
func (s *Store) Append(entry Entry) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if entry.ID == "" {
		entry.ID = newID()
	}
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	}

	all, err := s.loadLocked()
	if err != nil {
		return Entry{}, err
	}
	all = append(all, entry)
	if err := s.saveLocked(all); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// SetExitCode updates the exit code on the most recent entry with the
// given ID. No-op if the entry is missing.
func (s *Store) SetExitCode(id string, code int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	all, err := s.loadLocked()
	if err != nil {
		return err
	}
	for i := range all {
		if all[i].ID == id {
			all[i].ExitCode = &code
			return s.saveLocked(all)
		}
	}
	return nil
}

// Recent returns the `limit` most recent entries, newest first.
func (s *Store) Recent(limit int) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Timestamp.After(all[j].Timestamp) })
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}

// ForBox returns the `limit` most recent entries for a specific box
// (matched by name, falling back to IP). Newest first.
func (s *Store) ForBox(nameOrIP string, limit int) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	filtered := all[:0]
	for _, e := range all {
		if e.BoxName == nameOrIP || e.BoxIP == nameOrIP {
			filtered = append(filtered, e)
		}
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].Timestamp.After(filtered[j].Timestamp) })
	if limit > 0 && len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, nil
}

func (s *Store) loadLocked() ([]Entry, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []Entry{}, nil
		}
		return nil, fmt.Errorf("read %s: %w", s.path, err)
	}
	if len(data) == 0 {
		return []Entry{}, nil
	}
	var out []Entry
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.path, err)
	}
	return out, nil
}

func (s *Store) saveLocked(entries []Entry) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create cache dir: %w", err)
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal history: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "history-*.json.tmp")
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

func newID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf[:])
}

func historyPath() (string, error) {
	dir := strings.TrimSpace(os.Getenv("RATS_CACHE_DIR"))
	if dir == "" {
		userCache, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("resolve user cache dir: %w", err)
		}
		dir = filepath.Join(userCache, "rats_client")
	}
	return filepath.Join(dir, "command_history.json"), nil
}

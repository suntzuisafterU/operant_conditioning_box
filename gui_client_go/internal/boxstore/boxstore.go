// Package boxstore reads and writes the shared scan cache used by both
// the GUI and the CLI (cli_client_go). The file path follows the CLI's
// convention in cli_client_go/main.go: $RATS_CACHE_DIR/boxes.json, or
// <UserCacheDir>/rats_client/boxes.json when unset.
package boxstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Box mirrors cli_client_go/main.go's boxRecord exactly so both tools
// can read and write the same file without schema drift. Name is the
// OS hostname reported by GET /identity (always populated). Old
// cache files with `"name": null` round-trip to the empty string.
type Box struct {
	Host string `json:"host,omitempty"`
	IP   string `json:"ip"`
	MAC  string `json:"mac"`
	Name string `json:"name"`
}

type Store struct {
	path string
}

// New returns a Store pointing at the shared cache file.
func New() (*Store, error) {
	path, err := cachePath()
	if err != nil {
		return nil, err
	}
	return &Store{path: path}, nil
}

func (s *Store) Path() string { return s.path }

// Load reads the cache file. A missing file is not an error; it returns
// an empty slice so the UI can render "no boxes yet".
func (s *Store) Load() ([]Box, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []Box{}, nil
		}
		return nil, fmt.Errorf("read %s: %w", s.path, err)
	}
	var out []Box
	if len(data) == 0 {
		return []Box{}, nil
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.path, err)
	}
	return out, nil
}

// Save writes boxes atomically: write to a temp file in the same
// directory, then rename. This avoids torn writes if the CLI is
// scanning at the same moment.
func (s *Store) Save(boxes []Box) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create cache dir: %w", err)
	}

	data, err := json.MarshalIndent(boxes, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal boxes: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(s.path), "boxes-*.json.tmp")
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

func cachePath() (string, error) {
	dir := strings.TrimSpace(os.Getenv("RATS_CACHE_DIR"))
	if dir == "" {
		userCache, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("resolve user cache dir: %w", err)
		}
		dir = filepath.Join(userCache, "rats_client")
	}
	return filepath.Join(dir, "boxes.json"), nil
}

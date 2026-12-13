// Package videocache tracks which videos the GUI has already
// downloaded to the user's chosen save folder. Two-tier design:
//
//   - **Sidecars** ($videoSaveDir/<name>.mp4.sha256) are the source
//     of truth, written next to each downloaded MP4. They survive
//     cache-file corruption, manual file moves between machines,
//     and let an admin rebuild state from a USB stick if needed.
//
//   - **Cache index** ($RATS_CACHE_DIR/video_cache.json) is a fast
//     hash → filename lookup that the download manager polls on
//     every reconcile. It can be regenerated from sidecars at any
//     time via Rescan.
//
// The cache is process-local: no other RATS component reads or writes
// it. There is at most one GUI instance per user at a time, so we
// don't bother with cross-process locking.
package videocache

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// SidecarSuffix matches the suffix the GUI writes next to a
// downloaded MP4 to record its hash. We use ".sha256" (just the hex
// hash on one line) rather than the server's richer JSON sidecar
// because the GUI only needs the hash to dedupe.
const SidecarSuffix = ".sha256"

// ErrNoSaveDir is returned when an operation needs the save folder
// but none is configured. UI code should prompt the user before
// calling Record.
var ErrNoSaveDir = errors.New("no video save folder configured")

// Cache stores the GUI's view of which video hashes are already
// downloaded. Methods are safe for concurrent use.
type Cache struct {
	indexPath string
	saveDir   string

	mu      sync.RWMutex
	entries map[string]string // hash -> filename (basename, no path)
	loaded  bool
}

// New constructs a Cache. Pass an empty saveDir to indicate the user
// hasn't picked one yet — Has still works (returns false for all)
// and Record returns ErrNoSaveDir.
func New(indexPath, saveDir string) *Cache {
	return &Cache{
		indexPath: indexPath,
		saveDir:   saveDir,
		entries:   make(map[string]string),
	}
}

// SaveDir returns the configured save folder.
func (c *Cache) SaveDir() string { return c.saveDir }

// IndexPath returns the on-disk index file path, useful for
// diagnostic logging.
func (c *Cache) IndexPath() string { return c.indexPath }

// SetSaveDir updates the save folder (e.g. after the user picks one
// in the Settings dialog) and triggers a Rescan from the new dir.
func (c *Cache) SetSaveDir(dir string) error {
	c.mu.Lock()
	c.saveDir = dir
	c.entries = make(map[string]string)
	c.loaded = false
	c.mu.Unlock()
	return c.Rescan()
}

// Has reports whether a hash is in the cache. False for unknown
// hashes, false when no save dir is configured.
func (c *Cache) Has(hash string) bool {
	c.ensureLoaded()
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.entries[hash]
	return ok
}

// FilenameFor returns the cached filename for a hash, if any.
func (c *Cache) FilenameFor(hash string) (string, bool) {
	c.ensureLoaded()
	c.mu.RLock()
	defer c.mu.RUnlock()
	name, ok := c.entries[hash]
	return name, ok
}

// All returns a copy of the hash→filename map.
func (c *Cache) All() map[string]string {
	c.ensureLoaded()
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]string, len(c.entries))
	for k, v := range c.entries {
		out[k] = v
	}
	return out
}

// Record persists a (hash, filename) pair: writes the sidecar next
// to the MP4 and updates the index file. Filename must be a plain
// basename (no path components); the file itself must already exist
// in saveDir before Record is called.
func (c *Cache) Record(hash, filename string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.saveDir == "" {
		return ErrNoSaveDir
	}
	if hash == "" {
		return errors.New("hash is required")
	}
	if filename == "" || strings.ContainsAny(filename, `/\`) {
		return fmt.Errorf("filename must be a plain basename, got %q", filename)
	}
	sidecar := filepath.Join(c.saveDir, filename+SidecarSuffix)
	if err := atomicWrite(sidecar, []byte(hash+"\n")); err != nil {
		return fmt.Errorf("write sidecar: %w", err)
	}
	c.entries[hash] = filename
	if err := c.saveIndexLocked(); err != nil {
		// Sidecar already on disk; an Rescan can recover the index.
		return fmt.Errorf("write index (sidecar OK): %w", err)
	}
	return nil
}

// Forget removes the in-memory entry, the sidecar, AND the cached
// MP4 (best-effort) when the user explicitly tells the GUI to drop
// a download. Returns no error if the entry was never present.
func (c *Cache) Forget(hash string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	filename, ok := c.entries[hash]
	if !ok {
		return nil
	}
	delete(c.entries, hash)
	if c.saveDir != "" {
		_ = os.Remove(filepath.Join(c.saveDir, filename+SidecarSuffix))
		_ = os.Remove(filepath.Join(c.saveDir, filename))
	}
	return c.saveIndexLocked()
}

// Rescan walks saveDir for sidecar files, rebuilds the in-memory
// index, and persists it. Used at startup and after the user
// changes the save folder.
func (c *Cache) Rescan() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]string)
	c.loaded = true
	if c.saveDir == "" {
		return c.saveIndexLocked()
	}
	entries, err := os.ReadDir(c.saveDir)
	if err != nil {
		if os.IsNotExist(err) {
			return c.saveIndexLocked()
		}
		return fmt.Errorf("read save dir: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, SidecarSuffix) {
			continue
		}
		mp4Name := strings.TrimSuffix(name, SidecarSuffix)
		// Drop sidecars whose MP4 has been moved or deleted.
		if _, err := os.Stat(filepath.Join(c.saveDir, mp4Name)); err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(c.saveDir, name))
		if err != nil {
			continue
		}
		hash := strings.TrimSpace(string(data))
		if hash == "" {
			continue
		}
		c.entries[hash] = mp4Name
	}
	return c.saveIndexLocked()
}

func (c *Cache) ensureLoaded() {
	c.mu.RLock()
	loaded := c.loaded
	c.mu.RUnlock()
	if loaded {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loaded {
		return
	}
	if err := c.loadIndexLocked(); err != nil {
		// Best-effort: fall through to an empty cache. A subsequent
		// Rescan can populate it from sidecars.
		c.entries = make(map[string]string)
	}
	c.loaded = true
}

func (c *Cache) loadIndexLocked() error {
	data, err := os.ReadFile(c.indexPath)
	if err != nil {
		if os.IsNotExist(err) {
			c.entries = make(map[string]string)
			return nil
		}
		return err
	}
	if len(data) == 0 {
		c.entries = make(map[string]string)
		return nil
	}
	var out map[string]string
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	c.entries = out
	return nil
}

func (c *Cache) saveIndexLocked() error {
	if err := os.MkdirAll(filepath.Dir(c.indexPath), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c.entries, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(c.indexPath, data)
}

func atomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp.*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

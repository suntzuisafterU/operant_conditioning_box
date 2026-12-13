package videos

import (
	"os"
	"path/filepath"
	"strings"
)

// rebuildFromDisk scans videoDir for sidecars and populates the
// in-memory index. Called from New, before Start. If videoDir doesn't
// exist that's fine — a fresh box has no videos yet.
func (m *Manager) rebuildFromDisk() error {
	entries, err := os.ReadDir(m.videoDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !strings.HasSuffix(e.Name(), sidecarSuffix) {
			continue
		}
		path := filepath.Join(m.videoDir, e.Name())
		entry, err := readSidecar(path)
		if err != nil {
			logf("videos: skipping unreadable sidecar %s: %v", e.Name(), err)
			continue
		}
		// Confirm the .mp4 it references actually exists; if not the
		// pair was half-deleted (eviction interrupted) — drop the
		// orphan sidecar.
		mp4Path := filepath.Join(m.videoDir, entry.Filename)
		if _, err := os.Stat(mp4Path); err != nil {
			_ = os.Remove(path)
			continue
		}
		m.mu.Lock()
		m.entries[entry.Hash] = entry
		m.mu.Unlock()
	}
	return nil
}

// queueOrphans walks videoDir for *.mp4 files without a sidecar and
// queues them for finalization. Called from Start after the worker
// is ready to consume. This recovers from server crashes mid-run:
// the recording is on disk but never got hashed.
func (m *Manager) queueOrphans() {
	entries, err := os.ReadDir(m.videoDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".mp4") {
			continue
		}
		mp4Path := filepath.Join(m.videoDir, name)
		// If a sidecar already exists, skip — already finalized.
		if _, err := os.Stat(sidecarPath(mp4Path)); err == nil {
			continue
		}
		select {
		case m.queue <- finalizeJob{videoPath: mp4Path}:
		default:
			logf("videos: rescan queue full, %s deferred", mp4Path)
		}
	}
}

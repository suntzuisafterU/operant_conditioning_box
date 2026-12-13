package videos

import (
	"fmt"
	"os"
	"path/filepath"
)

// evict deletes finalized videos in ascending-index order until the
// total size of *.mp4 files is at or below capBytes. It never deletes
// the highest-indexed video, so the runner's index counter remains
// recoverable from the videos dir alone (and from rats_data/ as a
// backup). Sidecars are removed alongside the .mp4.
//
// We delete even if the GUI hasn't fetched the video yet — the design
// is "short runs, FIFO retention, user pulls when they care". Phase 5
// surfaces a "Recording present, not yet downloaded" badge so the user
// has a chance to act before retention catches up.
func (m *Manager) evict() error {
	m.mu.RLock()
	entries := snapshotEntries(m.entries)
	m.mu.RUnlock()
	sortByIndex(entries)

	if len(entries) <= 1 {
		return nil
	}

	total := int64(0)
	for _, e := range entries {
		total += e.SizeBytes
	}
	if total <= m.capBytes {
		return nil
	}

	// Delete oldest-first; preserve the last entry no matter what.
	indexFileChanged := false
	for i := 0; i < len(entries)-1 && total > m.capBytes; i++ {
		victim := entries[i]
		size, err := m.deleteEntry(victim)
		if err != nil {
			// Log via the package logger; keep going so a single weird
			// file doesn't lock the rest of the queue out.
			logf("videos: failed to evict %s: %v", victim.Filename, err)
			continue
		}
		total -= size
		indexFileChanged = true
	}

	if indexFileChanged {
		m.mu.RLock()
		snapshot := snapshotEntries(m.entries)
		m.mu.RUnlock()
		if err := writeIndex(filepath.Join(m.videoDir, "index.json"), snapshot); err != nil {
			return fmt.Errorf("rewrite index after eviction: %w", err)
		}
	}
	return nil
}

// deleteEntry removes the .mp4 and its .sidecar.json, evicts from the
// in-memory index, and returns the freed bytes for total accounting.
func (m *Manager) deleteEntry(e Entry) (int64, error) {
	videoPath := filepath.Join(m.videoDir, e.Filename)
	info, statErr := os.Stat(videoPath)
	freed := e.SizeBytes
	if statErr == nil {
		freed = info.Size()
	}

	if err := os.Remove(videoPath); err != nil && !os.IsNotExist(err) {
		return 0, fmt.Errorf("remove mp4: %w", err)
	}
	// The sidecar is best-effort: if it's missing the eviction still
	// counts as success, since the in-memory index is what matters.
	_ = os.Remove(sidecarPath(videoPath))

	m.mu.Lock()
	delete(m.entries, e.Hash)
	m.mu.Unlock()

	return freed, nil
}

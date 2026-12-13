package videos

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"box_server/internal/recdebug"
)

// sidecarSuffix is appended to the .mp4 filename to form the per-file
// sidecar JSON path.
const sidecarSuffix = ".sidecar.json"

// finalize hashes the MP4 at job.videoPath, writes its sidecar
// atomically, updates the in-memory index, and rewrites the on-disk
// index.json. If anything fails the .mp4 is left in place — the next
// boot rescan will retry.
func (m *Manager) finalize(job finalizeJob) error {
	recdebug.Logf("videos.finalize: start path=%q", job.videoPath)
	info, err := os.Stat(job.videoPath)
	if err != nil {
		recdebug.Logf("videos.finalize: stat FAILED err=%v", err)
		return fmt.Errorf("stat: %w", err)
	}
	recdebug.Logf("videos.finalize: stat ok size=%d", info.Size())

	hash, err := hashFile(job.videoPath)
	if err != nil {
		recdebug.Logf("videos.finalize: hash FAILED err=%v", err)
		return fmt.Errorf("hash: %w", err)
	}
	recdebug.Logf("videos.finalize: hash=%s", hash)

	entry := Entry{
		Hash:      hash,
		Filename:  filepath.Base(job.videoPath),
		SizeBytes: info.Size(),
		Index:     job.meta.Index,
		BoxName:   job.meta.BoxName,
		MouseID:   job.meta.MouseID,
		StartedAt: job.meta.StartedAt,
		Command:   job.meta.Command,
	}
	// If the meta is zero (orphan from boot rescan), best-effort fill
	// from filename so the GUI at least gets index/timestamp/box/mouse.
	if entry.Index == 0 {
		if parsed, ok := parseFilename(entry.Filename); ok {
			entry.Index = parsed.Index
			entry.StartedAt = parsed.StartedAt
			if entry.BoxName == "" {
				entry.BoxName = parsed.BoxName
			}
			if entry.MouseID == "" {
				entry.MouseID = parsed.MouseID
			}
		}
	}

	scPath := sidecarPath(job.videoPath)
	if err := writeSidecar(scPath, entry); err != nil {
		recdebug.Logf("videos.finalize: writeSidecar FAILED path=%q err=%v", scPath, err)
		return fmt.Errorf("write sidecar: %w", err)
	}
	recdebug.Logf("videos.finalize: sidecar written %q", scPath)

	m.mu.Lock()
	m.entries[hash] = entry
	snapshot := snapshotEntries(m.entries)
	m.mu.Unlock()

	idxPath := filepath.Join(m.videoDir, "index.json")
	if err := writeIndex(idxPath, snapshot); err != nil {
		recdebug.Logf("videos.finalize: writeIndex FAILED path=%q err=%v", idxPath, err)
		return fmt.Errorf("write index: %w", err)
	}
	recdebug.Logf("videos.finalize: index updated path=%q entries=%d", idxPath, len(snapshot))
	return nil
}

// hashFile streams the file through SHA-256 and returns the lowercase
// hex digest.
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// sidecarPath returns the .sidecar.json path corresponding to a .mp4.
func sidecarPath(videoPath string) string {
	return videoPath + sidecarSuffix
}

// writeSidecar serializes entry to JSON and writes it atomically next
// to the video file. The atomic rename guarantees readers (boot
// rescan, future Phase 4 GET handlers) never see a torn file.
func writeSidecar(path string, entry Entry) error {
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, data)
}

// readSidecar parses a sidecar from disk. Used by rebuildFromDisk.
func readSidecar(path string) (Entry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Entry{}, err
	}
	var e Entry
	if err := json.Unmarshal(data, &e); err != nil {
		return Entry{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return e, nil
}

// writeIndex writes the central index.json atomically. The on-disk
// index is a sorted-by-index array so a human reading it sees a
// chronological list.
func writeIndex(path string, entries []Entry) error {
	sortByIndex(entries)
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, data)
}

// atomicWrite writes data to a sibling temp file and renames it over
// the destination. On POSIX this is atomic for same-filesystem
// renames, which is what we need for sidecar/index integrity.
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

// snapshotEntries copies the entries map to a slice for index.json
// serialization; m.mu must be held by the caller.
func snapshotEntries(m map[string]Entry) []Entry {
	out := make([]Entry, 0, len(m))
	for _, e := range m {
		out = append(out, e)
	}
	return out
}

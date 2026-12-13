// Package videodownloader is the GUI's background fetch engine for
// recorded videos. The Manager reconciles the box's /videos response
// against the local cache and pulls anything missing, with one
// in-flight download per box and multiple boxes in parallel. The UI
// observes per-video state via StatesFor for rendering.
//
// Lifecycle:
//
//	mgr := videodownloader.New(api, cache, log)
//	defer mgr.Stop()
//	// when the poller sees status running -> idle on box X:
//	go mgr.RefreshBox(ctx, baseURL)
//
// Reconciliation strategy:
//
//   - GET /videos against the box.
//   - For each entry whose hash is NOT in the local cache, enqueue
//     a download on the box's worker queue.
//   - The worker streams the file into <saveDir>/<filename>.part,
//     resuming from the partial size via Range, verifies the SHA-256
//     of the resulting bytes, and renames to <filename> on success.
//
// Hash mismatch is treated as data corruption: the .part file is
// removed and the next reconcile retries from scratch.
package videodownloader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"rats_gui_client/internal/apiclient"
	"rats_gui_client/internal/videocache"
)

// State is the lifecycle stage of one (box, hash) download.
type State string

const (
	StatePending     State = "pending"
	StateDownloading State = "downloading"
	StateDone        State = "done"
	StateFailed      State = "failed"
)

// Status is the snapshot the UI renders for one row in the Videos tab.
// All fields are valid in every state; Bytes and Progress are zero
// before downloading starts, and Reason is populated only when the
// state is Failed.
type Status struct {
	BaseURL   string
	Hash      string
	Filename  string
	State     State
	Bytes     int64
	SizeBytes int64
	Progress  float64
	Reason    string
	UpdatedAt time.Time
}

// Manager owns the per-box workers and the in-memory state map. It is
// safe for concurrent use; UI code reads state via StatesFor and the
// poller drives reconcile via RefreshBox.
type Manager struct {
	api   *apiclient.Client
	cache *videocache.Cache
	log   *slog.Logger

	mu     sync.RWMutex
	boxes  map[string]*boxWorker          // baseURL -> worker
	states map[string]map[string]Status   // baseURL -> hash -> status

	rootCtx    context.Context
	rootCancel context.CancelFunc
}

type boxWorker struct {
	baseURL string
	queue   chan apiclient.Video
	done    chan struct{}
}

// New constructs a Manager. The api client is used for ListVideos and
// DownloadVideo; the cache decides which hashes can be skipped and
// receives the (hash, filename) pair on each successful download.
func New(api *apiclient.Client, cache *videocache.Cache, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		api:        api,
		cache:      cache,
		log:        log,
		boxes:      make(map[string]*boxWorker),
		states:     make(map[string]map[string]Status),
		rootCtx:    ctx,
		rootCancel: cancel,
	}
}

// Stop signals all workers to drain and exit. In-flight downloads are
// cancelled via context; partial files remain on disk for the next
// session to resume.
func (m *Manager) Stop() {
	m.rootCancel()
	m.mu.Lock()
	workers := make([]*boxWorker, 0, len(m.boxes))
	for _, w := range m.boxes {
		workers = append(workers, w)
	}
	m.mu.Unlock()
	for _, w := range workers {
		<-w.done
	}
}

// RefreshBox fetches the /videos list from the box, identifies hashes
// the local cache doesn't already have, and enqueues downloads. It
// returns once the GET /videos call completes; downloads run in the
// background. Calling concurrently for the same baseURL is safe.
func (m *Manager) RefreshBox(ctx context.Context, baseURL string) error {
	if m.cache.SaveDir() == "" {
		return videocache.ErrNoSaveDir
	}

	listing, err := m.api.ListVideos(ctx, baseURL)
	if err != nil {
		return fmt.Errorf("list videos: %w", err)
	}

	worker := m.workerFor(baseURL)
	for _, v := range listing {
		if m.cache.Has(v.Hash) {
			// Already on disk; record/refresh a Done status for the UI.
			m.setStatus(Status{
				BaseURL:   baseURL,
				Hash:      v.Hash,
				Filename:  v.Filename,
				State:     StateDone,
				SizeBytes: v.SizeBytes,
				Bytes:     v.SizeBytes,
				Progress:  1,
				UpdatedAt: time.Now(),
			})
			continue
		}
		// Already pending or downloading? Don't double-queue.
		if cur, ok := m.statusFor(baseURL, v.Hash); ok {
			if cur.State == StatePending || cur.State == StateDownloading {
				continue
			}
		}
		m.setStatus(Status{
			BaseURL:   baseURL,
			Hash:      v.Hash,
			Filename:  v.Filename,
			State:     StatePending,
			SizeBytes: v.SizeBytes,
			UpdatedAt: time.Now(),
		})
		select {
		case worker.queue <- v:
		case <-m.rootCtx.Done():
			return m.rootCtx.Err()
		}
	}
	return nil
}

// StatesFor returns a copy of the latest Status for every video the
// Manager has heard about for this box. The slice is unsorted; UI
// code can sort by index/hash as needed.
func (m *Manager) StatesFor(baseURL string) []Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	box, ok := m.states[baseURL]
	if !ok {
		return nil
	}
	out := make([]Status, 0, len(box))
	for _, s := range box {
		out = append(out, s)
	}
	return out
}

// ActiveCount returns how many downloads are pending or in progress
// on the given box. Used by the dashboard to show the "saving N/M"
// badge without exposing the full state map.
func (m *Manager) ActiveCount(baseURL string) (active, total int) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	box, ok := m.states[baseURL]
	if !ok {
		return 0, 0
	}
	for _, s := range box {
		total++
		if s.State == StatePending || s.State == StateDownloading {
			active++
		}
	}
	return active, total
}

// workerFor returns (creating if needed) the worker goroutine for one
// baseURL. Workers run for the lifetime of the Manager.
func (m *Manager) workerFor(baseURL string) *boxWorker {
	m.mu.RLock()
	w, ok := m.boxes[baseURL]
	m.mu.RUnlock()
	if ok {
		return w
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if w, ok := m.boxes[baseURL]; ok {
		return w
	}
	w = &boxWorker{
		baseURL: baseURL,
		queue:   make(chan apiclient.Video, 64),
		done:    make(chan struct{}),
	}
	m.boxes[baseURL] = w
	go m.run(w)
	return w
}

func (m *Manager) run(w *boxWorker) {
	defer close(w.done)
	for {
		select {
		case <-m.rootCtx.Done():
			return
		case v := <-w.queue:
			m.downloadOne(w.baseURL, v)
		}
	}
}

// downloadOne is the work unit: open partial, GET with Range, stream
// to disk, verify hash, rename, record. State is updated at start,
// during streaming (low-frequency to avoid lock storms), and at the
// end on either success or failure.
func (m *Manager) downloadOne(baseURL string, v apiclient.Video) {
	saveDir := m.cache.SaveDir()
	if saveDir == "" {
		m.fail(baseURL, v, "no save dir configured")
		return
	}
	finalPath := filepath.Join(saveDir, v.Filename)
	partPath := finalPath + ".part"

	// Resume support: if a .part exists, send a Range request so we
	// fetch only the missing tail.
	var rangeStart int64
	if info, err := os.Stat(partPath); err == nil {
		rangeStart = info.Size()
	}

	m.setStatus(Status{
		BaseURL:   baseURL,
		Hash:      v.Hash,
		Filename:  v.Filename,
		State:     StateDownloading,
		SizeBytes: v.SizeBytes,
		Bytes:     rangeStart,
		Progress:  fractionOf(rangeStart, v.SizeBytes),
		UpdatedAt: time.Now(),
	})

	body, _, err := m.api.DownloadVideo(m.rootCtx, baseURL, v.Hash, rangeStart)
	if err != nil {
		m.fail(baseURL, v, err.Error())
		return
	}
	defer body.Close()

	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		m.fail(baseURL, v, "open part file: "+err.Error())
		return
	}

	pw := &progressWriter{
		dst: f,
		written: rangeStart,
		onWrite: func(n int64) {
			// Only push state updates on every ~256 KB so the UI
			// doesn't see thousands of redraws per file.
			if n%(256*1024) >= 32*1024 {
				return
			}
			m.setStatus(Status{
				BaseURL:   baseURL,
				Hash:      v.Hash,
				Filename:  v.Filename,
				State:     StateDownloading,
				SizeBytes: v.SizeBytes,
				Bytes:     n,
				Progress:  fractionOf(n, v.SizeBytes),
				UpdatedAt: time.Now(),
			})
		},
	}

	if _, err := io.Copy(pw, body); err != nil {
		_ = f.Close()
		// Leave .part in place so the next attempt resumes.
		m.fail(baseURL, v, "stream: "+err.Error())
		return
	}
	if err := f.Close(); err != nil {
		m.fail(baseURL, v, "close part: "+err.Error())
		return
	}

	actual, err := hashFile(partPath)
	if err != nil {
		m.fail(baseURL, v, "hash: "+err.Error())
		return
	}
	if actual != v.Hash {
		// Bytes are corrupted; remove and let next reconcile retry.
		_ = os.Remove(partPath)
		m.fail(baseURL, v, fmt.Sprintf("hash mismatch (got %s want %s)", actual, v.Hash))
		return
	}

	if err := os.Rename(partPath, finalPath); err != nil {
		m.fail(baseURL, v, "rename: "+err.Error())
		return
	}
	if err := m.cache.Record(v.Hash, v.Filename); err != nil {
		// File is on disk; cache index can be rebuilt by Rescan.
		m.log.Warn("videodownloader: cache record failed", "hash", v.Hash, "err", err)
	}

	m.setStatus(Status{
		BaseURL:   baseURL,
		Hash:      v.Hash,
		Filename:  v.Filename,
		State:     StateDone,
		SizeBytes: v.SizeBytes,
		Bytes:     v.SizeBytes,
		Progress:  1,
		UpdatedAt: time.Now(),
	})
}

func (m *Manager) fail(baseURL string, v apiclient.Video, reason string) {
	m.log.Warn("videodownloader: download failed", "box", baseURL, "hash", v.Hash, "reason", reason)
	m.setStatus(Status{
		BaseURL:   baseURL,
		Hash:      v.Hash,
		Filename:  v.Filename,
		State:     StateFailed,
		SizeBytes: v.SizeBytes,
		Reason:    reason,
		UpdatedAt: time.Now(),
	})
}

func (m *Manager) setStatus(s Status) {
	m.mu.Lock()
	defer m.mu.Unlock()
	box, ok := m.states[s.BaseURL]
	if !ok {
		box = make(map[string]Status)
		m.states[s.BaseURL] = box
	}
	box[s.Hash] = s
}

func (m *Manager) statusFor(baseURL, hash string) (Status, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	box, ok := m.states[baseURL]
	if !ok {
		return Status{}, false
	}
	s, ok := box[hash]
	return s, ok
}

// fractionOf is a safe progress fraction that never panics on a
// zero-byte source (those get reported as 0% until they finish).
func fractionOf(n, total int64) float64 {
	if total <= 0 {
		return 0
	}
	if n >= total {
		return 1
	}
	return float64(n) / float64(total)
}

// progressWriter wraps a writer with a callback that fires on every
// successful Write. Used to drive the Status.Bytes field.
type progressWriter struct {
	dst     io.Writer
	written int64
	onWrite func(written int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.dst.Write(b)
	p.written += int64(n)
	if p.onWrite != nil {
		p.onWrite(p.written)
	}
	return n, err
}

// hashFile streams a file through SHA-256 and returns the lowercase
// hex digest. Same algorithm the box server uses, so values match.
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

// ErrNoSaveDir re-exports the cache's sentinel so callers don't need
// to import videocache just for this check.
var ErrNoSaveDir = videocache.ErrNoSaveDir

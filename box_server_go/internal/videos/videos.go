// Package videos owns the post-recording lifecycle: SHA-256 hashing,
// sidecar writes, the central index.json, and FIFO eviction at the
// configured size cap. The Recorder writes raw MP4 files; this package
// is what turns them into "videos the GUI can list and download".
//
// Lifecycle:
//
//	mgr, _ := videos.New(videoDir, 10 << 30)   // 10 GiB cap
//	mgr.Start(ctx)
//	// per run, when ffmpeg has exited cleanly:
//	mgr.NotifyClosed(videoPath, runMeta)
//	// on shutdown:
//	mgr.Stop()
//
// Files on disk under videoDir:
//
//	<name>.mp4              the recording itself
//	<name>.mp4.sidecar.json hash + metadata, written atomically AFTER hashing
//	index.json              array of all sidecars, rebuilt from disk on Start
//
// The sidecar is the source of truth: if index.json is corrupted or
// deleted, Start rebuilds it by scanning the directory. An MP4 with no
// sidecar is treated as orphaned (e.g. server crashed before finalize)
// and queued for re-finalization.
package videos

import (
	"errors"
	"sync"
	"time"

	"box_server/internal/recdebug"
)

const (
	// DefaultCapBytes is the default total budget for *.mp4 files in
	// videoDir before eviction kicks in.
	DefaultCapBytes int64 = 10 << 30 // 10 GiB
)

// RunMeta is what the runner hands the videos manager when a recording
// has been closed. Everything in this struct is known at run-start
// time, so even if the server crashes mid-run we can recover most of
// it from the canonical filename on boot.
type RunMeta struct {
	Index     int       `json:"index"`
	BoxName   string    `json:"box_name"`
	MouseID   string    `json:"mouse_id"`
	StartedAt time.Time `json:"started_at"`
	Command   string    `json:"command"`
}

// Entry is one finalized video, both as it appears in index.json and
// as it appears in the GUI-facing /videos response. Hash is the
// SHA-256 hex digest of the bytes on disk at finalize time; it is the
// stable identifier the GUI uses to decide "do I already have this?"
type Entry struct {
	Hash      string    `json:"hash"`
	Filename  string    `json:"filename"`
	SizeBytes int64     `json:"size_bytes"`
	Index     int       `json:"index"`
	BoxName   string    `json:"box_name"`
	MouseID   string    `json:"mouse_id"`
	StartedAt time.Time `json:"started_at"`
	Command   string    `json:"command"`
}

// Notifier is the small surface the runner depends on. The runner does
// not need to know about hashing, eviction, or index files — it only
// signals "this video is now closed, here is its metadata".
type Notifier interface {
	NotifyClosed(videoPath string, meta RunMeta)
}

// ErrUnknownHash is returned by Get/Open when no entry matches.
var ErrUnknownHash = errors.New("unknown video hash")

// finalizeJob is what flows on the worker channel.
type finalizeJob struct {
	videoPath string
	meta      RunMeta // zero value when finalizing an orphan from boot rescan
}

// Manager is the single owner of videoDir. All state mutations (index
// updates, eviction, sidecar writes) flow through the worker goroutine
// so disk I/O is serialized and tests don't race.
type Manager struct {
	videoDir string
	capBytes int64

	queue chan finalizeJob
	stop  chan struct{}
	done  chan struct{}

	mu      sync.RWMutex
	entries map[string]Entry // keyed by hash
}

// New constructs a Manager and rebuilds the in-memory index from
// existing sidecars in videoDir. Pass capBytes <= 0 to use the
// default. The returned Manager is not yet running; call Start.
func New(videoDir string, capBytes int64) (*Manager, error) {
	if capBytes <= 0 {
		capBytes = DefaultCapBytes
	}
	m := &Manager{
		videoDir: videoDir,
		capBytes: capBytes,
		queue:    make(chan finalizeJob, 16),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
		entries:  make(map[string]Entry),
	}
	if err := m.rebuildFromDisk(); err != nil {
		return nil, err
	}
	return m, nil
}

// Start launches the worker goroutine and queues any orphan MP4s for
// finalization. Only call once per Manager.
func (m *Manager) Start() {
	go m.workLoop()
	m.queueOrphans()
}

// Stop signals the worker to drain and exit. Blocks until the worker
// has finished any in-flight finalize.
func (m *Manager) Stop() {
	close(m.stop)
	<-m.done
}

// NotifyClosed enqueues a freshly closed video for finalize. Non-
// blocking with a generous buffer; if the queue is somehow full the
// drop is logged and the file becomes an orphan that the next boot
// rescan will pick up.
func (m *Manager) NotifyClosed(videoPath string, meta RunMeta) {
	recdebug.Logf("videos.NotifyClosed: path=%q meta={Index:%d Box:%q Mouse:%q Cmd:%q} qLen=%d/%d",
		videoPath, meta.Index, meta.BoxName, meta.MouseID, meta.Command, len(m.queue), cap(m.queue))
	select {
	case m.queue <- finalizeJob{videoPath: videoPath, meta: meta}:
		recdebug.Logf("videos.NotifyClosed: enqueued %q (qLen now %d)", videoPath, len(m.queue))
	case <-m.stop:
		recdebug.Logf("videos.NotifyClosed: manager stopping, dropping %q", videoPath)
	default:
		recdebug.Logf("videos.NotifyClosed: QUEUE FULL, dropping %q", videoPath)
		logf("videos: queue full, dropping %s; will be picked up on next boot rescan", videoPath)
	}
}

// List returns every finalized entry, ordered by index ascending. Used
// by GET /videos in Phase 4. The slice is a copy; callers may mutate
// it freely.
func (m *Manager) List() []Entry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Entry, 0, len(m.entries))
	for _, e := range m.entries {
		out = append(out, e)
	}
	sortByIndex(out)
	return out
}

// Get returns the entry for a hash, if any.
func (m *Manager) Get(hash string) (Entry, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	e, ok := m.entries[hash]
	return e, ok
}

// VideoDir returns the configured video directory, useful for the
// HTTP layer that needs to construct a full path.
func (m *Manager) VideoDir() string { return m.videoDir }

// CapBytes returns the configured eviction cap.
func (m *Manager) CapBytes() int64 { return m.capBytes }

// workLoop is the single goroutine that processes finalize jobs and
// runs eviction. Disk I/O is serialized to avoid contention with the
// runner writing the next MP4.
func (m *Manager) workLoop() {
	recdebug.Logf("videos.workLoop: started")
	defer close(m.done)
	for {
		select {
		case <-m.stop:
			recdebug.Logf("videos.workLoop: stop signal received, exiting")
			return
		case job := <-m.queue:
			recdebug.Logf("videos.workLoop: dequeued job path=%q", job.videoPath)
			if err := m.finalize(job); err != nil {
				recdebug.Logf("videos.workLoop: finalize FAILED path=%q err=%v", job.videoPath, err)
				logf("videos: finalize failed for %s: %v", job.videoPath, err)
				continue
			}
			recdebug.Logf("videos.workLoop: finalize ok, running eviction")
			if err := m.evictLocked(); err != nil {
				recdebug.Logf("videos.workLoop: eviction FAILED err=%v", err)
				logf("videos: eviction failed: %v", err)
			}
		}
	}
}

// evictLocked is named "Locked" by convention but acquires its own
// lock; the suffix signals that callers should not hold m.mu when
// invoking it.
func (m *Manager) evictLocked() error {
	return m.evict()
}

var _ Notifier = (*Manager)(nil)

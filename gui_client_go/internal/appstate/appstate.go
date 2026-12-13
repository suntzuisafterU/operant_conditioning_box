// Package appstate holds the in-memory state shared across the UI.
// All fields are mutex-protected; UI code reads via the snapshot methods.
package appstate

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"rats_gui_client/internal/apiclient"
	"rats_gui_client/internal/boxstore"
	"rats_gui_client/internal/history"
	"rats_gui_client/internal/poller"
)

// BoxView is the UI-facing shape of a box plus its last observed status.
type BoxView struct {
	Box       boxstore.Box
	BaseURL   string
	Reachable bool
	Running   bool
	Command   string
	StartedAt string
	LogTail   string
	ExitCode  *int
	Recording *apiclient.RecordingStatus
	LastErr   error
	LastCheck time.Time
}

// State is the canonical GUI state. Methods are safe for concurrent use.
type State struct {
	mu       sync.RWMutex
	boxes    map[string]*BoxView // keyed by Box.Host (falls back to IP)
	order    []string            // stable ordering for the dashboard
	manifest map[string]apiclient.CommandManifest // keyed by BaseURL
	history  []history.Entry
}

func New() *State {
	return &State{
		boxes:    make(map[string]*BoxView),
		manifest: make(map[string]apiclient.CommandManifest),
	}
}

// MergeBoxes adds or updates boxes from a scan result without removing
// any previously discovered boxes. A box is only ever removed if it
// fails health checks via the poller, not because it missed a scan.
func (s *State) MergeBoxes(boxes []boxstore.Box) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, b := range boxes {
		id := boxID(b)
		if existing, ok := s.boxes[id]; ok {
			existing.Box = b
			existing.BaseURL = baseURL(b)
		} else {
			s.boxes[id] = &BoxView{Box: b, BaseURL: baseURL(b)}
			s.order = append(s.order, id)
		}
	}
	sort.Strings(s.order)
}

// ApplyStatus updates a single box's observed status.
func (s *State) ApplyStatus(u poller.Update) {
	s.mu.Lock()
	defer s.mu.Unlock()

	view, ok := s.boxes[u.BoxID]
	if !ok {
		return
	}
	view.Reachable = u.Reachable
	view.Running = u.Running
	view.Command = u.Command
	view.StartedAt = u.StartedAt
	view.LogTail = u.LogTail
	view.ExitCode = u.ExitCode
	view.Recording = u.Recording
	view.LastErr = u.Err
	view.LastCheck = u.ObservedAt
}

// Boxes returns a copy of the current BoxViews in display order.
func (s *State) Boxes() []BoxView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]BoxView, 0, len(s.order))
	for _, id := range s.order {
		if v, ok := s.boxes[id]; ok {
			out = append(out, *v)
		}
	}
	return out
}

// Box returns a copy of a single BoxView by id.
func (s *State) Box(id string) (BoxView, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.boxes[id]
	if !ok {
		return BoxView{}, false
	}
	return *v, true
}

// SetManifest caches a command manifest for a base URL.
func (s *State) SetManifest(baseURL string, m apiclient.CommandManifest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.manifest[baseURL] = m
}

// Manifest returns a cached manifest if available.
func (s *State) Manifest(baseURL string) (apiclient.CommandManifest, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.manifest[baseURL]
	return m, ok
}

// SetHistory replaces the cached history (typically reloaded after an append).
func (s *State) SetHistory(entries []history.Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = entries
}

// History returns a copy of the cached history.
func (s *State) History() []history.Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]history.Entry, len(s.history))
	copy(out, s.history)
	return out
}

func boxID(b boxstore.Box) string {
	if b.Host != "" {
		return b.Host
	}
	return b.IP
}

// BoxID returns the canonical id used as the map key.
func BoxID(b boxstore.Box) string { return boxID(b) }

func baseURL(b boxstore.Box) string {
	host := b.IP
	if host == "" {
		host = b.Host + ".local"
	}
	port := 8000
	if p := strings.TrimSpace(os.Getenv("RATS_PORT")); p != "" {
		if parsed, err := strconv.Atoi(p); err == nil && parsed > 0 && parsed <= 65535 {
			port = parsed
		}
	}
	return fmt.Sprintf("http://%s:%d", host, port)
}

// BaseURL returns the HTTP base URL for a box using the same rule as
// the internal helper (IP preferred, hostname fallback).
func BaseURL(b boxstore.Box) string { return baseURL(b) }

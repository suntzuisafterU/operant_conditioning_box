// Package poller drives the per-box status polling loop used by the
// dashboard. One Poller is started per known box; it ticks every
// interval and publishes BoxStatus updates onto a channel consumed by
// the UI dispatcher.
package poller

import (
	"context"
	"sync"
	"time"

	"rats_gui_client/internal/apiclient"
)

const (
	defaultInterval = 2 * time.Second
	maxBackoff      = 30 * time.Second
	reqTimeout      = 4 * time.Second
)

// BoxStatus is one tick of observed state for a single box.
type BoxStatus struct {
	BoxID      string // key used by AppState; matches boxstore.Box.Host or IP
	BaseURL    string
	Reachable  bool
	Running    bool
	Command    string
	StartedAt  string
	LogTail    string
	ExitCode   *int
	Recording  *apiclient.RecordingStatus
	Err        error
	ObservedAt time.Time
}

// Update is the payload published by a Poller. Consumers select on the channel.
type Update = BoxStatus

type Manager struct {
	api      *apiclient.Client
	updates  chan Update
	interval time.Duration

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

func NewManager(api *apiclient.Client, buffer int) *Manager {
	if buffer <= 0 {
		buffer = 32
	}
	return &Manager{
		api:      api,
		updates:  make(chan Update, buffer),
		interval: defaultInterval,
		cancels:  make(map[string]context.CancelFunc),
	}
}

// Updates is the channel the UI dispatcher should consume.
func (m *Manager) Updates() <-chan Update { return m.updates }

// Start begins polling a box identified by id at the given baseURL.
// Safe to call multiple times for the same id — later calls replace
// the existing poller.
func (m *Manager) Start(parent context.Context, id, baseURL string) {
	m.mu.Lock()
	if cancel, ok := m.cancels[id]; ok {
		cancel()
	}
	ctx, cancel := context.WithCancel(parent)
	m.cancels[id] = cancel
	m.mu.Unlock()

	go m.loop(ctx, id, baseURL)
}

// Stop cancels polling for the given id.
func (m *Manager) Stop(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cancel, ok := m.cancels[id]; ok {
		cancel()
		delete(m.cancels, id)
	}
}

// StopAll cancels every active poller (called on app shutdown).
func (m *Manager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, cancel := range m.cancels {
		cancel()
		delete(m.cancels, id)
	}
}

func (m *Manager) loop(ctx context.Context, id, baseURL string) {
	backoff := m.interval
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		status := m.tick(ctx, id, baseURL)
		m.publish(ctx, status)

		wait := m.interval
		if !status.Reachable {
			// Exponential backoff on failure, capped.
			backoff = backoff * 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
			wait = backoff
		} else {
			backoff = m.interval
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (m *Manager) tick(ctx context.Context, id, baseURL string) BoxStatus {
	reqCtx, cancel := context.WithTimeout(ctx, reqTimeout)
	defer cancel()

	resp, err := m.api.GetStatus(reqCtx, baseURL)
	out := BoxStatus{
		BoxID:      id,
		BaseURL:    baseURL,
		ObservedAt: time.Now(),
	}
	if err != nil {
		out.Err = err
		return out
	}
	out.Reachable = true
	out.Running = resp.Running
	out.Command = resp.Command
	out.StartedAt = resp.StartedAt
	out.ExitCode = resp.ExitCode
	out.Recording = resp.Recording
	if resp.LogContent != nil {
		out.LogTail = *resp.LogContent
	}
	return out
}

func (m *Manager) publish(ctx context.Context, s BoxStatus) {
	select {
	case m.updates <- s:
	case <-ctx.Done():
	default:
		// Drop if the consumer is backed up; a more recent tick will arrive.
	}
}


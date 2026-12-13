// Package hwlock provides a non-blocking mutual exclusion lock for RPi hardware access.
//
// Only one hardware-touching operation (Python subprocess, LED control, etc.) may run
// at a time. Callers use TryAcquire to attempt the lock and get an immediate error if
// the hardware is already in use, rather than queueing behind a long-running operation.
package hwlock

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrHardwareBusy is returned when TryAcquire fails because the lock is already held.
var ErrHardwareBusy = errors.New("hardware is busy")

// HWLock is a non-blocking lock for exclusive hardware access.
// It is safe for concurrent use by multiple goroutines.
type HWLock struct {
	mu     sync.Mutex // protects the fields below
	held   bool
	holder string
	heldAt time.Time
}

// New creates a new HWLock in the unlocked state.
func New() *HWLock {
	return &HWLock{}
}

// TryAcquire attempts to acquire the hardware lock for the named operation.
// Returns nil on success, or an error wrapping ErrHardwareBusy if the lock is
// already held by another operation.
func (l *HWLock) TryAcquire(holder string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.held {
		return fmt.Errorf("%w: %s (since %s)",
			ErrHardwareBusy, l.holder, l.heldAt.Format(time.RFC3339))
	}

	l.held = true
	l.holder = holder
	l.heldAt = time.Now()
	return nil
}

// Release releases the hardware lock. It is safe to call on an already-released lock.
func (l *HWLock) Release() {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.held = false
	l.holder = ""
	l.heldAt = time.Time{}
}

// Status returns the current lock state: whether it is held, by whom, and since when.
func (l *HWLock) Status() (held bool, holder string, since time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.held, l.holder, l.heldAt
}

// Package recdebug is the single sink for [rec-dbg] log lines emitted
// across the recording pipeline (main, runner, recorder, videos).
//
// During the Phase 2/3 hardware bring-up we want a dedicated log file
// for the recording pipeline so the noisy debug output does not drown
// out the rest of the server log in journalctl. Once recording is
// stable on hardware these calls (and this package) can be deleted.
//
// The package logger is configured once at server boot via Init. If
// Init is never called, log lines fall back to the standard log
// package (i.e. server stderr -> journalctl), preserving the previous
// behavior.
package recdebug

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	mu     sync.Mutex
	logger *log.Logger
	sink   io.WriteCloser // non-nil when a dedicated file is open
)

// Init opens the dedicated debug log file at path, creating parent
// directories if needed. Subsequent Logf calls append to it. Pass an
// empty path to keep the fallback (stderr via standard log package).
// Safe to call multiple times — the previous file (if any) is closed.
func Init(path string) error {
	mu.Lock()
	defer mu.Unlock()

	if sink != nil {
		_ = sink.Close()
		sink = nil
		logger = nil
	}

	if path == "" {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("recdebug: mkdir parent: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("recdebug: open log: %w", err)
	}
	sink = f
	logger = log.New(f, "", log.LstdFlags|log.Lmicroseconds)

	logger.Printf("[rec-dbg] recdebug: log opened path=%s pid=%d at=%s",
		path, os.Getpid(), time.Now().Format(time.RFC3339))
	return nil
}

// Close flushes and closes the dedicated log file (if any). Idempotent.
func Close() error {
	mu.Lock()
	defer mu.Unlock()
	if sink == nil {
		return nil
	}
	err := sink.Close()
	sink = nil
	logger = nil
	return err
}

// Logf writes one debug line. Format is the same as fmt.Printf. Caller
// should NOT include the [rec-dbg] prefix — this function adds it so
// every line is greppable from a single tag regardless of source file.
func Logf(format string, args ...any) {
	mu.Lock()
	l := logger
	mu.Unlock()
	msg := "[rec-dbg] " + fmt.Sprintf(format, args...)
	if l != nil {
		l.Println(msg)
		return
	}
	log.Println(msg)
}

// Package logger opens the GUI debug log file and returns a structured logger.
// Logs are written to ~/Downloads/rats_gui_debug.log with size-based rotation.
package logger

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/natefinch/lumberjack.v2"
)

// Open returns a logger writing to ~/Downloads/rats_gui_debug.log with rotation.
// Rotates at 10MB, keeps 3 compressed backups, drops files older than 14 days.
// Falls back to stderr if the home dir cannot be resolved.
func Open() (*slog.Logger, func()) {
	home, err := os.UserHomeDir()
	if err != nil {
		l := slog.New(slog.NewTextHandler(os.Stderr, nil))
		l.Warn("could not find home dir, logging to stderr", "err", err)
		return l, func() {}
	}

	path := filepath.Join(home, "Downloads", "rats_gui_debug.log")
	w := &lumberjack.Logger{
		Filename:   path,
		MaxSize:    10,
		MaxBackups: 3,
		MaxAge:     14,
		Compress:   true,
	}

	handler := slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug})
	l := slog.New(handler)
	l.Info("--- rats_gui_client started ---", "time", time.Now().Format(time.RFC3339), "log_file", path)
	fmt.Fprintf(os.Stderr, "debug log: %s\n", path)

	return l, func() { _ = w.Close() }
}

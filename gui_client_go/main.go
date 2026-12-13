// rats_gui_client is a Fyne-based operator GUI for the box_server_go
// fleet. On launch it renders the last cached scan immediately, then
// runs a fresh scan in the background and starts per-box status pollers.
package main

import (
	"context"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	"rats_gui_client/internal/apiclient"
	"rats_gui_client/internal/appstate"
	"rats_gui_client/internal/boxstore"
	"rats_gui_client/internal/history"
	"rats_gui_client/internal/logger"
	"rats_gui_client/internal/poller"
	"rats_gui_client/internal/scanner"
	"rats_gui_client/internal/settings"
	"rats_gui_client/internal/ui"
	"rats_gui_client/internal/videocache"
	"rats_gui_client/internal/videodownloader"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	lg, closeLog := logger.Open()
	defer closeLog()

	store, err := boxstore.New()
	if err != nil {
		lg.Error("boxstore init failed", "err", err)
		log.Fatalf("boxstore init: %v", err)
	}
	hist, err := history.New()
	if err != nil {
		lg.Error("history init failed", "err", err)
		log.Fatalf("history init: %v", err)
	}

	api := apiclient.New().WithLogger(lg)
	state := appstate.New()
	pollers := poller.NewManager(api, 64)

	settingsStore, err := settings.New()
	if err != nil {
		lg.Error("settings init failed", "err", err)
		log.Fatalf("settings init: %v", err)
	}
	curSettings, err := settingsStore.Get()
	if err != nil {
		lg.Warn("settings load failed; treating as empty", "err", err)
		curSettings = settings.Settings{}
	}
	cacheIndexPath := videoCacheIndexPath()
	cache := videocache.New(cacheIndexPath, curSettings.VideoSaveDir)
	if curSettings.VideoSaveDir != "" {
		if err := cache.Rescan(); err != nil {
			lg.Warn("video cache rescan failed at startup", "err", err)
		}
	}
	downloader := videodownloader.New(api, cache, lg)
	defer downloader.Stop()

	fyneApp := app.NewWithID("io.rats.gui")
	win := fyneApp.NewWindow("RATS Control")

	sc := scanner.New(api, store, lg)

	var root *ui.Root
	deps := ui.Deps{
		Ctx:        ctx,
		State:      state,
		API:        api,
		History:    hist,
		Pollers:    pollers,
		Log:        lg,
		Settings:   settingsStore,
		VideoCache: cache,
		Downloader: downloader,
		OnRescan: func() {
			go startScan(ctx, sc, state, root, pollers, lg)
		},
		RefreshHist: func() {
			if recent, err := hist.Recent(500); err == nil {
				state.SetHistory(recent)
			}
		},
	}
	root = ui.NewRoot(win, deps)

	// Seed from cache immediately.
	if boxes, err := store.Load(); err != nil {
		lg.Warn("load cached boxes failed", "err", err)
		log.Printf("load cached boxes: %v", err)
	} else {
		lg.Debug("loaded boxes from cache", "count", len(boxes))
		state.MergeBoxes(boxes)
		root.ApplyBoxes()
		startPollers(ctx, pollers, state)
	}

	// Seed history.
	if recent, err := hist.Recent(500); err == nil {
		state.SetHistory(recent)
	}

	// Consume poller updates.
	go dispatch(ctx, pollers, state, root, hist, lg, downloader)

	// Kick off a scan in the background right away.
	go startScan(ctx, sc, state, root, pollers, lg)

	// Graceful shutdown when the context is cancelled.
	go func() {
		<-ctx.Done()
		pollers.StopAll()
		fyne.CurrentApp().Quit()
	}()

	win.ShowAndRun()
	pollers.StopAll()
}

func startScan(ctx context.Context, sc *scanner.Scanner, state *appstate.State, root *ui.Root, pollers *poller.Manager, lg *slog.Logger) {
	lg.Info("scan started")
	fyne.Do(func() { root.SetScanStatus("Scanning…") })
	scanCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	result := sc.Scan(scanCtx)
	if result.Err != nil {
		lg.Error("scan failed", "err", result.Err)
		fyne.Do(func() { root.SetScanStatus("Scan failed: " + result.Err.Error()) })
		return
	}

	lg.Info("scan complete", "boxes_found", len(result.Boxes))
	state.MergeBoxes(result.Boxes)
	fyne.Do(func() {
		root.ApplyBoxes()
		root.SetScanStatus(formatScanStatus(len(result.Boxes)))
	})
	startPollers(ctx, pollers, state)
}

func startPollers(ctx context.Context, pollers *poller.Manager, state *appstate.State) {
	for _, b := range state.Boxes() {
		pollers.Start(ctx, appstate.BoxID(b.Box), b.BaseURL)
	}
}

func dispatch(ctx context.Context, pollers *poller.Manager, state *appstate.State, root *ui.Root, hist *history.Store, lg *slog.Logger, downloader *videodownloader.Manager) {
	// Track the last-seen "running" flag per box so we only call
	// RefreshBox on the running -> idle edge, not every tick the box
	// is idle.
	lastRunning := make(map[string]bool)
	for {
		select {
		case <-ctx.Done():
			lg.Info("dispatcher shutting down")
			return
		case update := <-pollers.Updates():
			if update.Err != nil {
				lg.Debug("poll error", "box", update.BoxID, "err", update.Err)
			} else {
				lg.Debug("poll update", "box", update.BoxID, "reachable", update.Reachable, "running", update.Running, "command", update.Command)
			}
			state.ApplyStatus(update)
			if update.ExitCode != nil {
				lg.Info("run completed", "box", update.BoxID, "exit_code", *update.ExitCode)
				go patchHistoryExit(hist, update)
			}
			// Auto-refresh videos on the running -> idle transition so
			// a finished recording lands on disk without the user
			// having to press anything.
			if update.Reachable {
				prev := lastRunning[update.BoxID]
				if prev && !update.Running && downloader != nil {
					url := update.BaseURL
					go func() {
						refreshCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
						defer cancel()
						if err := downloader.RefreshBox(refreshCtx, url); err != nil {
							lg.Warn("auto refresh videos failed", "box", url, "err", err)
						}
					}()
				}
				lastRunning[update.BoxID] = update.Running
			}
			id := update.BoxID
			fyne.Do(func() { root.ApplyStatus(id) })
		}
	}
}

func patchHistoryExit(hist *history.Store, update poller.Update) {
	entries, err := hist.ForBox(update.BoxID, 10)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.ExitCode != nil {
			continue
		}
		// Patch the most recent open entry for this box and stop.
		_ = hist.SetExitCode(e.ID, *update.ExitCode)
		return
	}
}

// videoCacheIndexPath returns the on-disk location of the GUI's
// hash → filename map. Lives next to settings.json and boxes.json
// under $RATS_CACHE_DIR (or the user cache dir).
func videoCacheIndexPath() string {
	dir := strings.TrimSpace(os.Getenv("RATS_CACHE_DIR"))
	if dir == "" {
		userCache, err := os.UserCacheDir()
		if err != nil {
			return "video_cache.json"
		}
		dir = filepath.Join(userCache, "rats_client")
	}
	return filepath.Join(dir, "video_cache.json")
}

func formatScanStatus(n int) string {
	switch n {
	case 0:
		return "No boxes discovered"
	case 1:
		return "1 box discovered"
	default:
		return "Scan complete"
	}
}

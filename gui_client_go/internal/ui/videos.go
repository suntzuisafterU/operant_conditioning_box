package ui

import (
	"context"
	"fmt"
	"sort"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"rats_gui_client/internal/appstate"
	"rats_gui_client/internal/videodownloader"
)

// VideosTab is the per-box "Videos" detail pane content. It renders
// every entry videodownloader.Manager knows about for the selected
// box, plus a Refresh button that triggers a fresh /videos pull.
//
// The list is rebuilt from Manager.StatesFor on every render — cheap,
// since the state map is small (one entry per video the box has ever
// reported in this GUI session).
type VideosTab struct {
	deps Deps

	header     *widget.Label
	refreshBtn *widget.Button
	list       *widget.List
	rows       []videodownloader.Status
	current    appstate.BoxView
	hasBox     bool
	root       fyne.CanvasObject
}

func NewVideosTab(deps Deps) *VideosTab {
	v := &VideosTab{
		deps:   deps,
		header: widget.NewLabel("No box selected"),
	}
	v.list = widget.NewList(
		func() int { return len(v.rows) },
		func() fyne.CanvasObject {
			return widget.NewLabel("")
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			if int(i) >= len(v.rows) {
				return
			}
			o.(*widget.Label).SetText(renderVideoRow(v.rows[i]))
		},
	)

	v.refreshBtn = widget.NewButton("Refresh", v.onRefresh)
	v.refreshBtn.Disable()

	top := container.NewVBox(
		v.header,
		v.refreshBtn,
		widget.NewSeparator(),
	)
	v.root = container.NewBorder(top, nil, nil, nil, v.list)
	return v
}

// Container returns the root canvas object Fyne renders.
func (v *VideosTab) Container() fyne.CanvasObject { return v.root }

// ShowBox swaps the tab to display videos for a different box. Must
// run on the Fyne goroutine. Calls Refresh() to repopulate the list
// from the manager's current state map (does not hit the network).
func (v *VideosTab) ShowBox(view appstate.BoxView) {
	v.current = view
	v.hasBox = true
	v.refreshBtn.Enable()
	v.header.SetText("Videos for " + displayName(view.Box))
	v.Refresh()
}

// Refresh re-pulls the in-memory state and rerenders. Cheap; called
// on box selection and via the dispatcher when a download status
// changes. Does NOT trigger a /videos network call — that's
// onRefresh.
func (v *VideosTab) Refresh() {
	if !v.hasBox || v.deps.Downloader == nil {
		v.rows = nil
		v.list.Refresh()
		return
	}
	rows := v.deps.Downloader.StatesFor(v.current.BaseURL)
	sort.Slice(rows, func(i, j int) bool {
		// Newest first, falling back to filename for stable order.
		if rows[i].UpdatedAt.Equal(rows[j].UpdatedAt) {
			return rows[i].Filename > rows[j].Filename
		}
		return rows[i].UpdatedAt.After(rows[j].UpdatedAt)
	})
	v.rows = rows
	v.list.Refresh()
}

// onRefresh is the user-clicked manual reconcile. Fires a /videos
// GET in the background; the result feeds back through the manager's
// state and a subsequent Refresh repaints.
func (v *VideosTab) onRefresh() {
	if !v.hasBox || v.deps.Downloader == nil {
		return
	}
	view := v.current
	go func() {
		ctx, cancel := context.WithTimeout(v.deps.Ctx, 30*time.Second)
		defer cancel()
		if err := v.deps.Downloader.RefreshBox(ctx, view.BaseURL); err != nil {
			fyneDo(func() {
				dialog.ShowError(fmt.Errorf("refresh videos: %w", err), fyne.CurrentApp().Driver().AllWindows()[0])
			})
		}
		fyneDo(v.Refresh)
	}()
}

func renderVideoRow(s videodownloader.Status) string {
	switch s.State {
	case videodownloader.StateDone:
		return fmt.Sprintf("✓  %s   on disk", truncate(s.Filename, 60))
	case videodownloader.StateDownloading:
		pct := int(s.Progress * 100)
		return fmt.Sprintf("⇣  %s   %d%% (%s/%s)",
			truncate(s.Filename, 50), pct, humanBytes(s.Bytes), humanBytes(s.SizeBytes))
	case videodownloader.StatePending:
		return fmt.Sprintf("…  %s   pending", truncate(s.Filename, 60))
	case videodownloader.StateFailed:
		return fmt.Sprintf("✗  %s   failed: %s", truncate(s.Filename, 40), truncate(s.Reason, 50))
	default:
		return s.Filename
	}
}

func humanBytes(n int64) string {
	const k = 1024
	switch {
	case n < k:
		return fmt.Sprintf("%dB", n)
	case n < k*k:
		return fmt.Sprintf("%.1fKB", float64(n)/k)
	case n < k*k*k:
		return fmt.Sprintf("%.1fMB", float64(n)/(k*k))
	default:
		return fmt.Sprintf("%.1fGB", float64(n)/(k*k*k))
	}
}

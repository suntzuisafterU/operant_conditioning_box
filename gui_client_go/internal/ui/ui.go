// Package ui wires the Fyne widgets that make up the RATS GUI.
// The Root type owns the main window and exposes methods the dispatcher
// calls on the Fyne goroutine to apply state changes.
package ui

import (
	"context"
	"log/slog"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"rats_gui_client/internal/apiclient"
	"rats_gui_client/internal/appstate"
	"rats_gui_client/internal/history"
	"rats_gui_client/internal/poller"
	"rats_gui_client/internal/settings"
	"rats_gui_client/internal/videocache"
	"rats_gui_client/internal/videodownloader"
)

// Deps bundles the services the UI calls into.
type Deps struct {
	Ctx         context.Context
	State       *appstate.State
	API         *apiclient.Client
	History     *history.Store
	Pollers     *poller.Manager
	Log         *slog.Logger
	Settings    *settings.Store
	VideoCache  *videocache.Cache
	Downloader  *videodownloader.Manager
	OnRescan    func()
	RefreshHist func() // called when a history update is needed
}

// Root composes the main window content.
type Root struct {
	deps     Deps
	window   fyne.Window
	dash     *Dashboard
	detail   *Detail
	selected string
	split    *container.Split
}

func NewRoot(w fyne.Window, deps Deps) *Root {
	r := &Root{deps: deps, window: w}
	r.dash = NewDashboard(deps,
		func(id string) { r.Select(id) },
		deps.OnRescan,
		func() { ShowHistoryDialog(w, deps) },
		func() { ShowSettingsDialog(w, deps) },
	)
	r.detail = NewDetail(deps)

	r.split = container.NewHSplit(r.dash.Container(), r.detail.Container())
	r.split.Offset = 0.28

	w.SetContent(r.split)
	w.Resize(fyne.NewSize(1100, 700))
	return r
}

// Select switches the detail pane to show a specific box.
func (r *Root) Select(id string) {
	r.selected = id
	view, ok := r.deps.State.Box(id)
	if !ok {
		return
	}
	r.detail.ShowBox(view)
}

// ApplyBoxes refreshes the dashboard listing from current state.
// Must be called on the Fyne goroutine (via fyne.Do).
func (r *Root) ApplyBoxes() {
	boxes := r.deps.State.Boxes()
	r.dash.SetBoxes(boxes)
	if r.selected != "" {
		if view, ok := r.deps.State.Box(r.selected); ok {
			r.detail.ShowBox(view)
		}
	}
}

// ApplyStatus refreshes a single box row and, if it's the selected one,
// the detail pane. Must be called on the Fyne goroutine.
func (r *Root) ApplyStatus(id string) {
	view, ok := r.deps.State.Box(id)
	if !ok {
		return
	}
	r.dash.UpdateBox(view)
	if r.selected == id {
		r.detail.ShowBox(view)
	}
}

// SetScanStatus updates the fleet-level scan progress label.
func (r *Root) SetScanStatus(msg string) {
	r.dash.SetStatus(msg)
}

// Notify pops a transient info message. Safe only on Fyne goroutine.
func (r *Root) Notify(title, body string) {
	dlg := widget.NewLabel(body)
	_ = dlg
	// Fall back to an information dialog; implemented inline to keep deps tidy.
	showInfo(r.window, title, body)
}

package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"rats_gui_client/internal/appstate"
)

// Dashboard is the left sidebar: fleet status label, actions, and a
// list of boxes with their current reachability/running state.
type Dashboard struct {
	deps        Deps
	onSelect    func(id string)
	onRescan    func()
	onHistory   func()
	onSettings  func()
	statusLabel *widget.Label
	banner      *widget.Label
	boxes       []appstate.BoxView
	list        *widget.List
	root        fyne.CanvasObject
}

func NewDashboard(deps Deps, onSelect func(id string), onRescan, onHistory, onSettings func()) *Dashboard {
	d := &Dashboard{
		deps:        deps,
		onSelect:    onSelect,
		onRescan:    onRescan,
		onHistory:   onHistory,
		onSettings:  onSettings,
		statusLabel: widget.NewLabel("Ready"),
		banner:      widget.NewLabel(""),
	}
	d.banner.Hide()
	d.refreshBanner()

	d.list = widget.NewList(
		func() int { return len(d.boxes) },
		func() fyne.CanvasObject {
			return widget.NewLabel("placeholder")
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			if int(i) >= len(d.boxes) {
				return
			}
			b := d.boxes[i]
			o.(*widget.Label).SetText(d.renderBoxRow(b))
		},
	)
	d.list.OnSelected = func(i widget.ListItemID) {
		if int(i) >= len(d.boxes) {
			return
		}
		d.onSelect(appstate.BoxID(d.boxes[i].Box))
	}

	rescanBtn := widget.NewButton("Rescan", func() {
		if d.onRescan != nil {
			d.onRescan()
		}
	})
	historyBtn := widget.NewButton("History", func() {
		if d.onHistory != nil {
			d.onHistory()
		}
	})
	settingsBtn := widget.NewButton("Settings", func() {
		if d.onSettings != nil {
			d.onSettings()
		}
	})
	toolbar := container.NewGridWithColumns(3, rescanBtn, historyBtn, settingsBtn)

	top := container.NewVBox(
		widget.NewLabelWithStyle("RATS Fleet", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		d.statusLabel,
		d.banner,
		toolbar,
		widget.NewSeparator(),
	)

	d.root = container.NewBorder(top, nil, nil, nil, d.list)
	return d
}

// refreshBanner shows or hides the "pick a save folder" prompt based
// on whether the user has configured one. Call this after Settings
// changes so the banner appears/disappears reactively.
func (d *Dashboard) refreshBanner() {
	if d.deps.Settings == nil {
		d.banner.Hide()
		return
	}
	cur, err := d.deps.Settings.Get()
	if err != nil || cur.VideoSaveDir == "" {
		d.banner.SetText("Pick a video save folder in Settings to enable downloads.")
		d.banner.Show()
		return
	}
	d.banner.Hide()
}

// RefreshBanner is the public entry point so callers can re-evaluate
// banner state after they update settings.
func (d *Dashboard) RefreshBanner() { d.refreshBanner() }

func (d *Dashboard) Container() fyne.CanvasObject { return d.root }

// SetBoxes replaces the full list. Must run on the Fyne goroutine.
func (d *Dashboard) SetBoxes(boxes []appstate.BoxView) {
	d.boxes = boxes
	d.list.Refresh()
}

// UpdateBox updates a single row if the id matches. No-op if not found.
// Safe to call on the Fyne goroutine.
func (d *Dashboard) UpdateBox(view appstate.BoxView) {
	id := appstate.BoxID(view.Box)
	for i, b := range d.boxes {
		if appstate.BoxID(b.Box) == id {
			d.boxes[i] = view
			d.list.RefreshItem(i)
			return
		}
	}
}

// SetStatus updates the fleet status label (e.g. "Scanning…", "Idle").
func (d *Dashboard) SetStatus(msg string) {
	d.statusLabel.SetText(msg)
}

func (d *Dashboard) renderBoxRow(b appstate.BoxView) string {
	name := displayName(b.Box)

	reach := "○"
	if b.Reachable {
		reach = "●"
	}
	state := "idle"
	switch {
	case !b.Reachable && !b.LastCheck.IsZero():
		state = "unreachable"
	case b.Running:
		state = "running"
	}

	// REC marker when the box is actively recording. Failure shows up
	// as REC! so the operator notices the run is going without video.
	rec := ""
	if b.Recording != nil {
		switch {
		case b.Recording.Failed:
			rec = " REC!"
		case b.Recording.Active:
			rec = " REC"
		}
	}

	// "Saving N/M" badge when the GUI is fetching this box's videos.
	save := ""
	if d.deps.Downloader != nil {
		active, total := d.deps.Downloader.ActiveCount(b.BaseURL)
		if active > 0 {
			save = fmt.Sprintf("  saving %d/%d", active, total)
		}
	}

	return fmt.Sprintf("%s  %-14s  %s%s%s", reach, truncate(name, 14), state, rec, save)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}

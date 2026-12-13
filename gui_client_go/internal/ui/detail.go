package ui

import (
	"context"
	"fmt"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"rats_gui_client/internal/apiclient"
	"rats_gui_client/internal/appstate"
	"rats_gui_client/internal/boxstore"
	"rats_gui_client/internal/history"
)

// Detail is the right-hand pane: identity, status, action buttons, and
// the command builder. ShowBox swaps content for a specific box.
type Detail struct {
	deps Deps

	header       *widget.Label
	macLabel     *widget.Label
	ipLabel      *widget.Label
	versionLabel *widget.Label
	stateLabel   *widget.Label
	cmdLabel     *widget.Label
	recLabel     *widget.Label
	logOutput    *widget.Entry
	logScroll    *container.Scroll

	stopBtn   *widget.Button
	primeBtn  *widget.Button
	updateBtn *widget.Button

	runner    *Runner
	videosTab *VideosTab
	tabs      *container.AppTabs
	root      fyne.CanvasObject

	current     appstate.BoxView
	hasBox      bool
	lastLogTail string
}

func NewDetail(deps Deps) *Detail {
	d := &Detail{
		deps:         deps,
		header:       widget.NewLabelWithStyle("Select a box", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		macLabel:     widget.NewLabel(""),
		ipLabel:      widget.NewLabel(""),
		versionLabel: widget.NewLabel(""),
		stateLabel:   widget.NewLabel(""),
		cmdLabel:     widget.NewLabel(""),
		recLabel:     widget.NewLabel(""),
	}

	d.logOutput = widget.NewMultiLineEntry()
	d.logOutput.Wrapping = fyne.TextWrapOff
	d.logOutput.Scroll = container.ScrollNone
	d.logScroll = container.NewScroll(d.logOutput)

	d.stopBtn = widget.NewButton("Stop", d.onStop)
	d.primeBtn = widget.NewButton("Prime pump", d.onPrime)
	d.updateBtn = widget.NewButton("Update server", d.onUpdate)

	actions := container.NewGridWithColumns(3, d.stopBtn, d.primeBtn, d.updateBtn)

	statusCard := container.NewVBox(
		d.header,
		d.macLabel,
		d.ipLabel,
		d.versionLabel,
		d.stateLabel,
		d.cmdLabel,
		d.recLabel,
		actions,
		widget.NewSeparator(),
		widget.NewLabelWithStyle("Log", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
	)

	statusTab := container.NewBorder(statusCard, nil, nil, nil, d.logScroll)

	d.runner = NewRunner(deps, func() appstate.BoxView { return d.current })
	d.videosTab = NewVideosTab(deps)
	d.tabs = container.NewAppTabs(
		container.NewTabItem("Status", statusTab),
		container.NewTabItem("Run command", d.runner.Container()),
		container.NewTabItem("Videos", d.videosTab.Container()),
	)
	d.root = d.tabs

	d.setEmpty()
	return d
}

func (d *Detail) Container() fyne.CanvasObject { return d.root }

// ShowBox renders the given box. Must run on the Fyne goroutine.
func (d *Detail) ShowBox(view appstate.BoxView) {
	if view.BaseURL != d.current.BaseURL {
		d.lastLogTail = ""
	}
	d.current = view
	d.hasBox = true

	name := boxDisplayName(view.Box)
	d.header.SetText(name)
	d.macLabel.SetText("MAC: " + view.Box.MAC)
	d.ipLabel.SetText("IP:  " + view.Box.IP + "   (" + view.BaseURL + ")")
	d.versionLabel.SetText("Version: …")
	go func(baseURL string) {
		ctx, cancel := context.WithTimeout(d.deps.Ctx, 5*time.Second)
		defer cancel()
		v, err := d.deps.API.GetVersion(ctx, baseURL)
		fyneDo(func() {
			if d.current.BaseURL != baseURL {
				return
			}
			if err != nil {
				d.versionLabel.SetText("Version: unknown")
			} else {
				d.versionLabel.SetText("Version: " + v)
			}
		})
	}(view.BaseURL)

	state := "idle"
	switch {
	case !view.Reachable && !view.LastCheck.IsZero():
		state = fmt.Sprintf("unreachable — last check %s", view.LastCheck.Format(time.Kitchen))
		if view.LastErr != nil {
			state += " · " + view.LastErr.Error()
		}
	case view.Running:
		state = "running since " + view.StartedAt
	case view.ExitCode != nil:
		state = fmt.Sprintf("finished (exit %d)", *view.ExitCode)
	}
	d.stateLabel.SetText("State: " + state)
	d.cmdLabel.SetText("Command: " + view.Command)
	d.recLabel.SetText("Recording: " + describeRecording(view.Recording))

	if view.LogTail != d.lastLogTail {
		prevOffset := d.logScroll.Offset
		viewport := d.logScroll.Size()
		contentH := d.logScroll.Content.Size().Height
		atBottom := contentH == 0 || prevOffset.Y+viewport.Height >= contentH-2

		d.lastLogTail = view.LogTail
		d.logOutput.SetText(view.LogTail)
		d.logScroll.Refresh()

		if atBottom {
			d.logScroll.ScrollToBottom()
		} else {
			d.logScroll.Offset = prevOffset
			d.logScroll.Refresh()
		}
	}

	d.stopBtn.Enable()
	d.primeBtn.Enable()
	d.updateBtn.Enable()

	d.runner.Refresh()
	d.videosTab.ShowBox(view)
}

// describeRecording returns a one-liner for the Recording label. Empty
// pointer means recording wasn't attempted (e.g. /script run, no
// camera). Failed shows the reason so operators see why.
func describeRecording(rec *apiclient.RecordingStatus) string {
	if rec == nil {
		return "(not attempted)"
	}
	if rec.Failed {
		if rec.Reason != "" {
			return "FAILED — " + rec.Reason
		}
		return "FAILED"
	}
	if rec.Active {
		return "active"
	}
	return "idle"
}

func (d *Detail) setEmpty() {
	d.stopBtn.Disable()
	d.primeBtn.Disable()
	d.updateBtn.Disable()
}

func (d *Detail) onStop() {
	if !d.hasBox {
		return
	}
	view := d.current
	d.deps.Log.Info("stop button pressed",
		"box", view.BaseURL,
		"running", view.Running,
		"command", view.Command,
	)
	go func() {
		ctx, cancel := context.WithTimeout(d.deps.Ctx, 15*time.Second)
		defer cancel()
		resp, err := d.deps.API.StopRun(ctx, view.BaseURL)
		if err != nil {
			d.deps.Log.Error("stop run failed", "box", view.BaseURL, "err", err)
			d.reportErr("Stop failed", err)
			return
		}
		d.deps.Log.Info("stop run response",
			"box", view.BaseURL,
			"stopped", resp.Stopped,
			"exit_code", resp.ExitCode,
			"log_path", resp.LogPath,
		)
	}()
}

func (d *Detail) onPrime() {
	if !d.hasBox {
		return
	}
	view := d.current
	go func() {
		ctx, cancel := context.WithTimeout(d.deps.Ctx, 15*time.Second)
		defer cancel()
		resp, err := d.deps.API.PrimePump(ctx, view.BaseURL)
		if err != nil {
			d.reportErr("Prime failed", err)
			return
		}
		d.recordHistory(view, history.EndpointPrime, "prime", resp.LogPath)
	}()
}

func (d *Detail) onUpdate() {
	if !d.hasBox {
		return
	}
	view := d.current
	entry := widget.NewEntry()
	entry.SetPlaceHolder("branch (blank = keep current)")
	form := widget.NewForm(widget.NewFormItem("Branch", entry))
	dlg := dialog.NewCustomConfirm("Update box server", "Update", "Cancel", form, func(ok bool) {
		if !ok {
			return
		}
		go func() {
			client := d.deps.API.WithTimeout(180 * time.Second)
			ctx, cancel := context.WithTimeout(d.deps.Ctx, 180*time.Second)
			defer cancel()
			resp, err := client.UpdateServer(ctx, view.BaseURL, entry.Text)
			if err != nil {
				d.reportErr("Update failed", err)
				return
			}
			fyneDo(func() {
				showInfo(fyne.CurrentApp().Driver().AllWindows()[0], "Update complete", resp.Message)
			})
		}()
	}, fyne.CurrentApp().Driver().AllWindows()[0])
	dlg.Show()
}

func (d *Detail) recordHistory(view appstate.BoxView, ep history.Endpoint, command, logPath string) {
	if d.deps.History == nil {
		return
	}
	entry := history.Entry{
		BoxName:  displayName(view.Box),
		BoxIP:    view.Box.IP,
		Endpoint: ep,
		Command:  command,
		LogPath:  logPath,
	}
	_, err := d.deps.History.Append(entry)
	if err != nil {
		d.reportErr("History append failed", err)
		return
	}
	if d.deps.RefreshHist != nil {
		d.deps.RefreshHist()
	}
}

func (d *Detail) reportErr(title string, err error) {
	fyneDo(func() {
		win := fyne.CurrentApp().Driver().AllWindows()[0]
		dialog.ShowError(fmt.Errorf("%s: %w", title, err), win)
	})
}

// displayName picks the human-friendly name for a box. Name comes
// from GET /identity (the OS hostname). Host is the mDNS-discovered
// hostname; should equal Name. IP is the last-resort fallback.
func displayName(b boxstore.Box) string {
	if b.Name != "" {
		return b.Name
	}
	if b.Host != "" {
		return b.Host
	}
	return b.IP
}

// boxDisplayName is an alias used by detail-pane code; same chain.
func boxDisplayName(b boxstore.Box) string { return displayName(b) }

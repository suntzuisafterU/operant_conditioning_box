package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"rats_gui_client/internal/apiclient"
	"rats_gui_client/internal/appstate"
	"rats_gui_client/internal/history"
)

// Runner is the command-builder tab: a task/script selector on top and
// a dynamically generated form driven by the server's /commands manifest.
type Runner struct {
	deps      Deps
	getView   func() appstate.BoxView

	selector  *widget.Select
	formHost  *fyne.Container
	runBtn    *widget.Button
	historyBtn *widget.Button
	preview   *widget.Entry
	root      fyne.CanvasObject

	manifest       apiclient.CommandManifest
	manifestLoaded bool
	manifestURL    string          // base URL for which the manifest is currently applied
	fetchedURLs    map[string]bool // tracks URLs we have already attempted, win-scoped

	currentItems    []*widget.FormItem
	currentReaders  []func() (argTokens []string, err error)
	currentResetters []func() // resets each form field to its manifest default
	selectedOption  string
}

func NewRunner(deps Deps, getView func() appstate.BoxView) *Runner {
	r := &Runner{
		deps:        deps,
		getView:     getView,
		formHost:    container.NewVBox(),
		fetchedURLs: make(map[string]bool),
		preview: func() *widget.Entry {
			e := widget.NewMultiLineEntry()
			e.Wrapping = fyne.TextWrapWord
			return e
		}(),
	}

	r.selector = widget.NewSelect(nil, func(choice string) {
		r.selectedOption = choice
		r.rebuildForm()
	})
	r.selector.PlaceHolder = "Choose a task or script"

	r.runBtn = widget.NewButton("Run", r.onRun)
	r.runBtn.Disable()

	r.historyBtn = widget.NewButton("Load from history", r.onLoadFromHistory)

	restoreBtn := widget.NewButton("Restore defaults", r.onRestoreDefaults)

	top := container.NewVBox(
		widget.NewLabelWithStyle("Command builder", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		r.selector,
		r.formHost,
		r.preview,
		container.NewGridWithColumns(3, r.runBtn, r.historyBtn, restoreBtn),
	)
	r.root = container.NewVScroll(top)
	return r
}

func (r *Runner) Container() fyne.CanvasObject { return r.root }

// Refresh is called when the selected box changes. Fetches the manifest
// once per base URL and rebuilds the selector options.
func (r *Runner) Refresh() {
	view := r.getView()
	if view.Box.IP == "" && view.Box.Host == "" {
		r.runBtn.Disable()
		return
	}
	if m, ok := r.deps.State.Manifest(view.BaseURL); ok {
		if !r.manifestLoaded || r.manifestURL != view.BaseURL {
			r.applyManifest(view.BaseURL, m)
		} else if view.Running {
			r.runBtn.Disable()
		} else {
			r.runBtn.Enable()
		}
		return
	}
	// Only attempt once per session per box, even on failure.
	if r.fetchedURLs[view.BaseURL] {
		return
	}
	r.fetchedURLs[view.BaseURL] = true
	// Background fetch.
	go func(baseURL string) {
		r.deps.Log.Debug("fetching command manifest", "url", baseURL+"/commands")
		ctx, cancel := context.WithTimeout(r.deps.Ctx, 10*time.Second)
		defer cancel()
		m, err := r.deps.API.GetCommands(ctx, baseURL)
		if err != nil {
			r.deps.Log.Error("manifest fetch failed", "url", baseURL+"/commands", "err", err)
			fyneDo(func() {
				r.preview.SetText(fmt.Sprintf("Manifest fetch failed\nURL: %s/commands\n\n%s", baseURL, err.Error()))
			})
			return
		}
		r.deps.Log.Debug("manifest fetched", "url", baseURL, "tasks", len(m.Tasks), "scripts", len(m.Scripts))
		r.deps.State.SetManifest(baseURL, m)
		fyneDo(func() {
			// Only apply if the user is still looking at this box.
			if r.getView().BaseURL == baseURL {
				r.applyManifest(baseURL, m)
			}
		})
	}(view.BaseURL)
}

func (r *Runner) applyManifest(url string, m apiclient.CommandManifest) {
	r.manifest = m
	r.manifestLoaded = true
	r.manifestURL = url

	opts := make([]string, 0, len(m.Tasks)+len(m.Scripts))
	for _, t := range m.Tasks {
		opts = append(opts, "task:"+t.Name)
	}
	for _, s := range m.Scripts {
		opts = append(opts, "script:"+s.Name)
	}
	r.selector.Options = opts
	r.selector.Refresh()
	if r.getView().Running {
		r.runBtn.Disable()
	} else {
		r.runBtn.Enable()
	}
	if r.selectedOption == "" && len(opts) > 0 {
		r.selector.SetSelected(opts[0])
	} else if r.selectedOption != "" {
		r.rebuildForm()
	}
}

// rebuildForm regenerates the dynamic form for the selected task/script.
func (r *Runner) rebuildForm() {
	r.formHost.Objects = nil
	r.currentItems = nil
	r.currentReaders = nil
	r.currentResetters = nil

	if !r.manifestLoaded || r.selectedOption == "" {
		r.formHost.Refresh()
		return
	}

	kind, name, ok := strings.Cut(r.selectedOption, ":")
	if !ok {
		r.formHost.Refresh()
		return
	}

	switch kind {
	case "task":
		var task *apiclient.Task
		for i := range r.manifest.Tasks {
			if r.manifest.Tasks[i].Name == name {
				task = &r.manifest.Tasks[i]
				break
			}
		}
		if task == nil {
			r.formHost.Refresh()
			return
		}
		desc := widget.NewLabel(task.Description)
		r.formHost.Add(desc)
		form := widget.NewForm()
		for _, flag := range task.Flags {
			item, reader, resetter := r.buildFlagWidget(flag)
			form.AppendItem(item)
			r.currentItems = append(r.currentItems, item)
			r.currentReaders = append(r.currentReaders, reader)
			r.currentResetters = append(r.currentResetters, resetter)
		}
		r.formHost.Add(form)
	case "script":
		var script *apiclient.Script
		for i := range r.manifest.Scripts {
			if r.manifest.Scripts[i].Name == name {
				script = &r.manifest.Scripts[i]
				break
			}
		}
		if script == nil {
			r.formHost.Refresh()
			return
		}
		r.formHost.Add(widget.NewLabel(script.Description))
		argsEntry := widget.NewEntry()
		argsEntry.SetPlaceHolder("script arguments")
		form := widget.NewForm(widget.NewFormItem("Args", argsEntry))
		r.currentReaders = append(r.currentReaders, func() ([]string, error) {
			if s := strings.TrimSpace(argsEntry.Text); s != "" {
				return strings.Fields(s), nil
			}
			return nil, nil
		})
		r.formHost.Add(form)
	}

	r.formHost.Refresh()
	r.updatePreview()
}

func (r *Runner) buildFlagWidget(flag apiclient.Flag) (*widget.FormItem, func() ([]string, error), func()) {
	label := flag.Name
	if flag.Description != "" {
		label = flag.Name
	}
	switch flag.Type {
	case "bool":
		def, _ := flag.Default.(bool)
		check := widget.NewCheck("", func(bool) { r.updatePreview() })
		check.SetChecked(def)
		item := widget.NewFormItem(label, check)
		if flag.Description != "" {
			item.HintText = flag.Description
		}
		return item, func() ([]string, error) {
			if check.Checked {
				return []string{flag.Name}, nil
			}
			return nil, nil
		}, func() { check.SetChecked(def) }

	case "enum":
		defVal := ""
		if s, ok := flag.Default.(string); ok {
			defVal = s
		} else if len(flag.Choices) > 0 {
			defVal = flag.Choices[0]
		}
		sel := widget.NewSelect(flag.Choices, func(string) { r.updatePreview() })
		sel.SetSelected(defVal)
		item := widget.NewFormItem(label, sel)
		if flag.Description != "" {
			item.HintText = flag.Description
		}
		return item, func() ([]string, error) {
			if sel.Selected == "" {
				return nil, nil
			}
			return []string{flag.Name, shellQuote(sel.Selected)}, nil
		}, func() { sel.SetSelected(defVal) }

	case "int":
		defText := ""
		if flag.Default != nil {
			defText = fmt.Sprintf("%v", flag.Default)
		}
		entry := widget.NewEntry()
		entry.OnChanged = func(string) { r.updatePreview() }
		entry.SetText(defText)
		item := widget.NewFormItem(label, entry)
		if flag.Description != "" {
			item.HintText = flag.Description
		}
		return item, func() ([]string, error) {
			s := strings.TrimSpace(entry.Text)
			if s == "" {
				return nil, nil
			}
			if _, err := strconv.Atoi(s); err != nil {
				return nil, fmt.Errorf("%s: must be an integer", flag.Name)
			}
			return []string{flag.Name, s}, nil
		}, func() { entry.SetText(defText) }

	case "float":
		defText := ""
		if flag.Default != nil {
			defText = fmt.Sprintf("%v", flag.Default)
		}
		entry := widget.NewEntry()
		entry.OnChanged = func(string) { r.updatePreview() }
		entry.SetText(defText)
		item := widget.NewFormItem(label, entry)
		if flag.Description != "" {
			item.HintText = flag.Description
		}
		return item, func() ([]string, error) {
			s := strings.TrimSpace(entry.Text)
			if s == "" {
				return nil, nil
			}
			if _, err := strconv.ParseFloat(s, 64); err != nil {
				return nil, fmt.Errorf("%s: must be a number", flag.Name)
			}
			return []string{flag.Name, s}, nil
		}, func() { entry.SetText(defText) }

	default: // string
		defText := ""
		if s, ok := flag.Default.(string); ok {
			defText = s
		}
		entry := widget.NewEntry()
		entry.OnChanged = func(string) { r.updatePreview() }
		entry.SetText(defText)
		item := widget.NewFormItem(label, entry)
		if flag.Description != "" {
			item.HintText = flag.Description
		}
		return item, func() ([]string, error) {
			s := strings.TrimSpace(entry.Text)
			if s == "" {
				return nil, nil
			}
			return []string{flag.Name, shellQuote(s)}, nil
		}, func() { entry.SetText(defText) }
	}
}

func (r *Runner) onRestoreDefaults() {
	for _, reset := range r.currentResetters {
		reset()
	}
	r.updatePreview()
}

func (r *Runner) updatePreview() {
	cmd, err := r.buildCommand()
	if err != nil {
		r.preview.SetText("⚠ " + err.Error())
		return
	}
	r.preview.SetText("→ " + cmd)
}

// buildCommand assembles the argv string the /run endpoint expects
// (e.g. "five_choice --mouse-id M123 --num-trials 30") or, for scripts,
// just the argument portion (script name is sent separately).
func (r *Runner) buildCommand() (string, error) {
	if r.selectedOption == "" {
		return "", nil
	}
	kind, name, ok := strings.Cut(r.selectedOption, ":")
	if !ok {
		return "", nil
	}

	var tokens []string
	if kind == "task" {
		tokens = append(tokens, name)
	}
	for _, reader := range r.currentReaders {
		extra, err := reader()
		if err != nil {
			return "", err
		}
		tokens = append(tokens, extra...)
	}
	return strings.Join(tokens, " "), nil
}

func (r *Runner) onRun() {
	view := r.getView()
	r.deps.Log.Info("run button pressed",
		"box_host", view.Box.Host,
		"box_ip", view.Box.IP,
		"box_mac", view.Box.MAC,
		"base_url", view.BaseURL,
		"currently_running", view.Running,
		"current_command", view.Command,
		"reachable", view.Reachable,
		"selected_option", r.selectedOption,
	)
	if view.Box.IP == "" && view.Box.Host == "" {
		r.deps.Log.Warn("run pressed with no box selected")
		return
	}
	kind, name, ok := strings.Cut(r.selectedOption, ":")
	if !ok {
		r.deps.Log.Warn("run pressed with no option selected")
		return
	}
	cmd, err := r.buildCommand()
	if err != nil {
		r.deps.Log.Warn("build command failed", "err", err)
		r.preview.SetText("⚠ " + err.Error())
		return
	}
	r.deps.Log.Info("dispatching command", "kind", kind, "name", name, "full_cmd", cmd)

	switch kind {
	case "task":
		go r.dispatchRun(view, cmd)
	case "script":
		argsOnly := strings.TrimSpace(strings.TrimPrefix(cmd, ""))
		go r.dispatchScript(view, name, argsOnly)
	}
}

func (r *Runner) dispatchRun(view appstate.BoxView, command string) {
	r.deps.Log.Info("dispatching run", "box", view.BaseURL, "command", command)
	ctx, cancel := context.WithTimeout(r.deps.Ctx, 30*time.Second)
	defer cancel()
	resp, err := r.deps.API.StartRun(ctx, view.BaseURL, command)
	if err != nil {
		r.deps.Log.Error("run failed", "box", view.BaseURL, "command", command, "err", err)
		if strings.HasPrefix(err.Error(), "409") {
			r.offerStopAndRetry(view, err.Error(), func() { go r.dispatchRun(view, command) })
			return
		}
		r.reportErr("Run failed", err)
		return
	}
	r.deps.Log.Info("run started", "box", view.BaseURL, "full_command", resp.FullCommand, "log", resp.LogPath)
	fyneDo(func() {
		r.runBtn.Disable()
		r.preview.SetText("✓ Started: " + resp.FullCommand + "\nLog: " + resp.LogPath)
	})
	r.record(view, history.EndpointRun, command, resp.LogPath)
}

func (r *Runner) dispatchScript(view appstate.BoxView, script, args string) {
	r.deps.Log.Info("dispatching script", "box", view.BaseURL, "script", script, "args", args)
	ctx, cancel := context.WithTimeout(r.deps.Ctx, 30*time.Second)
	defer cancel()
	resp, err := r.deps.API.RunScript(ctx, view.BaseURL, apiclient.ScriptRequest{
		Script: script,
		Args:   args,
	})
	if err != nil {
		r.deps.Log.Error("script failed", "box", view.BaseURL, "script", script, "err", err)
		if strings.HasPrefix(err.Error(), "409") {
			r.offerStopAndRetry(view, err.Error(), func() { go r.dispatchScript(view, script, args) })
			return
		}
		r.reportErr("Script failed", err)
		return
	}
	r.deps.Log.Info("script started", "box", view.BaseURL, "full_command", resp.FullCommand, "log", resp.LogPath)
	human := script
	if args != "" {
		human += " " + args
	}
	fyneDo(func() {
		r.runBtn.Disable()
		r.preview.SetText("✓ Started: " + resp.FullCommand + "\nLog: " + resp.LogPath)
	})
	r.record(view, history.EndpointScript, human, resp.LogPath)
}

func (r *Runner) record(view appstate.BoxView, ep history.Endpoint, command, logPath string) {
	if r.deps.History == nil {
		return
	}
	_, err := r.deps.History.Append(history.Entry{
		BoxName:  displayName(view.Box),
		BoxIP:    view.Box.IP,
		Endpoint: ep,
		Command:  command,
		LogPath:  logPath,
	})
	if err != nil {
		r.reportErr("History append failed", err)
		return
	}
	if r.deps.RefreshHist != nil {
		r.deps.RefreshHist()
	}
}

// offerStopAndRetry shows a confirm dialog when the server returns 409.
// If the user confirms, it stops the current run then calls retry.
func (r *Runner) offerStopAndRetry(view appstate.BoxView, busyMsg string, retry func()) {
	fyneDo(func() {
		dialog.ShowConfirm(
			"Hardware busy",
			"Hardware is already running:\n\n"+busyMsg+"\n\nStop it and start the new run?",
			func(ok bool) {
				if !ok {
					return
				}
				go func() {
					r.deps.Log.Info("stopping existing run before retry", "box", view.BaseURL)
					ctx, cancel := context.WithTimeout(r.deps.Ctx, 15*time.Second)
					defer cancel()
					if _, err := r.deps.API.StopRun(ctx, view.BaseURL); err != nil {
						r.deps.Log.Error("stop run failed", "box", view.BaseURL, "err", err)
						r.reportErr("Stop failed", err)
						return
					}
					r.deps.Log.Info("existing run stopped, retrying", "box", view.BaseURL)
					retry()
				}()
			},
			fyne.CurrentApp().Driver().AllWindows()[0],
		)
	})
}

func (r *Runner) reportErr(title string, err error) {
	fyneDo(func() {
		r.preview.SetText(fmt.Sprintf("%s\n\n%s", title, err.Error()))
	})
}

func (r *Runner) onLoadFromHistory() {
	view := r.getView()
	if view.Box.IP == "" && view.Box.Host == "" {
		return
	}
	entries, err := r.deps.History.ForBox(displayName(view.Box), 50)
	if err != nil {
		dialog.ShowError(err, fyne.CurrentApp().Driver().AllWindows()[0])
		return
	}
	if len(entries) == 0 {
		// Fall back to matching by IP in case the name has since changed.
		entries, _ = r.deps.History.ForBox(view.Box.IP, 50)
	}
	if len(entries) == 0 {
		dialog.ShowInformation("No history", "No previous commands found for this box.",
			fyne.CurrentApp().Driver().AllWindows()[0])
		return
	}

	labels := make([]string, len(entries))
	for i, e := range entries {
		labels[i] = fmt.Sprintf("%s  [%s]  %s", e.Timestamp.Local().Format("01-02 15:04"), e.Endpoint, e.Command)
	}
	sel := widget.NewSelect(labels, nil)
	sel.PlaceHolder = "pick an entry"

	dlg := dialog.NewCustomConfirm("Re-run from history", "Use", "Cancel",
		container.NewVBox(widget.NewLabel("Select a previous command to load:"), sel),
		func(ok bool) {
			if !ok || sel.SelectedIndex() < 0 {
				return
			}
			r.applyHistoryEntry(entries[sel.SelectedIndex()])
		},
		fyne.CurrentApp().Driver().AllWindows()[0])
	dlg.Resize(fyne.NewSize(520, 180))
	dlg.Show()
}

// applyHistoryEntry sets the selector to match the history entry's task/script.
// It does NOT re-populate every form field (flag set may have changed); it
// just points the user at the right form so they can tweak and submit.
func (r *Runner) applyHistoryEntry(e history.Entry) {
	switch e.Endpoint {
	case history.EndpointRun:
		head, _, _ := strings.Cut(strings.TrimSpace(e.Command), " ")
		if head == "" {
			return
		}
		r.selector.SetSelected("task:" + head)
	case history.EndpointScript:
		head, _, _ := strings.Cut(strings.TrimSpace(e.Command), " ")
		if head == "" {
			return
		}
		r.selector.SetSelected("script:" + head)
	}
}

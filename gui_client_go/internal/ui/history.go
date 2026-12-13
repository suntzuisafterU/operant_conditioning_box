package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// ShowHistoryDialog pops a modal with the most recent global history.
// Must be called from the Fyne goroutine.
func ShowHistoryDialog(parent fyne.Window, deps Deps) {
	entries, err := deps.History.Recent(500)
	if err != nil {
		dialog.ShowError(err, parent)
		return
	}
	if len(entries) == 0 {
		dialog.ShowInformation("Command history", "No commands recorded yet.", parent)
		return
	}

	list := widget.NewList(
		func() int { return len(entries) },
		func() fyne.CanvasObject { return widget.NewLabel("placeholder") },
		func(i widget.ListItemID, o fyne.CanvasObject) {
			if int(i) >= len(entries) {
				return
			}
			e := entries[i]
			exit := ""
			if e.ExitCode != nil {
				exit = fmt.Sprintf(" (exit %d)", *e.ExitCode)
			}
			o.(*widget.Label).SetText(fmt.Sprintf("%s  %s  [%s]  %s%s",
				e.Timestamp.Local().Format("2006-01-02 15:04:05"),
				e.BoxName,
				e.Endpoint,
				e.Command,
				exit,
			))
		},
	)

	dlg := dialog.NewCustom("Command history", "Close",
		container.NewBorder(
			widget.NewLabelWithStyle(fmt.Sprintf("%d entries (newest first)", len(entries)),
				fyne.TextAlignLeading, fyne.TextStyle{Italic: true}),
			nil, nil, nil, list),
		parent)
	dlg.Resize(fyne.NewSize(820, 520))
	dlg.Show()
}

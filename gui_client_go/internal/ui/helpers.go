package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// fyneDo is a thin alias over fyne.Do so callers don't need to import fyne
// directly when all they need is a thread-safe trampoline.
func fyneDo(fn func()) { fyne.Do(fn) }

// shellQuote wraps a value in double quotes if it contains whitespace so that
// the server's shell-aware splitter keeps it as a single argument. Values
// without whitespace are returned unchanged. Existing double quotes are
// backslash-escaped.
func shellQuote(s string) string {
	if !strings.ContainsAny(s, " \t") {
		return s
	}
	escaped := strings.ReplaceAll(s, `"`, `\"`)
	return `"` + escaped + `"`
}

func showInfo(w fyne.Window, title, msg string) {
	dialog.ShowInformation(title, msg, w)
}

// newReadOnlyEntry creates a MultiLineEntry that is disabled but
// still shows scrollable text.
func newReadOnlyEntry() *widget.Entry {
	e := widget.NewMultiLineEntry()
	e.Wrapping = fyne.TextWrapOff
	e.Disable()
	return e
}

// showCopyableError shows a dialog with the full error text in a selectable,
// copyable entry so the user can read and copy the complete message.
func showCopyableError(title, message string) {
	wins := fyne.CurrentApp().Driver().AllWindows()
	if len(wins) == 0 {
		return
	}
	entry := widget.NewMultiLineEntry()
	entry.SetText(message)
	entry.Wrapping = fyne.TextWrapWord
	scroll := container.NewVScroll(entry)
	scroll.SetMinSize(fyne.NewSize(480, 200))
	dlg := dialog.NewCustom(title, "OK", scroll, wins[0])
	dlg.Show()
}

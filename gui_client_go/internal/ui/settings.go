package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"

	"rats_gui_client/internal/settings"
)

// ShowSettingsDialog renders the global Settings sheet. Today the only
// setting is the video save folder; future preferences slot into the
// same form. Saving updates settings.json atomically and triggers a
// videocache rescan against the new folder so previously-downloaded
// MP4s are picked up without a re-download.
func ShowSettingsDialog(parent fyne.Window, deps Deps) {
	if deps.Settings == nil {
		dialog.ShowInformation("Settings unavailable", "Settings store not configured", parent)
		return
	}

	cur, err := deps.Settings.Get()
	if err != nil {
		dialog.ShowError(fmt.Errorf("load settings: %w", err), parent)
		return
	}

	dirEntry := widget.NewEntry()
	dirEntry.SetText(cur.VideoSaveDir)
	dirEntry.SetPlaceHolder("Pick a folder…")

	browseBtn := widget.NewButton("Browse…", func() {
		picker := dialog.NewFolderOpen(func(uri fyne.ListableURI, err error) {
			if err != nil {
				dialog.ShowError(err, parent)
				return
			}
			if uri == nil {
				return
			}
			dirEntry.SetText(uri.Path())
		}, parent)
		// Start in the current value if there is one.
		if cur.VideoSaveDir != "" {
			if u, err := storage.ListerForURI(storage.NewFileURI(cur.VideoSaveDir)); err == nil {
				picker.SetLocation(u)
			}
		}
		picker.Show()
	})

	form := widget.NewForm(
		widget.NewFormItem("Video save folder", widget.NewLabelWithStyle(
			"Where downloaded recordings are stored on this machine.",
			fyne.TextAlignLeading,
			fyne.TextStyle{Italic: true},
		)),
		widget.NewFormItem("Folder", dirEntry),
		widget.NewFormItem("", browseBtn),
	)

	dlg := dialog.NewCustomConfirm("Settings", "Save", "Cancel", form, func(ok bool) {
		if !ok {
			return
		}
		newDir := dirEntry.Text
		if _, err := deps.Settings.Update(func(s settings.Settings) settings.Settings {
			s.VideoSaveDir = newDir
			return s
		}); err != nil {
			dialog.ShowError(fmt.Errorf("save settings: %w", err), parent)
			return
		}
		// Rescan the cache against the new folder so existing
		// downloads aren't re-fetched.
		if deps.VideoCache != nil {
			if err := deps.VideoCache.SetSaveDir(newDir); err != nil {
				dialog.ShowError(fmt.Errorf("rescan cache: %w", err), parent)
				return
			}
		}
	}, parent)
	dlg.Resize(fyne.NewSize(520, 200))
	dlg.Show()
}

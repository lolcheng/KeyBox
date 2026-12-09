package gui

import (
	"context"
	"errors"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"keybox/internal/platform"
)

type fileChoice struct {
	title, suggestion, filter string
	save                      bool
	ctx                       context.Context
}

func (d *Desktop) chooseFile(choice fileChoice) (string, error) {
	path, err := platform.ChooseFile(choice.ctx, platform.FileChoice{
		Title: choice.title, Suggestion: choice.suggestion, Filter: choice.filter, Save: choice.save,
	})
	if choice.ctx.Err() != nil {
		return "", nil
	}
	if errors.Is(err, platform.ErrPickerUnavailable) {
		path = d.choosePath(choice)
		err = nil
	}
	if path != "" && !filepath.IsAbs(path) {
		return "", errors.New("the file chooser returned an invalid path")
	}
	return path, err
}

// The fallback chooses a path only. Fyne's file-save dialog opens the output
// before invoking its callback, which would bypass KeyBox's atomic publication.
func (d *Desktop) choosePath(choice fileChoice) string {
	answer := make(chan string, 1)
	d.post(func() {
		if choice.ctx.Err() != nil {
			return
		}
		entry := widget.NewEntry()
		entry.SetPlaceHolder(d.text("Absolute file path"))
		entry.Validator = func(path string) error {
			if !filepath.IsAbs(path) {
				return errors.New(d.text("Enter an absolute file path"))
			}
			return nil
		}
		var folderPicker *dialog.FileDialog
		browse := widget.NewButton(d.text("Choose folder"), func() {
			folderPicker = dialog.NewFolderOpen(func(uri fyne.ListableURI, err error) {
				if err != nil || uri == nil || choice.ctx.Err() != nil {
					return
				}
				name := choice.suggestion
				if filepath.IsAbs(entry.Text) {
					name = filepath.Base(entry.Text)
				}
				path := filepath.Join(uri.Path(), name)
				if name == "" {
					path += string(filepath.Separator)
				}
				entry.SetText(path)
				d.window.Canvas().Focus(entry)
			}, d.window)
			folderPicker.Show()
		})
		prompt := dialog.NewCustomConfirm(choice.title, d.text("Continue"), d.text("Cancel"),
			container.NewVBox(subtle(d.text("Enter a file path or choose a folder and type the file name.")), entry, browse),
			func(ok bool) {
				d.modal = nil
				if folderPicker != nil {
					folderPicker.Hide()
				}
				if !ok || choice.ctx.Err() != nil {
					answer <- ""
					return
				}
				answer <- entry.Text
			}, d.window)
		prompt.Resize(fyne.NewSize(640, 205))
		d.modal = prompt
		prompt.Show()
		d.window.Canvas().Focus(entry)
	})
	select {
	case <-choice.ctx.Done():
		return ""
	case path := <-answer:
		return path
	}
}

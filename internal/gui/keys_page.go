package gui

import (
	"errors"
	"io"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"keybox/internal/keyring"
)

type keysPage struct {
	desktop                 *Desktop
	view                    fyne.CanvasObject
	list                    *widget.List
	empty, kind             *widget.Label
	name, notes             *widget.Entry
	tags                    *widget.Entry
	trust                   *widget.Check
	public, digest          *widget.Label
	generate                *widget.Button
	importPublic            *widget.Button
	importPrivate           *widget.Button
	save                    *widget.Button
	exportPublic            *widget.Button
	exportPrivate           *widget.Button
	copyPublic              *widget.Button
	archive, rotate, remove *widget.Button
	entries                 []keyring.Key
	selected                keyring.Key
}

func newKeysPage(d *Desktop) *keysPage {
	p := &keysPage{desktop: d}
	p.generate = widget.NewButtonWithIcon(d.text("Generate key pair"), theme.ContentAddIcon(), p.createKey)
	p.generate.Importance = widget.HighImportance
	p.importPublic = widget.NewButton(d.text("Import public"), func() { p.importFile(false) })
	p.importPrivate = widget.NewButton(d.text("Import private"), func() { p.importFile(true) })
	p.empty = subtle(d.text("Generate a key pair or import an existing age key."))
	p.list = widget.NewList(
		func() int { return len(p.entries) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.ListItemID, row fyne.CanvasObject) {
			entry := p.entries[id]
			row.(*widget.Label).SetText(keyLabel(entry) + "  /  " + d.text(keyKind(entry)))
		},
	)
	p.list.OnSelected = func(id widget.ListItemID) {
		d.touch()
		p.show(p.entries[id])
	}
	p.list.Hide()
	keyList := container.NewStack(gap(1, 288), p.list, container.NewVBox(p.empty))
	library := panel(d.text("Local key vault"), p.generate,
		container.NewGridWithColumns(2, p.importPublic, p.importPrivate), keyList)

	p.kind = subtle(d.text("Select a key to view its details."))
	p.name = widget.NewEntry()
	p.name.SetPlaceHolder(d.text("Key name"))
	p.notes = widget.NewMultiLineEntry()
	p.notes.SetMinRowsVisible(2)
	p.notes.Wrapping = fyne.TextWrapWord
	p.notes.SetPlaceHolder(d.text("Optional notes"))
	p.tags = widget.NewEntry()
	p.tags.SetPlaceHolder(d.text("Tags, separated by commas"))
	p.trust = widget.NewCheck(d.text("Fingerprint verified"), func(bool) { d.touch() })
	for _, entry := range []*widget.Entry{p.name, p.notes, p.tags} {
		entry.OnChanged = func(string) { d.touch() }
		entry.OnCursorChanged = d.touch
	}
	p.public = valueLabel()
	p.digest = valueLabel()
	p.save = widget.NewButton(d.text("Save details"), p.saveDetails)
	p.exportPublic = widget.NewButton(d.text("Export public"), func() { p.export(false) })
	p.exportPrivate = widget.NewButton(d.text("Export private"), func() { p.export(true) })
	p.archive = widget.NewButton(d.text("Archive"), p.toggleArchive)
	p.rotate = widget.NewButton(d.text("Rotate"), p.rotateKey)
	p.remove = widget.NewButton(d.text("Delete"), p.deleteKey)
	p.remove.Importance = widget.DangerImportance
	p.copyPublic = widget.NewButtonWithIcon(d.text("Copy public"), theme.ContentCopyIcon(), func() {
		if p.selected.Public != "" {
			d.touch()
			fyne.CurrentApp().Clipboard().SetContent(p.selected.Public)
			d.setStatus("Public key copied")
		}
	})
	form := container.New(layout.NewFormLayout(),
		widget.NewLabel(d.text("Name")), p.name,
		widget.NewLabel(d.text("Notes")), p.notes,
		widget.NewLabel(d.text("Tags")), p.tags)
	details := panel(d.text("Key details"), p.kind, form,
		container.NewBorder(nil, nil, nil, p.save, p.trust), widget.NewSeparator(),
		widget.NewLabel(d.text("Public key")), p.public,
		widget.NewLabel(d.text("SHA-256 fingerprint")), p.digest,
		container.NewGridWithColumns(3, p.copyPublic, p.exportPublic, p.exportPrivate),
		container.NewGridWithColumns(3, p.archive, p.rotate, p.remove))
	p.view = d.pageLayout(d.text("Keys"), d.text("Manage X25519 public keys and private identities stored on this device."),
		container.NewGridWithColumns(2, library, details))
	p.refreshActions()
	return p
}

func valueLabel() *widget.Label {
	label := widget.NewLabel("—")
	label.TextStyle.Monospace = true
	label.Wrapping = fyne.TextWrapBreak
	return label
}

func keyKind(key keyring.Key) string {
	if key.Archived {
		if key.HasPrivate {
			return "Archived key pair"
		}
		return "Archived public key"
	}
	if key.HasPrivate {
		return "Key pair"
	}
	return "Public only"
}

func (p *keysPage) setKeys(keys []keyring.Key, selection string) {
	if selection == "" {
		selection = p.selected.Public
	}
	p.entries = keys
	p.list.UnselectAll()
	p.list.Refresh()
	if len(keys) == 0 {
		p.list.Hide()
		p.empty.Show()
		p.show(keyring.Key{})
		return
	}
	p.empty.Hide()
	p.list.Show()
	for i, key := range keys {
		if key.Public == selection {
			p.list.Select(i)
			p.show(key)
			return
		}
	}
	p.list.Select(0)
	p.show(keys[0])
}

func (p *keysPage) show(key keyring.Key) {
	p.selected = key
	kind, public, fingerprint := keyKind(key), key.Public, key.Fingerprint
	if key.Public == "" {
		kind, public, fingerprint = "Select a key to view its details.", "—", "—"
	}
	p.kind.SetText(p.desktop.text(kind))
	p.name.SetText(key.Name)
	p.notes.SetText(key.Notes)
	p.tags.SetText(strings.Join(key.Tags, ", "))
	p.trust.SetChecked(key.Trusted)
	p.public.SetText(public)
	p.digest.SetText(fingerprint)
	action := "Archive"
	if key.Archived {
		action = "Unarchive"
	}
	p.archive.SetText(p.desktop.text(action))
	p.refreshActions()
}

func (p *keysPage) refreshActions() {
	ready := !p.desktop.busy && p.desktop.unlocked && p.desktop.store != nil
	selected := ready && p.selected.Public != ""
	for _, action := range []*widget.Button{p.generate, p.importPublic, p.importPrivate} {
		setEnabled(action, ready)
	}
	for _, action := range []*widget.Button{p.save, p.copyPublic, p.exportPublic, p.archive, p.remove} {
		setEnabled(action, selected)
	}
	setEnabled(p.exportPrivate, selected && p.selected.HasPrivate)
	setEnabled(p.rotate, selected && p.selected.HasPrivate && !p.selected.Archived)
	if selected {
		p.name.Enable()
		p.notes.Enable()
		p.tags.Enable()
		p.trust.Enable()
	} else {
		p.name.Disable()
		p.notes.Disable()
		p.tags.Disable()
		p.trust.Disable()
	}
}

func (p *keysPage) createKey() {
	d := p.desktop
	store := d.store
	run(d, "Generating key pair", store.Generate, p.changed("Key pair generated"))
}

func (p *keysPage) importFile(private bool) {
	d := p.desktop
	title := "Import a public key file"
	if private {
		title = "Import a private key file"
	}
	store := d.store
	d.pickOpen(fileChoice{title: title}, func(path string) {
		run(d, "Importing keys", func() (string, error) {
			file, err := openInputFile(path)
			if err != nil {
				return "", errors.New("could not open the selected key file")
			}
			defer file.Close()
			return store.Import(file, private)
		}, p.changed("Keys imported"))
	})
}

func (p *keysPage) saveDetails() {
	d := p.desktop
	store := d.store
	public, name, notes := p.selected.Public, p.name.Text, p.notes.Text
	tags, verified := strings.Split(p.tags.Text, ","), p.trust.Checked
	run(d, "Saving key details", func() (string, error) {
		return public, store.UpdateDetails(public, name, notes, tags, verified)
	}, p.changed("Key details saved"))
}

func (p *keysPage) changed(status string) func(string, error) {
	return func(public string, err error) {
		if err != nil {
			p.desktop.problem(err)
			return
		}
		p.desktop.refreshKeys(public)
		p.desktop.setStatus(status)
	}
}

func (p *keysPage) export(private bool) {
	if private {
		p.desktop.ask("Export plaintext private key?",
			"The exported file contains an unencrypted private key. Anyone who obtains it can decrypt files for this key.",
			"Export plaintext key", func(ok bool) {
				if ok && p.desktop.unlocked {
					p.exportConfirmed(true)
				}
			})
		return
	}
	p.exportConfirmed(false)
}

func (p *keysPage) exportConfirmed(private bool) {
	d := p.desktop
	key := p.selected
	store := d.store
	title, extension := "Export public key", ".pub"
	if private {
		title, extension = "Export private key", ".key"
	}
	d.pickSave(fileChoice{title: title, suggestion: "keybox-" + key.Fingerprint[:8] + extension},
		func(to target, ok bool) {
			if !ok || !d.unlocked {
				return
			}
			run(d, "Exporting key", func() (struct{}, error) {
				return struct{}{}, to.save(func(dst io.Writer) error {
					return store.Export(dst, key.Public, private)
				})
			}, func(_ struct{}, err error) {
				if err != nil {
					d.problem(err)
					return
				}
				d.setStatus("Key exported")
			})
		})
}

func (p *keysPage) toggleArchive() {
	d, store, key := p.desktop, p.desktop.store, p.selected
	run(d, "Updating archive", func() (string, error) {
		return key.Public, store.SetArchived(key.Public, !key.Archived)
	}, p.changed("Archive updated"))
}

func (p *keysPage) rotateKey() {
	d, store, key := p.desktop, p.desktop.store, p.selected
	d.ask("Rotate this key?", "KeyBox will create a new key pair and keep the old private key archived for decryption.",
		"Rotate", func(ok bool) {
			if !ok || !d.unlocked {
				return
			}
			run(d, "Rotating key", func() (string, error) {
				return store.Rotate(key.Public)
			}, p.changed("Key rotated"))
		})
}

func (p *keysPage) deleteKey() {
	d, store, key := p.desktop, p.desktop.store, p.selected
	message := "This removes the public key from this vault."
	if key.HasPrivate {
		message = "Keep a backup. Without this private key, KeyBox cannot decrypt historical files encrypted solely to it."
	}
	d.ask("Delete this key?", message,
		"Delete", func(ok bool) {
			if !ok || !d.unlocked {
				return
			}
			run(d, "Deleting key", func() (string, error) {
				return "", store.Delete(key.Public)
			}, p.changed("Key deleted"))
		})
}

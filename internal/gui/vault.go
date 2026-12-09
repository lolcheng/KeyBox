package gui

import (
	"errors"
	"io"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"keybox/core"
	"keybox/internal/keyring"
)

func (d *Desktop) newVaultView() fyne.CanvasObject {
	heading, detail, action := "Unlock vault", "Enter the master password for this local vault.", "Unlock vault"
	if !d.vault.Encrypted {
		heading, detail, action = "Create vault",
			"The master password encrypts your keys, names, notes, and tags.", "Create encrypted vault"
		if d.vault.Legacy {
			heading, detail, action = "Migrate P2 vault",
				"KeyBox will verify an encrypted backup and the new vault before removing the old plaintext file.",
				"Back up and migrate"
		}
	} else if d.vault.Legacy {
		detail = "Enter the master password to verify and finish the interrupted P2 migration."
	}
	d.password = widget.NewPasswordEntry()
	d.password.SetPlaceHolder(d.text("Master password"))
	d.password.OnSubmitted = func(string) {
		if d.vault.Encrypted && !d.busy {
			d.openSession()
		}
	}
	d.confirmation = widget.NewPasswordEntry()
	d.confirmation.SetPlaceHolder(d.text("Confirm master password"))
	d.confirmation.OnSubmitted = func(string) {
		if !d.vault.Encrypted && !d.busy {
			d.openSession()
		}
	}
	d.vaultAction = widget.NewButtonWithIcon(d.text(action), theme.ConfirmIcon(), d.openSession)
	d.vaultAction.Importance = widget.HighImportance
	form := container.NewVBox(d.password, d.confirmation, d.vaultAction)
	if d.vault.Encrypted {
		d.confirmation.Hide()
	}
	note := "Use Settings to restore an encrypted backup."
	card := panel(d.text("Local key vault"), form, subtle(d.text(note)))
	return d.pageLayout(d.text(heading), d.text(detail), card)
}

func (d *Desktop) updateVaultView() {
	d.lockedView = d.newVaultView()
	d.show(d.page)
	d.refreshVaultActions()
}

func (d *Desktop) refreshVaultActions() {
	for i, button := range d.nav {
		setEnabled(button, !d.busy && (d.unlocked || i == 3))
	}
	setEnabled(d.vaultAction, !d.busy && d.store != nil)
	setEnabled(d.lockButton, d.store != nil && (d.unlocked || !d.busy))
	setEnabled(d.settingsBackup, d.unlocked && !d.busy)
	setEnabled(d.settingsRestore, d.store != nil && !d.busy)
	if d.busy {
		d.settingsLanguage.Disable()
		d.settingsTimeout.Disable()
	} else {
		d.settingsLanguage.Enable()
		d.settingsTimeout.Enable()
	}
	action := "Unlock vault"
	if d.unlocked {
		action = "Lock vault"
	}
	d.lockButton.SetText(d.text(action))
}

func (d *Desktop) openSession() {
	if d.store == nil || d.busy || d.unlocked {
		return
	}
	if d.password.Text == "" {
		d.problem(core.ErrEmptyPassphrase)
		return
	}
	if !d.vault.Encrypted && d.password.Text != d.confirmation.Text {
		d.problem(errors.New("the master passwords do not match"))
		return
	}
	password := []byte(d.password.Text)
	d.clearMasterInputs()
	store, state := d.store, d.vault
	open := store.Initialize
	status := "Creating encrypted vault"
	if state.Encrypted {
		open, status = store.Unlock, "Unlocking vault"
	} else if state.Legacy {
		open, status = store.Migrate, "Backing up and migrating"
	}
	run(d, status, func() (keyring.State, error) {
		defer clear(password)
		err := open(password)
		current, stateErr := store.State()
		if err != nil {
			if stateErr != nil {
				return state, err
			}
			return current, err
		}
		return current, stateErr
	}, func(current keyring.State, err error) {
		d.vault = current
		if err != nil {
			d.updateVaultView()
			d.problem(err)
			return
		}
		d.beginSession(2)
	})
}

func (d *Desktop) beginSession(index int) {
	d.vault = keyring.State{Encrypted: true}
	d.unlocked = true
	d.lockedView = d.newVaultView()
	d.show(index)
	d.refreshKeys("")
	d.setStatus("Vault unlocked")
}

func (d *Desktop) lock() {
	if !d.unlocked {
		return
	}
	d.unlocked = false
	d.stopIdleTimer()
	d.lockPending = d.working
	// A chooser does not access vault secrets. A message job uses its own
	// passphrase or snapshots the needed identities before reading the payload.
	if !d.lockPending || d.cancelPicker != nil || d.messageJob {
		d.store.Lock()
	}
	d.finishPicker()
	if d.cancelSelection != nil {
		d.cancelSelection()
		d.cancelSelection = nil
	}
	d.dismissOverlays()
	if d.clipboardPlain != "" {
		clipboard := fyne.CurrentApp().Clipboard()
		if clipboard.Content() == d.clipboardPlain {
			clipboard.SetContent("")
		}
		d.clipboardPlain = ""
	}
	d.window.Canvas().Unfocus()
	d.encrypt.reset()
	d.decrypt.reset()
	d.clearMasterInputs()
	d.refreshKeys("")
	d.renderPage(0)
	d.setStatus("Vault locked")
}

func (d *Desktop) dismissOverlays() {
	if d.modal != nil {
		modal := d.modal
		d.modal = nil
		modal.Hide()
	}
	// Menus created by Fyne widgets are outside the current page's tree.
	stack := d.window.Canvas().Overlays()
	for top := stack.Top(); top != nil; top = stack.Top() {
		top.Hide()
		if stack.Top() == top {
			stack.Remove(top)
		}
	}
}

func clearPassword(entry *widget.Entry) {
	entry.Password = true
	entry.SetText("")
}

func (d *Desktop) clearMasterInputs() {
	clearPassword(d.password)
	clearPassword(d.confirmation)
}

func (d *Desktop) stopIdleTimer() {
	d.timerEpoch++
	d.idleDeadline = time.Time{}
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
}

func (d *Desktop) touch() {
	if !d.unlocked {
		return
	}
	d.stopIdleTimer()
	if d.autoLock <= 0 {
		return
	}
	epoch := d.timerEpoch
	d.idleDeadline = time.Now().Add(d.autoLock)
	d.timer = time.AfterFunc(d.autoLock, func() {
		d.post(func() {
			if epoch == d.timerEpoch {
				d.lock()
			}
		})
	})
}

func (d *Desktop) askUser(title, message, accept string, answer func(bool)) {
	d.touch()
	prompt := dialog.NewConfirm(d.text(title), d.text(message), func(ok bool) {
		d.modal = nil
		answer(ok)
	}, d.window)
	prompt.SetConfirmText(d.text(accept))
	prompt.SetDismissText(d.text("Cancel"))
	d.modal = prompt
	prompt.Show()
}

func (d *Desktop) info(title, message string) {
	messageLabel := subtle(message)
	prompt := dialog.NewCustom(d.text(title), d.text("Close"), messageLabel, d.window)
	prompt.Resize(fyne.NewSize(460, 150))
	prompt.Show()
}

func (d *Desktop) newSettingsView() fyne.CanvasObject {
	language := widget.NewSelect([]string{"English", "简体中文"}, nil)
	d.settingsLanguage = language
	language.SetSelected("English")
	if d.lang == "zh" {
		language.SetSelected("简体中文")
	}
	language.OnChanged = func(value string) {
		next := "en"
		if value == "简体中文" {
			next = "zh"
		}
		if d.busy || next == d.lang {
			return
		}
		d.clearMasterInputs()
		d.encrypt.clearPassphrases()
		d.decrypt.clearPassphrases()
		d.lang = next
		fyne.CurrentApp().Preferences().SetString("language", next)
		d.build()
	}

	var durations []string
	minutes := []int{0, 1, 5, 15, 30, 60}
	for _, value := range minutes {
		if value == 0 {
			durations = append(durations, d.text("Off"))
		} else {
			durations = append(durations, d.format("%s min", strconv.Itoa(value)))
		}
	}
	timeout := widget.NewSelect(durations, nil)
	d.settingsTimeout = timeout
	timeout.SetSelected(durations[2])
	for i, duration := range minutes {
		if time.Duration(duration)*time.Minute == d.autoLock {
			timeout.SetSelected(durations[i])
		}
	}
	timeout.OnChanged = func(value string) {
		for i, label := range durations {
			if label == value {
				d.autoLock = time.Duration(minutes[i]) * time.Minute
				fyne.CurrentApp().Preferences().SetInt("autoLockMinutes", minutes[i])
				d.touch()
				return
			}
		}
	}
	d.settingsBackup = widget.NewButtonWithIcon(d.text("Export encrypted backup"), theme.DocumentSaveIcon(), d.backup)
	d.settingsRestore = widget.NewButtonWithIcon(d.text("Restore encrypted backup"), theme.FolderOpenIcon(), d.restore)
	return d.pageLayout(d.text("Settings"), d.text("Change the interface language, vault timeout, or backup."),
		container.NewGridWithColumns(2,
			panel(d.text("Preferences"), widget.NewLabel(d.text("Language")), language,
				widget.NewLabel(d.text("Auto-lock")), timeout,
				subtle(d.text("Locks after inactivity in KeyBox."))),
			panel(d.text("Vault backup"), d.settingsBackup, d.settingsRestore,
				subtle(d.text("A backup is protected by the master password used when it was created.")))))
}

func (d *Desktop) backup() {
	if !d.unlocked || d.busy {
		return
	}
	store := d.store
	d.pickSave(fileChoice{title: "Export encrypted backup", suggestion: "keybox-backup.age"}, func(to target, ok bool) {
		if !ok || !d.unlocked {
			return
		}
		run(d, "Encrypting vault backup", func() (struct{}, error) {
			return struct{}{}, to.save(store.Backup)
		}, func(_ struct{}, err error) {
			if err != nil {
				d.problem(err)
				return
			}
			d.setStatus("Encrypted backup saved")
		})
	})
}

func (d *Desktop) restore() {
	if d.store == nil || d.busy {
		return
	}
	if d.vault.Legacy {
		d.problem(keyring.ErrMigrationRequired)
		return
	}
	d.pickOpen(fileChoice{title: "Restore encrypted backup", filter: "age files | *.age"}, func(path string) {
		prompt := func(ok bool) {
			if ok {
				d.restorePassword(path, d.vault.Encrypted)
			}
		}
		if d.vault.Encrypted {
			message := "Restoring replaces the current key list. Back up current keys first if you need them."
			if !d.unlocked {
				message = "Restoring replaces the locked vault and uses the backup password as its master password."
			}
			d.ask("Replace this vault?", message, "Continue", prompt)
		} else {
			prompt(true)
		}
	})
}

func (d *Desktop) restorePassword(path string, replace bool) {
	entry := widget.NewPasswordEntry()
	entry.SetPlaceHolder(d.text("Enter backup password"))
	entry.OnChanged = func(string) { d.touch() }
	prompt := dialog.NewForm(d.text("Backup password"), d.text("Restore"), d.text("Cancel"),
		[]*widget.FormItem{widget.NewFormItem(d.text("Backup password"), entry)},
		func(ok bool) {
			d.modal = nil
			if !ok {
				clearPassword(entry)
				return
			}
			password := []byte(entry.Text)
			clearPassword(entry)
			store := d.store
			run(d, "Verifying and restoring backup", func() (struct{}, error) {
				defer clear(password)
				file, err := openInputFile(path)
				if err != nil {
					return struct{}{}, errors.New("could not open the selected backup")
				}
				defer file.Close()
				return struct{}{}, store.Restore(io.Reader(file), password, replace)
			}, func(_ struct{}, err error) {
				if err != nil {
					d.problem(err)
					return
				}
				d.beginSession(2)
				d.setStatus("Backup restored")
			})
		}, d.window)
	prompt.Resize(fyne.NewSize(460, 165))
	d.modal = prompt
	prompt.Show()
}

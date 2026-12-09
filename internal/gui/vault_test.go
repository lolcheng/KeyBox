package gui

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"keybox/core"
	"keybox/internal/keyring"
)

func TestLockHidesSensitiveViewsAndClearsOwnedClipboard(t *testing.T) {
	desktop, callbacks := testDesktop(t)
	key := generate(t, desktop.store, "Sensitive contact")
	desktop.refreshKeys(key)
	if desktop.keys.selected.Public != key {
		t.Fatal("key was not visible before Lock")
	}

	test.Tap(desktop.nav[1])
	desktop.decrypt.showResult("verified test plaintext")
	test.Tap(desktop.decrypt.copy)
	desktop.decrypt.password.SetText("secondary passphrase")
	desktop.decrypt.password.Password = false
	menu := widget.NewPopUpMenu(fyne.NewMenu("", fyne.NewMenuItem("Sensitive contact", nil)), desktop.window.Canvas())
	menu.Show()
	test.Tap(desktop.lockButton)
	if desktop.unlocked || desktop.keys.selected.Public != "" || desktop.keys.name.Text != "" ||
		desktop.decrypt.result != "" || desktop.decrypt.output.Text != "" || !desktop.decrypt.copy.Disabled() ||
		desktop.decrypt.password.Text != "" || len(desktop.encrypt.keyChoice.Options) != 0 ||
		desktop.content.Objects[0] != desktop.lockedView || desktop.window.Canvas().Overlays().Top() != nil ||
		!desktop.decrypt.password.Password {
		t.Fatal("locking left sensitive UI state accessible")
	}
	if fyne.CurrentApp().Clipboard().Content() != "" {
		t.Fatal("locking did not clear the app's copied plaintext")
	}
	if err := desktop.store.Export(io.Discard, key, true); !errors.Is(err, keyring.ErrLocked) {
		t.Fatal("private data remained available through the store")
	}

	desktop.password.SetText("wrong fixture password")
	test.Tap(desktop.vaultAction)
	finish(t, callbacks)
	if desktop.unlocked || len(desktop.keys.entries) != 0 {
		t.Fatal("a bad password exposed the vault")
	}
	desktop.password.SetText("desktop test password")
	test.Tap(desktop.vaultAction)
	finish(t, callbacks)
	if !desktop.unlocked || desktop.keys.selected.Public != key {
		t.Fatal("unlock did not restore keys")
	}
}

func TestLockCancelsNativeSelectionAndReleasesVault(t *testing.T) {
	d, callbacks := testDesktop(t)
	ready := make(chan struct{})
	canceled := make(chan struct{})
	targetPath := filepath.Join(t.TempDir(), "unexpected.age")
	d.pick = func(choice fileChoice) (string, error) {
		close(ready)
		<-choice.ctx.Done()
		close(canceled)
		// Even if the picker had just produced a path, do not use it.
		return targetPath, nil
	}
	p := d.encrypt
	p.mode.SetSelected(choicePassphrase)
	p.destination.SetSelected(choiceSave)
	p.input.SetText("synthetic sensitive document")
	p.password.SetText("message passphrase")
	p.verify.SetText("message passphrase")
	test.Tap(p.submit)
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("picker did not start")
	}
	test.Tap(d.lockButton)
	if d.cancelSelection != nil || p.input.Text != "" || p.password.Text != "" ||
		!errors.Is(d.store.Backup(io.Discard), keyring.ErrLocked) {
		t.Fatal("locking during the chooser retained credentials or a session")
	}
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("open chooser did not receive cancellation")
	}
	finish(t, callbacks)
	if _, err := os.Stat(targetPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("canceled chooser produced an output")
	}
}

func TestWindowCloseLocksVaultAndCancelsActivePicker(t *testing.T) {
	d, _ := testDesktop(t)
	d.show(1)
	d.decrypt.showResult("window close test plaintext")
	test.Tap(d.decrypt.copy)
	choice := d.startPicker(fileChoice{title: "Choose a file to encrypt"})

	d.window.Close()
	if d.unlocked || d.decrypt.result != "" || fyne.CurrentApp().Clipboard().Content() != "" {
		t.Fatal("closing the window left unlocked vault or plaintext state")
	}
	if choice.ctx.Err() == nil || !errors.Is(d.store.Backup(io.Discard), keyring.ErrLocked) {
		t.Fatal("closing the window retained a file picker or a vault session")
	}
}

func TestIdleActivityAndExpiredWorkerCompletion(t *testing.T) {
	d, callbacks := testDesktop(t)
	d.autoLock = time.Hour
	start := d.timerEpoch
	d.window.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyDown})
	if d.timerEpoch <= start {
		t.Fatal("keyboard activity did not reset the idle timer")
	}
	start = d.timerEpoch
	d.encrypt.input.OnCursorChanged()
	d.encrypt.keyScroll.OnScrolled(fyne.NewPos(0, 1))
	if d.timerEpoch <= start+1 {
		t.Fatal("cursor and scroll activity did not reset the idle timer")
	}

	d.messageJob = true
	run(d, "Decrypting and verifying", func() (string, error) {
		return "would be plaintext", nil
	}, func(result string, err error) {
		if result != "" || !errors.Is(err, keyring.ErrLocked) {
			t.Error("expired completion was delivered")
		}
	})
	// Model the completion entering the event loop ahead of its timer.
	d.idleDeadline = time.Now().Add(-time.Second)
	finish(t, callbacks)
	if d.unlocked || !errors.Is(d.store.Backup(io.Discard), keyring.ErrLocked) {
		t.Fatal("expired completion left the vault unlocked")
	}
}

func TestArchivedRecipientsAndHistoricalDecryptionAfterDelete(t *testing.T) {
	d, callbacks := testDesktop(t)
	old := generate(t, d.store, "Rotating contact")
	recipient, err := core.ParseRecipient(old)
	if err != nil {
		t.Fatal(err)
	}
	var historical bytes.Buffer
	if err := core.EncryptToRecipients(&historical, strings.NewReader("historical fixture"), true, recipient); err != nil {
		t.Fatal(err)
	}
	external, err := d.store.Identities([]string{old})
	if err != nil {
		t.Fatal(err)
	}
	next, err := d.store.Rotate(old)
	if err != nil {
		t.Fatal(err)
	}
	keys := d.store.List()
	d.refreshKeys(old)
	oldLabel, nextLabel := keyLabel(keys[0]), keyLabel(keys[1])
	if len(d.encrypt.keyChoice.Options) != 1 || d.encrypt.keyLookup[oldLabel] != "" ||
		d.encrypt.recoveryLookup[oldLabel] != "" || d.encrypt.recoveryLookup[nextLabel] != next {
		t.Fatal("archived key is still offered for encryption")
	}
	test.Tap(d.nav[1])
	d.decrypt.input.SetText(historical.String())
	d.decrypt.keyChoice.SetSelected([]string{oldLabel})
	test.Tap(d.decrypt.submit)
	finish(t, callbacks)
	if d.decrypt.result != "historical fixture" {
		t.Fatal("archived key failed to decrypt historical ciphertext")
	}
	test.Tap(d.nav[2])
	d.ask = func(_ string, message, _ string, answer func(bool)) {
		if !strings.Contains(message, "historical") || !strings.Contains(message, "backup") {
			t.Error("deletion omitted the historical-decryption warning")
		}
		answer(true)
	}
	test.Tap(d.keys.remove)
	finish(t, callbacks)
	test.Tap(d.nav[1])
	d.decrypt.input.SetText(historical.String())
	d.decrypt.keyChoice.SetSelected([]string{nextLabel})
	test.Tap(d.decrypt.submit)
	finish(t, callbacks)
	if d.decrypt.result != "" || !d.decrypt.copy.Disabled() {
		t.Fatal("replacement key decrypted ciphertext addressed to the deleted key")
	}
	var stillReadable bytes.Buffer
	if err := core.DecryptWithIdentities(&stillReadable, bytes.NewReader(historical.Bytes()), external...); err != nil ||
		stillReadable.String() != "historical fixture" {
		t.Fatalf("local deletion affected an independent copy: %v", err)
	}
}

func TestIdleLockDuringWorkSuppressesResult(t *testing.T) {
	desktop, callbacks := testDesktop(t)
	desktop.autoLock = 40 * time.Millisecond
	release := make(chan struct{})
	run(desktop, "Decrypting and verifying", func() (string, error) {
		<-release
		return "late plaintext", nil
	}, func(value string, err error) {
		if value != "" || !errors.Is(err, keyring.ErrLocked) {
			t.Error("lock failed to suppress completed operation")
		}
	})
	finish(t, callbacks)
	if desktop.unlocked || !desktop.lockPending || desktop.content.Objects[0] != desktop.lockedView {
		t.Fatal("idle timer did not immediately hide the active vault")
	}
	close(release)
	finish(t, callbacks)
	if desktop.lockPending || !errors.Is(desktop.store.Backup(io.Discard), keyring.ErrLocked) {
		t.Fatal("idle lock did not finish after the worker completed")
	}
}

func TestPrivateExportDeclineAndChineseSettings(t *testing.T) {
	desktop, _ := testDesktop(t)
	public := generate(t, desktop.store, "Recovery")
	desktop.refreshKeys(public)
	desktop.ask = func(title, description, _ string, answer func(bool)) {
		if !strings.Contains(title, "plaintext") || !strings.Contains(description, "unencrypted") {
			t.Fatal("private export warning was incomplete")
		}
		answer(false)
	}
	desktop.pick = func(fileChoice) (string, error) {
		t.Error("a declined plaintext export reached the file picker")
		return "", nil
	}
	test.Tap(desktop.keys.exportPrivate)
	if desktop.busy {
		t.Fatal("declining plaintext export launched a worker")
	}
	test.Tap(desktop.nav[3])
	desktop.settingsLanguage.SetSelected("简体中文")
	desktop.settingsTimeout.SetSelected("15 分钟")
	if desktop.nav[0].Text != "加密" || desktop.nav[3].Text != "设置" ||
		desktop.encrypt.mode.Selected != "公钥" || desktop.lockButton.Text != "锁定密钥库" {
		t.Fatal("Chinese did not apply across pages")
	}
	prefs := fyne.CurrentApp().Preferences()
	if prefs.String("language") != "zh" || prefs.Int("autoLockMinutes") != 15 {
		t.Fatal("settings were not persisted")
	}
	desktop.settingsLanguage.SetSelected("English")
	if desktop.nav[0].Text != "Encrypt" || desktop.settingsTimeout.Selected != "15 min" {
		t.Fatal("English did not restore the English labels")
	}
}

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

	"keybox/core"
	"keybox/internal/keyring"
	"keybox/internal/platform"
	"keybox/internal/safefile"
)

func testDesktop(t *testing.T) (*Desktop, <-chan func()) {
	t.Helper()
	application := test.NewApp()
	application.Settings().SetTheme(DesktopTheme{})
	window := application.NewWindow("test")
	store, err := keyring.Open(filepath.Join(t.TempDir(), "vault"))
	if err != nil {
		t.Fatal(err)
	}
	desktop := New(window)
	desktop.store = store
	if err := store.Initialize([]byte("desktop test password")); err != nil {
		t.Fatal(err)
	}
	callbacks := make(chan func(), 1)
	desktop.post = func(fn func()) { callbacks <- fn }
	desktop.beginSession(0)
	t.Cleanup(func() {
		desktop.Close()
		for _, open := range application.Driver().AllWindows() {
			if open == window {
				window.Close()
				break
			}
		}
		application.Quit()
	})
	return desktop, callbacks
}

func finish(t *testing.T, callbacks <-chan func()) {
	t.Helper()
	select {
	case callback := <-callbacks:
		callback()
	case <-time.After(15 * time.Second):
		t.Fatal("GUI operation did not complete")
	}
}

func generate(t *testing.T, store *keyring.Store, name string) string {
	t.Helper()
	public, err := store.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(public, name, ""); err != nil {
		t.Fatal(err)
	}
	return public
}

func TestDesktopMultiRecipientAndVerifiedClipboard(t *testing.T) {
	desktop, callbacks := testDesktop(t)
	alice := generate(t, desktop.store, "Alice")
	bob := generate(t, desktop.store, "Bob")
	owner := generate(t, desktop.store, "My recovery key")
	keys := desktop.store.List()
	desktop.refreshKeys("")
	encrypt := desktop.encrypt
	encrypt.input.SetText("KeyBox GUI 秘密消息")
	encrypt.keyChoice.SetSelected([]string{keyLabel(keys[0]), keyLabel(keys[1])})
	encrypt.recovery.SetSelected(keyLabel(keys[2]))
	test.Tap(encrypt.submit)
	if !desktop.busy || !encrypt.copy.Disabled() || !encrypt.submit.Disabled() {
		t.Fatal("actions should be disabled while encryption runs")
	}
	finish(t, callbacks)
	if !strings.HasPrefix(encrypt.result, "-----BEGIN AGE ENCRYPTED FILE-----") {
		t.Fatal("expected Armor output")
	}
	info, err := core.Inspect(strings.NewReader(encrypt.result))
	if err != nil || info.X25519Recipients != 3 {
		t.Fatalf("unexpected recipient header: %+v %v", info, err)
	}
	test.Tap(encrypt.copy)
	armor := fyne.CurrentApp().Clipboard().Content()
	for _, public := range []string{alice, bob, owner} {
		keys, err := desktop.store.Identities([]string{public})
		if err != nil {
			t.Fatal(err)
		}
		var decoded bytes.Buffer
		if err := core.DecryptWithIdentities(&decoded, strings.NewReader(armor), keys...); err != nil ||
			decoded.String() != encrypt.input.Text {
			t.Fatalf("recipient could not decrypt: %v", err)
		}
	}

	test.Tap(desktop.nav[1])
	decrypt := desktop.decrypt
	decrypt.input.SetText(armor)
	decrypt.keyChoice.SetSelected(decrypt.keyChoice.Options)
	test.Tap(decrypt.submit)
	if !decrypt.copy.Disabled() {
		t.Fatal("copy was enabled before verification")
	}
	finish(t, callbacks)
	test.Tap(decrypt.copy)
	if fyne.CurrentApp().Clipboard().Content() != encrypt.input.Text {
		t.Fatal("clipboard does not contain the verified result")
	}
	test.Tap(desktop.nav[2])
	if decrypt.result != "" || decrypt.output.Text != "" || !decrypt.copy.Disabled() {
		t.Fatal("plaintext remained visible after leaving the Decrypt page")
	}
}

func TestDesktopPassphraseAndRejection(t *testing.T) {
	desktop, callbacks := testDesktop(t)
	encrypt := desktop.encrypt
	encrypt.input.SetText("passphrase text")
	encrypt.mode.SetSelected(choicePassphrase)
	if !encrypt.password.Password || !encrypt.verify.Password || !desktop.decrypt.password.Password {
		t.Fatal("passphrase inputs should begin masked")
	}
	encrypt.password.SetText("fixture-only passphrase")
	encrypt.verify.SetText("fixture-only passphrase")
	test.Tap(encrypt.submit)
	if encrypt.password.Text != "" || encrypt.verify.Text != "" {
		t.Fatal("passphrase fields still contain input after submission")
	}
	finish(t, callbacks)
	test.Tap(desktop.nav[1])
	decrypt := desktop.decrypt
	decrypt.mode.SetSelected(choicePassphrase)
	decrypt.input.SetText(encrypt.result)
	decrypt.password.SetText("a different passphrase")
	test.Tap(decrypt.submit)
	finish(t, callbacks)
	if decrypt.result != "" || !decrypt.copy.Disabled() || desktop.status.Text != "Action needs attention" {
		t.Fatal("failed decryption produced a result")
	}
	decrypt.password.SetText("fixture-only passphrase")
	test.Tap(decrypt.submit)
	finish(t, callbacks)
	if decrypt.result != "passphrase text" {
		t.Fatal("password decryption did not restore the text")
	}
}

func TestDesktopFilesAndOverwriteConfirmation(t *testing.T) {
	desktop, callbacks := testDesktop(t)
	generate(t, desktop.store, "File recipient")
	desktop.refreshKeys("")
	dir := t.TempDir()
	input, cipher, output := filepath.Join(dir, "input"), filepath.Join(dir, "input.age"), filepath.Join(dir, "output")
	original := []byte{0, 0xff, 0x80, 13}
	writeFixture(t, input, original)
	writeFixture(t, output, []byte("keep the old output"))
	desktop.pick = func(choice fileChoice) (string, error) {
		if choice.save {
			return cipher, nil
		}
		return input, nil
	}
	encrypt := desktop.encrypt
	encrypt.sourceType.SetSelected(choiceFile)
	encrypt.keyChoice.SetSelected(encrypt.keyChoice.Options)
	test.Tap(encrypt.filePick)
	finish(t, callbacks)
	test.Tap(encrypt.submit)
	finish(t, callbacks)
	finish(t, callbacks)
	if !bytes.HasPrefix(readFixture(t, cipher), []byte("age-encryption.org/v1\n")) {
		t.Fatal("expected a binary age file")
	}

	desktop.pick = func(choice fileChoice) (string, error) {
		if choice.save {
			return output, nil
		}
		return cipher, nil
	}
	desktop.confirm = func(name string, answer func(bool)) {
		if name != filepath.Base(output) || !desktop.busy {
			t.Fatal("overwrite confirmation did not identify the file")
		}
		answer(false)
	}
	test.Tap(desktop.nav[1])
	decrypt := desktop.decrypt
	decrypt.sourceType.SetSelected(choiceFile)
	decrypt.keyChoice.SetSelected(decrypt.keyChoice.Options)
	test.Tap(decrypt.filePick)
	finish(t, callbacks)
	test.Tap(decrypt.submit)
	finish(t, callbacks)
	if string(readFixture(t, output)) != "keep the old output" {
		t.Fatal("canceling overwrite modified the destination")
	}
	desktop.confirm = func(_ string, answer func(bool)) { answer(true) }
	test.Tap(decrypt.submit)
	finish(t, callbacks)
	finish(t, callbacks)
	if !bytes.Equal(readFixture(t, output), original) {
		t.Fatal("confirmed overwrite did not restore the original file")
	}
}

func TestDesktopKeyManager(t *testing.T) {
	desktop, callbacks := testDesktop(t)
	test.Tap(desktop.nav[2])
	page := desktop.keys
	test.Tap(page.generate)
	finish(t, callbacks)
	if !page.selected.HasPrivate || len(page.digest.Text) != 64 {
		t.Fatal("missing generated identity or fingerprint")
	}
	page.name.SetText("Recovery")
	page.notes.SetText("Offline copy")
	test.Tap(page.save)
	finish(t, callbacks)
	if page.selected.Name != "Recovery" || page.selected.Notes != "Offline copy" {
		t.Fatal("key details were not retained")
	}
	dest := filepath.Join(t.TempDir(), "backup.key")
	desktop.pick = func(fileChoice) (string, error) { return dest, nil }
	desktop.ask = func(title, message, _ string, answer func(bool)) {
		if !strings.Contains(title, "plaintext") || !strings.Contains(message, "unencrypted") {
			t.Fatal("private export omitted the plaintext warning")
		}
		answer(true)
	}
	test.Tap(page.exportPrivate)
	finish(t, callbacks)
	finish(t, callbacks)
	if _, err := platform.PrivateInfo(dest, false); err != nil {
		t.Fatal("private export lacks protection:", err)
	}
	if _, err := core.ReadIdentities(bytes.NewReader(readFixture(t, dest))); err != nil {
		t.Fatal(err)
	}
	newPublic := filepath.Join(t.TempDir(), "contact.pub")
	other, err := core.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, newPublic, []byte(other.Recipient().String()))
	desktop.pick = func(fileChoice) (string, error) { return newPublic, nil }
	test.Tap(page.importPublic)
	finish(t, callbacks)
	finish(t, callbacks)
	if page.selected.HasPrivate || !page.exportPrivate.Disabled() || len(page.entries) != 2 {
		t.Fatal("public-only entry was not distinguished from the private pair")
	}
}

func TestDecryptDoesNotReleaseTamperedContent(t *testing.T) {
	store, err := keyring.Open(filepath.Join(t.TempDir(), "vault"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Initialize([]byte("operation test password")); err != nil {
		t.Fatal(err)
	}
	public := generate(t, store, "Owner")
	auth := protection{keys: []string{public}}
	var encrypted bytes.Buffer
	recipient, err := core.ParseRecipient(public)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.EncryptToRecipients(&encrypted, strings.NewReader(strings.Repeat("text", 40_000)), false, recipient); err != nil {
		t.Fatal(err)
	}
	cipher := encrypted.Bytes()
	cipher[len(cipher)-1] ^= 1
	dir := t.TempDir()
	input, output := filepath.Join(dir, "corrupt.age"), filepath.Join(dir, "existing")
	writeFixture(t, input, cipher)
	writeFixture(t, output, []byte("safe"))

	request := decryption{source{path: input}, auth}
	result, err := request.run(target{}, store)
	if err == nil || result != "" {
		t.Fatal("tampered ciphertext exposed plaintext in the preview")
	}
	to, err := inspectTarget(output)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := request.run(to, store); !errors.Is(err, core.ErrInvalidCiphertext) ||
		string(readFixture(t, output)) != "safe" {
		t.Fatal("tampered ciphertext was accepted or replaced an existing file")
	}
}

func TestPreviewBoundsAndFilesystemRace(t *testing.T) {
	if result, err := (target{}).complete(8, false, func(dst io.Writer) error {
		_, err := io.WriteString(dst, "too many bytes")
		return err
	}); !errors.Is(err, errPreviewLimit) || result != "" {
		t.Fatal("preview overflow released data")
	}
	if _, err := (target{}).complete(8, true, func(dst io.Writer) error {
		_, err := dst.Write([]byte{0, 0xff})
		return err
	}); !errors.Is(err, errBinaryText) {
		t.Fatal("binary data was treated as previewable text")
	}
	path := filepath.Join(t.TempDir(), "target")
	writeFixture(t, path, []byte("first"))
	to, err := inspectTarget(path)
	if err != nil {
		t.Fatal(err)
	}
	err = to.save(func(dst io.Writer) error {
		writeFixture(t, path, []byte("modified since confirmation"))
		_, err := io.WriteString(dst, "new output")
		return err
	})
	if !errors.Is(err, safefile.ErrChanged) || string(readFixture(t, path)) != "modified since confirmation" {
		t.Fatal("destination changed after confirmation without protecting its new contents")
	}
}

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

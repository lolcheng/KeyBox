//go:build releasecheck

package gui

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"

	"keybox/internal/keyring"
)

// CheckNative runs against a real Fyne window. Platform chooser interaction
// is verified separately because the operating system owns those dialogs.
func (d *Desktop) CheckNative(root, output string) error {
	store, err := keyring.Open(filepath.Join(root, "vault"))
	if err != nil {
		return err
	}
	pass := []byte("keybox release test only")
	defer clear(pass)
	if err := store.Initialize(pass); err != nil {
		store.Close()
		return err
	}
	public, err := store.Generate()
	if err != nil {
		store.Close()
		return err
	}
	if err := store.Update(public, "Release test identity", "Disposable test data"); err != nil {
		store.Close()
		return err
	}
	var backup bytes.Buffer
	if err := store.Backup(&backup); err != nil {
		store.Close()
		return err
	}
	store.Lock()
	if err := store.Restore(&backup, pass, true); err != nil {
		store.Close()
		return err
	}
	fyne.DoAndWait(func() {
		d.store = store
		d.lang = "en"
		d.build()
		d.beginSession(0)
		d.encrypt.input.SetText("KeyBox native release test")
		d.encrypt.keyChoice.SetSelected(d.encrypt.keyChoice.Options)
		d.encrypt.submit.OnTapped()
	})
	if err := d.waitNativeIdle(); err != nil {
		return err
	}
	var armor string
	fyne.DoAndWait(func() {
		armor = d.encrypt.result
		d.show(1)
		d.decrypt.input.SetText(armor)
		d.decrypt.keyChoice.SetSelected(d.decrypt.keyChoice.Options)
		d.decrypt.submit.OnTapped()
	})
	if !strings.HasPrefix(armor, "-----BEGIN AGE ENCRYPTED FILE-----") {
		return fmt.Errorf("native encryption did not produce Armor")
	}
	if err := d.waitNativeIdle(); err != nil {
		return err
	}
	var copied string
	fyne.DoAndWait(func() {
		if d.decrypt.result == "KeyBox native release test" {
			d.decrypt.copy.OnTapped()
			copied = fyne.CurrentApp().Clipboard().Content()
		}
	})
	if copied != "KeyBox native release test" {
		return fmt.Errorf("native plaintext verification or clipboard failed")
	}
	if err := d.capture(filepath.Join(output, "verified-decrypt.png")); err != nil {
		return err
	}
	var translated bool
	fyne.DoAndWait(func() {
		d.show(3)
		d.settingsLanguage.SetSelected("简体中文")
		translated = d.nav[3].Text == "设置"
	})
	if !translated {
		return fmt.Errorf("native language change did not reach navigation")
	}
	if err := d.capture(filepath.Join(output, "settings-zh.png")); err != nil {
		return err
	}
	fyne.DoAndWait(func() {
		d.autoLock = 40 * time.Millisecond
		d.touch()
	})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var locked bool
		fyne.DoAndWait(func() {
			locked = !d.unlocked && d.decrypt.result == "" &&
				fyne.CurrentApp().Clipboard().Content() != copied
		})
		if locked {
			return d.capture(filepath.Join(output, "vault-locked.png"))
		}
		time.Sleep(25 * time.Millisecond)
	}
	return fmt.Errorf("native idle lock did not clear sensitive state")
}

func (d *Desktop) waitNativeIdle() error {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var busy bool
		fyne.DoAndWait(func() { busy = d.busy })
		if !busy {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return fmt.Errorf("native GUI operation did not finish")
}

func (d *Desktop) capture(path string) (err error) {
	// The native renderer completes a frame asynchronously. Use the X server
	// screenshot helper on headless X11, where GL front-buffer reads can be blank.
	time.Sleep(300 * time.Millisecond)
	if helper := os.Getenv("KEYBOX_NATIVE_CAPTURE"); helper != "" {
		return exec.Command("python3", helper, path).Run()
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	fyne.DoAndWait(func() {
		img := d.window.Canvas().Capture()
		if img == nil || img.Bounds().Empty() {
			err = fmt.Errorf("native window did not produce a screenshot")
			return
		}
		bounds := img.Bounds()
		first := img.At(bounds.Min.X, bounds.Min.Y)
		visible := false
		for y := bounds.Min.Y; y < bounds.Max.Y && !visible; y += 7 {
			for x := bounds.Min.X; x < bounds.Max.X; x += 7 {
				if img.At(x, y) != first {
					visible = true
					break
				}
			}
		}
		if !visible {
			err = fmt.Errorf("native window screenshot is blank")
			return
		}
		err = png.Encode(file, img)
	})
	return err
}

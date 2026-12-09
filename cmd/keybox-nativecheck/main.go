//go:build releasecheck

// This helper exercises the native desktop driver with a disposable vault.
// Release packages only include cmd/keybox and cmd/keybox-gui.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	"keybox/internal/gui"
)

func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: keybox-nativecheck SCREENSHOT_DIRECTORY")
	}
	output, err := filepath.Abs(os.Args[1])
	if err != nil {
		return err
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		return err
	}
	root, err := os.MkdirTemp("", "keybox-nativecheck-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)

	a := app.NewWithID("local.keybox.releasecheck")
	a.Settings().SetTheme(gui.DesktopTheme{})
	w := a.NewWindow("KeyBox release check")
	w.Resize(fyne.NewSize(1160, 820))
	d := gui.New(w)
	defer d.Close()
	result := make(chan error, 1)
	a.Lifecycle().SetOnStarted(func() {
		go func() {
			result <- d.CheckNative(root, output)
			fyne.Do(w.Close)
		}()
	})
	w.ShowAndRun()
	select {
	case err := <-result:
		return err
	default:
		return fmt.Errorf("native desktop exited before completing verification")
	}
}

func main() {
	timer := time.AfterFunc(90*time.Second, func() {
		fmt.Fprintln(os.Stderr, "native check timed out")
		os.Exit(2)
	})
	defer timer.Stop()
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Native desktop: vault restore, Armor unlock/decrypt, clipboard, locale and auto-lock verified.")
}

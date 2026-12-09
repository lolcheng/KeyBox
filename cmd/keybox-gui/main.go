package main

import (
	"fmt"
	"os"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/theme"

	"keybox/internal/gui"
	"keybox/internal/release"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println(release.Version())
		return
	}
	application := app.NewWithID("local.keybox.desktop")
	application.Settings().SetTheme(gui.DesktopTheme{})
	application.SetIcon(theme.ConfirmIcon())
	window := application.NewWindow("KeyBox")
	window.Resize(fyne.NewSize(1160, 820))
	window.CenterOnScreen()
	desktop := gui.New(window)
	defer desktop.Close()
	desktop.OpenVault()
	window.ShowAndRun()
}

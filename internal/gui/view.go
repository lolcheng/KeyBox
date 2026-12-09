package gui

import (
	"context"
	"errors"
	"image/color"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"keybox/internal/keyring"
	"keybox/internal/safefile"
)

var (
	background = color.NRGBA{R: 13, G: 22, B: 35, A: 255}
	sidebar    = color.NRGBA{R: 16, G: 27, B: 43, A: 255}
	surface    = color.NRGBA{R: 22, G: 36, B: 55, A: 255}
	stroke     = color.NRGBA{R: 46, G: 63, B: 84, A: 255}
	foreground = color.NRGBA{R: 233, G: 241, B: 251, A: 255}
	muted      = color.NRGBA{R: 162, G: 181, B: 203, A: 255}
	accent     = color.NRGBA{R: 113, G: 224, B: 192, A: 255}
)

type DesktopTheme struct{}

func (DesktopTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground, theme.ColorNameInputBackground:
		return background
	case theme.ColorNameForeground:
		return foreground
	case theme.ColorNameForegroundOnPrimary:
		return background
	case theme.ColorNameDisabled, theme.ColorNamePlaceHolder:
		return muted
	case theme.ColorNameInputBorder, theme.ColorNameSeparator:
		return stroke
	case theme.ColorNameButton, theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground:
		return surface
	case theme.ColorNamePrimary, theme.ColorNameFocus:
		return accent
	case theme.ColorNameSelection:
		return color.NRGBA{R: 56, G: 105, B: 111, A: 255}
	}
	return theme.DefaultTheme().Color(name, theme.VariantDark)
}

func (DesktopTheme) Font(style fyne.TextStyle) fyne.Resource { return theme.DefaultTheme().Font(style) }

func (DesktopTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return theme.DefaultTheme().Icon(name)
}

func (DesktopTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNamePadding:
		return 7
	case theme.SizeNameInputRadius:
		return 8
	}
	return theme.DefaultTheme().Size(name)
}

type Desktop struct {
	window                            fyne.Window
	store                             *keyring.Store
	encrypt                           *cryptoPage
	decrypt                           *cryptoPage
	keys                              *keysPage
	content                           *fyne.Container
	nav                               []*widget.Button
	pages                             []fyne.CanvasObject
	status                            *widget.Label
	activity                          *widget.Activity
	page                              int
	busy                              bool
	post                              func(func())
	pick                              func(fileChoice) (string, error)
	confirm                           func(string, func(bool))
	ask                               func(string, string, string, func(bool))
	modal                             dialog.Dialog
	vault                             keyring.State
	unlocked                          bool
	lockPending                       bool
	working                           bool
	messageJob                        bool
	cancelPicker                      context.CancelFunc
	cancelSelection                   func()
	lockedView                        fyne.CanvasObject
	password, confirmation            *widget.Entry
	vaultAction, lockButton           *widget.Button
	settingsBackup, settingsRestore   *widget.Button
	settingsLanguage, settingsTimeout *widget.Select
	timer                             *time.Timer
	timerEpoch                        uint64
	idleDeadline                      time.Time
	autoLock                          time.Duration
	lang                              string
	clipboardPlain                    string
}

func New(window fyne.Window) *Desktop {
	prefs := fyne.CurrentApp().Preferences()
	d := &Desktop{window: window, post: fyne.Do,
		lang:     prefs.StringWithFallback("language", "en"),
		autoLock: time.Duration(prefs.IntWithFallback("autoLockMinutes", 5)) * time.Minute}
	d.pick = d.chooseFile
	d.ask = d.askUser
	d.confirm = func(name string, answer func(bool)) {
		d.ask("Replace existing file?", d.format("Replace “%s” with this output?", name), "Replace file", answer)
	}
	d.build()
	window.Canvas().SetOnTypedKey(func(*fyne.KeyEvent) { d.touch() })
	window.Canvas().SetOnTypedRune(func(rune) { d.touch() })
	window.SetCloseIntercept(func() {
		if d.busy {
			dialog.ShowInformation(d.text("KeyBox is working"), d.text("Wait for the current operation or close the file chooser."), window)
			return
		}
		window.Close()
	})
	window.SetOnClosed(func() {
		d.lock()
		d.finishPicker()
		d.clearMasterInputs()
		d.dismissOverlays()
	})
	return d
}

func (d *Desktop) build() {
	d.status = subtle(d.text("Ready"))
	d.activity = widget.NewActivity()
	d.activity.Hide()
	d.encrypt = newCryptoPage(d, true)
	d.decrypt = newCryptoPage(d, false)
	d.keys = newKeysPage(d)
	d.lockedView = d.newVaultView()
	d.pages = []fyne.CanvasObject{d.encrypt.view, d.decrypt.view, d.keys.view, d.newSettingsView()}
	d.content = container.NewStack(d.pages[0])
	d.nav = nil
	for i, item := range []struct {
		name string
		icon fyne.Resource
	}{
		{"Encrypt", theme.DocumentCreateIcon()},
		{"Decrypt", theme.FolderOpenIcon()},
		{"Keys", theme.StorageIcon()},
		{"Settings", theme.SettingsIcon()},
	} {
		button := widget.NewButtonWithIcon(d.text(item.name), item.icon, func() { d.show(i) })
		button.Alignment = widget.ButtonAlignLeading
		d.nav = append(d.nav, button)
	}
	d.lockButton = widget.NewButtonWithIcon("", theme.VisibilityOffIcon(), func() {
		if d.unlocked {
			d.lock()
		} else {
			d.show(0)
		}
	})
	brand := container.NewVBox(
		title("KeyBox", 26, foreground),
		title(d.text("Local encryption"), 13, muted),
	)
	links := container.NewVBox(brand, gap(184, 20), d.nav[0], d.nav[1], d.nav[2], d.nav[3])
	side := container.NewStack(canvas.NewRectangle(sidebar),
		inset(23, 20, 17, 17, container.NewBorder(links, d.lockButton, nil, nil)))
	statusBar := inset(6, 6, 16, 16, container.NewHBox(d.activity, d.status))
	d.window.SetContent(container.NewBorder(nil, statusBar, side, nil, d.content))
	d.show(d.page)
	d.refreshKeys("")
}

func (d *Desktop) OpenVault() {
	type opened struct {
		store *keyring.Store
		state keyring.State
	}
	run(d, "Opening local key vault", func() (opened, error) {
		store, err := keyring.OpenUserStore()
		if err != nil {
			return opened{}, err
		}
		state, err := store.State()
		if err != nil {
			store.Close()
			return opened{}, err
		}
		return opened{store, state}, nil
	}, func(result opened, err error) {
		if err != nil {
			d.problem(err)
			return
		}
		d.store, d.vault = result.store, result.state
		d.updateVaultView()
		d.setStatus("Ready")
	})
}

func (d *Desktop) Close() {
	d.stopIdleTimer()
	d.finishPicker()
	if d.store != nil {
		_ = d.store.Close()
	}
}

func (d *Desktop) show(index int) {
	if d.busy {
		return
	}
	if index != d.page {
		d.clearMasterInputs()
		d.encrypt.clearPassphrases()
		d.decrypt.clearPassphrases()
		d.decrypt.clearResult()
	}
	d.renderPage(index)
	d.setStatus("Ready")
	d.touch()
}

func (d *Desktop) renderPage(index int) {
	d.page = index
	view := d.pages[index]
	if !d.unlocked && index != 3 {
		view = d.lockedView
	}
	d.content.Objects = []fyne.CanvasObject{view}
	d.content.Refresh()
	for i, button := range d.nav {
		button.Importance = widget.LowImportance
		if i == index && (d.unlocked || index == 3) {
			button.Importance = widget.HighImportance
		}
		button.Refresh()
	}
}

func (d *Desktop) refreshKeys(selected string) {
	var keys []keyring.Key
	if d.unlocked && d.store != nil {
		keys = d.store.List()
	}
	d.encrypt.setKeys(keys)
	d.decrypt.setKeys(keys)
	d.encrypt.refreshActions()
	d.decrypt.refreshActions()
	d.keys.setKeys(keys, selected)
	d.keys.refreshActions()
	d.refreshVaultActions()
}

func (d *Desktop) setBusy(busy bool, status string) {
	d.busy = busy
	d.setStatus(status)
	if busy {
		d.activity.Show()
		d.activity.Start()
	} else {
		d.activity.Stop()
		d.activity.Hide()
	}
	d.encrypt.refreshActions()
	d.decrypt.refreshActions()
	d.keys.refreshActions()
	d.refreshVaultActions()
}

func run[T any](d *Desktop, state string, work func() (T, error), complete func(T, error)) {
	d.touch()
	d.working = true
	d.setBusy(true, state)
	go func() {
		value, err := work()
		d.post(func() {
			// A worker can reach the event loop before an already-due timer.
			if d.unlocked && !d.idleDeadline.IsZero() && !time.Now().Before(d.idleDeadline) {
				d.lock()
			}
			d.working = false
			d.messageJob = false
			d.setBusy(false, "Ready")
			if d.lockPending {
				d.lockPending = false
				d.store.Lock()
				var empty T
				complete(empty, keyring.ErrLocked)
				d.setStatus("Vault locked")
				return
			}
			complete(value, err)
			d.touch()
		})
	}()
}

func (d *Desktop) pickOpen(choice fileChoice, selected func(string)) {
	choice = d.startPicker(choice)
	run(d, "Waiting for a file selection", func() (string, error) { return d.pick(choice) },
		func(path string, err error) {
			d.finishPicker()
			if err != nil {
				d.problem(err)
			} else if path != "" {
				selected(path)
			}
		})
}

func (d *Desktop) pickSave(choice fileChoice, selected func(target, bool)) {
	choice = d.startPicker(choice)
	choice.save = true
	store := d.store
	run(d, "Waiting for a save location", func() (target, error) {
		path, err := d.pick(choice)
		if err != nil || path == "" {
			return target{}, err
		}
		if store != nil && store.ContainsPath(path) {
			return target{}, errors.New("choose a location outside the vault folder")
		}
		return inspectTarget(path)
	}, func(to target, err error) {
		d.finishPicker()
		switch {
		case err != nil:
			d.problem(err)
			selected(target{}, false)
		case to.path == "":
			selected(target{}, false)
		case to.previous != nil:
			d.setBusy(true, "Waiting for overwrite confirmation")
			d.confirm(filepath.Base(to.path), func(replace bool) {
				d.setBusy(false, "Ready")
				selected(to, replace)
			})
		default:
			selected(to, true)
		}
	})
}

func (d *Desktop) startPicker(choice fileChoice) fileChoice {
	choice.title = d.text(choice.title)
	choice.ctx, d.cancelPicker = context.WithCancel(context.Background())
	return choice
}

func (d *Desktop) finishPicker() {
	if d.cancelPicker != nil {
		d.cancelPicker()
		d.cancelPicker = nil
	}
}

func (d *Desktop) problem(err error) {
	if errors.Is(err, keyring.ErrLocked) && !d.unlocked {
		return
	}
	if d.unlocked && (errors.Is(err, keyring.ErrVaultCommit) || errors.Is(err, keyring.ErrVaultChanged)) {
		d.lock()
	}
	if errors.Is(err, safefile.ErrExists) || errors.Is(err, safefile.ErrChanged) {
		err = errors.New("the destination changed. Choose the file again and confirm any replacement")
	}
	d.setStatus("Action needs attention")
	d.info("Action needs attention", d.text(err.Error()))
}

func (d *Desktop) setStatus(text string) { d.status.SetText(d.text(text)) }

func setEnabled(button *widget.Button, enabled bool) {
	if enabled {
		button.Enable()
	} else {
		button.Disable()
	}
}

func inset(top, bottom, left, right float32, obj fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedLayout(top, bottom, left, right), obj)
}

func gap(width, height float32) fyne.CanvasObject {
	spacer := canvas.NewRectangle(color.Transparent)
	spacer.SetMinSize(fyne.NewSize(width, height))
	return spacer
}

func title(text string, size float32, tone color.Color) *canvas.Text {
	label := canvas.NewText(text, tone)
	label.TextStyle.Bold = true
	label.TextSize = size
	return label
}

func subtle(text string) *widget.Label {
	label := widget.NewLabel(text)
	label.Importance = widget.LowImportance
	label.Wrapping = fyne.TextWrapWord
	return label
}

func panel(heading string, body ...fyne.CanvasObject) fyne.CanvasObject {
	frame := canvas.NewRectangle(surface)
	frame.CornerRadius = 12
	frame.StrokeColor = stroke
	frame.StrokeWidth = 1
	items := append([]fyne.CanvasObject{title(heading, 17, foreground), gap(0, 1)}, body...)
	return container.NewStack(frame, inset(16, 16, 17, 17, container.NewVBox(items...)))
}

func (d *Desktop) pageLayout(heading, explanation string, contents ...fyne.CanvasObject) fyne.CanvasObject {
	header := container.NewVBox(title(heading, 33, foreground), subtle(explanation), gap(0, 4))
	items := append([]fyne.CanvasObject{header}, contents...)
	scroll := container.NewVScroll(inset(23, 23, 25, 25, container.NewVBox(items...)))
	scroll.OnScrolled = func(fyne.Position) { d.touch() }
	return scroll
}

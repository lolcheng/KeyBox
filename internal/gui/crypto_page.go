package gui

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"filippo.io/age/armor"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"keybox/core"
	"keybox/internal/keyring"
)

const (
	choiceFile       = "File"
	choicePassphrase = "Passphrase"
	choicePreview    = "Preview"
	choiceSave       = "Save file"
	choiceArmor      = "ASCII Armor"
	choiceBinary     = "Binary age"
	noRecovery       = "None"
)

type cryptoPage struct {
	desktop *Desktop
	encrypt bool
	view    fyne.CanvasObject

	sourceType, mode, destination, format *widget.RadioGroup
	input, password, verify, output       *widget.Entry
	fileName, outputNote                  *widget.Label
	filePick, submit, copy, save, discard *widget.Button
	keyChoice                             *widget.CheckGroup
	keyLookup                             map[string]string
	recovery                              *widget.Select
	recoveryLookup                        map[string]string
	emptyKeys                             *widget.Label
	keyScroll                             *container.Scroll
	path, result                          string
}

func newCryptoPage(d *Desktop, encrypt bool) *cryptoPage {
	p := &cryptoPage{desktop: d, encrypt: encrypt}
	verb, inputText, heading, resultCopy := "Decrypt", "Paste Armor", "Identity", "Copy plaintext"
	explanation := "Open an age file or paste Armor. Plaintext is released after verification."
	noKeys := "Import private keys from the Keys page."
	previewHint := "Verified text appears here."
	mode := "Private keys"
	if encrypt {
		verb, inputText, heading, resultCopy = "Encrypt", "Text", "Protection", "Copy Armor"
		explanation = "Encrypt a message or file for selected recipients or with a passphrase."
		noKeys = "Add public keys from the Keys page."
		previewHint = "Encrypted Armor appears here."
		mode = "Public keys"
	}

	p.input = widget.NewMultiLineEntry()
	p.input.Wrapping = fyne.TextWrapWord
	p.input.SetMinRowsVisible(6)
	p.input.SetPlaceHolder(d.text("Enter or paste the text to encrypt."))
	p.input.OnChanged = func(string) { d.touch() }
	p.input.OnCursorChanged = d.touch
	if !encrypt {
		p.input.SetPlaceHolder(d.text("Paste the complete ASCII Armor block."))
		p.input.OnChanged = func(string) {
			d.touch()
			if p.result != "" || p.outputNote.Visible() {
				p.clearResult()
			}
		}
	}
	p.fileName = subtle(d.text("No file selected"))
	p.filePick = widget.NewButtonWithIcon(d.text("Choose file"), theme.FolderOpenIcon(), p.pickInput)
	fileInput := container.NewVBox(p.filePick, p.fileName)
	fileInput.Hide()
	p.sourceType = choices(d, []string{inputText, choiceFile}, inputText)
	p.sourceType.OnChanged = func(value string) {
		d.touch()
		p.clearResult()
		if value == d.text(choiceFile) {
			p.input.Hide()
			fileInput.Show()
			if p.encrypt {
				p.format.SetSelected(d.text(choiceBinary))
			}
			p.destination.SetSelected(d.text(choiceSave))
		} else {
			fileInput.Hide()
			p.input.Show()
			if p.encrypt {
				p.format.SetSelected(d.text(choiceArmor))
			}
			p.destination.SetSelected(d.text(choicePreview))
		}
	}
	sourcePanel := panel(d.text("Source"), p.sourceType, container.NewStack(p.input, fileInput))

	p.password = widget.NewPasswordEntry()
	p.password.SetPlaceHolder(d.text("Enter passphrase"))
	p.verify = widget.NewPasswordEntry()
	p.verify.SetPlaceHolder(d.text("Confirm passphrase"))
	p.password.OnChanged = func(string) { d.touch() }
	p.verify.OnChanged = func(string) { d.touch() }
	p.password.OnCursorChanged = d.touch
	p.verify.OnCursorChanged = d.touch
	passwords := container.NewVBox(p.password)
	if encrypt {
		passwords.Add(p.verify)
	}
	passwords.Hide()

	p.keyChoice = widget.NewCheckGroup(nil, func([]string) { d.touch() })
	p.keyScroll = container.NewVScroll(p.keyChoice)
	p.keyScroll.SetMinSize(fyne.NewSize(1, 105))
	p.keyScroll.OnScrolled = func(fyne.Position) { d.touch() }
	p.emptyKeys = subtle(d.text(noKeys))
	p.keyScroll.Hide()
	keys := container.NewVBox(container.NewStack(p.keyScroll, p.emptyKeys))
	if encrypt {
		p.recovery = widget.NewSelect([]string{d.text(noRecovery)}, func(string) { d.touch() })
		p.recovery.SetSelected(d.text(noRecovery))
		keys.Add(widget.NewLabel(d.text("Recovery public key (optional)")))
		keys.Add(p.recovery)
	}
	p.mode = choices(d, []string{mode, choicePassphrase}, mode)
	p.mode.OnChanged = func(value string) {
		d.touch()
		p.clearPassphrases()
		p.clearResult()
		if value == d.text(choicePassphrase) {
			keys.Hide()
			passwords.Show()
		} else {
			passwords.Hide()
			keys.Show()
		}
	}
	protectionPanel := panel(d.text(heading), p.mode, container.NewStack(passwords, keys))

	p.destination = choices(d, []string{choicePreview, choiceSave}, choicePreview)
	p.destination.OnChanged = func(string) { d.touch() }
	p.submit = widget.NewButton(d.text(verb), p.submitOperation)
	p.submit.Importance = widget.HighImportance
	controls := container.NewHBox(p.destination)
	if encrypt {
		p.format = choices(d, []string{choiceArmor, choiceBinary}, choiceArmor)
		p.format.OnChanged = func(value string) {
			d.touch()
			if value == d.text(choiceBinary) {
				p.destination.SetSelected(d.text(choiceSave))
				p.destination.Disable()
			} else {
				p.destination.Enable()
			}
		}
		controls = container.NewHBox(p.format, gap(21, 1), p.destination)
	}
	destinationPanel := panel(d.text("Output"), container.NewBorder(nil, nil, nil, container.NewCenter(p.submit), controls))

	p.output = widget.NewMultiLineEntry()
	p.output.Wrapping = fyne.TextWrapBreak
	p.output.SetMinRowsVisible(3)
	p.output.SetPlaceHolder(d.text(previewHint))
	p.output.Disable()
	p.outputNote = subtle("")
	p.outputNote.Hide()
	p.copy = widget.NewButtonWithIcon(d.text(resultCopy), theme.ContentCopyIcon(), func() {
		if p.result != "" && d.unlocked {
			d.touch()
			fyne.CurrentApp().Clipboard().SetContent(p.result)
			if !p.encrypt {
				d.clipboardPlain = p.result
			}
			d.setStatus("Copied to clipboard")
		}
	})
	p.discard = widget.NewButton(d.text("Clear"), p.clearResult)
	p.save = widget.NewButtonWithIcon(d.text("Save Armor"), theme.DocumentSaveIcon(), p.savePreview)
	actions := container.NewHBox(p.copy, p.discard)
	if encrypt {
		actions = container.NewHBox(p.copy, p.save, p.discard)
	}
	resultPanel := panel(d.text("Result"), p.output, p.outputNote, actions)
	p.view = d.pageLayout(d.text(verb), d.text(explanation), container.NewGridWithColumns(2, sourcePanel, protectionPanel),
		destinationPanel, resultPanel)
	p.refreshActions()
	return p
}

func choices(d *Desktop, options []string, selected string) *widget.RadioGroup {
	for i := range options {
		options[i] = d.text(options[i])
	}
	group := widget.NewRadioGroup(options, nil)
	group.Horizontal = true
	group.Required = true
	group.SetSelected(d.text(selected))
	return group
}

func (p *cryptoPage) setKeys(keys []keyring.Key) {
	var previous []string
	for _, label := range p.keyChoice.Selected {
		previous = append(previous, p.keyLookup[label])
	}
	p.keyLookup = make(map[string]string)
	labels := make(map[string]string)
	options, selected := []string{}, []string{}
	for _, key := range keys {
		if (p.encrypt && key.Archived) || (!p.encrypt && !key.HasPrivate) {
			continue
		}
		label := keyLabel(key)
		if _, duplicate := p.keyLookup[label]; duplicate {
			label = fmt.Sprintf("%s (%d)", label, len(options)+1)
		}
		options = append(options, label)
		p.keyLookup[label] = key.Public
		labels[key.Public] = label
		if slices.Contains(previous, key.Public) {
			selected = append(selected, label)
		}
	}
	p.keyChoice.Options = options
	p.keyChoice.SetSelected(selected)
	p.keyChoice.Refresh()
	if len(options) == 0 {
		p.keyScroll.Hide()
		p.emptyKeys.Show()
	} else {
		p.emptyKeys.Hide()
		p.keyScroll.Show()
	}
	if p.recovery != nil {
		previousRecovery := p.recoveryLookup[p.recovery.Selected]
		p.recoveryLookup = make(map[string]string)
		recoveryOptions := []string{p.desktop.text(noRecovery)}
		active := p.desktop.text(noRecovery)
		for _, key := range keys {
			label := labels[key.Public]
			if label == "" {
				continue
			}
			recoveryOptions = append(recoveryOptions, label)
			p.recoveryLookup[label] = key.Public
			if key.Public == previousRecovery {
				active = label
			}
		}
		p.recovery.SetOptions(recoveryOptions)
		p.recovery.SetSelected(active)
	}
}

func keyLabel(key keyring.Key) string {
	return fmt.Sprintf("%s · %s", shorten(key.Name, 24), key.Fingerprint[:8])
}

func shorten(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}

func (p *cryptoPage) pickInput() {
	choice := fileChoice{title: "Choose a file to encrypt"}
	if !p.encrypt {
		choice = fileChoice{title: "Open an age file", filter: "age files | *.age *.asc"}
	}
	p.desktop.pickOpen(choice, func(path string) {
		p.path = path
		p.fileName.SetText(shorten(filepath.Base(path), 46))
		p.clearResult()
	})
}

func (p *cryptoPage) getSource() (source, error) {
	if p.sourceType.Selected == p.desktop.text(choiceFile) {
		if p.path == "" {
			return source{}, errors.New("choose an input file")
		}
		return source{path: p.path}, nil
	}
	if p.encrypt {
		if len(p.input.Text) > textLimit {
			return source{}, errors.New("the editor accepts up to 4 MiB. Choose the input as a file")
		}
	} else if len(p.input.Text) > armorLimit || !strings.HasPrefix(strings.TrimSpace(p.input.Text), armor.Header) {
		return source{}, errors.New("paste an ASCII Armor block up to 8 MiB, or choose an age file")
	}
	return source{text: p.input.Text}, nil
}

func (p *cryptoPage) getProtection() (protection, error) {
	if p.mode.Selected == p.desktop.text(choicePassphrase) {
		if p.password.Text == "" {
			return protection{}, core.ErrEmptyPassphrase
		}
		if p.encrypt && p.password.Text != p.verify.Text {
			return protection{}, errors.New("the passphrases do not match")
		}
		pass := []byte(p.password.Text)
		p.clearPassphrases()
		return protection{passphrase: pass}, nil
	}
	var keys []string
	for _, label := range p.keyChoice.Selected {
		if public := p.keyLookup[label]; public != "" {
			keys = append(keys, public)
		}
	}
	if p.recovery != nil {
		own := p.recoveryLookup[p.recovery.Selected]
		if own != "" && !slices.Contains(keys, own) {
			keys = append(keys, own)
		}
	}
	if len(keys) == 0 {
		if p.encrypt {
			return protection{}, errors.New("select a recipient or a recovery key")
		}
		return protection{}, errors.New("select one or more private keys")
	}
	return protection{keys: keys}, nil
}

func (p *cryptoPage) submitOperation() {
	d := p.desktop
	if d.busy || !d.unlocked {
		return
	}
	p.clearResult()
	from, err := p.getSource()
	if err != nil {
		d.problem(err)
		return
	}
	auth, err := p.getProtection()
	if err != nil {
		d.problem(err)
		return
	}
	armored := p.encrypt && p.format.Selected == p.desktop.text(choiceArmor)
	discard := func() {
		clear(auth.passphrase)
		auth = protection{}
		from = source{}
	}
	start := func(to target, ok bool) {
		d.cancelSelection = nil
		if !ok || !d.unlocked {
			discard()
			return
		}
		state, complete := "Decrypting and verifying", "Integrity verified"
		if p.encrypt {
			state, complete = "Encrypting", "Encryption complete"
		}
		store := d.store
		input, credentials := from, auth
		from, auth = source{}, protection{}
		d.messageJob = true
		run(d, state, func() (string, error) {
			if p.encrypt {
				return (encryption{input, credentials, armored}).run(to)
			}
			return (decryption{input, credentials}).run(to, store)
		}, func(result string, err error) {
			if err != nil {
				d.problem(err)
				return
			}
			if to.path != "" {
				p.outputNote.SetText(d.format("Saved to %s", shorten(filepath.Base(to.path), 60)))
				p.outputNote.Show()
			} else {
				p.showResult(result)
			}
			d.setStatus(complete)
		})
	}
	if p.destination.Selected == p.desktop.text(choiceSave) {
		d.cancelSelection = discard
		choice := fileChoice{title: "Save verified plaintext", suggestion: "decrypted"}
		if p.encrypt {
			choice = fileChoice{title: "Save encrypted file", suggestion: "encrypted.age"}
		}
		d.pickSave(choice, start)
		return
	}
	start(target{}, true)
}

func (p *cryptoPage) showResult(result string) {
	p.result = result
	const renderedLimit = 12 << 10
	if len(result) <= renderedLimit {
		p.output.SetText(result)
	} else {
		limit := renderedLimit
		for !utf8.RuneStart(result[limit]) {
			limit--
		}
		p.output.SetText(result[:limit])
		p.outputNote.SetText(p.desktop.text("Showing the start of the result. Copy returns the complete text."))
		p.outputNote.Show()
	}
	if result == "" {
		p.outputNote.SetText(p.desktop.text("Verified empty plaintext"))
		p.outputNote.Show()
	}
	p.refreshActions()
}

func (p *cryptoPage) savePreview() {
	d := p.desktop
	result := p.result
	d.pickSave(fileChoice{title: "Save encrypted Armor", suggestion: "encrypted.age"}, func(to target, ok bool) {
		if !ok {
			return
		}
		run(d, "Saving Armor", func() (struct{}, error) {
			return struct{}{}, to.save(func(dst io.Writer) error {
				if _, err := io.WriteString(dst, result); err != nil {
					return core.ErrWriteOutput
				}
				return nil
			})
		}, func(_ struct{}, err error) {
			if err != nil {
				d.problem(err)
				return
			}
			d.setStatus("Armor saved")
		})
	})
}

func (p *cryptoPage) clearPassphrases() {
	clearPassword(p.password)
	clearPassword(p.verify)
}

func (p *cryptoPage) clearResult() {
	p.result = ""
	p.output.SetText("")
	p.outputNote.SetText("")
	p.outputNote.Hide()
	p.refreshActions()
}

func (p *cryptoPage) refreshActions() {
	enabled := !p.desktop.busy && p.desktop.unlocked
	setEnabled(p.submit, enabled)
	setEnabled(p.filePick, enabled)
	setEnabled(p.copy, enabled && p.result != "")
	setEnabled(p.save, enabled && p.result != "" && p.encrypt)
	setEnabled(p.discard, enabled && p.result != "")
}

func (p *cryptoPage) reset() {
	p.input.SetText("")
	p.path = ""
	p.fileName.SetText(p.desktop.text("No file selected"))
	p.clearPassphrases()
	p.clearResult()
}

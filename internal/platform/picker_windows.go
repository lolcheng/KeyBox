package platform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// Use the common Windows file dialog through the built-in Windows PowerShell
// and .NET Framework. The script is fixed and only returns a selected path.
const pickerScript = `$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName System.Windows.Forms
if ($env:KEYBOX_PICKER_SAVE -eq 'yes') {
  $picker = [System.Windows.Forms.SaveFileDialog]::new()
  $picker.OverwritePrompt = $false
  $picker.AddExtension = $false
  $picker.FileName = $env:KEYBOX_PICKER_FILENAME
} else {
  $picker = [System.Windows.Forms.OpenFileDialog]::new()
  $picker.CheckFileExists = $true
}
try {
  $picker.Title = $env:KEYBOX_PICKER_TITLE
  $picker.Filter = 'All files (*.*)|*.*'
  $picker.RestoreDirectory = $true
  $picker.CheckPathExists = $true
  if ($picker.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) {
    [Console]::Write($picker.FileName)
  }
} finally {
  $picker.Dispose()
}`

func ChooseFile(ctx context.Context, choice FileChoice) (string, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return "", ErrPickerUnavailable
	}
	mode := "no"
	if choice.Save {
		mode = "yes"
	}
	binary := filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, binary, "-NoProfile", "-NonInteractive", "-STA", "-Command", pickerScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(os.Environ(),
		"KEYBOX_PICKER_SAVE="+mode, "KEYBOX_PICKER_TITLE="+choice.Title,
		"KEYBOX_PICKER_FILENAME="+filepath.Base(choice.Suggestion),
	)
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return "", nil
	}
	if err != nil {
		return "", ErrPickerUnavailable
	}
	return strings.TrimPrefix(string(output), "\ufeff"), nil
}

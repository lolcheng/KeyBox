package platform

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
)

// Standard Additions displays the native file panels and returns a path
// without opening the selected file. User-controlled data only enters argv.
const pickerScript = `on run argv
	try
		set dialogTitle to item 1 of argv
		if item 2 of argv is "save" then
			set chosenPath to choose file name with prompt dialogTitle default name (item 3 of argv)
		else
			set chosenPath to choose file with prompt dialogTitle
		end if
		return POSIX path of chosenPath
	on error number -128
		return ""
	end try
end run`

func ChooseFile(ctx context.Context, choice FileChoice) (string, error) {
	mode := "open"
	if choice.Save {
		mode = "save"
	}
	output, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", pickerScript, "--",
		choice.Title, mode, filepath.Base(choice.Suggestion)).Output()
	if ctx.Err() != nil {
		return "", nil
	}
	if err != nil {
		return "", ErrPickerUnavailable
	}
	return strings.TrimSuffix(string(output), "\n"), nil
}

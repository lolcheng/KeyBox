package platform

import "errors"

var ErrPickerUnavailable = errors.New("the system file chooser is unavailable")

type FileChoice struct {
	Title, Suggestion, Filter string
	Save                      bool
}

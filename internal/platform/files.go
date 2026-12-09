// Package platform implements the operating-system boundaries of the desktop
// and CLI, without carrying any key or passphrase state.
package platform

import (
	"errors"
	"os"
)

var (
	ErrProtection = errors.New("the filesystem does not provide the required private file protection")
	ErrLockBusy   = errors.New("another process holds the vault lock")
)

func PrivateInfo(path string, directory bool) (os.FileInfo, error) {
	file, err := openProtected(path, directory)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.Stat()
}

func OpenPrivate(path string) (*os.File, error) { return openProtected(path, false) }

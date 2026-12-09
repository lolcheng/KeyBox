//go:build linux || darwin

package platform

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func ConfigDir() (string, error)                   { return os.UserConfigDir() }
func FileVersion(path string) (os.FileInfo, error) { return os.Lstat(path) }

func EnsurePrivateDir(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	_, err := PrivateInfo(path, true)
	return err
}

func ownedWithMode(info os.FileInfo, mode os.FileMode) bool {
	const special = os.ModeSetuid | os.ModeSetgid | os.ModeSticky
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid()) && info.Mode()&(os.ModePerm|special) == mode
}

func openProtected(path string, directory bool) (*os.File, error) {
	flags, mode := os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, os.FileMode(0o600)
	if directory {
		flags |= unix.O_DIRECTORY
		mode = 0o700
	}
	file, err := os.OpenFile(path, flags, 0)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) ||
		!ownedWithMode(info, mode) || !privateACL(file) {
		file.Close()
		return nil, ErrProtection
	}
	return file, nil
}

func CreatePrivateTemp(dir, prefix string) (*os.File, error) {
	file, err := os.CreateTemp(dir, prefix+"*")
	if err != nil {
		return nil, err
	}
	if err := file.Chmod(0o600); err != nil || !privateACL(file) {
		file.Close()
		os.Remove(file.Name())
		return nil, ErrProtection
	}
	return file, nil
}

func OpenLock(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !ownedWithMode(info, 0o600) || !privateACL(file) {
		file.Close()
		return nil, ErrProtection
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrLockBusy
		}
		return nil, err
	}
	return file, nil
}

func Publish(stage, path string, replace bool) error {
	if replace {
		return os.Rename(stage, path)
	}
	return os.Link(stage, path)
}

func SyncDirectory(path string) error {
	file, err := openProtected(path, true)
	if err != nil {
		return err
	}
	defer file.Close()
	return file.Sync()
}

func OpenSelectedFile(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrProtection
	}
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, ErrProtection
	}
	return file, nil
}

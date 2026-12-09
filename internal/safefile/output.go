// Package safefile publishes completed outputs with private permissions.
package safefile

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"keybox/core"
	"keybox/internal/platform"
)

var (
	ErrExists  = errors.New("output already exists (use --force to replace it)")
	ErrChanged = errors.New("the selected file changed since confirmation")
)

// Write stages output beside the destination and publishes it on success.
func Write(path string, force bool, write func(io.Writer) error) error {
	return writeFile(path, force, nil, write)
}

// WriteConfirmed replaces a regular file after the user confirms the
// particular file seen by the caller. Recheck it just before publishing.
func WriteConfirmed(path string, confirmed fs.FileInfo, write func(io.Writer) error) error {
	return writeFile(path, true, func() error {
		current, err := platform.FileVersion(path)
		if err != nil || !current.Mode().IsRegular() || !os.SameFile(confirmed, current) ||
			confirmed.Mode() != current.Mode() || confirmed.Size() != current.Size() ||
			!confirmed.ModTime().Equal(current.ModTime()) {
			return ErrChanged
		}
		return nil
	}, write)
}

func writeFile(path string, force bool, checkReplace func() error, write func(io.Writer) error) error {
	if path == "" {
		return errors.New("output file path is empty")
	}
	if !force {
		_, err := os.Lstat(path)
		switch {
		case err == nil:
			return ErrExists
		case !errors.Is(err, fs.ErrNotExist):
			return errors.New("could not check output path")
		}
	}
	if checkReplace != nil {
		if err := checkReplace(); err != nil {
			return err
		}
	}

	file, err := platform.CreatePrivateTemp(filepath.Dir(path), ".keybox-")
	if err != nil {
		if errors.Is(err, platform.ErrProtection) {
			return err
		}
		return errors.New("could not create temporary output file")
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := write(file); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return core.ErrWriteOutput
	}
	if err := file.Close(); err != nil {
		return core.ErrWriteOutput
	}
	if force {
		if checkReplace != nil {
			if err := checkReplace(); err != nil {
				return err
			}
		}
		if err := platform.Publish(file.Name(), path, true); err != nil {
			return errors.New("could not replace output file")
		}
		return nil
	}

	// The platform commit refuses files created after the existence check.
	if err := platform.Publish(file.Name(), path, false); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return ErrExists
		}
		return errors.New("could not publish output file without overwriting")
	}
	return nil
}

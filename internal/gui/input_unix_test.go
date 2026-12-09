//go:build linux || darwin

package gui

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestNativeInputRejectsFIFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipe.age")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if file, err := openInputFile(path); err == nil {
		file.Close()
		t.Fatal("accepted a named pipe as a native input file")
	}
}

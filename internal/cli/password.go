package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"golang.org/x/term"

	"keybox/core"
)

func promptPassphrase(confirm bool) ([]byte, error) {
	var in, out *os.File
	var err error
	if runtime.GOOS == "windows" {
		in, err = os.OpenFile("CONIN$", os.O_RDWR, 0)
		if err != nil {
			return nil, terminalRequired()
		}
		defer in.Close()
		out, err = os.OpenFile("CONOUT$", os.O_WRONLY, 0)
		if err != nil {
			return nil, terminalRequired()
		}
		defer out.Close()
	} else {
		in, err = os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			return nil, terminalRequired()
		}
		defer in.Close()
		out = in
	}

	fd := int(in.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return nil, terminalRequired()
	}
	interrupts := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(interrupts, os.Interrupt, syscall.SIGTERM)
	defer func() {
		signal.Stop(interrupts)
		close(done)
	}()
	go func() {
		select {
		case sig := <-interrupts:
			_ = term.Restore(fd, state)
			if sig == os.Interrupt {
				os.Exit(130)
			}
			os.Exit(143)
		case <-done:
		}
	}()

	password, err := readPassword(fd, out, "Passphrase: ")
	if err != nil {
		return nil, err
	}
	if confirm {
		repeated, err := readPassword(fd, out, "Confirm passphrase: ")
		defer clear(repeated)
		if err != nil {
			clear(password)
			return nil, err
		}
		if !bytes.Equal(password, repeated) {
			clear(password)
			return nil, errors.New("passphrases do not match")
		}
	}
	return password, nil
}

func readPassword(fd int, terminal *os.File, prompt string) ([]byte, error) {
	if _, err := fmt.Fprint(terminal, prompt); err != nil {
		return nil, terminalRequired()
	}
	password, err := term.ReadPassword(fd)
	_, _ = fmt.Fprintln(terminal)
	if err != nil {
		clear(password)
		return nil, errors.New("could not read passphrase from terminal")
	}
	if len(password) == 0 {
		return nil, core.ErrEmptyPassphrase
	}
	return password, nil
}

func terminalRequired() error {
	return errors.New("passphrase entry requires an interactive terminal")
}

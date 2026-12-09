package cli

import (
	"errors"
	"io"
	"os"

	"keybox/core"
	"keybox/internal/platform"
	"keybox/internal/safefile"
)

var errOutputExists = safefile.ErrExists

func (a application) writeOutput(options outputOptions, verified bool, write func(io.Writer) error) error {
	if options.path != "-" {
		return writeFile(options, write)
	}
	if !verified {
		return write(a.stdout)
	}

	// Withhold all plaintext until the final ciphertext chunk is verified,
	// while keeping memory use independent of the payload size.
	file, err := platform.CreatePrivateTemp("", ".keybox-")
	if err != nil {
		return errors.New("could not stage plaintext for stdout")
	}
	defer os.Remove(file.Name())
	defer file.Close()

	if err := write(file); err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return errors.New("could not read staged plaintext")
	}
	if _, err := io.Copy(a.stdout, file); err != nil {
		return core.ErrWriteOutput
	}
	return nil
}

func writeFile(options outputOptions, write func(io.Writer) error) error {
	return safefile.Write(options.path, options.force, write)
}

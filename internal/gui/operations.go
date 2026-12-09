package gui

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"unicode/utf8"

	"filippo.io/age"

	"keybox/core"
	"keybox/internal/keyring"
	"keybox/internal/platform"
	"keybox/internal/safefile"
)

const (
	textLimit  = 4 << 20
	armorLimit = 8 << 20
)

var (
	errPreviewLimit = errors.New("the data is too large to preview. Choose Save file")
	errBinaryText   = errors.New("the decrypted data is binary. Choose Save file to keep the original bytes")
)

type source struct{ path, text string }

func (s source) read(use func(io.Reader) error) error {
	if s.path == "" {
		return use(strings.NewReader(s.text))
	}
	file, err := openInputFile(s.path)
	if err != nil {
		return errors.New("could not open the selected input file")
	}
	defer file.Close()
	return use(file)
}

func openInputFile(path string) (*os.File, error) {
	return platform.OpenSelectedFile(path)
}

type target struct {
	path     string
	previous fs.FileInfo
}

func inspectTarget(path string) (target, error) {
	if path == "" {
		return target{}, errors.New("choose a destination file")
	}
	info, err := platform.FileVersion(path)
	if errors.Is(err, fs.ErrNotExist) {
		return target{path: path}, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return target{}, errors.New("choose a new path or an existing regular file")
	}
	return target{path, info}, nil
}

func (t target) save(write func(io.Writer) error) error {
	if t.previous != nil {
		return safefile.WriteConfirmed(t.path, t.previous, write)
	}
	return safefile.Write(t.path, false, write)
}

type boundedBuffer struct {
	data     bytes.Buffer
	limit    int
	exceeded bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.data.Len() {
		b.exceeded = true
		return 0, errPreviewLimit
	}
	return b.data.Write(p)
}

func (t target) complete(limit int, textOnly bool, write func(io.Writer) error) (string, error) {
	if t.path != "" {
		return "", t.save(write)
	}
	var output boundedBuffer
	output.limit = limit
	defer func() { clear(output.data.Bytes()) }()
	err := write(&output)
	if output.exceeded {
		return "", errPreviewLimit
	}
	if err != nil {
		return "", err
	}
	if textOnly && (!utf8.Valid(output.data.Bytes()) || bytes.ContainsRune(output.data.Bytes(), 0)) {
		return "", errBinaryText
	}
	return output.data.String(), nil
}

type protection struct {
	passphrase []byte
	keys       []string
}

type encryption struct {
	from source
	protection
	armor bool
}

func (e encryption) run(to target) (string, error) {
	defer clear(e.passphrase)
	if !e.armor && to.path == "" {
		return "", errors.New("choose a file for binary age output")
	}
	return to.complete(armorLimit, false, func(dst io.Writer) error {
		return e.from.read(func(src io.Reader) error {
			if e.passphrase != nil {
				return core.EncryptWithPassphrase(dst, src, e.armor, e.passphrase)
			}
			var recipients []*age.X25519Recipient
			for _, public := range e.keys {
				recipient, err := core.ParseRecipient(public)
				if err != nil {
					return err
				}
				recipients = append(recipients, recipient)
			}
			return core.EncryptToRecipients(dst, src, e.armor, recipients...)
		})
	})
}

type decryption struct {
	from source
	protection
}

func (d decryption) run(to target, store *keyring.Store) (string, error) {
	defer clear(d.passphrase)
	return to.complete(textLimit, true, func(dst io.Writer) error {
		return d.from.read(func(src io.Reader) error {
			if d.passphrase != nil {
				return core.DecryptWithPassphrase(dst, src, d.passphrase)
			}
			if store == nil {
				return keyring.ErrKey
			}
			keys, err := store.Identities(d.keys)
			if err != nil {
				return err
			}
			return core.DecryptWithIdentities(dst, src, keys...)
		})
	})
}

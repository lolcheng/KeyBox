package core

import (
	"bufio"
	"bytes"
	"errors"
	"io"

	"filippo.io/age"
	"filippo.io/age/armor"
)

const ageVersion = "age-encryption.org/v1"

// Metadata contains public, unauthenticated information from an age header.
type Metadata struct {
	Version          string
	Armored          bool
	X25519Recipients int
	ScryptRecipients int
	OtherRecipients  int
}

// Inspect parses the header without a key and without reading the payload
// beyond incidental buffering. It does not verify ciphertext integrity.
func Inspect(src io.Reader) (Metadata, error) {
	encoded, armored, err := openCiphertext(src)
	if err != nil {
		return Metadata{}, err
	}
	_, err = age.Decrypt(encoded, inspectIdentity{})
	var header *age.NoIdentityMatchError
	if !errors.As(err, &header) {
		return Metadata{}, ciphertextError(err)
	}
	info := Metadata{Version: ageVersion, Armored: armored}
	for _, stanza := range header.StanzaTypes {
		switch stanza {
		case "X25519":
			info.X25519Recipients++
		case "scrypt":
			info.ScryptRecipients++
		default:
			info.OtherRecipients++
		}
	}
	return info, nil
}

// This identity only asks age to expose parsed stanza types via
// NoIdentityMatchError. It cannot unwrap a file key or decrypt a payload.
type inspectIdentity struct{}

func (inspectIdentity) Unwrap([]*age.Stanza) ([]byte, error) {
	return nil, age.ErrIncorrectIdentity
}

func openCiphertext(src io.Reader) (io.Reader, bool, error) {
	buffered := bufio.NewReader(inputReader{src})
	leadingWhitespace := 0
	for {
		line, err := buffered.ReadSlice('\n')
		if err != nil {
			return nil, false, ciphertextError(err)
		}
		lineWithRest := io.MultiReader(bytes.NewReader(line), buffered)
		lineWithoutEnding := bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
		switch {
		case leadingWhitespace == 0 && string(line) == ageVersion+"\n":
			return lineWithRest, false, nil
		case string(lineWithoutEnding) == armor.Header:
			return armor.NewReader(lineWithRest), true, nil
		case len(bytes.TrimSpace(line)) == 0:
			leadingWhitespace += len(line)
			// Match the official armor reader's leading whitespace bound.
			if leadingWhitespace <= 1024 {
				continue
			}
		}
		return nil, false, ErrInvalidCiphertext
	}
}

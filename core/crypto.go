package core

import (
	"errors"
	"io"
	"slices"

	"filippo.io/age"
	"filippo.io/age/armor"
)

var (
	ErrNoRecipients      = errors.New("at least one public key is required")
	ErrNoIdentities      = errors.New("at least one private key is required")
	ErrEmptyPassphrase   = errors.New("passphrase cannot be empty")
	ErrNoMatchingKey     = errors.New("no private key matches the ciphertext")
	ErrWrongPassphrase   = errors.New("wrong passphrase or damaged recipient data")
	ErrInvalidCiphertext = errors.New("invalid, damaged, or unsupported age ciphertext")
	ErrReadInput         = errors.New("could not read input")
	ErrWriteOutput       = errors.New("could not write output")
)

// Limit resource use for received files. Factor 19 takes about 512 MiB and
// accepts the official age default (18) used by EncryptWithPassphrase.
const maxScryptWorkFactor = 19

// EncryptToRecipients streams src to one or more X25519 public keys.
// A caller can supply its own public key as another recipient.
func EncryptToRecipients(dst io.Writer, src io.Reader, armored bool, keys ...*age.X25519Recipient) error {
	if len(keys) == 0 {
		return ErrNoRecipients
	}
	recipients := make([]age.Recipient, 0, len(keys))
	for _, key := range keys {
		if key == nil {
			return ErrInvalidRecipient
		}
		recipients = append(recipients, key)
	}
	return encrypt(dst, src, armored, recipients...)
}

// EncryptWithPassphrase streams src using the official age scrypt mode.
func EncryptWithPassphrase(dst io.Writer, src io.Reader, armored bool, passphrase []byte) error {
	recipient, err := age.NewScryptRecipient(string(passphrase))
	if err != nil {
		return ErrEmptyPassphrase
	}
	return encrypt(dst, src, armored, recipient)
}

func encrypt(dst io.Writer, src io.Reader, armored bool, recipients ...age.Recipient) error {
	var output io.Writer = outputWriter{dst}
	var armorWriter io.WriteCloser
	if armored {
		armorWriter = armor.NewWriter(output)
		output = armorWriter
	}
	stream, err := age.Encrypt(output, recipients...)
	if err != nil {
		if errors.Is(err, ErrWriteOutput) {
			return ErrWriteOutput
		}
		return errors.New("could not start age encryption")
	}
	if _, err := io.Copy(stream, inputReader{src}); err != nil {
		if errors.Is(err, ErrReadInput) {
			return ErrReadInput
		}
		return ErrWriteOutput
	}
	if err := stream.Close(); err != nil {
		return ErrWriteOutput
	}
	if armorWriter != nil {
		if err := armorWriter.Close(); err != nil {
			return ErrWriteOutput
		}
	}
	return nil
}

// DecryptWithIdentities accepts binary and armored age ciphertext and streams
// authenticated chunks to dst. A later error can invalidate the overall
// result. Callers should publish dst only after this function returns nil.
func DecryptWithIdentities(dst io.Writer, src io.Reader, keys ...*age.X25519Identity) error {
	if len(keys) == 0 {
		return ErrNoIdentities
	}
	identities := make([]age.Identity, 0, len(keys))
	for _, key := range keys {
		if key == nil {
			return ErrInvalidIdentity
		}
		identities = append(identities, key)
	}
	return decrypt(dst, src, false, identities...)
}

// DecryptWithPassphrase accepts binary and armored age ciphertext. As with
// DecryptWithIdentities, callers should publish dst only after success.
func DecryptWithPassphrase(dst io.Writer, src io.Reader, passphrase []byte) error {
	identity, err := age.NewScryptIdentity(string(passphrase))
	if err != nil {
		return ErrEmptyPassphrase
	}
	identity.SetMaxWorkFactor(maxScryptWorkFactor)
	return decrypt(dst, src, true, identity)
}

func decrypt(dst io.Writer, src io.Reader, passwordMode bool, identities ...age.Identity) error {
	encoded, _, err := openCiphertext(src)
	if err != nil {
		return err
	}
	stream, err := age.Decrypt(encoded, identities...)
	if err != nil {
		var noMatch *age.NoIdentityMatchError
		if errors.As(err, &noMatch) {
			isPasswordFile := slices.Contains(noMatch.StanzaTypes, "scrypt")
			if passwordMode && isPasswordFile {
				return ErrWrongPassphrase
			}
			if passwordMode {
				return errors.New("ciphertext requires an X25519 private key")
			}
			if isPasswordFile {
				return errors.New("ciphertext requires a passphrase")
			}
			return ErrNoMatchingKey
		}
		return ciphertextError(err)
	}
	if _, err := io.Copy(outputWriter{dst}, stream); err != nil {
		return ciphertextError(err)
	}
	return nil
}

func ciphertextError(err error) error {
	switch {
	case errors.Is(err, ErrReadInput):
		return ErrReadInput
	case errors.Is(err, ErrWriteOutput):
		return ErrWriteOutput
	default:
		return ErrInvalidCiphertext
	}
}

// Only report trusted error text. Readers, writers and age's format parser
// may return errors containing input data or paths.
type inputReader struct{ io.Reader }

func (r inputReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err != nil && err != io.EOF {
		err = ErrReadInput
	}
	return n, err
}

type outputWriter struct{ io.Writer }

func (w outputWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	if err != nil || n != len(p) {
		return n, ErrWriteOutput
	}
	return n, nil
}

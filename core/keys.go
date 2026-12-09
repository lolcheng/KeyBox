// Package core provides local, streaming encryption in the standard age
// format. Applications supply their own input, output, and password prompts.
package core

import (
	"errors"
	"io"
	"strings"

	"filippo.io/age"
)

var (
	ErrInvalidIdentity  = errors.New("expected an age X25519 private key")
	ErrInvalidRecipient = errors.New("expected an age X25519 public key")
)

// GenerateIdentity creates a new X25519 private key. Use Recipient to get
// its corresponding public key.
func GenerateIdentity() (*age.X25519Identity, error) {
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		return nil, errors.New("could not generate an X25519 key")
	}
	return identity, nil
}

// ReadIdentities reads a standard age identity file containing X25519 keys.
func ReadIdentities(src io.Reader) ([]*age.X25519Identity, error) {
	parsed, err := age.ParseIdentities(src)
	if err != nil {
		return nil, ErrInvalidIdentity
	}
	identities := make([]*age.X25519Identity, 0, len(parsed))
	for _, key := range parsed {
		identity, ok := key.(*age.X25519Identity)
		if !ok {
			return nil, ErrInvalidIdentity
		}
		identities = append(identities, identity)
	}
	return identities, nil
}

// WriteIdentity writes a private key in standard age identity-file syntax.
// The caller must provide a destination appropriate for private key material.
func WriteIdentity(dst io.Writer, identity *age.X25519Identity) error {
	if identity == nil {
		return ErrInvalidIdentity
	}
	_, err := io.WriteString(outputWriter{dst}, identity.String()+"\n")
	return err
}

// ParseRecipient reads an X25519 public key in standard age text encoding.
func ParseRecipient(key string) (*age.X25519Recipient, error) {
	recipient, err := age.ParseX25519Recipient(strings.TrimSpace(key))
	if err != nil {
		return nil, ErrInvalidRecipient
	}
	return recipient, nil
}

// ReadRecipients reads a standard age recipients file containing X25519 keys.
func ReadRecipients(src io.Reader) ([]*age.X25519Recipient, error) {
	parsed, err := age.ParseRecipients(src)
	if err != nil {
		return nil, ErrInvalidRecipient
	}
	recipients := make([]*age.X25519Recipient, 0, len(parsed))
	for _, key := range parsed {
		recipient, ok := key.(*age.X25519Recipient)
		if !ok {
			return nil, ErrInvalidRecipient
		}
		recipients = append(recipients, recipient)
	}
	return recipients, nil
}

// WriteRecipient writes a public key in standard age recipients-file syntax.
func WriteRecipient(dst io.Writer, recipient *age.X25519Recipient) error {
	if recipient == nil {
		return ErrInvalidRecipient
	}
	_, err := io.WriteString(outputWriter{dst}, recipient.String()+"\n")
	return err
}

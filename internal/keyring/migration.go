package keyring

import (
	"bytes"
	"io"
	"os"
	"path/filepath"

	"keybox/core"
	"keybox/internal/platform"
	"keybox/internal/safefile"
)

const maxLegacySize = 4 << 20

// Migrate verifies an encrypted, byte-for-byte P2 backup before creating the
// P3 vault. The P2 source is unlinked only after verifying the new vault.
func (s *Store) Migrate(password []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.state()
	if err != nil {
		return err
	}
	if state.Encrypted {
		return ErrAlreadyExists
	}
	if !state.Legacy {
		return ErrNoVault
	}
	legacy, err := s.readLegacy()
	defer clear(legacy)
	if err != nil {
		return err
	}
	records, err := decodeLegacy(legacy)
	if err != nil {
		return err
	}
	backup := filepath.Join(s.dir, migrationBackup)
	exists, err := existsPrivate(backup)
	if err != nil {
		return err
	}
	if !exists {
		if err := safefile.Write(backup, false, func(dst io.Writer) error {
			return core.EncryptWithPassphrase(dst, bytes.NewReader(legacy), false, password)
		}); err != nil {
			return err
		}
	}
	if err := s.verifyBackup(legacy, password); err != nil {
		return err
	}
	if err := s.syncVaultDirectory(); err != nil {
		return err
	}
	if _, err := s.writeRecords(records, password, nil); err != nil {
		return err
	}
	verified, revision, err := readRecords(s.path, password)
	if err != nil || !sameRecords(records, verified) {
		return ErrVault
	}
	if err := s.removeLegacy(legacy); err != nil {
		return err
	}
	s.startSession(verified, password, revision)
	return nil
}

func (s *Store) finishMigration(password []byte, records []record) error {
	original, err := s.readLegacy()
	defer clear(original)
	if err != nil {
		return err
	}
	legacy, err := decodeLegacy(original)
	if err != nil || !sameRecords(legacy, records) {
		return ErrMigrationBackup
	}
	if err := s.verifyBackup(original, password); err != nil {
		return err
	}
	return s.removeLegacy(original)
}

func (s *Store) readLegacy() ([]byte, error) {
	file, err := openPrivate(filepath.Join(s.dir, legacyName))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	p2, err := io.ReadAll(io.LimitReader(file, maxLegacySize+1))
	if err != nil || len(p2) > maxLegacySize {
		clear(p2)
		return nil, ErrVault
	}
	return p2, nil
}

func (s *Store) verifyBackup(original, password []byte) error {
	file, err := openPrivate(filepath.Join(s.dir, migrationBackup))
	if err != nil {
		return ErrMigrationBackup
	}
	defer file.Close()
	backup, err := readEncrypted(file, password)
	defer clear(backup)
	if err != nil || !bytes.Equal(backup, original) {
		return ErrMigrationBackup
	}
	return nil
}

func (s *Store) removeLegacy(expected []byte) error {
	if err := s.syncVaultDirectory(); err != nil {
		return err
	}
	current, err := s.readLegacy()
	defer clear(current)
	if err != nil || !bytes.Equal(expected, current) {
		return ErrMigrationBackup
	}
	if err := os.Remove(filepath.Join(s.dir, legacyName)); err != nil {
		return ErrMigrationBackup
	}
	// If the unlink is replayed after a crash, Unlock verifies both copies.
	return s.syncVaultDirectory()
}

func (s *Store) syncVaultDirectory() error {
	if err := platform.SyncDirectory(s.dir); err != nil {
		return ErrVault
	}
	return nil
}

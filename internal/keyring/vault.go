package keyring

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"keybox/core"
	"keybox/internal/platform"
	"keybox/internal/safefile"
)

const (
	legacyName      = "keys.json"
	migrationBackup = "keys.p2-backup.age"
	vaultVersion    = 1
)

var (
	ErrNoVault           = errors.New("create or restore a vault first")
	ErrAlreadyExists     = errors.New("a vault already exists")
	ErrMigrationRequired = errors.New("migrate the P2 vault first")
	ErrMigrationBackup   = errors.New("the P2 backup does not match the original or could not be verified. The original was kept")
	ErrVaultMode         = errors.New("the key vault must be a regular file with private permissions")
	ErrVaultChanged      = errors.New("the key vault changed outside this session. Unlock again before making changes")
	ErrVaultCommit       = errors.New("the vault write was published but could not be verified as durable. Unlock again before making changes")
	ErrTags              = errors.New("use up to 12 tags, with at most 32 characters per tag")
)

type State struct {
	Encrypted, Legacy bool
}

type document struct {
	Version int      `json:"version"`
	Keys    []record `json:"keys"`
}

func (s *Store) State() (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state()
}

func (s *Store) state() (State, error) {
	if s.lock == nil {
		return State{}, ErrLocked
	}
	if err := checkDirectory(s.dir); err != nil {
		return State{}, err
	}
	active, err := existsPrivate(s.path)
	if err != nil {
		return State{}, err
	}
	legacy, err := existsPrivate(filepath.Join(s.dir, legacyName))
	if err != nil {
		return State{}, err
	}
	return State{Encrypted: active, Legacy: legacy}, nil
}

func existsPrivate(path string) (bool, error) {
	info, err := privateFileInfo(path)
	return info != nil, err
}

func checkDirectory(path string) error {
	if _, err := platform.PrivateInfo(path, true); err != nil {
		return errors.New("the KeyBox configuration folder needs private permissions")
	}
	return nil
}

func privateFileInfo(path string) (os.FileInfo, error) {
	info, err := platform.PrivateInfo(path, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if errors.Is(err, platform.ErrProtection) {
		return nil, ErrVaultMode
	}
	if err != nil {
		return nil, ErrVault
	}
	return info, nil
}

func openPrivate(path string) (*os.File, error) {
	file, err := platform.OpenPrivate(path)
	if errors.Is(err, platform.ErrProtection) {
		return nil, ErrVaultMode
	}
	if err != nil {
		return nil, ErrVault
	}
	return file, nil
}

// ContainsPath protects internal vault files against replacement by exports.
func (s *Store) ContainsPath(path string) bool {
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return false
	}
	parent, err = filepath.Abs(parent)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(s.dir, parent)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

func (s *Store) Initialize(password []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.state()
	if err != nil {
		return err
	}
	if state.Encrypted {
		return ErrAlreadyExists
	}
	if state.Legacy {
		return ErrMigrationRequired
	}
	revision, err := s.writeRecords(nil, password, nil)
	if err != nil {
		return err
	}
	s.startSession(nil, password, revision)
	return nil
}

func (s *Store) Unlock(password []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.state()
	if err != nil {
		return err
	}
	if len(s.password) != 0 {
		return ErrAlreadyExists
	}
	if !state.Encrypted {
		if state.Legacy {
			return ErrMigrationRequired
		}
		return ErrNoVault
	}
	records, revision, err := readRecords(s.path, password)
	if err != nil {
		return err
	}
	if state.Legacy {
		// Resume the final step of a migration interrupted after publication.
		if err := s.finishMigration(password, records); err != nil {
			return err
		}
	}
	s.startSession(records, password, revision)
	return nil
}

func (s *Store) startSession(records []record, password []byte, revision os.FileInfo) {
	s.dropSession()
	s.records = records
	s.password = bytes.Clone(password)
	s.revision = revision
}

func (s *Store) Backup(dst io.Writer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.password) == 0 {
		return ErrLocked
	}
	return encryptRecords(dst, s.records, s.password)
}

// Restore validates the complete backup before making any changes. A running
// session retains its master password. A locked vault adopts the backup's.
func (s *Store) Restore(src io.Reader, backupPassword []byte, replace bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.state()
	if err != nil {
		return err
	}
	if state.Legacy {
		return ErrMigrationRequired
	}
	if state.Encrypted && !replace {
		return ErrAlreadyExists
	}
	previous := s.revision
	if state.Encrypted && previous == nil {
		previous, err = privateFileInfo(s.path)
		if err != nil {
			return err
		}
		if previous == nil {
			return safefile.ErrChanged
		}
	}
	plain, err := readEncrypted(src, backupPassword)
	defer clear(plain)
	if err != nil {
		return err
	}
	// The one-time migration backup contains the exact P2 JSON bytes.
	trimmed := bytes.TrimSpace(plain)
	var records []record
	if bytes.HasPrefix(trimmed, []byte("[")) || bytes.Equal(trimmed, []byte("null")) {
		records, err = decodeLegacy(trimmed)
	} else {
		records, err = decodeRecords(plain)
	}
	if err != nil {
		return err
	}
	password := backupPassword
	if len(s.password) != 0 {
		password = s.password
	}
	revision, err := s.writeRecords(records, password, previous)
	if err != nil {
		return err
	}
	password = bytes.Clone(password)
	defer clear(password)
	s.startSession(records, password, revision)
	return nil
}

func (s *Store) writeRecords(records []record, password []byte, previous os.FileInfo) (os.FileInfo, error) {
	if err := checkDirectory(s.dir); err != nil {
		return nil, err
	}
	write := func(dst io.Writer) error {
		return encryptRecords(dst, records, password)
	}
	var err error
	if previous == nil {
		err = safefile.Write(s.path, false, write)
	} else if _, err = privateFileInfo(s.path); err == nil {
		err = safefile.WriteConfirmed(s.path, previous, write)
	}
	if err != nil {
		if errors.Is(err, safefile.ErrChanged) && s.revision != nil {
			s.dropSession()
			return nil, ErrVaultChanged
		}
		return nil, err
	}
	// Rename/link has already published the file. If the directory cannot
	// be synced, end the session so no more writes use an uncertain state.
	info, err := privateFileInfo(s.path)
	if err != nil || info == nil || s.syncVaultDirectory() != nil {
		s.dropSession()
		return nil, ErrVaultCommit
	}
	return info, nil
}

func encryptRecords(dst io.Writer, records []record, password []byte) error {
	encoded, err := json.Marshal(document{Version: vaultVersion, Keys: records})
	defer clear(encoded)
	if err != nil || len(encoded) > maxVaultSize {
		return errors.New("could not encode the key vault (maximum size 5 MiB)")
	}
	return core.EncryptWithPassphrase(dst, bytes.NewReader(encoded), false, password)
}

func readRecords(path string, password []byte) ([]record, os.FileInfo, error) {
	file, err := openPrivate(path)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	revision, err := file.Stat()
	if err != nil {
		return nil, nil, ErrVault
	}
	plain, err := readEncrypted(file, password)
	defer clear(plain)
	if err != nil {
		return nil, nil, err
	}
	records, err := decodeRecords(plain)
	return records, revision, err
}

type boundedVault struct {
	data bytes.Buffer
}

func (b *boundedVault) Write(p []byte) (int, error) {
	if len(p) > maxVaultSize-b.data.Len() {
		return 0, ErrVault
	}
	return b.data.Write(p)
}

func readEncrypted(src io.Reader, password []byte) ([]byte, error) {
	var decrypted boundedVault
	// Include space for the age header and encoding overhead of backups.
	cipher := &io.LimitedReader{R: src, N: 8 << 20}
	if err := core.DecryptWithPassphrase(&decrypted, cipher, password); err != nil {
		clear(decrypted.data.Bytes())
		if errors.Is(err, core.ErrWrongPassphrase) || errors.Is(err, core.ErrEmptyPassphrase) {
			return nil, err
		}
		return nil, ErrVault
	}
	if cipher.N == 0 {
		clear(decrypted.data.Bytes())
		return nil, ErrVault
	}
	return decrypted.data.Bytes(), nil
}

func decodeRecords(data []byte) ([]record, error) {
	var value struct {
		Version int             `json:"version"`
		Keys    json.RawMessage `json:"keys"`
	}
	err := json.Unmarshal(data, &value)
	defer clear(value.Keys)
	var keys []record
	if err != nil || value.Version != vaultVersion || len(value.Keys) == 0 ||
		json.Unmarshal(value.Keys, &keys) != nil || !validRecords(keys) {
		return nil, ErrVault
	}
	return keys, nil
}

func decodeLegacy(data []byte) ([]record, error) {
	var legacy []struct {
		Name    string `json:"name"`
		Notes   string `json:"notes"`
		Public  string `json:"public"`
		Private string `json:"private"`
	}
	if json.Unmarshal(data, &legacy) != nil {
		return nil, ErrVault
	}
	records := make([]record, len(legacy))
	for i, item := range legacy {
		records[i] = record{Name: item.Name, Notes: item.Notes, Public: item.Public, Private: item.Private}
	}
	if !validRecords(records) {
		return nil, ErrVault
	}
	return records, nil
}

func validRecords(records []record) bool {
	seen := make(map[string]bool, len(records))
	for _, item := range records {
		public, err := core.ParseRecipient(item.Public)
		if err != nil || public.String() != item.Public || seen[item.Public] ||
			!validDetails(item.Name, item.Notes) || !validTags(item.Tags) {
			return false
		}
		seen[item.Public] = true
		if item.Private != "" {
			key, err := parseIdentity(item)
			if err != nil || key.Recipient().String() != item.Public {
				return false
			}
		}
	}
	return true
}

func sameRecords(first, other []record) bool {
	return slices.EqualFunc(first, other, func(a, b record) bool {
		return a.Name == b.Name && a.Notes == b.Notes && a.Public == b.Public && a.Private == b.Private &&
			a.Trusted == b.Trusted && a.Archived == b.Archived && slices.Equal(a.Tags, b.Tags)
	})
}

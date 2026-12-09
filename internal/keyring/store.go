// Package keyring stores local X25519 keys and their display metadata.
package keyring

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"filippo.io/age"

	"keybox/core"
	"keybox/internal/platform"
)

const maxVaultSize = 5 << 20

var (
	ErrVaultBusy = errors.New("another KeyBox window is using this key vault")
	ErrVault     = errors.New("could not read the local key vault")
	ErrDetails   = errors.New("use a name of 1–80 characters and notes of at most 500 characters")
	ErrKey       = errors.New("the selected key is unavailable")
	ErrLocked    = errors.New("unlock the key vault first")
)

// Key contains the information that may be displayed in the interface.
type Key struct {
	Name, Notes, Public, Fingerprint string
	HasPrivate                       bool
	Tags                             []string
	Trusted, Archived                bool
}

type record struct {
	Name     string   `json:"name"`
	Notes    string   `json:"notes,omitempty"`
	Public   string   `json:"public"`
	Private  string   `json:"private,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Trusted  bool     `json:"trusted,omitempty"`
	Archived bool     `json:"archived,omitempty"`
}

type Store struct {
	mu       sync.Mutex
	dir      string
	path     string
	lock     *os.File
	password []byte
	records  []record
	revision os.FileInfo
}

func OpenUserStore() (*Store, error) {
	dir, err := platform.ConfigDir()
	if err != nil {
		return nil, errors.New("could not locate the local configuration folder")
	}
	return Open(filepath.Join(dir, "keybox"))
}

func Open(dir string) (*Store, error) {
	if err := platform.EnsurePrivateDir(dir); err != nil {
		return nil, errors.New("could not create or verify a private KeyBox configuration folder")
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err == nil {
		dir, err = filepath.Abs(dir)
	}
	if err != nil {
		return nil, ErrVault
	}
	lock, err := platform.OpenLock(filepath.Join(dir, "keys.lock"))
	if errors.Is(err, platform.ErrLockBusy) {
		return nil, ErrVaultBusy
	}
	if err != nil {
		return nil, errors.New("could not open or verify the private vault lock")
	}
	store := &Store{dir: dir, path: filepath.Join(dir, "vault.age"), lock: lock}
	if _, err := store.State(); err != nil {
		store.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Lock() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropSession()
}

func (s *Store) dropSession() {
	clear(s.password)
	s.password = nil
	clear(s.records)
	s.records = nil
	s.revision = nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropSession()
	if s.lock == nil {
		return nil
	}
	err := s.lock.Close()
	s.lock = nil
	return err
}

func (s *Store) List() []Key {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]Key, len(s.records))
	for i, item := range s.records {
		keys[i] = Key{Name: item.Name, Notes: item.Notes, Public: item.Public, Fingerprint: fingerprint(item.Public),
			HasPrivate: item.Private != "", Tags: slices.Clone(item.Tags), Trusted: item.Trusted, Archived: item.Archived}
	}
	return keys
}

func (s *Store) Generate() (string, error) {
	key, err := core.GenerateIdentity()
	if err != nil {
		return "", err
	}
	return s.add([]record{identityRecord(key)})
}

func (s *Store) Import(src io.Reader, private bool) (string, error) {
	var imported []record
	if private {
		keys, err := core.ReadIdentities(src)
		if err != nil {
			return "", err
		}
		for _, key := range keys {
			imported = append(imported, identityRecord(key))
		}
	} else {
		keys, err := core.ReadRecipients(src)
		if err != nil {
			return "", err
		}
		for _, key := range keys {
			public := key.String()
			imported = append(imported, record{Name: defaultName(public), Public: public})
		}
	}
	return s.add(imported)
}

func (s *Store) add(imported []record) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.password) == 0 {
		return "", ErrLocked
	}
	updated := slices.Clone(s.records)
	for _, candidate := range imported {
		index := findRecord(updated, candidate.Public)
		if index == -1 {
			updated = append(updated, candidate)
		} else if candidate.Private != "" {
			updated[index].Private = candidate.Private
		}
	}
	return imported[0].Public, s.save(updated)
}

func (s *Store) Update(public, name, notes string) error {
	return s.edit(public, func(item *record) error {
		return setDetails(item, name, notes)
	})
}

func (s *Store) UpdateDetails(public, name, notes string, tags []string, trusted bool) error {
	return s.edit(public, func(item *record) error {
		if err := setDetails(item, name, notes); err != nil {
			return err
		}
		item.Tags = nil
		for _, value := range tags {
			tag := strings.TrimSpace(value)
			if tag != "" && !slices.Contains(item.Tags, tag) {
				item.Tags = append(item.Tags, tag)
			}
		}
		if !validTags(item.Tags) {
			return ErrTags
		}
		item.Trusted = trusted
		return nil
	})
}

func setDetails(item *record, name, notes string) error {
	name = strings.TrimSpace(name)
	if !validDetails(name, notes) {
		return ErrDetails
	}
	item.Name, item.Notes = name, notes
	return nil
}

func (s *Store) SetArchived(public string, archived bool) error {
	return s.edit(public, func(item *record) error {
		item.Archived = archived
		return nil
	})
}

func (s *Store) edit(public string, change func(*record) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.password) == 0 {
		return ErrLocked
	}
	index := findRecord(s.records, public)
	if index == -1 {
		return ErrKey
	}
	updated := slices.Clone(s.records)
	if err := change(&updated[index]); err != nil {
		return err
	}
	return s.save(updated)
}

func (s *Store) Delete(public string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.password) == 0 {
		return ErrLocked
	}
	index := findRecord(s.records, public)
	if index == -1 {
		return ErrKey
	}
	return s.save(slices.Delete(slices.Clone(s.records), index, index+1))
}

// Rotate publishes the new identity and archives the old identity in one write.
func (s *Store) Rotate(public string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.password) == 0 {
		return "", ErrLocked
	}
	index := findRecord(s.records, public)
	if index == -1 || s.records[index].Private == "" || s.records[index].Archived {
		return "", ErrKey
	}
	key, err := core.GenerateIdentity()
	if err != nil {
		return "", err
	}
	updated := slices.Clone(s.records)
	old := &updated[index]
	old.Archived = true
	next := identityRecord(key)
	next.Name, next.Notes, next.Tags = old.Name, old.Notes, slices.Clone(old.Tags)
	return next.Public, s.save(append(updated, next))
}

func (s *Store) Export(dst io.Writer, public string, private bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.password) == 0 {
		return ErrLocked
	}
	index := findRecord(s.records, public)
	if index == -1 {
		return ErrKey
	}
	if private {
		key, err := parseIdentity(s.records[index])
		if err != nil {
			return err
		}
		return core.WriteIdentity(dst, key)
	}
	key, err := core.ParseRecipient(public)
	if err != nil {
		return err
	}
	return core.WriteRecipient(dst, key)
}

func (s *Store) Identities(publicKeys []string) ([]*age.X25519Identity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.password) == 0 {
		return nil, ErrLocked
	}
	var keys []*age.X25519Identity
	for _, public := range publicKeys {
		index := findRecord(s.records, public)
		if index == -1 || s.records[index].Private == "" {
			return nil, ErrKey
		}
		key, err := parseIdentity(s.records[index])
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func (s *Store) save(records []record) error {
	if reflect.DeepEqual(s.records, records) {
		return nil
	}
	revision, err := s.writeRecords(records, s.password, s.revision)
	if err != nil {
		return err
	}
	clear(s.records)
	s.records = records
	s.revision = revision
	return nil
}

func validDetails(name, notes string) bool {
	return name != "" && utf8.RuneCountInString(name) <= 80 && utf8.RuneCountInString(notes) <= 500 &&
		!strings.ContainsAny(name, "\r\n\x00") && !strings.ContainsRune(notes, 0)
}

func validTags(tags []string) bool {
	if len(tags) > 12 {
		return false
	}
	for _, tag := range tags {
		if tag == "" || utf8.RuneCountInString(tag) > 32 || strings.ContainsAny(tag, "\x00\r\n,") {
			return false
		}
	}
	return true
}

func findRecord(records []record, public string) int {
	return slices.IndexFunc(records, func(item record) bool { return item.Public == public })
}

func identityRecord(key *age.X25519Identity) record {
	public := key.Recipient().String()
	return record{Name: defaultName(public), Public: public, Private: key.String()}
}

func parseIdentity(item record) (*age.X25519Identity, error) {
	keys, err := core.ReadIdentities(strings.NewReader(item.Private))
	if err != nil || len(keys) != 1 {
		return nil, core.ErrInvalidIdentity
	}
	return keys[0], nil
}

func defaultName(public string) string { return "Key " + fingerprint(public)[:8] }

func fingerprint(public string) string {
	sum := sha256.Sum256([]byte(public))
	return hex.EncodeToString(sum[:])
}

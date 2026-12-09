package keyring

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"keybox/core"
	"keybox/internal/platform"
	"keybox/internal/safefile"
)

var testPassword = []byte("synthetic vault master password")

func fixtureIdentity(t *testing.T) record {
	t.Helper()
	key, err := core.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	item := identityRecord(key)
	item.Name, item.Notes = "fixture contact name", "fixture confidential note"
	return item
}

func newTestVault(t *testing.T, password []byte) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "vault"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if password != nil {
		if err := store.Initialize(password); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func writeFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := safefile.Write(path, true, func(dst io.Writer) error {
		_, err := dst.Write(data)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestEncryptedVaultLockAndTamper(t *testing.T) {
	store := newTestVault(t, testPassword)
	item := fixtureIdentity(t)
	item.Tags, item.Trusted = []string{"sensitive-tag-marker"}, true
	if _, err := store.add([]record{item}); err != nil {
		t.Fatal(err)
	}
	vault := readFixture(t, store.path)
	info, err := core.Inspect(bytes.NewReader(vault))
	if err != nil || info.ScryptRecipients != 1 {
		t.Fatalf("unexpected age header: %+v %v", info, err)
	}
	assertMode(t, store.path, 0o600)
	assertNoSecrets(t, store.dir, item)
	store.Lock()
	if len(store.List()) != 0 || len(store.password) != 0 {
		t.Fatal("locked vault kept session credentials or records")
	}
	if err := store.Export(io.Discard, item.Public, true); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked export: %v", err)
	}
	if _, err := store.Identities([]string{item.Public}); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked identities: %v", err)
	}
	if err := store.Unlock([]byte("different fixture password")); !errors.Is(err, core.ErrWrongPassphrase) || len(store.List()) != 0 {
		t.Fatalf("wrong password result: %v", err)
	}
	if err := store.Unlock(testPassword); err != nil {
		t.Fatal(err)
	}
	if keys := store.List(); len(keys) != 1 || !keys[0].Trusted || keys[0].Tags[0] != item.Tags[0] {
		t.Fatal("metadata did not survive relock")
	}
	store.Lock()
	vault[len(vault)-1] ^= 1
	writeFixture(t, store.path, vault)
	if err := store.Unlock(testPassword); !errors.Is(err, ErrVault) || len(store.List()) != 0 {
		t.Fatalf("tampered vault result: %v", err)
	}
}

func assertNoSecrets(t *testing.T, dir string, item record) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	markers := append([]string{item.Private, item.Public, item.Name, item.Notes, string(testPassword)}, item.Tags...)
	for _, entry := range entries {
		if entry.Name() == "keys.lock" {
			continue
		}
		data := readFixture(t, filepath.Join(dir, entry.Name()))
		for _, marker := range markers {
			if marker != "" && bytes.Contains(data, []byte(marker)) {
				t.Fatalf("found a plaintext marker in %s", entry.Name())
			}
		}
	}
}

func TestBackupRecoveryValidatesBeforeReplacing(t *testing.T) {
	source := newTestVault(t, testPassword)
	item := fixtureIdentity(t)
	if _, err := source.add([]record{item}); err != nil {
		t.Fatal(err)
	}
	var backup bytes.Buffer
	if err := source.Backup(&backup); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(backup.Bytes(), []byte(item.Private)) {
		t.Fatal("backup exposed private key")
	}
	restored := newTestVault(t, nil)
	if err := restored.Restore(bytes.NewReader(backup.Bytes()), []byte("bad"), false); !errors.Is(err, core.ErrWrongPassphrase) {
		t.Fatalf("bad backup password result: %v", err)
	}
	if state, err := restored.State(); err != nil || state.Encrypted {
		t.Fatal("a rejected backup created a vault")
	}
	if err := restored.Restore(bytes.NewReader(backup.Bytes()), testPassword, false); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(source.List(), restored.List()) {
		t.Fatal("restored data did not match")
	}
	oldCipher := readFixture(t, restored.path)
	corrupt := bytes.Clone(backup.Bytes())
	corrupt[len(corrupt)-1] ^= 1
	if err := restored.Restore(bytes.NewReader(corrupt), testPassword, true); !errors.Is(err, ErrVault) ||
		!bytes.Equal(oldCipher, readFixture(t, restored.path)) {
		t.Fatal("corrupt backup affected the existing vault")
	}
	current := []byte("existing different master password")
	target := newTestVault(t, current)
	if err := target.Restore(bytes.NewReader(backup.Bytes()), testPassword, true); err != nil {
		t.Fatal(err)
	}
	target.Lock()
	if err := target.Unlock(current); err != nil {
		t.Fatal("restore did not preserve the unlocked vault's password")
	}

	// Replace the original vault while locked with a copy protected by a new
	// password. The original backup still requires its original password.
	var reprotected bytes.Buffer
	if err := encryptRecords(&reprotected, []record{item}, current); err != nil {
		t.Fatal(err)
	}
	source.Lock()
	if err := source.Restore(bytes.NewReader(reprotected.Bytes()), current, true); err != nil {
		t.Fatal(err)
	}
	if err := source.Restore(bytes.NewReader(backup.Bytes()), testPassword, true); err != nil {
		t.Fatalf("old backup could not be restored after reprotection: %v", err)
	}
	source.Lock()
	if err := source.Unlock(current); err != nil || !reflect.DeepEqual(source.List(), target.List()) {
		t.Fatalf("restoring the old backup changed the new vault password or records: %v", err)
	}
}

func TestP2MigrationBacksUpVerifiesAndResumes(t *testing.T) {
	item := fixtureIdentity(t)
	original, err := json.MarshalIndent([]record{item}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	store := newTestVault(t, nil)
	legacyPath := filepath.Join(store.dir, legacyName)
	backupPath := filepath.Join(store.dir, migrationBackup)
	writeFixture(t, legacyPath, original)
	if err := store.Initialize(testPassword); !errors.Is(err, ErrMigrationRequired) {
		t.Fatal("initialization may have ignored legacy data")
	}
	// Simulate an interruption after the backup was published but before
	// the active vault was created. A retry must keep the exact source.
	if err := safefile.Write(backupPath, false, func(dst io.Writer) error {
		return core.EncryptWithPassphrase(dst, bytes.NewReader(original), false, testPassword)
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate([]byte("incorrect retry password")); !errors.Is(err, ErrMigrationBackup) ||
		!bytes.Equal(original, readFixture(t, legacyPath)) {
		t.Fatal("failed retry changed the P2 original")
	}
	existingBackup := readFixture(t, backupPath)
	if err := store.Migrate(testPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("verified legacy file was not removed")
	}
	assertMode(t, backupPath, 0o600)
	assertNoSecrets(t, store.dir, item)
	cipher := readFixture(t, backupPath)
	if !bytes.Equal(cipher, existingBackup) {
		t.Fatal("resumed migration overwrote the verified backup")
	}
	plain, err := readEncrypted(bytes.NewReader(cipher), testPassword)
	if err != nil || !bytes.Equal(plain, original) {
		t.Fatal("migration backup did not preserve exact P2 bytes")
	}
	restore := newTestVault(t, nil)
	if err := restore.Restore(bytes.NewReader(cipher), testPassword, false); err != nil {
		t.Fatalf("cannot restore migration backup: %v", err)
	}

	// Model an interruption after both encrypted files were published.
	store.Lock()
	changed := bytes.Clone(original)
	changed[len(changed)-1] = ' '
	writeFixture(t, legacyPath, changed)
	if err := store.Unlock(testPassword); !errors.Is(err, ErrMigrationBackup) ||
		!bytes.Equal(changed, readFixture(t, legacyPath)) {
		t.Fatal("failed migration verification removed the source")
	}
	writeFixture(t, legacyPath, original)
	if err := store.Unlock(testPassword); err != nil {
		t.Fatalf("failed to resume a verified migration: %v", err)
	}
	assertNoSecrets(t, store.dir, item)
}

func TestMigrationInvalidBackupPreservesOriginal(t *testing.T) {
	store := newTestVault(t, nil)
	p2, err := json.Marshal([]record{fixtureIdentity(t)})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.dir, legacyName)
	writeFixture(t, path, p2)
	writeFixture(t, filepath.Join(store.dir, migrationBackup), []byte("invalid fixture backup"))
	if err := store.Migrate(testPassword); !errors.Is(err, ErrMigrationBackup) {
		t.Fatalf("unexpected migration failure: %v", err)
	}
	if !bytes.Equal(readFixture(t, path), p2) {
		t.Fatal("P2 original changed")
	}
	if state, err := store.State(); err != nil || state.Encrypted {
		t.Fatal("migration published an unverified vault")
	}
}

func TestConcurrentUpdatesAndRotation(t *testing.T) {
	store := newTestVault(t, testPassword)
	items := []record{fixtureIdentity(t), fixtureIdentity(t), fixtureIdentity(t)}
	if _, err := store.add(items); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for _, item := range items {
		workers.Go(func() {
			if err := store.UpdateDetails(item.Public, item.Name, "new note", []string{"tag"}, true); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Go(func() {
		if len(store.List()) != len(items) {
			t.Error("concurrent read returned an incomplete snapshot")
		}
	})
	workers.Wait()
	for _, key := range store.List() {
		if key.Notes != "new note" || !key.Trusted {
			t.Fatal("concurrent update was lost")
		}
	}
	old := items[0].Public
	next, err := store.Rotate(old)
	if err != nil || old == next {
		t.Fatalf("rotation failed: %v", err)
	}
	keys := store.List()
	if !keys[0].Archived || keys[len(keys)-1].Trusted || keys[len(keys)-1].Archived {
		t.Fatal("rotation did not archive the old key and reset trust for the new fingerprint")
	}
	if _, err := store.Identities([]string{old, next}); err != nil {
		t.Fatalf("archived key unavailable for decryption: %v", err)
	}
	if err := store.Delete(old); err != nil {
		t.Fatal(err)
	}
	store.Lock()
	if err := store.Unlock(testPassword); err != nil || len(store.List()) != len(items) {
		t.Fatalf("deletion or concurrent state was not persisted: %v", err)
	}
	if _, err := store.Identities([]string{old}); !errors.Is(err, ErrKey) {
		t.Fatal("deleted key still available")
	}
}

func TestKilledProcessReleasesVaultAndPersistsCiphertext(t *testing.T) {
	if dir := os.Getenv("KEYBOX_CRASH_TEST_DIR"); dir != "" {
		store, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Initialize(testPassword); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Generate(); err != nil {
			t.Fatal(err)
		}
		// Leave the replacement incomplete while the process still holds
		// the vault lock. The committed revision must survive.
		err = safefile.WriteConfirmed(store.path, store.revision, func(dst io.Writer) error {
			if _, err := io.WriteString(dst, "age-encryption.org/v1\n"); err != nil {
				return err
			}
			os.Stdout.WriteString("replacement staging\n")
			time.Sleep(time.Minute)
			return errors.New("test helper was not terminated")
		})
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "vault")
	child := exec.Command(os.Args[0], "-test.run=^TestKilledProcessReleasesVaultAndPersistsCiphertext$")
	child.Env = append(os.Environ(), "KEYBOX_CRASH_TEST_DIR="+dir)
	child.Stderr = os.Stderr
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		child.Process.Kill()
		child.Wait()
	})
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(out).ReadString('\n')
		ready <- line
	}()
	select {
	case marker := <-ready:
		if marker != "replacement staging\n" {
			t.Fatal("helper did not stage the replacement")
		}
	case <-time.After(40 * time.Second):
		t.Fatal("helper did not open the vault")
	}
	committed := readFixture(t, filepath.Join(dir, "vault.age"))
	stages, err := filepath.Glob(filepath.Join(dir, ".keybox-*"))
	if err != nil || len(stages) != 1 {
		t.Fatal("helper did not leave a replacement stage")
	}
	assertMode(t, stages[0], 0o600)
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err == nil {
		t.Fatal("expected killed child")
	}
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Unlock(testPassword); err != nil || len(store.List()) != 1 {
		t.Fatalf("cannot unlock after an abrupt exit: %v", err)
	}
	if !bytes.Equal(committed, readFixture(t, store.path)) ||
		strings.Contains(string(readFixture(t, stages[0])), "AGE-SECRET-KEY") {
		t.Fatal("crash changed the committed vault or left a plaintext stage")
	}
}

func TestOpenVaultRefusesChangedPermissionsAndReplacement(t *testing.T) {
	store := newTestVault(t, testPassword)
	if runtime.GOOS != "windows" {
		if err := os.Chmod(store.dir, 0o750); err != nil {
			t.Fatal(err)
		}
		initial := readFixture(t, store.path)
		if _, err := store.Generate(); err == nil || !bytes.Equal(initial, readFixture(t, store.path)) {
			t.Fatal("write continued after the directory became accessible to others")
		}
		if err := os.Chmod(store.dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(store.path, 0o640); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Generate(); !errors.Is(err, ErrVaultMode) {
			t.Fatalf("vault permission change not caught: %v", err)
		}
	}
	replacement := filepath.Join(store.dir, "replacement.age")
	if err := safefile.Write(replacement, false, func(dst io.Writer) error {
		return encryptRecords(dst, []record{fixtureIdentity(t)}, testPassword)
	}); err != nil {
		t.Fatal(err)
	}
	second := readFixture(t, replacement)
	if err := platform.Publish(replacement, store.path, true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Generate(); !errors.Is(err, ErrVaultChanged) ||
		!bytes.Equal(second, readFixture(t, store.path)) || len(store.List()) != 0 {
		t.Fatal("the stale session overwrote an independently replaced vault")
	}
	store.Lock()
	if err := store.Unlock(testPassword); err != nil || len(store.List()) != 1 {
		t.Fatalf("failed to reload the substituted vault: %v", err)
	}
}

func TestDecodeRecordsRequiresKeyList(t *testing.T) {
	if _, err := decodeRecords([]byte(`{"version":1}`)); !errors.Is(err, ErrVault) {
		t.Fatalf("missing key list accepted: %v", err)
	}
	if keys, err := decodeRecords([]byte(`{"version":1,"keys":null}`)); err != nil || len(keys) != 0 {
		t.Fatalf("empty P3 vault was rejected: %v", err)
	}
}

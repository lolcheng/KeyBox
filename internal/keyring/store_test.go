package keyring

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"keybox/core"
	"keybox/internal/platform"
)

func TestImportUpgradeExportAndReopen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vault")
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { store.Close() }()
	if err := store.Initialize(testPassword); err != nil {
		t.Fatal(err)
	}
	identity, err := core.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	public := identity.Recipient().String()
	if _, err := store.Import(strings.NewReader(public), false); err != nil {
		t.Fatal(err)
	}
	if store.List()[0].HasPrivate {
		t.Fatal("public import became a private key")
	}
	if err := store.Update(public, " Alice ", "Backup contact"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Import(strings.NewReader(identity.String()), true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Import(strings.NewReader(public), false); err != nil {
		t.Fatal(err)
	}
	assertMode(t, dir, 0o700)
	assertMode(t, filepath.Join(dir, "vault.age"), 0o600)
	assertMode(t, filepath.Join(dir, "keys.lock"), 0o600)
	if _, err := Open(dir); !errors.Is(err, ErrVaultBusy) {
		t.Fatalf("expected the active vault lock, got %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Unlock(testPassword); err != nil {
		t.Fatal(err)
	}
	keys := store.List()
	expected := Key{Name: "Alice", Notes: "Backup contact", Public: public,
		Fingerprint: fmt.Sprintf("%x", sha256.Sum256([]byte(public))), HasPrivate: true}
	if len(keys) != 1 || !reflect.DeepEqual(keys[0], expected) {
		t.Fatal("reopened vault has unexpected summary")
	}
	var output bytes.Buffer
	if err := store.Export(&output, public, true); err != nil {
		t.Fatal(err)
	}
	if output.String() != identity.String()+"\n" {
		t.Fatal("invalid identity export")
	}
}

func TestVaultRejectsUnsafePermissionsAndMalformedData(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vault")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("accepted exposed vault directory")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := platform.EnsurePrivateDir(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "keys.json")
	if err := os.WriteFile(path, []byte("malformed-private-marker"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("accepted exposed vault file")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, path, []byte("malformed-private-marker"))
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(testPassword); !errors.Is(err, ErrVault) || strings.Contains(err.Error(), "private-marker") {
		t.Fatal("malformed vault was accepted or disclosed input")
	}
}

func assertMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if _, err := platform.PrivateInfo(path, mode == 0o700); err != nil {
		t.Fatalf("private permissions are insufficient: %v", err)
	}
}

package cli

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keybox/core"
	"keybox/internal/platform"
)

func invoke(input []byte, args ...string) ([]byte, error) {
	var output bytes.Buffer
	err := Run(args, bytes.NewReader(input), &output)
	return output.Bytes(), err
}

func runOK(t *testing.T, input []byte, args ...string) []byte {
	t.Helper()
	output, err := invoke(input, args...)
	if err != nil {
		t.Fatalf("%s failed: %v", args[0], err)
	}
	return output
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return contents
}

func assertPrivate(t *testing.T, path string) {
	t.Helper()
	if _, err := platform.PrivateInfo(path, false); err != nil {
		t.Fatalf("file lacks private protections: %v", err)
	}
}

func TestKeyFilesAndSelfRecovery(t *testing.T) {
	dir := t.TempDir()
	alice := filepath.Join(dir, "alice.key")
	bob := filepath.Join(dir, "bob.key")
	bobPublic := filepath.Join(dir, "bob.pub")
	sender := filepath.Join(dir, "sender.key")
	senderPublic := filepath.Join(dir, "sender.pub")
	copyOfSender := filepath.Join(dir, "sender-backup.key")
	alicePublic := strings.TrimSpace(string(runOK(t, nil, "keygen", "-o", alice)))
	runOK(t, nil, "keygen", "-o", bob)
	runOK(t, nil, "keygen", "-o", sender)
	runOK(t, nil, "keyexport", "-i", bob, "-o", bobPublic)
	runOK(t, nil, "keyexport", "-i", sender, "-o", senderPublic)
	runOK(t, nil, "keyexport", "--private", "-i", sender, "-o", copyOfSender)
	if !bytes.Equal(readFile(t, sender), readFile(t, copyOfSender)) {
		t.Fatal("exported private key differs")
	}
	assertPrivate(t, alice)
	assertPrivate(t, copyOfSender)
	if out, err := invoke(nil, "keyexport", "--private", "-i", sender); err == nil || len(out) != 0 {
		t.Fatal("private key export required a file destination")
	}

	ciphertext := filepath.Join(dir, "message.age")
	message := []byte("KeyBox 文本\n")
	runOK(t, message, "encrypt", "--armor", "-r", alicePublic, "-R", bobPublic,
		"--self", senderPublic, "-o", ciphertext)
	metadata := runOK(t, nil, "inspect", ciphertext)
	if !bytes.Contains(metadata, []byte("ASCII Armor")) || !bytes.Contains(metadata, []byte("X25519=3")) ||
		bytes.Contains(metadata, message) {
		t.Fatalf("unexpected output from inspect: %q", metadata)
	}
	for _, identity := range []string{alice, bob, copyOfSender} {
		got := runOK(t, nil, "decrypt", "-i", identity, ciphertext)
		if !bytes.Equal(got, message) {
			t.Fatal("recipient could not recover message")
		}
	}
}

func TestFileEncryptAndDecryptProtectExistingOutput(t *testing.T) {
	dir := t.TempDir()
	identity := filepath.Join(dir, "owner.key")
	publicKey := strings.TrimSpace(string(runOK(t, nil, "keygen", "-o", identity)))
	source := filepath.Join(dir, "source.bin")
	ciphertext := filepath.Join(dir, "sealed.age")
	restored := filepath.Join(dir, "restored.bin")
	contents := []byte{0xff, 0x00, 0x01, 0xc0, 0x80}
	if err := os.WriteFile(source, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	runOK(t, nil, "encrypt", "-r", publicKey, "-o", ciphertext, source)
	if _, err := invoke(nil, "encrypt", "-r", publicKey, "-o", ciphertext, source); !errors.Is(err, errOutputExists) {
		t.Fatalf("expected existing output error, got %v", err)
	}
	if _, err := invoke(nil, "keygen", "-o", identity); !errors.Is(err, errOutputExists) {
		t.Fatalf("expected existing key error, got %v", err)
	}
	previous := []byte("existing content")
	if err := os.WriteFile(restored, previous, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke(nil, "decrypt", "-i", identity, "-o", restored, ciphertext); !errors.Is(err, errOutputExists) {
		t.Fatalf("expected existing output error, got %v", err)
	}
	if !bytes.Equal(readFile(t, restored), previous) {
		t.Fatal("existing output was changed")
	}
	runOK(t, nil, "decrypt", "--force", "-i", identity, "-o", restored, ciphertext)
	assertPrivate(t, restored)
	if !bytes.Equal(readFile(t, restored), contents) {
		t.Fatal("restored binary file differs")
	}
}

func TestTamperedCiphertextPublishesNoPlaintext(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	identity := filepath.Join(dir, "owner.key")
	publicKey := strings.TrimSpace(string(runOK(t, nil, "keygen", "-o", identity)))
	payload := bytes.Repeat([]byte("payload"), 24_000)
	ciphertext := runOK(t, payload, "encrypt", "-r", publicKey)
	ciphertext[len(ciphertext)-1] ^= 1

	restored := filepath.Join(dir, "restored.bin")
	if _, err := invoke(ciphertext, "decrypt", "-i", identity, "-o", restored); !errors.Is(err, core.ErrInvalidCiphertext) {
		t.Fatalf("expected invalid ciphertext, got %v", err)
	}
	if _, err := os.Lstat(restored); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("decryption failure published an output file")
	}
	previous := []byte("keep this file")
	if err := os.WriteFile(restored, previous, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke(ciphertext, "decrypt", "-i", identity, "--force", "-o", restored); !errors.Is(err, core.ErrInvalidCiphertext) {
		t.Fatalf("expected invalid ciphertext, got %v", err)
	}
	if !bytes.Equal(readFile(t, restored), previous) {
		t.Fatal("decryption failure replaced an existing output file")
	}
	if out, err := invoke(ciphertext, "decrypt", "-i", identity); !errors.Is(err, core.ErrInvalidCiphertext) || len(out) != 0 {
		t.Fatalf("decryption failure wrote %d bytes to stdout, error %v", len(out), err)
	}
	assertNoTempFiles(t, dir)
}

func TestOutputCreatedDuringWriteIsPreserved(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "target")
	err := writeFile(outputOptions{path: path}, func(dst io.Writer) error {
		if _, err := io.WriteString(dst, "staged result"); err != nil {
			return err
		}
		return os.WriteFile(path, []byte("concurrent result"), 0o600)
	})
	if !errors.Is(err, errOutputExists) {
		t.Fatalf("expected existing output error, got %v", err)
	}
	if string(readFile(t, path)) != "concurrent result" {
		t.Fatal("concurrently created file was replaced")
	}
	assertNoTempFiles(t, dir)
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".keybox-") {
			t.Fatal("temporary output was left behind")
		}
	}
}

func TestInvalidArgumentsDoNotEchoSecrets(t *testing.T) {
	for _, args := range [][]string{
		{"encrypt", "--passphrase=secret-marker"},
		{"decrypt", "--secret-marker"},
		{"encrypt", "-r", "secret-marker"},
		{"decrypt", "-i", filepath.Join(t.TempDir(), "secret-marker")},
		{"keyexport", "-i", "secret-marker"},
		{"inspect", "secret-marker"},
		{"secret-marker"},
	} {
		out, err := invoke(nil, args...)
		if err == nil || strings.Contains(err.Error(), "secret-marker") || len(out) != 0 {
			t.Fatal("command error exposed input or unexpectedly wrote to stdout")
		}
	}
}

func TestCLIHelpAndModeValidation(t *testing.T) {
	if help := runOK(t, nil, "encrypt", "-h"); !bytes.Contains(help, []byte("passphrase")) {
		t.Fatal("encryption help lacks passphrase option")
	}
	for _, args := range [][]string{
		{"encrypt", "--passphrase", "-r", "unknown-key"},
		{"encrypt", "--passphrase", "--self", "unknown-key"},
		{"decrypt", "--passphrase", "-i", "unknown-key"},
		{"encrypt"}, {"decrypt"}, {"keygen", "-o", "-"},
	} {
		if _, err := invoke(nil, args...); err == nil {
			t.Fatal("invalid mode accepted")
		}
	}
}

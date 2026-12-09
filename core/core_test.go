package core_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"filippo.io/age/armor"

	"keybox/core"
)

func newKey(t *testing.T) *age.X25519Identity {
	t.Helper()
	key, err := core.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func seal(t *testing.T, plaintext []byte, armored bool, recipients ...*age.X25519Recipient) []byte {
	t.Helper()
	var encrypted bytes.Buffer
	if err := core.EncryptToRecipients(&encrypted, bytes.NewReader(plaintext), armored, recipients...); err != nil {
		t.Fatal(err)
	}
	return encrypted.Bytes()
}

func assertDecrypted(t *testing.T, encrypted, expected []byte, keys ...*age.X25519Identity) {
	t.Helper()
	var got bytes.Buffer
	if err := core.DecryptWithIdentities(&got, bytes.NewReader(encrypted), keys...); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), expected) {
		t.Fatal("plaintext differs")
	}
}

func TestX25519KeyImportExportAndRoundTrip(t *testing.T) {
	key := newKey(t)
	var private, public strings.Builder
	private.WriteString("# age identity file\n\n")
	if err := core.WriteIdentity(&private, key); err != nil {
		t.Fatal(err)
	}
	public.WriteString("# age recipients file\r\n\r\n")
	if err := core.WriteRecipient(&public, key.Recipient()); err != nil {
		t.Fatal(err)
	}
	identities, err := core.ReadIdentities(strings.NewReader(private.String()))
	if err != nil {
		t.Fatal(err)
	}
	recipients, err := core.ReadRecipients(strings.NewReader(public.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(identities) != 1 || len(recipients) != 1 ||
		identities[0].Recipient().String() != recipients[0].String() {
		t.Fatal("imported key pair does not match")
	}
	plaintext := []byte("你好，KeyBox\n")
	encrypted := seal(t, plaintext, false, recipients...)
	assertDecrypted(t, encrypted, plaintext, identities...)
}

func TestMultipleRecipientsAndSenderRecovery(t *testing.T) {
	alice, bob, sender := newKey(t), newKey(t), newKey(t)
	plaintext := []byte("one payload for three recipients")
	encrypted := seal(t, plaintext, false, alice.Recipient(), bob.Recipient(), sender.Recipient())
	for _, entry := range []struct {
		name string
		key  *age.X25519Identity
	}{{"Alice", alice}, {"Bob", bob}, {"Sender", sender}} {
		t.Run(entry.name, func(t *testing.T) {
			assertDecrypted(t, encrypted, plaintext, entry.key)
		})
	}
	assertDecrypted(t, encrypted, plaintext, newKey(t), bob)
}

func TestWrongPrivateKey(t *testing.T) {
	encrypted := seal(t, []byte("protected"), false, newKey(t).Recipient())
	var got bytes.Buffer
	err := core.DecryptWithIdentities(&got, bytes.NewReader(encrypted), newKey(t))
	if !errors.Is(err, core.ErrNoMatchingKey) || got.Len() != 0 {
		t.Fatalf("got error %v and %d output bytes", err, got.Len())
	}
}

func TestScryptRoundTrip(t *testing.T) {
	passphrase := []byte("test-only passphrase")
	payload := []byte{0x00, 0xff, 0x0a, 0xc0, 0xfe}
	var encrypted bytes.Buffer
	if err := core.EncryptWithPassphrase(&encrypted, bytes.NewReader(payload), true, passphrase); err != nil {
		t.Fatal(err)
	}
	info, err := core.Inspect(bytes.NewReader(encrypted.Bytes()))
	if err != nil || !info.Armored || info.ScryptRecipients != 1 || info.X25519Recipients != 0 {
		t.Fatalf("unexpected passphrase metadata: %+v, %v", info, err)
	}
	t.Run("CorrectPassphrase", func(t *testing.T) {
		var got bytes.Buffer
		if err := core.DecryptWithPassphrase(&got, bytes.NewReader(encrypted.Bytes()), passphrase); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Bytes(), payload) {
			t.Fatal("plaintext differs")
		}
	})
	t.Run("WrongPassphrase", func(t *testing.T) {
		var got bytes.Buffer
		err := core.DecryptWithPassphrase(&got, bytes.NewReader(encrypted.Bytes()), []byte("incorrect"))
		if !errors.Is(err, core.ErrWrongPassphrase) || got.Len() != 0 {
			t.Fatalf("got error %v and %d output bytes", err, got.Len())
		}
	})
	t.Run("EmptyPassphrase", func(t *testing.T) {
		if err := core.EncryptWithPassphrase(io.Discard, bytes.NewReader(payload), false, nil); !errors.Is(err, core.ErrEmptyPassphrase) {
			t.Fatalf("unexpected error: %v", err)
		}
		if err := core.DecryptWithPassphrase(io.Discard, bytes.NewReader(encrypted.Bytes()), nil); !errors.Is(err, core.ErrEmptyPassphrase) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestArmorRoundTrip(t *testing.T) {
	key := newKey(t)
	plaintext := []byte("Herzlich willkommen，欢迎\n")
	encrypted := seal(t, plaintext, true, key.Recipient())
	if !bytes.HasPrefix(encrypted, []byte(armor.Header+"\n")) ||
		!bytes.HasSuffix(encrypted, []byte(armor.Footer+"\n")) {
		t.Fatal("expected standard ASCII Armor")
	}
	assertDecrypted(t, encrypted, plaintext, key)
	pasted := append([]byte("\r\n \r\n"), bytes.ReplaceAll(encrypted, []byte("\n"), []byte("\r\n"))...)
	assertDecrypted(t, pasted, plaintext, key)
}

func TestCiphertextTampering(t *testing.T) {
	key := newKey(t)
	plaintext := bytes.Repeat([]byte("chunk"), 40_000)
	original := seal(t, plaintext, false, key.Recipient())
	headerMAC := bytes.Index(original, []byte("\n--- ")) + len("\n--- ")
	for _, tc := range []struct {
		name   string
		damage func([]byte) []byte
	}{
		{"HeaderMAC", func(data []byte) []byte {
			if data[headerMAC] == 'A' {
				data[headerMAC] = 'B'
			} else {
				data[headerMAC] = 'A'
			}
			return data
		}},
		{"LastChunk", func(data []byte) []byte { data[len(data)-1] ^= 1; return data }},
		{"Truncation", func(data []byte) []byte { return data[:len(data)-1] }},
		{"TrailingBytes", func(data []byte) []byte { return append(data, 0x01) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := core.DecryptWithIdentities(io.Discard, bytes.NewReader(tc.damage(bytes.Clone(original))), key)
			if !errors.Is(err, core.ErrInvalidCiphertext) {
				t.Fatalf("expected invalid ciphertext, got %v", err)
			}
		})
	}
	t.Run("TrailingArmorData", func(t *testing.T) {
		armored := append(seal(t, plaintext, true, key.Recipient()), 'x')
		err := core.DecryptWithIdentities(io.Discard, bytes.NewReader(armored), key)
		if !errors.Is(err, core.ErrInvalidCiphertext) {
			t.Fatalf("expected invalid ciphertext, got %v", err)
		}
	})
}

func TestFileRoundTrip(t *testing.T) {
	key := newKey(t)
	for _, test := range []struct {
		name string
		size int64
	}{
		{"Empty", 0},
		{"Binary", 64*1024 + 13},
		{"Large64MiB", 64 << 20},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "source.bin")
			encrypted := filepath.Join(dir, "cipher.age")
			restored := filepath.Join(dir, "restored.bin")
			fixture := make([]byte, 32*1024)
			for i := range fixture {
				fixture[i] = byte(i)
			}
			writeTestFile(t, source, func(dst io.Writer) error {
				remaining := test.size
				for remaining > 0 {
					block := fixture[:min(int64(len(fixture)), remaining)]
					if _, err := dst.Write(block); err != nil {
						return err
					}
					remaining -= int64(len(block))
				}
				return nil
			})
			input := openTestFile(t, source)
			writeTestFile(t, encrypted, func(dst io.Writer) error {
				return core.EncryptToRecipients(dst, input, false, key.Recipient())
			})
			ciphertext := openTestFile(t, encrypted)
			writeTestFile(t, restored, func(dst io.Writer) error {
				return core.DecryptWithIdentities(dst, ciphertext, key)
			})
			if hashFile(t, source) != hashFile(t, restored) {
				t.Fatal("restored file hash differs")
			}
		})
	}
}

func openTestFile(t *testing.T, path string) *os.File {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	return file
}

func writeTestFile(t *testing.T, path string, write func(io.Writer) error) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := write(file); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func hashFile(t *testing.T, path string) [sha256.Size]byte {
	t.Helper()
	hash := sha256.New()
	if _, err := io.Copy(hash, openTestFile(t, path)); err != nil {
		t.Fatal(err)
	}
	return [sha256.Size]byte(hash.Sum(nil))
}

func TestInspect(t *testing.T) {
	key := newKey(t)
	for _, armored := range []bool{false, true} {
		encrypted := seal(t, []byte("text"), armored, key.Recipient(), newKey(t).Recipient())
		info, err := core.Inspect(bytes.NewReader(encrypted))
		if err != nil || info.Version != "age-encryption.org/v1" || info.Armored != armored ||
			info.X25519Recipients != 2 || info.ScryptRecipients != 0 {
			t.Fatalf("unexpected metadata: %+v, %v", info, err)
		}
	}
	malformed := "age-encryption.org/v1\n-> secret-marker\n--- secret-marker\n"
	if _, err := core.Inspect(strings.NewReader(malformed)); !errors.Is(err, core.ErrInvalidCiphertext) {
		t.Fatalf("unexpected error: %v", err)
	}
}

type failingIO struct{}

func (failingIO) Read([]byte) (int, error)  { return 0, errors.New("secret marker") }
func (failingIO) Write([]byte) (int, error) { return 0, errors.New("secret marker") }

func TestIOAndKeyErrorsAreRedacted(t *testing.T) {
	key := newKey(t)
	encrypted := seal(t, []byte("data"), false, key.Recipient())
	for _, test := range []struct {
		got  error
		want error
	}{
		{core.EncryptToRecipients(io.Discard, failingIO{}, false, key.Recipient()), core.ErrReadInput},
		{core.EncryptToRecipients(failingIO{}, strings.NewReader("data"), true, key.Recipient()), core.ErrWriteOutput},
		{core.DecryptWithIdentities(failingIO{}, bytes.NewReader(encrypted), key), core.ErrWriteOutput},
		{core.WriteIdentity(failingIO{}, key), core.ErrWriteOutput},
	} {
		if !errors.Is(test.got, test.want) || strings.Contains(test.got.Error(), "secret marker") {
			t.Fatalf("expected %v, got %v", test.want, test.got)
		}
	}
	if _, err := core.ParseRecipient(key.String()); !errors.Is(err, core.ErrInvalidRecipient) ||
		strings.Contains(err.Error(), key.String()) {
		t.Fatal("invalid recipient error was incorrect or exposed a private key")
	}
	if _, err := core.ReadIdentities(strings.NewReader("AGE-SECRET-KEY-1SECRET-MARKER")); !errors.Is(err, core.ErrInvalidIdentity) ||
		strings.Contains(err.Error(), "SECRET-MARKER") {
		t.Fatal("invalid identity error was incorrect or exposed input")
	}
}

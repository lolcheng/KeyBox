package platform

import (
	"errors"
	"os/exec"
	"testing"
)

func TestPrivateFileRejectsDarwinExtendedACL(t *testing.T) {
	file, err := CreatePrivateTemp(t.TempDir(), ".fixture-")
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := PrivateInfo(file.Name(), false); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/bin/chmod", "+a", "everyone allow read", file.Name()).CombinedOutput(); err != nil {
		t.Fatalf("add a test ACL: %v (%s)", err, out)
	}
	if _, err := PrivateInfo(file.Name(), false); !errors.Is(err, ErrProtection) {
		t.Fatalf("extended ACL returned %v", err)
	}
}

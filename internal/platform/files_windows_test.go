package platform

import (
	"errors"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestPrivateFileRejectsAnExtraWindowsACLGrant(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vault")
	if err := EnsurePrivateDir(dir); err != nil {
		t.Fatal(err)
	}
	file, err := CreatePrivateTemp(dir, ".fixture-")
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := PrivateInfo(file.Name(), false); err != nil {
		t.Fatal(err)
	}
	sid, err := userSID()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + sid.String() + ")(A;;FR;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(file.Name(), windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := PrivateInfo(file.Name(), false); !errors.Is(err, ErrProtection) {
		t.Fatalf("broadened ACL returned %v", err)
	}
}

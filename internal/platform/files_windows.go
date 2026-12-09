package platform

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const sharedFiles = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE

func ConfigDir() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
}

// A handle's Stat records the file ID immediately. A Windows path Stat may
// resolve the ID later, after the user-confirmed path has been replaced.
func FileVersion(path string) (os.FileInfo, error) {
	handle, err := openHandle(path, windows.FILE_READ_ATTRIBUTES, sharedFiles, windows.OPEN_EXISTING, nil)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(handle), path)
	defer file.Close()
	return file.Stat()
}

func userSID() (*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return user.User.Sid, nil
}

func privateAttributes(directory bool) (*windows.SecurityAttributes, error) {
	sid, err := userSID()
	if err != nil {
		return nil, err
	}
	flags := ""
	if directory {
		flags = "OICI"
	}
	owner := sid.String()
	sd, err := windows.SecurityDescriptorFromString("O:" + owner + "D:P(A;" + flags + ";FA;;;" + owner + ")(A;" + flags + ";FA;;;SY)")
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

func EnsurePrivateDir(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attributes, err := privateAttributes(true)
	if err != nil {
		return err
	}
	if err := windows.CreateDirectory(name, attributes); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	_, err = PrivateInfo(path, true)
	return err
}

// Open a reparse point itself, so it can be refused before reading or writing.
func openHandle(path string, access, share, creation uint32, attributes *windows.SecurityAttributes) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return windows.CreateFile(name, access, share, attributes, creation,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
}

func checkPrivateHandle(handle windows.Handle, directory bool) error {
	var data windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &data); err != nil ||
		data.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		(data.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory {
		return ErrProtection
	}
	var flags uint32
	if err := windows.GetVolumeInformationByHandle(handle, nil, 0, nil, nil, &flags, nil, 0); err != nil ||
		flags&windows.FILE_PERSISTENT_ACLS == 0 {
		return ErrProtection
	}
	user, err := userSID()
	if err != nil {
		return ErrProtection
	}
	sd, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return ErrProtection
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !owner.Equals(user) {
		return ErrProtection
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		return ErrProtection
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount == 0 {
		return ErrProtection
	}
	ownerAllowed := false
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return ErrProtection
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		switch {
		case sid.Equals(user):
			ownerAllowed = true
		case !sid.IsWellKnown(windows.WinLocalSystemSid):
			return ErrProtection
		}
	}
	if !ownerAllowed {
		return ErrProtection
	}
	return nil
}

func openProtected(path string, directory bool) (*os.File, error) {
	handle, err := openHandle(path, windows.GENERIC_READ|windows.READ_CONTROL, sharedFiles, windows.OPEN_EXISTING, nil)
	if err != nil {
		return nil, err
	}
	if err := checkPrivateHandle(handle, directory); err != nil {
		windows.CloseHandle(handle)
		return nil, err
	}
	return os.NewFile(uintptr(handle), path), nil
}

func CreatePrivateTemp(dir, prefix string) (*os.File, error) {
	if dir == "" {
		dir = os.TempDir()
	}
	attributes, err := privateAttributes(false)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, prefix+rand.Text())
	handle, err := openHandle(path, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.READ_CONTROL,
		sharedFiles, windows.CREATE_NEW, attributes)
	if err != nil {
		return nil, err
	}
	if err := checkPrivateHandle(handle, false); err != nil {
		windows.CloseHandle(handle)
		os.Remove(path)
		return nil, err
	}
	return os.NewFile(uintptr(handle), path), nil
}

func OpenLock(path string) (*os.File, error) {
	attributes, err := privateAttributes(false)
	if err != nil {
		return nil, err
	}
	handle, err := openHandle(path, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.READ_CONTROL,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, windows.OPEN_ALWAYS, attributes)
	if err != nil {
		return nil, err
	}
	if err := checkPrivateHandle(handle, false); err != nil {
		windows.CloseHandle(handle)
		return nil, err
	}
	if err := windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0, 1, 0, &windows.Overlapped{}); err != nil {
		windows.CloseHandle(handle)
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, ErrLockBusy
		}
		return nil, err
	}
	return os.NewFile(uintptr(handle), path), nil
}

func Publish(stage, path string, replace bool) error {
	src, err := windows.UTF16PtrFromString(stage)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	flags := uint32(windows.MOVEFILE_WRITE_THROUGH)
	if replace {
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	}
	return windows.MoveFileEx(src, dst, flags)
}

func SyncDirectory(path string) error {
	// Windows commits with MoveFileEx and write-through. A POSIX directory
	// fsync is not available, so recheck protection at the boundary.
	_, err := PrivateInfo(path, true)
	return err
}

func OpenSelectedFile(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrProtection
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, ErrProtection
	}
	return file, nil
}

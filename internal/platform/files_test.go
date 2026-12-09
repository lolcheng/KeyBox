package platform

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateStagePublishAndNoClobber(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := EnsurePrivateDir(dir); err != nil {
		t.Fatal(err)
	}
	stage := func(contents string) string {
		t.Helper()
		file, err := CreatePrivateTemp(dir, ".stage-")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.WriteString(contents); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		return file.Name()
	}
	path := filepath.Join(dir, "destination")
	if err := Publish(stage("first"), path, false); err != nil {
		t.Fatal(err)
	}
	next := stage("second")
	if err := Publish(next, path, false); !os.IsExist(err) {
		t.Fatalf("no-replace commit returned %v", err)
	}
	read := func(want string) {
		t.Helper()
		if _, err := PrivateInfo(path, false); err != nil {
			t.Fatal(err)
		}
		contents, err := os.ReadFile(path)
		if err != nil || string(contents) != want {
			t.Fatalf("read %q, %v; want %q", contents, err, want)
		}
	}
	read("first")
	before, err := FileVersion(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Publish(next, path, true); err != nil {
		t.Fatal(err)
	}
	read("second")
	after, err := FileVersion(path)
	if err != nil || os.SameFile(before, after) {
		t.Fatalf("replacement version was not detected: %v", err)
	}
	if err := SyncDirectory(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := PrivateInfo(filepath.Join(dir, "missing"), false); !os.IsNotExist(err) {
		t.Fatalf("missing private file: %v, want %v", err, fs.ErrNotExist)
	}
}

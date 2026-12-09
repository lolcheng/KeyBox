package platform

import (
	"context"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestPortalPathRequiresLocalFileURI(t *testing.T) {
	path, err := localPortalPath("file:///tmp/KeyBox%20file.age")
	if err != nil || path != "/tmp/KeyBox file.age" {
		t.Fatalf("selection = %q, %v", path, err)
	}
	for _, raw := range []string{"smb://server/file.age", "file://server/home/file.age", "file:relative.age", "file:///tmp?query=1"} {
		if _, err := localPortalPath(raw); err == nil {
			t.Fatalf("accepted unsupported selection %q", raw)
		}
	}
}

func TestPortalIgnoresUnrelatedSignalsWhileWaiting(t *testing.T) {
	handle := dbus.ObjectPath(portalPath + "/request/1_20/test")
	signals := make(chan *dbus.Signal, 2)
	signals <- &dbus.Signal{Path: "/org/freedesktop/DBus", Name: "org.freedesktop.DBus.NameAcquired"}
	signals <- &dbus.Signal{Path: handle, Name: requestAPI + ".Response", Body: []any{
		uint32(0), map[string]dbus.Variant{"uris": dbus.MakeVariant([]string{"file:///tmp/candidate.age"})},
	}}
	ctx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if path, err := waitPortalSelection(ctx, handle, signals); err != nil || path != "/tmp/candidate.age" {
		t.Fatalf("selection = %q, %v", path, err)
	}
}

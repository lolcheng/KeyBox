package platform

import (
	"context"
	"crypto/rand"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	portalService = "org.freedesktop.portal.Desktop"
	portalPath    = "/org/freedesktop/portal/desktop"
	requestAPI    = "org.freedesktop.portal.Request"
)

type portalPattern struct {
	Kind uint32
	Glob string
}

type portalFilter struct {
	Name     string
	Patterns []portalPattern
}

func ChooseFile(ctx context.Context, choice FileChoice) (string, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return "", ErrPickerUnavailable
	}
	defer conn.Close()
	names := conn.Names()
	if len(names) == 0 || !strings.HasPrefix(names[0], ":") {
		return "", ErrPickerUnavailable
	}
	token := "keybox_" + rand.Text()
	sender := strings.ReplaceAll(names[0][1:], ".", "_")
	expected := dbus.ObjectPath(portalPath + "/request/" + sender + "/" + token)
	signals := make(chan *dbus.Signal, 4)
	conn.Signal(signals)
	if err := conn.AddMatchSignalContext(ctx, dbus.WithMatchInterface(requestAPI),
		dbus.WithMatchMember("Response"), dbus.WithMatchObjectPath(expected)); err != nil {
		return "", ErrPickerUnavailable
	}

	method := "OpenFile"
	options := map[string]dbus.Variant{
		"handle_token": dbus.MakeVariant(token),
		"modal":        dbus.MakeVariant(true),
	}
	if choice.Save {
		method = "SaveFile"
		if choice.Suggestion != "" {
			options["current_name"] = dbus.MakeVariant(filepath.Base(choice.Suggestion))
		}
	}
	if label, patterns, ok := strings.Cut(choice.Filter, "|"); ok {
		filter := portalFilter{Name: strings.TrimSpace(label)}
		for _, pattern := range strings.Fields(patterns) {
			filter.Patterns = append(filter.Patterns, portalPattern{Glob: pattern})
		}
		if len(filter.Patterns) > 0 {
			options["filters"] = dbus.MakeVariant([]portalFilter{filter,
				{Name: "All files", Patterns: []portalPattern{{Glob: "*"}}}})
		}
	}
	setup, done := context.WithTimeout(ctx, 5*time.Second)
	defer done()
	var handle dbus.ObjectPath
	call := conn.Object(portalService, portalPath).
		CallWithContext(setup, "org.freedesktop.portal.FileChooser."+method, 0, "", choice.Title, options)
	if call.Store(&handle) != nil || handle != expected {
		if handle.IsValid() {
			closePortalRequest(conn, handle)
		} else if setup.Err() != nil {
			closePortalRequest(conn, expected)
		}
		return "", ErrPickerUnavailable
	}
	path, err := waitPortalSelection(ctx, handle, signals)
	if ctx.Err() != nil {
		closePortalRequest(conn, handle)
	}
	return path, err
}

func waitPortalSelection(ctx context.Context, handle dbus.ObjectPath, signals <-chan *dbus.Signal) (string, error) {
	for {
		select {
		case <-ctx.Done():
			return "", nil
		case signal, open := <-signals:
			if !open {
				return "", ErrPickerUnavailable
			}
			// A private D-Bus connection can still receive unicast signals,
			// such as NameAcquired, outside the broadcast match rule.
			if signal == nil || signal.Path != handle || signal.Name != requestAPI+".Response" {
				continue
			}
			return portalSelection(ctx, signal.Body)
		}
	}
}

func portalSelection(ctx context.Context, body []any) (string, error) {
	if len(body) != 2 {
		return "", ErrPickerUnavailable
	}
	status, ok := body[0].(uint32)
	if !ok || status > 1 {
		return "", ErrPickerUnavailable
	}
	if status == 1 || ctx.Err() != nil {
		return "", nil
	}
	results, ok := body[1].(map[string]dbus.Variant)
	if !ok {
		return "", ErrPickerUnavailable
	}
	uris, ok := results["uris"].Value().([]string)
	if !ok || len(uris) != 1 {
		return "", ErrPickerUnavailable
	}
	return localPortalPath(uris[0])
}

func closePortalRequest(conn *dbus.Conn, handle dbus.ObjectPath) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = conn.Object(portalService, handle).CallWithContext(ctx, requestAPI+".Close", 0).Err
}

func localPortalPath(raw string) (string, error) {
	uri, err := url.Parse(raw)
	if err != nil || uri.Scheme != "file" || (uri.Host != "" && uri.Host != "localhost") ||
		uri.User != nil || uri.RawQuery != "" || uri.Fragment != "" || !filepath.IsAbs(uri.Path) {
		return "", ErrPickerUnavailable
	}
	return uri.Path, nil
}

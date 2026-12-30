//go:build linux && !android

package credential

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSecretServiceBackendFailuresGeneric(t *testing.T) {
	dir := t.TempDir()
	bin := dir + "/fail"
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 2\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	b := &secretServiceBackend{bin: bin, gdbus: bin, timeout: time.Second}
	if _, ok, err := b.Get("s", "a"); !errors.Is(err, ErrBackendFailed) || ok {
		t.Fatalf("Get err=%v ok=%v, want ErrBackendFailed", err, ok)
	}
	if err := b.Put("s", "a", "leaked-secret-X"); !errors.Is(err, ErrBackendFailed) {
		t.Fatalf("Put err=%v, want ErrBackendFailed", err)
	} else if strings.Contains(err.Error(), "leaked-secret-X") {
		t.Fatalf("Put error leaked secret: %v", err)
	}
	if err := b.Delete("s", "a"); !errors.Is(err, ErrBackendFailed) {
		t.Fatalf("Delete err=%v, want ErrBackendFailed", err)
	}
	if _, err := b.List("s"); !errors.Is(err, ErrBackendFailed) {
		t.Fatalf("List err=%v, want ErrBackendFailed", err)
	}
}

func TestParseGDBusSecretListOutput(t *testing.T) {
	paths := parseGDBusObjectPaths("([objectpath '/org/freedesktop/secrets/collection/login/231', '/org/freedesktop/secrets/collection/login/232'], @ao [])")
	if len(paths) != 2 || paths[0] != "/org/freedesktop/secrets/collection/login/231" || paths[1] != "/org/freedesktop/secrets/collection/login/232" {
		t.Fatalf("paths = %v", paths)
	}
	if got := parseGDBusObjectPaths("([], @ao [])"); len(got) != 0 {
		t.Fatalf("empty paths = %v", got)
	}
	account, ok := parseGDBusAccount("(<{'account': 'AAAA', 'service': 'castui-credentials'}>,)")
	if !ok || account != "AAAA" {
		t.Fatalf("account = %q ok=%v", account, ok)
	}
	if _, ok := parseGDBusAccount("(<{'service': 'x'}>,)"); ok {
		t.Fatal("missing account parsed as present")
	}
}

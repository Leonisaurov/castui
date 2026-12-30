package credential

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/remote"
)

func TestMemoryLifecycle(t *testing.T) {
	m := NewMemory()
	if v, ok, err := m.Get("dev1", "lg-ssap"); err != nil || ok || v != "" {
		t.Fatalf("empty Get = %q, %v, %v", v, ok, err)
	}
	if err := m.Put("dev1", "lg-ssap", "client-key-A"); err != nil {
		t.Fatal(err)
	}
	if err := m.Put("dev1", "androidtv-adb", "other"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := m.Get("dev1", "lg-ssap"); err != nil || !ok || v != "client-key-A" {
		t.Fatalf("Get = %q, %v, %v", v, ok, err)
	}
	// Stored-but-empty is distinct from absent.
	if err := m.Put("dev2", "lg-ssap", ""); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := m.Get("dev2", "lg-ssap"); err != nil || !ok || v != "" {
		t.Fatalf("stored empty Get = %q, %v, %v", v, ok, err)
	}
	if err := m.Delete("dev1", "lg-ssap"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := m.Get("dev1", "lg-ssap"); ok {
		t.Fatal("deleted entry still present")
	}
	if err := m.DeleteAllForDevice("dev1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := m.Get("dev1", "androidtv-adb"); ok {
		t.Fatal("DeleteAllForDevice left another protocol")
	}
	if _, ok, _ := m.Get("dev2", "lg-ssap"); !ok {
		t.Fatal("DeleteAllForDevice removed another device")
	}
}

func TestMemoryInvalidKeys(t *testing.T) {
	m := NewMemory()
	if _, _, err := m.Get("", "lg-ssap"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("Get empty device err = %v", err)
	}
	if err := m.Put("dev", "", "x"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("Put empty protocol err = %v", err)
	}
	if err := m.DeleteAllForDevice(""); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("DeleteAllForDevice err = %v", err)
	}
}

func TestCleanupHook(t *testing.T) {
	if CleanupHook(nil) != nil {
		t.Fatal("nil provider must yield nil hook")
	}
	m := NewMemory()
	_ = m.Put("dev1", "lg-ssap", "k")
	h := CleanupHook(m)
	h("dev1")
	if _, ok, _ := m.Get("dev1", "lg-ssap"); ok {
		t.Fatal("hook did not delete credentials")
	}
	var p remote.CredentialProvider = m
	_ = p
}

type fakeBackend struct {
	mu      sync.Mutex
	service map[string]map[string]string
	fail    error
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{service: map[string]map[string]string{}}
}

func (f *fakeBackend) Get(service, account string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return "", false, f.fail
	}
	v, ok := f.service[service][account]
	return v, ok, nil
}

func (f *fakeBackend) Put(service, account, secret string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	if f.service[service] == nil {
		f.service[service] = map[string]string{}
	}
	f.service[service][account] = secret
	return nil
}

func (f *fakeBackend) Delete(service, account string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	delete(f.service[service], account)
	return nil
}

func (f *fakeBackend) List(service string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return nil, f.fail
	}
	out := make([]string, 0, len(f.service[service]))
	for account := range f.service[service] {
		out = append(out, account)
	}
	return out, nil
}

func TestPersistentProviderLifecycle(t *testing.T) {
	b := newFakeBackend()
	p, err := NewPersistent(b)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok, err := p.Get("dev:1", "lg-ssap"); err != nil || ok || v != "" {
		t.Fatalf("empty Get = %q, %v, %v", v, ok, err)
	}
	if err := p.Put("dev:1", "lg-ssap", "client-key-A"); err != nil {
		t.Fatal(err)
	}
	if err := p.Put("dev:1", "androidtv-adb", "other"); err != nil {
		t.Fatal(err)
	}
	if err := p.Put("dev:2", "lg-ssap", "client-key-B"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := p.Get("dev:1", "lg-ssap"); err != nil || !ok || v != "client-key-A" {
		t.Fatalf("Get = %q, %v, %v", v, ok, err)
	}
	for service, accounts := range b.service {
		if service != ServiceName {
			t.Fatalf("unexpected service %q", service)
		}
		for account, secret := range accounts {
			if strings.Contains(account, "dev:1") || strings.Contains(account, "lg-ssap") {
				t.Fatalf("account name not opaque: %q", account)
			}
			if secret == "" {
				t.Fatal("secret missing in backend")
			}
		}
	}
	if err := p.DeleteAllForDevice("dev:1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := p.Get("dev:1", "lg-ssap"); ok {
		t.Fatal("DeleteAllForDevice left lg credential")
	}
	if _, ok, _ := p.Get("dev:1", "androidtv-adb"); ok {
		t.Fatal("DeleteAllForDevice left adb credential")
	}
	if _, ok, _ := p.Get("dev:2", "lg-ssap"); !ok {
		t.Fatal("DeleteAllForDevice removed another device")
	}
}

func TestPersistentNoFallbackAndGenericErrors(t *testing.T) {
	if _, err := NewPersistent(nil); !errors.Is(err, ErrBackendUnavailable) {
		t.Fatalf("nil backend err = %v, want ErrBackendUnavailable", err)
	}
	b := newFakeBackend()
	b.fail = errors.New("backend leaked secret-K9")
	p, err := NewPersistent(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Get("dev", "lg-ssap"); !errors.Is(err, ErrBackendFailed) {
		t.Fatalf("Get err = %v, want ErrBackendFailed", err)
	} else if strings.Contains(err.Error(), "secret-K9") {
		t.Fatalf("backend error leaked: %v", err)
	}
	if err := p.Put("dev", "lg-ssap", "secret-K9"); !errors.Is(err, ErrBackendFailed) {
		t.Fatalf("Put err = %v, want ErrBackendFailed", err)
	}
	if err := p.Delete("dev", "lg-ssap"); !errors.Is(err, ErrBackendFailed) {
		t.Fatalf("Delete err = %v, want ErrBackendFailed", err)
	}
	if err := p.DeleteAllForDevice("dev"); !errors.Is(err, ErrBackendFailed) {
		t.Fatalf("DeleteAllForDevice err = %v, want ErrBackendFailed", err)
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

func TestSecretServiceBackendMissingBinaryUnavailable(t *testing.T) {
	if _, err := PlatformBackend(); err != nil && !errors.Is(err, ErrBackendUnavailable) {
		t.Fatalf("PlatformBackend err=%v, want nil or ErrBackendUnavailable", err)
	}
}

func TestPlatformBackendSecretServiceRoundTrip(t *testing.T) {
	b, err := PlatformBackend()
	if errors.Is(err, ErrBackendUnavailable) {
		t.Skip("Secret Service unavailable on this host")
	}
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPersistent(b)
	if err != nil {
		t.Fatal(err)
	}
	dev := fmt.Sprintf("androidtv-remote-v2:keyring-test-%d-%d", os.Getpid(), time.Now().UnixNano())
	other := dev + "-other"
	defer p.DeleteAllForDevice(dev)
	defer p.DeleteAllForDevice(other)
	secret := "-----BEGIN CERTIFICATE-----\nabc\n-----END CERTIFICATE-----\n-----BEGIN PRIVATE KEY-----\nxyz\n-----END PRIVATE KEY-----\n"
	if err := p.Put(dev, "androidtv-remote-v2", secret); err != nil {
		t.Fatal(err)
	}
	if err := p.Put(dev, "other-proto", "other"); err != nil {
		t.Fatal(err)
	}
	if err := p.Put(other, "androidtv-remote-v2", "keep"); err != nil {
		t.Fatal(err)
	}
	got, ok, err := p.Get(dev, "androidtv-remote-v2")
	if err != nil || !ok || got != secret {
		t.Fatalf("Get exact roundtrip failed: ok=%v err=%v len=%d", ok, err, len(got))
	}
	if err := p.DeleteAllForDevice(dev); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := p.Get(dev, "androidtv-remote-v2"); ok {
		t.Fatal("device credential still present after DeleteAllForDevice")
	}
	if _, ok, _ := p.Get(dev, "other-proto"); ok {
		t.Fatal("protocol credential still present after DeleteAllForDevice")
	}
	if v, ok, err := p.Get(other, "androidtv-remote-v2"); err != nil || !ok || v != "keep" {
		t.Fatalf("other device affected: ok=%v err=%v", ok, err)
	}
}

package cast

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestMatchDevice(t *testing.T) {
	devices := []Device{
		{Name: "GoogleTV-Test-A", Host: "192.0.2.24", Port: 8009},
		{Name: "SecondReceiver", Host: "192.0.2.9", Port: 8009},
		{Name: "GoogleTV-Test-B", Host: "192.0.2.50", Port: 8009},
	}
	cases := []struct {
		target string
		want   string
		ok     bool
		err    bool
	}{
		{"googletv-test-a", "GoogleTV-Test-A", true, false}, // exact, case-insensitive
		{"SECONDRECEIVER", "SecondReceiver", true, false},
		{"second", "SecondReceiver", true, false}, // unique prefix
		{"google", "", false, true},               // ambiguous prefix
		{"nope", "", false, false},                // no match
	}
	for _, tc := range cases {
		d, ok, err := matchDevice(devices, tc.target)
		if (err != nil) != tc.err {
			t.Errorf("%q: err = %v, want err=%v", tc.target, err, tc.err)
			continue
		}
		if ok != tc.ok {
			t.Errorf("%q: ok = %v, want %v", tc.target, ok, tc.ok)
			continue
		}
		if ok && d.Name != tc.want {
			t.Errorf("%q: matched %q, want %q", tc.target, d.Name, tc.want)
		}
	}
}

func TestMatchDeviceAmbiguousListsCandidates(t *testing.T) {
	devices := []Device{{Name: "GoogleTV-Test-A"}, {Name: "GoogleTV-Test-B"}}
	_, _, err := matchDevice(devices, "google")
	if err == nil || !strings.Contains(err.Error(), "GoogleTV-Test-A") || !strings.Contains(err.Error(), "GoogleTV-Test-B") {
		t.Fatalf("want an ambiguous error listing both, got %v", err)
	}
}

func TestResolveLiteralTargetsNeedNoMDNS(t *testing.T) {
	// A 50ms context is plenty for the literal forms; if Resolve started
	// browsing mDNS for these it would fail with DeadlineExceeded.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	cases := []struct {
		target string
		host   string
		port   int
	}{
		{"192.0.2.24", "192.0.2.24", 8009},
		{"192.0.2.24:9123", "192.0.2.24", 9123},
		{"example.local:8009", "example.local", 8009},
	}
	for _, tc := range cases {
		d, err := Resolve(ctx, tc.target)
		if err != nil {
			t.Fatalf("%q: %v", tc.target, err)
		}
		if d.Host != tc.host || d.Port != tc.port {
			t.Errorf("%q: got %s:%d, want %s:%d", tc.target, d.Host, d.Port, tc.host, tc.port)
		}
	}
}

func TestResolveEmpty(t *testing.T) {
	if _, err := Resolve(context.Background(), "  "); err == nil {
		t.Fatal("want an error for an empty target")
	}
}

func TestDeviceAddr(t *testing.T) {
	if got := (Device{Host: "192.0.2.2"}).Addr(); got != "192.0.2.2:8009" {
		t.Fatalf("Addr() = %q", got)
	}
	if got := (Device{Host: "192.0.2.2", Port: 9123}).Addr(); got != "192.0.2.2:9123" {
		t.Fatalf("Addr() = %q", got)
	}
}

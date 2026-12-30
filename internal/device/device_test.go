package device

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/roku"
)

func TestAddrByKind(t *testing.T) {
	cases := []struct {
		dev  Device
		want string
	}{
		{Device{Kind: KindRoku, Host: "192.0.2.40"}, "192.0.2.40:8060"},
		{Device{Kind: KindCast, Host: "192.0.2.24"}, "192.0.2.24:8009"},
		{Device{Kind: KindRoku, Host: "h", Port: 9000}, "h:9000"},
		{Device{Host: "x"}, "x:8009"}, // zero kind defaults to Cast
	}
	for _, tc := range cases {
		if got := tc.dev.Addr(); got != tc.want {
			t.Errorf("%+v.Addr() = %q, want %q", tc.dev, got, tc.want)
		}
	}
}

func TestString(t *testing.T) {
	d := Device{Kind: KindRoku, Name: "RokuTest", Host: "192.0.2.40", Model: "Example Roku TV"}
	if got := d.String(); got != "RokuTest (Example Roku TV) 192.0.2.40:8060" {
		t.Fatalf("String() = %q", got)
	}
}

func TestResolveIPRokuWithoutMDNS(t *testing.T) {
	old := identifyRoku
	defer func() { identifyRoku = old }()
	identifyRoku = func(_ context.Context, host string) (roku.Device, error) {
		if host != "192.0.2.40" {
			t.Fatalf("probed %q", host)
		}
		return roku.Device{Name: "RokuTest", Host: host, Port: 8060, Model: "Example Roku TV", AppsKnown: true}, nil
	}
	// A 100ms context would fail an mDNS browse; literal IPs must not use it.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	d, err := Resolve(ctx, "192.0.2.40")
	if err != nil {
		t.Fatal(err)
	}
	if d.Kind != KindRoku || d.Addr() != "192.0.2.40:8060" || d.Name != "RokuTest" {
		t.Fatalf("device = %+v", d)
	}
}

func TestResolveIPCastNoRegression(t *testing.T) {
	old := identifyRoku
	defer func() { identifyRoku = old }()
	identifyRoku = func(context.Context, string) (roku.Device, error) {
		return roku.Device{}, errors.New("no ecp here")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	d, err := Resolve(ctx, "192.0.2.24")
	if err != nil {
		t.Fatal(err)
	}
	if d.Kind != KindCast || d.Addr() != "192.0.2.24:8009" {
		t.Fatalf("device = %+v", d)
	}
}

func TestResolveExplicitPorts(t *testing.T) {
	old := identifyRoku
	defer func() { identifyRoku = old }()
	probed := 0
	identifyRoku = func(_ context.Context, host string) (roku.Device, error) {
		probed++
		return roku.Device{Name: "RokuTest", Host: host, Port: 8060}, nil
	}

	d, err := Resolve(context.Background(), "192.0.2.40:8060")
	if err != nil || d.Kind != KindRoku || d.Addr() != "192.0.2.40:8060" {
		t.Fatalf("roku: %+v err=%v", d, err)
	}
	if probed != 1 {
		t.Fatalf("probed = %d", probed)
	}

	// An explicit Cast port must not probe the Roku.
	d, err = Resolve(context.Background(), "192.0.2.24:8009")
	if err != nil || d.Kind != KindCast || d.Addr() != "192.0.2.24:8009" {
		t.Fatalf("cast: %+v err=%v", d, err)
	}
	if probed != 1 {
		t.Fatalf("probed a Cast port: %d", probed)
	}
}

func TestResolveRokuPortFailure(t *testing.T) {
	old := identifyRoku
	defer func() { identifyRoku = old }()
	identifyRoku = func(context.Context, string) (roku.Device, error) {
		return roku.Device{}, errors.New("dial tcp: connection refused")
	}
	_, err := Resolve(context.Background(), "192.0.2.40:8060")
	if err == nil || !strings.Contains(err.Error(), "Roku no responde en 192.0.2.40:8060") {
		t.Fatalf("err = %v", err)
	}
}

func TestMatchDevice(t *testing.T) {
	devices := []Device{
		{Kind: KindCast, Name: "GoogleTV-A"},
		{Kind: KindCast, Name: "SecondTV"},
		{Kind: KindRoku, Name: "RokuTest"},
	}
	if d, ok, err := matchDevice(devices, "rokutest"); err != nil || !ok || d.Kind != KindRoku {
		t.Fatalf("exact match = %+v ok=%v err=%v", d, ok, err)
	}
	if d, ok, err := matchDevice(devices, "second"); err != nil || !ok || d.Name != "SecondTV" {
		t.Fatalf("prefix match = %+v ok=%v err=%v", d, ok, err)
	}
	if _, ok, err := matchDevice(devices, "nope"); ok || err != nil {
		t.Fatalf("no match: ok=%v err=%v", ok, err)
	}
	devices = append(devices, Device{Kind: KindCast, Name: "GoogleTV-B"})
	if _, _, err := matchDevice(devices, "google"); err == nil || !strings.Contains(err.Error(), "ambiguo") {
		t.Fatalf("ambiguous err = %v", err)
	}
}

package roku

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHostsInSlash24(t *testing.T) {
	hosts := hostsInSlash24(net.ParseIP("192.0.2.55"))
	if len(hosts) != 253 { // .1-.254 minus the own address
		t.Fatalf("len = %d, want 253 (own IP excluded)", len(hosts))
	}
	if hosts[0] != "192.0.2.1" || hosts[len(hosts)-1] != "192.0.2.254" {
		t.Fatalf("bounds = %q .. %q", hosts[0], hosts[len(hosts)-1])
	}
	has40, own := false, false
	for _, h := range hosts {
		if h == "192.0.2.40" {
			has40 = true
		}
		if h == "192.0.2.55" {
			own = true
		}
	}
	if !has40 || own {
		t.Fatalf("has40=%v own=%v", has40, own)
	}
	if hostsInSlash24(net.ParseIP("::1")) != nil {
		t.Fatal("IPv6 must not expand")
	}
}

func TestSweepHostsDedupe(t *testing.T) {
	hosts := sweepHosts([]net.IP{
		net.ParseIP("192.0.2.55"),
		net.ParseIP("192.0.2.55"), // duplicate interface
		net.ParseIP("198.51.100.2"),
		net.ParseIP("127.0.0.1"), // loopback ignored
	})
	seen := map[string]bool{}
	for _, h := range hosts {
		if seen[h] {
			t.Fatalf("duplicate host %q", h)
		}
		seen[h] = true
		if strings.HasPrefix(h, "127.") {
			t.Fatalf("loopback host swept: %q", h)
		}
	}
	if len(hosts) != 506 { // 253 + 253, each without its own IP
		t.Fatalf("len = %d, want 506", len(hosts))
	}
	if len(sweepHosts(nil)) != 0 {
		t.Fatal("no interfaces must mean no hosts")
	}
}

func TestSweepECP(t *testing.T) {
	resp := map[string]bool{"192.0.2.40": true, "192.0.2.41": true}
	probe := func(_ context.Context, host string) bool { return resp[host] }

	got := sweepECP(context.Background(),
		[]string{"192.0.2.1", "192.0.2.40", "192.0.2.41", "192.0.2.40", "192.0.2.99"}, probe)
	if len(got) != 2 || got[0] != "192.0.2.40" || got[1] != "192.0.2.41" {
		t.Fatalf("sweepECP = %v", got)
	}

	// Cancelled context: returns promptly with whatever it found.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if got := sweepECP(ctx, []string{"192.0.2.40"}, probe); len(got) != 0 {
		t.Fatalf("cancelled sweep returned %v", got)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("cancelled sweep took %v", time.Since(start))
	}

	// Slow host: probe blocks until its context ends; the sweep must not hang.
	slowCtx, slowCancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer slowCancel()
	slow := func(ctx context.Context, host string) bool {
		if host == "192.0.2.40" {
			return true
		}
		<-ctx.Done()
		return false
	}
	start = time.Now()
	var many []string
	for i := 1; i <= 254; i++ {
		many = append(many, "198.51.100."+strconv.Itoa(i))
	}
	got = sweepECP(slowCtx, append([]string{"192.0.2.40"}, many...), slow)
	if len(got) != 1 || got[0] != "192.0.2.40" {
		t.Fatalf("slow sweep = %v", got)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("slow sweep took %v", d)
	}
}

func TestDiscoverWithDedupeAndFallback(t *testing.T) {
	identify := func(_ context.Context, host string) (Device, error) {
		return Device{Name: "Roku " + host, Host: host, Port: 8060}, nil
	}
	ssdp := func(context.Context, time.Duration) ([]string, error) { return []string{"192.0.2.40"}, nil }
	sweep := func(context.Context) ([]string, error) { return []string{"192.0.2.40", "192.0.2.41"}, nil }
	got, err := discoverWith(context.Background(), ssdp, sweep, identify)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Host != "192.0.2.40" || got[1].Host != "192.0.2.41" {
		t.Fatalf("devices = %+v", got)
	}

	// SSDP broken (socket error): the sweep alone still finds the TV.
	ssdpErr := func(context.Context, time.Duration) ([]string, error) {
		return nil, errors.New("udp socket denied")
	}
	got, err = discoverWith(context.Background(), ssdpErr, sweep, identify)
	if err != nil || len(got) != 2 {
		t.Fatalf("ssdp-error fallback: got=%+v err=%v", got, err)
	}

	// SSDP broken and sweep has nothing: empty list, no error (sweep worked).
	emptySweep := func(context.Context) ([]string, error) { return nil, nil }
	got, err = discoverWith(context.Background(), ssdpErr, emptySweep, identify)
	if err != nil || len(got) != 0 {
		t.Fatalf("ssdp-error empty: got=%+v err=%v", got, err)
	}

	// Both broken: error.
	sweepErr := func(context.Context) ([]string, error) { return nil, errors.New("no interfaces") }
	if _, err := discoverWith(context.Background(), ssdpErr, sweepErr, identify); err == nil {
		t.Fatal("want an error when both SSDP and sweep failed")
	}
}

func TestDiscoverWithCompletenessRetainsUnverifiedCandidateAndSweepCoverage(t *testing.T) {
	ctx := context.Background()
	ssdp := func(context.Context, time.Duration) ([]string, error) { return []string{"192.0.2.83"}, nil }
	// The legacy contract returns useful partial observations and no fatal
	// error, but the classified path must not turn this bounded sweep into
	// evidence that the rest of the network was absent.
	sweepIncomplete := func(context.Context) ([]string, bool, error) { return nil, false, nil }
	identifyTimeout := func(context.Context, string) (Device, error) { return Device{}, context.DeadlineExceeded }
	got, complete, err := discoverWithCompleteness(ctx, ssdp, sweepIncomplete, identifyTimeout)
	if err != nil || complete || len(got) != 0 {
		t.Fatalf("incomplete Roku scan: devices=%v complete=%t err=%v", got, complete, err)
	}

	// A clean, full sweep and successfully identified candidates can certify
	// absence for the source even when it found no receivers.
	emptySSDP := func(context.Context, time.Duration) ([]string, error) { return nil, nil }
	sweepComplete := func(context.Context) ([]string, bool, error) { return nil, true, nil }
	got, complete, err = discoverWithCompleteness(ctx, emptySSDP, sweepComplete, identifyTimeout)
	if err != nil || !complete || len(got) != 0 {
		t.Fatalf("complete empty Roku scan: devices=%v complete=%t err=%v", got, complete, err)
	}
}

func TestProbeECPDefaultsHTTP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:8060")
	if err != nil {
		t.Skipf("127.0.0.1:8060 not available: %v", err)
	}
	var mode atomic.Int32 // 0 roku device-info, 1 html, 2 http error
	mux := http.NewServeMux()
	mux.HandleFunc("/query/device-info", func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case 0:
			io.WriteString(w, fixtureDeviceInfo("RokuTestReceiver", "Roku Test Model", "MODEL-TEST-1", "SERIAL-TEST-1", "PowerOn", false))
		case 1:
			io.WriteString(w, "<html><body>no es una roku</body></html>")
		default:
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if !probeECPDefaults(ctx, "127.0.0.1") {
		t.Fatal("Roku device-info not accepted")
	}
	mode.Store(1)
	if probeECPDefaults(ctx, "127.0.0.1") {
		t.Fatal("an HTML page was accepted as a Roku")
	}
	mode.Store(2)
	if probeECPDefaults(ctx, "127.0.0.1") {
		t.Fatal("HTTP 500 was accepted as a Roku")
	}
}

func TestSSDPHost(t *testing.T) {
	remote := net.ParseIP("192.0.2.40")
	resp := "HTTP/1.1 200 OK\r\nLOCATION: http://192.0.2.40:8060/\r\nUSN: uuid:roku:ecp:SERIAL-TEST-1\r\n\r\n"
	if got := ssdpHost(resp, remote); got != "192.0.2.40" {
		t.Fatalf("ssdpHost = %q", got)
	}
	// No usable LOCATION: fall back to the UDP source address.
	if got := ssdpHost("HTTP/1.1 200 OK\r\n\r\n", remote); got != "192.0.2.40" {
		t.Fatalf("ssdpHost fallback = %q", got)
	}
	if got := ssdpHost("HTTP/1.1 200 OK\r\nLOCATION: not a url\r\n\r\n", remote); got != "192.0.2.40" {
		t.Fatalf("ssdpHost malformed = %q", got)
	}
}

func TestIdentifyClient(t *testing.T) {
	f := newFakeECP()
	c := fakeClient(t, f)

	d, err := identifyClient(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "RokuTestReceiver" || d.Host != "127.0.0.1" || d.Port != 8060 {
		t.Fatalf("device = %+v", d)
	}
	if d.Model != "Roku Test Model (MODEL-TEST-1)" {
		t.Fatalf("model = %q", d.Model)
	}
	if d.ID != "SERIAL-TEST-1" || !d.AppsKnown {
		t.Fatalf("device = %+v", d)
	}
	if d.Hint != "" {
		t.Fatalf("hint with Media Assistant installed = %q", d.Hint)
	}

	// Without Media Assistant the hint tells the user what to install.
	f.setApps(fixtureApps("12", "Netflix"))
	d, err = identifyClient(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Hint, "782875") {
		t.Fatalf("hint = %q", d.Hint)
	}

	// Standby is surfaced, not fatal.
	f.setDeviceInfo(fixtureDeviceInfo("RokuTestReceiver", "Roku Test Model", "MODEL-TEST-1", "SERIAL-TEST-2", "Headless", false))
	d, err = identifyClient(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Hint, "standby") {
		t.Fatalf("hint = %q", d.Hint)
	}
}

func TestComputeHint(t *testing.T) {
	d := Device{PowerMode: "PowerOn", AppsKnown: true, Apps: []App{{ID: MediaAssistantAppID}}}
	if got := d.ComputeHint(); got != "" {
		t.Fatalf("hint = %q", got)
	}
	d = Device{PowerMode: "Headless", AppsKnown: true}
	got := d.ComputeHint()
	if !strings.Contains(got, "standby") || !strings.Contains(got, "782875") {
		t.Fatalf("hint = %q", got)
	}
	d = Device{AppsKnown: false}
	if got := d.ComputeHint(); !strings.Contains(got, "apps") {
		t.Fatalf("hint = %q", got)
	}
}

func TestHasAppAndHintForApps(t *testing.T) {
	apps := []App{{ID: "12", Name: "Netflix"}, {ID: MediaAssistantAppID, Name: "Media Assistant"}}
	if !HasApp(apps, MediaAssistantAppID) || HasApp(apps, "nope") {
		t.Fatal("HasApp mismatch")
	}
	if got := HintForApps(apps); got != "" {
		t.Fatalf("HintForApps = %q", got)
	}
	if got := HintForApps(apps[:1]); !strings.Contains(got, "782875") || !strings.Contains(got, "Network access") {
		t.Fatalf("HintForApps = %q", got)
	}
}

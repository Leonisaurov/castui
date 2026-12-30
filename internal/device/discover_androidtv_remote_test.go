package device

import (
	"context"
	"net"
	"testing"

	"github.com/grandcat/zeroconf"
)

func TestAndroidTVRemoteDiscoveryUsesSeparateServiceAndProvenance(t *testing.T) {
	old := browseAndroidTVRemoteMDNS
	defer func() { browseAndroidTVRemoteMDNS = old }()
	var gotService string
	browseAndroidTVRemoteMDNS = func(_ context.Context, entries chan *zeroconf.ServiceEntry) error {
		gotService = androidTVRemoteMDNSService
		entries <- &zeroconf.ServiceEntry{
			ServiceRecord: zeroconf.ServiceRecord{Instance: "Sala"},
			Port:          6466,
			AddrIPv4:      []net.IP{net.ParseIP("192.0.2.30")},
			Text:          []string{"bt=AA:BB:CC:DD:EE:FF", "other=x"},
		}
		entries <- &zeroconf.ServiceEntry{
			ServiceRecord: zeroconf.ServiceRecord{Instance: "Sala"},
			Port:          6466,
			AddrIPv4:      []net.IP{net.ParseIP("192.0.2.30")},
			Text:          []string{"bt=AA:BB:CC:DD:EE:FF"},
		} // duplicate endpoint
		entries <- &zeroconf.ServiceEntry{
			ServiceRecord: zeroconf.ServiceRecord{Instance: "Sin host"},
			Port:          6466,
		} // no address, rejected
		close(entries)
		return nil
	}
	devs, err := (AndroidTVRemoteDiscovery{}).Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if gotService != "_androidtvremote2._tcp" {
		t.Fatalf("browsed service = %q", gotService)
	}
	if AndroidTVRemoteDiscoveryName == AndroidTVDiscoveryName {
		t.Fatal("remote and ADB discoveries must have distinct provenance")
	}
	if len(devs) != 1 {
		t.Fatalf("devices = %+v", devs)
	}
	d := devs[0]
	if d.DisplayName != "Sala" || d.IdentityKind != IdentityPersistent {
		t.Fatalf("device = %+v", d)
	}
	if d.HardwareID != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("hardware id = %q", d.HardwareID)
	}
	c, ok := d.RemoteEndpointFor("androidtv-remote-v2")
	if !ok || c.Protocol != "androidtv-remote-v2" || c.Kind != CapRemoteControl {
		t.Fatalf("capability = %+v ok=%v", c, ok)
	}
	if c.Verified {
		t.Fatal("discovery must not imply trust; endpoint must stay unverified")
	}
	if c.Endpoint.Host != "192.0.2.30" || c.Endpoint.Port != 6466 {
		t.Fatalf("endpoint = %+v", c.Endpoint)
	}
	if c.Metadata[HardwareIDMetadataKey] != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("metadata = %+v", c.Metadata)
	}
	// Discovery must not create an ADB transport on the same observation.
	if _, hasADB := d.RemoteEndpointFor("androidtv-adb"); hasADB {
		t.Fatal("remote discovery invented an ADB endpoint")
	}
}

func TestAndroidTVRemoteDeviceWithoutMACIsProvisional(t *testing.T) {
	e := &zeroconf.ServiceEntry{
		ServiceRecord: zeroconf.ServiceRecord{Instance: "TV"},
		Port:          6466,
		AddrIPv4:      []net.IP{net.ParseIP("192.0.2.31")},
		Text:          []string{"bt=not-a-mac", "serial=IGNORED"},
	}
	d, ok := androidTVRemoteDeviceFromEntry(e)
	if !ok {
		t.Fatal("entry rejected")
	}
	if d.IdentityKind != IdentityEndpointDerived || !IsProvisionalID(d.ID) {
		t.Fatalf("expected provisional identity, got %q (%s)", d.ID, d.IdentityKind)
	}
	if d.HardwareID != "" {
		t.Fatalf("invalid TXT MAC became hardware identity: %q", d.HardwareID)
	}
	c, _ := d.RemoteEndpointFor("androidtv-remote-v2")
	if c.Verified || c.Endpoint.Port != 6466 {
		t.Fatalf("capability = %+v", c)
	}
	// Bare service name "." strip fallback is not needed; empty address is rejected.
	if _, ok := androidTVRemoteDeviceFromEntry(&zeroconf.ServiceEntry{Port: 6466}); ok {
		t.Fatal("entry without address accepted")
	}
}

func TestRemoteDiscoveryNotInADBDiscoverySource(t *testing.T) {
	// The two discoveries stay independent sources with distinct names and
	// service filters; neither absorbs the other's protocol.
	if (AndroidTVRemoteDiscovery{}).Name() != AndroidTVRemoteDiscoveryName {
		t.Fatal("remote discovery name mismatch")
	}
	if (AndroidTVDiscovery{}).Name() != AndroidTVDiscoveryName {
		t.Fatal("adb discovery name mismatch")
	}
	if androidTVRemoteMDNSService == androidTVMDNSService {
		t.Fatal("discoveries share a service")
	}
}

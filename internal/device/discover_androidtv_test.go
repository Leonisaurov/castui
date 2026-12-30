package device

import (
	"context"
	"net"
	"testing"

	"github.com/grandcat/zeroconf"
)

func TestAndroidTVDeviceFromEntryIsProvisionalAndIgnoresTXT(t *testing.T) {
	e := &zeroconf.ServiceEntry{
		ServiceRecord: zeroconf.ServiceRecord{Instance: "Living Room TV"},
		Port:          37123,
		AddrIPv4:      []net.IP{net.ParseIP("192.0.2.20")},
		Text:          []string{"id=SHOULD-NOT-BE-IDENTITY", "serial=SHOULD-NOT-BE-IDENTITY"},
	}
	p, ok := androidTVDeviceFromEntry(e)
	if !ok {
		t.Fatal("entry rejected")
	}
	if p.IdentityKind != IdentityEndpointDerived || !IsProvisionalID(p.ID) {
		t.Fatalf("expected provisional identity, got %q (%s)", p.ID, p.IdentityKind)
	}
	if p.DisplayName != "Living Room TV" {
		t.Fatalf("display name = %q", p.DisplayName)
	}
	c, has := p.RemoteEndpoint()
	if !has || c.Protocol != "androidtv-adb" || c.Kind != CapRemoteControl {
		t.Fatalf("capability = %+v has=%v", c, has)
	}
	if c.Verified {
		t.Fatal("mDNS observation must not be verified")
	}
	if c.Endpoint.Host != "192.0.2.20" || c.Endpoint.Port != 37123 {
		t.Fatalf("endpoint = %+v", c.Endpoint)
	}
	if _, hasSerial := c.Metadata[SerialMetadataKey]; hasSerial {
		t.Fatalf("TXT must not become identity metadata: %+v", c.Metadata)
	}
}

func TestAndroidTVDiscoveryUsesConnectionService(t *testing.T) {
	old := browseAndroidTVMDNS
	defer func() { browseAndroidTVMDNS = old }()
	var gotService string
	browseAndroidTVMDNS = func(_ context.Context, entries chan *zeroconf.ServiceEntry) error {
		gotService = androidTVMDNSService
		entries <- &zeroconf.ServiceEntry{
			ServiceRecord: zeroconf.ServiceRecord{Instance: "TV"},
			Port:          5555,
			AddrIPv4:      []net.IP{net.ParseIP("192.0.2.21")},
		}
		close(entries)
		return nil
	}
	devs, err := (AndroidTVDiscovery{}).Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if gotService != "_adb-tls-connect._tcp" {
		t.Fatalf("browsed service = %q", gotService)
	}
	if len(devs) != 1 || devs[0].DisplayName != "TV" {
		t.Fatalf("devices = %+v", devs)
	}
	if c, ok := devs[0].RemoteEndpoint(); !ok || c.Verified || c.Endpoint.Port != 5555 {
		t.Fatalf("capability = %+v ok=%v", c, ok)
	}
}

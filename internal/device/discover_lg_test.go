package device

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leonisauro/castui/internal/dlna"
)

func TestLGSSAPDiscoveryAcceptsOnlyTheAdvertisedService(t *testing.T) {
	previous := searchLGSSAPSSDP
	searchLGSSAPSSDP = func(context.Context) ([]dlna.SSDPResponse, error) {
		return []dlna.SSDPResponse{
			{SourceHost: "192.0.2.20", ServiceType: dlna.MediaRendererDeviceType, USN: "uuid:other"},
			{SourceHost: "192.0.2.21", ServiceType: LGSSAPServiceType, USN: "uuid:tv-001::" + LGSSAPServiceType},
			{SourceHost: "192.0.2.22", ServiceType: LGSSAPServiceType, USN: "uuid:tv-002::" + LGSSAPServiceType},
			{SourceHost: "not-an-ip", ServiceType: LGSSAPServiceType, USN: "uuid:tv-002::" + LGSSAPServiceType},
		}, nil
	}
	t.Cleanup(func() { searchLGSSAPSSDP = previous })

	devices, err := (LGSSAPDiscovery{Host: "192.0.2.21"}).Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 {
		t.Fatalf("LG discoveries = %d, want one exact-service IPv4 response: %+v", len(devices), devices)
	}
	physical := devices[0]
	if physical.DisplayName != "LG webOS @ 192.0.2.21" || physical.Model != "" {
		t.Fatalf("unverified discovery must not invent a model: %+v", physical)
	}
	endpoint, ok := physical.RemoteEndpointFor("lg-ssap")
	if !ok || endpoint.Endpoint.Host != "192.0.2.21" || endpoint.Endpoint.Port != 3001 || endpoint.Verified {
		t.Fatalf("LG SSAP endpoint = %+v, want unverified TLS endpoint on 3001", endpoint)
	}
	if physical.HardwareID != "upnp-uuid:tv-001" {
		t.Fatalf("UPnP hardware identity = %q", physical.HardwareID)
	}
	legacy := physicalToLegacy(physical, LGSSAPDiscoveryName)
	if legacy.ProtocolLabel() != LGSSAPProtocol || legacy.PhysicalID() != physical.ID || legacy.Host != "192.0.2.21" {
		t.Fatalf("legacy device view = %+v, want the independent LG remote workspace", legacy)
	}
}

func TestLGSSAPDiscoveryCoveragePreservesObservedDeviceButReportsTruncatedSearch(t *testing.T) {
	old := searchLGSSAPSSDPWithCompleteness
	searchLGSSAPSSDPWithCompleteness = func(context.Context) ([]dlna.SSDPResponse, bool, error) {
		return []dlna.SSDPResponse{{ServiceType: LGSSAPServiceType, SourceHost: "192.0.2.84", USN: "uuid:lg-coverage"}}, false, nil
	}
	defer func() { searchLGSSAPSSDPWithCompleteness = old }()
	devices, complete, err := (LGSSAPDiscovery{}).DiscoverWithCoverage(context.Background())
	if err != nil || complete || len(devices) != 1 || devices[0].ID == "" {
		t.Fatalf("partial LG scan: devices=%+v complete=%t err=%v", devices, complete, err)
	}
}

func TestLGSSAPDiscoveryUsesItsOwnDescriptionOnlyWhenUPnPUUIDMatches(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/device.xml" {
			t.Errorf("description path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(lgRendererDescription))
	}))
	defer server.Close()

	previous := searchLGSSAPSSDP
	usn := "uuid:tv-001::" + LGSSAPServiceType
	searchLGSSAPSSDP = func(context.Context) ([]dlna.SSDPResponse, error) {
		return []dlna.SSDPResponse{{
			Location: server.URL + "/device.xml", SourceHost: "127.0.0.1",
			ServiceType: LGSSAPServiceType, USN: usn,
		}}, nil
	}
	t.Cleanup(func() { searchLGSSAPSSDP = previous })

	devices, err := (LGSSAPDiscovery{Host: "127.0.0.1"}).Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 || devices[0].Model != "OLED55-Test" ||
		!devices[0].HasCapability(CapStreaming, dlna.Protocol) {
		t.Fatalf("matching UPnP description was not attached: %+v", devices)
	}

	usn = "uuid:different-device::" + LGSSAPServiceType
	devices, err = (LGSSAPDiscovery{Host: "127.0.0.1"}).Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 || devices[0].Model != "" ||
		devices[0].HasCapability(CapStreaming, dlna.Protocol) {
		t.Fatalf("different UPnP identity was incorrectly attached: %+v", devices)
	}
	if requests != 2 {
		t.Fatalf("same-device description requests = %d, want two fixture requests", requests)
	}
}

const lgRendererDescription = `<?xml version="1.0"?>
<root xmlns="urn:schemas-upnp-org:device-1-0">
  <device>
    <deviceType>urn:schemas-upnp-org:device:MediaRenderer:1</deviceType>
    <friendlyName>LG OLED</friendlyName>
    <manufacturer>LG Electronics</manufacturer>
    <modelName>OLED55-Test</modelName>
    <UDN>uuid:tv-001</UDN>
    <serviceList>
      <service>
        <serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType>
        <controlURL>/control</controlURL>
      </service>
      <service>
        <serviceType>urn:schemas-upnp-org:service:ConnectionManager:1</serviceType>
        <controlURL>/connection-manager</controlURL>
      </service>
    </serviceList>
  </device>
</root>`

func TestLGAndDLNAObservationsMergeOnlyOnSharedUPnPUUID(t *testing.T) {
	sharedUDN := "uuid:tv-001"
	dlnaDevice := FromDLNADevice("webOS TV", "LG Electronics", "Model X", sharedUDN,
		"192.0.2.21", 1400, "http://192.0.2.21/desc.xml", "", "", "", "")
	lgDevice := FromLGSSAPDevice("192.0.2.21", "uuid:tv-001::"+LGSSAPServiceType, 3001)

	seen := make(map[string]int)
	devices := appendDiscoveredObservation(nil, seen, Observation{Source: "dlna-ssdp", Device: dlnaDevice})
	devices = appendDiscoveredObservation(devices, seen, Observation{Source: LGSSAPDiscoveryName, Device: lgDevice})
	if len(devices) != 1 {
		t.Fatalf("same UPnP UUID produced %d workspaces, want one", len(devices))
	}
	if !devices[0].Physical().HasCapability(CapStreaming, dlna.Protocol) ||
		!devices[0].Physical().HasCapability(CapRemoteControl, "lg-ssap") {
		t.Fatalf("merged LG workspace lost a transport: %+v", devices[0].Physical())
	}

	otherTV := FromLGSSAPDevice("192.0.2.21", "uuid:tv-002::"+LGSSAPServiceType, 3001)
	devices = appendDiscoveredObservation(devices, seen, Observation{Source: LGSSAPDiscoveryName, Device: otherTV})
	if len(devices) != 2 {
		t.Fatalf("different UUIDs at the same host merged into %d workspaces", len(devices))
	}
}

func TestLGDLNADiscoveryFetchesOnlyTheSelectedHostDescription(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/device.xml" {
			t.Errorf("description path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(lgRendererDescription))
	}))
	defer server.Close()

	previous := searchLGDLNASSDP
	searchLGDLNASSDP = func(context.Context) ([]dlna.SSDPResponse, error) {
		return []dlna.SSDPResponse{
			{Location: server.URL + "/device.xml", SourceHost: "192.0.2.44", ServiceType: dlna.MediaRendererDeviceType},
			{Location: server.URL + "/device.xml", SourceHost: "127.0.0.1", ServiceType: LGSSAPServiceType},
			{Location: server.URL + "/device.xml", SourceHost: "127.0.0.1", ServiceType: dlna.MediaRendererDeviceType, USN: "uuid:tv-001::" + dlna.MediaRendererDeviceType},
		}, nil
	}
	t.Cleanup(func() { searchLGDLNASSDP = previous })

	devices, err := (LGDLNADiscovery{Host: "127.0.0.1"}).Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 {
		t.Fatalf("targeted DLNA devices = %d, want one: %+v", len(devices), devices)
	}
	physical := devices[0]
	if physical.DisplayName != "LG OLED" || physical.Model != "OLED55-Test" ||
		!physical.HasCapability(CapStreaming, dlna.Protocol) {
		t.Fatalf("selected renderer capability = %+v", physical)
	}
	if requests != 1 {
		t.Fatalf("description requests = %d, want one request to the selected host", requests)
	}
}

func TestLGDLNADiscoveryRejectsNonIPv4TargetBeforeSearching(t *testing.T) {
	calls := 0
	previous := searchLGDLNASSDP
	searchLGDLNASSDP = func(context.Context) ([]dlna.SSDPResponse, error) {
		calls++
		return nil, nil
	}
	t.Cleanup(func() { searchLGDLNASSDP = previous })
	if _, err := (LGDLNADiscovery{Host: "not-an-ip"}).Discover(context.Background()); err == nil {
		t.Fatal("invalid target accepted")
	}
	if calls != 0 {
		t.Fatalf("invalid target caused %d discovery searches", calls)
	}
}

package device

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/dlna"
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
	d := Device{Kind: KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.40", Model: "Roku Test Model"}
	if got := d.String(); got != "RokuTestReceiver (Roku Test Model) 192.0.2.40:8060" {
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
		return roku.Device{Name: "RokuTestReceiver", Host: host, Port: 8060, Model: "Roku Test Model", AppsKnown: true}, nil
	}
	// A 100ms context would fail an mDNS browse; literal IPs must not use it.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	d, err := Resolve(ctx, "192.0.2.40")
	if err != nil {
		t.Fatal(err)
	}
	if d.Kind != KindRoku || d.Addr() != "192.0.2.40:8060" || d.Name != "RokuTestReceiver" {
		t.Fatalf("device = %+v", d)
	}
}

func TestResolveIPCastNoRegression(t *testing.T) {
	old := identifyRoku
	oldDLNA := discoverDLNA
	oldDLNAAt := discoverDLNAAt
	defer func() { identifyRoku = old }()
	defer func() { discoverDLNA = oldDLNA }()
	defer func() { discoverDLNAAt = oldDLNAAt }()
	identifyRoku = func(context.Context, string) (roku.Device, error) {
		return roku.Device{}, errors.New("no ecp here")
	}
	discoverDLNA = func(context.Context) ([]dlna.Device, error) { return nil, nil }
	discoverDLNAAt = func(context.Context, string) ([]dlna.Device, error) { return nil, nil }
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

func TestResolveIPUsesTargetedDLNAAfterMulticastMiss(t *testing.T) {
	oldRoku, oldDLNA, oldDLNAAt := identifyRoku, discoverDLNA, discoverDLNAAt
	defer func() {
		identifyRoku, discoverDLNA, discoverDLNAAt = oldRoku, oldDLNA, oldDLNAAt
	}()
	identifyRoku = func(context.Context, string) (roku.Device, error) {
		return roku.Device{}, errors.New("no ECP service")
	}
	discoverDLNA = func(context.Context) ([]dlna.Device, error) { return nil, nil }
	discoverDLNAAt = func(_ context.Context, host string) ([]dlna.Device, error) {
		if host != "192.0.2.34" {
			t.Fatalf("targeted DLNA host = %q", host)
		}
		return []dlna.Device{{
			UDN: "uuid:renderer-034", Name: "Living Room TV", Host: host, Port: 1400,
			AVTransportServiceType:       "urn:schemas-upnp-org:service:AVTransport:1",
			AVTransportControlURL:        "http://" + host + ":1400/avtransport",
			ConnectionManagerServiceType: "urn:schemas-upnp-org:service:ConnectionManager:1",
			ConnectionManagerControlURL:  "http://" + host + ":1400/connectionmanager",
		}}, nil
	}

	got, err := Resolve(context.Background(), "192.0.2.34")
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != KindDLNA || got.Name != "Living Room TV" {
		t.Fatalf("resolved device = %+v, want the friendly-named DLNA renderer", got)
	}
	endpoints := got.Physical().StreamingEndpoints()
	if len(endpoints) != 1 || endpoints[0].Protocol != dlna.Protocol || endpoints[0].Metadata[dlna.MetadataAVTransportControlURL] == "" {
		t.Fatalf("resolved streaming capabilities = %+v", endpoints)
	}
}

type progressDiscoverySource struct {
	name string
	fn   func(context.Context) ([]PhysicalDevice, error)
}

func (s progressDiscoverySource) Name() string { return s.name }
func (s progressDiscoverySource) Discover(ctx context.Context) ([]PhysicalDevice, error) {
	return s.fn(ctx)
}
func (s progressDiscoverySource) DiscoverWithCoverage(ctx context.Context) ([]PhysicalDevice, bool, error) {
	devices, err := s.fn(ctx)
	return devices, err == nil && ctx.Err() == nil, err
}

func TestCollectSourcesProgressPublishesFastSourceBeforeSlowSourceFinishes(t *testing.T) {
	releaseSlow := make(chan struct{})
	fastPublished := make(chan struct{})
	done := make(chan struct{})
	sources := []DiscoverySource{
		progressDiscoverySource{name: "slow", fn: func(ctx context.Context) ([]PhysicalDevice, error) {
			select {
			case <-releaseSlow:
				return nil, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}},
		progressDiscoverySource{name: "fast", fn: func(context.Context) ([]PhysicalDevice, error) { return nil, nil }},
	}
	go func() {
		CollectSourcesProgress(context.Background(), sources, func(result SourceResult) {
			if result.Source == "fast" {
				close(fastPublished)
			}
		})
		close(done)
	}()
	select {
	case <-fastPublished:
	case <-time.After(500 * time.Millisecond):
		close(releaseSlow)
		t.Fatal("fast discovery result waited for the slow source")
	}
	close(releaseSlow)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("discovery workers did not finish after release")
	}
}

func TestDiscoverSourcesProgressSeparatesPartialFailureFromCompleteness(t *testing.T) {
	physical := FromCastDevice("Available", "192.0.2.91", "Fixture", "cast-complete-1", CastPort)
	var published []Device
	complete, err := DiscoverSourcesProgressWithCompleteness(context.Background(), []DiscoverySource{
		progressDiscoverySource{name: "cast", fn: func(context.Context) ([]PhysicalDevice, error) {
			return []PhysicalDevice{physical}, nil
		}},
		progressDiscoverySource{name: "roku", fn: func(context.Context) ([]PhysicalDevice, error) {
			return nil, errors.New("synthetic source failure")
		}},
	}, func(batch []Device) { published = append(published, batch...) })
	if err != nil || complete {
		t.Fatalf("partial result classification: complete=%t err=%v", complete, err)
	}
	if len(published) != 1 || published[0].PhysicalID() != physical.ID {
		t.Fatalf("successful source observations were not preserved: %+v", published)
	}
}

func TestDiscoverSourcesProgressKeepsPartialDLNAObservationButBlocksExpiry(t *testing.T) {
	castDevice := FromCastDevice("Cast fixture", "192.0.2.90", "Fixture", "cast-source-coverage", CastPort)
	const description = `<root xmlns="urn:schemas-upnp-org:device-1-0"><device><deviceType>urn:schemas-upnp-org:device:MediaRenderer:1</deviceType><friendlyName>Partial renderer</friendlyName><UDN>uuid:partial-renderer</UDN><serviceList><service><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><controlURL>/avtransport</controlURL></service><service><serviceType>urn:schemas-upnp-org:service:ConnectionManager:1</serviceType><controlURL>/connectionmanager</controlURL></service></serviceList></device></root>`
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer slow.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(description)) }))
	defer good.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	partialDLNA := dlnaDiscoverySource{discoverCoverage: func(ctx context.Context) ([]dlna.Device, bool, error) {
		return dlna.DiscoverWithResponsesCompleteness(ctx, []dlna.SSDPResponse{
			{Location: slow.URL + "/description.xml", SourceHost: "127.0.0.1"},
			{Location: good.URL + "/description.xml", SourceHost: "127.0.0.1"},
		}, &http.Client{Timeout: 100 * time.Millisecond})
	}}
	var published []Device
	complete, err := DiscoverSourcesProgressWithCompleteness(ctx, []DiscoverySource{
		progressDiscoverySource{name: "cast", fn: func(context.Context) ([]PhysicalDevice, error) { return []PhysicalDevice{castDevice}, nil }},
		partialDLNA,
	}, func(batch []Device) { published = append(published, batch...) })
	if err != nil || complete || len(published) != 2 {
		t.Fatalf("partial DLNA fan-in: complete=%t err=%v published=%d", complete, err, len(published))
	}
	foundDLNA := false
	for _, got := range published {
		if got.ProtocolLabel() == dlna.Protocol && got.Physical().ID != "" {
			foundDLNA = true
		}
	}
	if !foundDLNA {
		t.Fatalf("useful partial DLNA result was not published: %+v", published)
	}
}

func TestDiscoverSourcesProgressEmptySuccessIsCompleteAndTotalFailureIsNot(t *testing.T) {
	complete, err := DiscoverSourcesProgressWithCompleteness(context.Background(), []DiscoverySource{
		progressDiscoverySource{name: "empty-a", fn: func(context.Context) ([]PhysicalDevice, error) { return nil, nil }},
		progressDiscoverySource{name: "empty-b", fn: func(context.Context) ([]PhysicalDevice, error) { return nil, nil }},
	}, nil)
	if err != nil || !complete {
		t.Fatalf("all-empty successful scan: complete=%t err=%v", complete, err)
	}
	complete, err = DiscoverSourcesProgressWithCompleteness(context.Background(), []DiscoverySource{
		progressDiscoverySource{name: "failed-a", fn: func(context.Context) ([]PhysicalDevice, error) { return nil, errors.New("synthetic a") }},
		progressDiscoverySource{name: "failed-b", fn: func(context.Context) ([]PhysicalDevice, error) { return nil, errors.New("synthetic b") }},
	}, nil)
	if complete || err == nil {
		t.Fatalf("all-failed scan classification: complete=%t err=%v", complete, err)
	}
}

func TestDiscoverSourcesProgressWithNoSourcesCannotCertifyAbsence(t *testing.T) {
	complete, err := DiscoverSourcesProgressWithCompleteness(context.Background(), nil, nil)
	if err != nil || complete {
		t.Fatalf("empty source set: complete=%t err=%v", complete, err)
	}
}

func TestDiscoverSourcesProgressDeadlineAfterPartialObservationIsIncomplete(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	physical := FromCastDevice("Available", "192.0.2.92", "Fixture", "cast-deadline-1", CastPort)
	var published []Device
	complete, err := DiscoverSourcesProgressWithCompleteness(ctx, []DiscoverySource{
		progressDiscoverySource{name: "cast", fn: func(context.Context) ([]PhysicalDevice, error) {
			return []PhysicalDevice{physical}, nil
		}},
		progressDiscoverySource{name: "slow", fn: func(ctx context.Context) ([]PhysicalDevice, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}},
	}, func(batch []Device) { published = append(published, batch...) })
	if err != nil || complete {
		t.Fatalf("deadline after partial observation: complete=%t err=%v", complete, err)
	}
	if len(published) != 1 || published[0].PhysicalID() != physical.ID {
		t.Fatalf("partial successful observation was lost: %+v", published)
	}
}

func TestMergeDiscoveredDevicesRequiresSharedIdentityEvidence(t *testing.T) {
	makeDevice := func(id, protocol string, kind CapabilityKind, hardwareID string, port int) Device {
		physical := PhysicalDevice{
			ID: id, DisplayName: "Android TV", Model: "TV Model", HardwareID: hardwareID,
			Type: TypeTelevision,
			Capabilities: []EndpointCapability{{
				Protocol: protocol, Kind: kind, Endpoint: Endpoint{Host: "192.0.2.41", Port: port},
				Metadata: map[string]string{"protocol_id": id},
			}},
		}
		return Device{Kind: KindCast, Name: physical.DisplayName, Host: "192.0.2.41", Port: port, ID: id, Source: protocol, PhysicalDevice: &physical}
	}

	stream := makeDevice("cast:id-1", "cast", CapCastStreaming, "aa:bb:cc:dd:ee:ff", CastPort)
	remote := makeDevice("androidtv-remote-v2:id-2", "androidtv-remote-v2", CapRemoteControl, "aa:bb:cc:dd:ee:ff", AndroidTVRemotePort)
	merged := MergeDiscoveredDevices(nil, []Device{stream, remote})
	if len(merged) != 1 {
		t.Fatalf("shared hardware identity produced %d device entries, want one", len(merged))
	}
	physical := merged[0].Physical()
	if len(physical.StreamingEndpoints()) != 1 || len(physical.RemoteEndpoints()) != 1 {
		t.Fatalf("merged capabilities lost a protocol: %+v", physical.Capabilities)
	}
	for _, capability := range physical.Capabilities {
		if capability.Metadata["protocol_id"] == "" {
			t.Errorf("metadata lost while merging %s capability: %+v", capability.Protocol, capability.Metadata)
		}
	}

	uncorrelatedStream := makeDevice("cast:id-3", "cast", CapCastStreaming, "", CastPort)
	uncorrelatedRemote := makeDevice("androidtv-remote-v2:id-4", "androidtv-remote-v2", CapRemoteControl, "", AndroidTVRemotePort)
	separate := MergeDiscoveredDevices(nil, []Device{uncorrelatedStream, uncorrelatedRemote})
	if len(separate) != 2 {
		t.Fatalf("same name and host without shared identity merged into %d entries, want two", len(separate))
	}
}

func TestProtocolLabelPrefersStreamingCapabilityOnCompositeDevice(t *testing.T) {
	physical := PhysicalDevice{
		ID: "test:living-room", DisplayName: "Living Room TV",
		Capabilities: []EndpointCapability{
			{Protocol: "lg-ssap", Kind: CapRemoteControl, Endpoint: Endpoint{Host: "192.0.2.34", Port: 3001}},
			{Protocol: dlna.Protocol, Kind: CapStreaming, Endpoint: Endpoint{Host: "192.0.2.34", Port: 1400}},
		},
	}
	got := (Device{PhysicalDevice: &physical}).ProtocolLabel()
	if got != dlna.Protocol {
		t.Fatalf("protocol label = %q, want streaming protocol %q for Cast workspace", got, dlna.Protocol)
	}
	if len(physical.Capabilities) != 2 {
		t.Fatalf("composite device lost independent remote/streaming capabilities: %+v", physical.Capabilities)
	}
}

func TestResolveIPFindsDLNARenderer(t *testing.T) {
	old := identifyRoku
	oldDLNA := discoverDLNA
	defer func() { identifyRoku = old }()
	defer func() { discoverDLNA = oldDLNA }()
	identifyRoku = func(context.Context, string) (roku.Device, error) {
		return roku.Device{}, errors.New("no ECP service")
	}
	discoverDLNA = func(context.Context) ([]dlna.Device, error) {
		return []dlna.Device{{
			UDN:                         "uuid:renderer-001",
			Name:                        "Living Room",
			Host:                        "192.0.2.10",
			Port:                        1400,
			AVTransportControlURL:       "http://192.0.2.10:1400/avtransport",
			ConnectionManagerControlURL: "http://192.0.2.10:1400/connectionmanager",
		}}, nil
	}
	dev, err := Resolve(context.Background(), "192.0.2.10")
	if err != nil {
		t.Fatal(err)
	}
	if dev.Kind != KindDLNA || dev.Physical().StreamingEndpoints()[0].Protocol != dlna.Protocol {
		t.Fatalf("resolved device = %+v", dev)
	}
}

func TestResolveExplicitPorts(t *testing.T) {
	old := identifyRoku
	defer func() { identifyRoku = old }()
	probed := 0
	identifyRoku = func(_ context.Context, host string) (roku.Device, error) {
		probed++
		return roku.Device{Name: "RokuTestReceiver", Host: host, Port: 8060}, nil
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
		{Kind: KindCast, Name: "GoogleTV-Test-A"},
		{Kind: KindCast, Name: "SecondReceiver"},
		{Kind: KindRoku, Name: "RokuTestReceiver"},
	}
	if d, ok, err := matchDevice(devices, "rokutestreceiver"); err != nil || !ok || d.Kind != KindRoku {
		t.Fatalf("exact match = %+v ok=%v err=%v", d, ok, err)
	}
	if d, ok, err := matchDevice(devices, "second"); err != nil || !ok || d.Name != "SecondReceiver" {
		t.Fatalf("prefix match = %+v ok=%v err=%v", d, ok, err)
	}
	if _, ok, err := matchDevice(devices, "nope"); ok || err != nil {
		t.Fatalf("no match: ok=%v err=%v", ok, err)
	}
	devices = append(devices, Device{Kind: KindCast, Name: "GoogleTV-Test-B"})
	if _, _, err := matchDevice(devices, "google"); err == nil || !strings.Contains(err.Error(), "ambiguo") {
		t.Fatalf("ambiguous err = %v", err)
	}
}

func TestSameNameAndAddressDoNotMergeDifferentProtocolIdentities(t *testing.T) {
	castDevice := FromCastDevice("Living Room TV", "192.0.2.40", "Fixture", "CAST-STABLE-A", 8009)
	rokuDevice := FromRokuDevice("Living Room TV", "192.0.2.40", "Fixture", "ROKU-STABLE-B", 8060)
	merged := MergeDiscoveredDevices(
		[]Device{{Kind: KindCast, Name: castDevice.DisplayName, Host: "192.0.2.40", Port: 8009, PhysicalDevice: &castDevice}},
		[]Device{{Kind: KindRoku, Name: rokuDevice.DisplayName, Host: "192.0.2.40", Port: 8060, PhysicalDevice: &rokuDevice}},
	)
	if len(merged) != 2 {
		t.Fatalf("same-name/address observations merged without identity evidence: %+v", merged)
	}
	if merged[0].Physical().ID == merged[1].Physical().ID {
		t.Fatalf("distinct stable identities became one route: %+v", merged)
	}
}

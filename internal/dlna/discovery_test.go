package dlna

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testDescription = `<?xml version="1.0"?>
<root xmlns="urn:schemas-upnp-org:device-1-0">
  <URLBase>http://127.0.0.1:1400/root/</URLBase>
  <device>
    <deviceType>urn:schemas-upnp-org:device:MediaRenderer:1</deviceType>
    <friendlyName>Living &amp; Room</friendlyName>
    <manufacturer>Example</manufacturer>
    <modelName>Renderer X</modelName>
    <UDN>uuid:renderer-001</UDN>
    <serviceList>
      <service>
        <serviceType>urn:schemas-upnp-org:service:AVTransport:2</serviceType>
        <SCPDURL>/AVTransport.xml</SCPDURL>
        <controlURL>control/AVTransport</controlURL>
      </service>
      <service>
        <serviceType>urn:schemas-upnp-org:service:ConnectionManager:3</serviceType>
        <SCPDURL>/ConnectionManager.xml</SCPDURL>
        <controlURL>/upnp/control/ConnectionManager</controlURL>
      </service>
    </serviceList>
  </device>
</root>`

func TestDiscoverWithResponsesResolvesRendererServicesAndDeduplicates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/description.xml" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(testDescription))
	}))
	defer server.Close()
	location := server.URL + "/description.xml"

	devices, err := DiscoverWithResponses(context.Background(), []SSDPResponse{
		{Location: location, SourceHost: "127.0.0.1"},
		{Location: location, SourceHost: "127.0.0.1"},
	}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 {
		t.Fatalf("devices = %d, want one deduplicated renderer", len(devices))
	}
	d := devices[0]
	if d.UDN != "uuid:renderer-001" || d.Name != "Living & Room" || d.Manufacturer != "Example" || d.Model != "Renderer X" {
		t.Fatalf("device identity/metadata = %+v", d)
	}
	if d.AVTransportServiceType != "urn:schemas-upnp-org:service:AVTransport:2" ||
		d.ConnectionManagerServiceType != "urn:schemas-upnp-org:service:ConnectionManager:3" {
		t.Fatalf("service types were not preserved: %+v", d)
	}
	if d.AVTransportControlURL != "http://127.0.0.1:1400/root/control/AVTransport" {
		t.Fatalf("AVTransport control URL = %q", d.AVTransportControlURL)
	}
	if d.ConnectionManagerControlURL != "http://127.0.0.1:1400/upnp/control/ConnectionManager" {
		t.Fatalf("ConnectionManager control URL = %q", d.ConnectionManagerControlURL)
	}
}

func TestDiscoverWithResponsesKeepsUsefulResultButMarksTimedOutDescriptionIncomplete(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer slow.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(testDescription))
	}))
	defer good.Close()
	client := &http.Client{Timeout: 100 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	devices, complete, err := DiscoverWithResponsesCompleteness(ctx, []SSDPResponse{
		{Location: slow.URL + "/description.xml", SourceHost: "127.0.0.1"},
		{Location: good.URL + "/description.xml", SourceHost: "127.0.0.1"},
	}, client)
	if err != nil || complete || len(devices) != 1 {
		t.Fatalf("partial DLNA description scan: devices=%d complete=%t err=%v", len(devices), complete, err)
	}
	// The legacy API remains useful to list the successfully parsed renderer.
	legacy, legacyErr := DiscoverWithResponses(ctx, []SSDPResponse{
		{Location: good.URL + "/description.xml", SourceHost: "127.0.0.1"},
	}, good.Client())
	if legacyErr != nil || len(legacy) != 1 {
		t.Fatalf("legacy DLNA listing changed: devices=%d err=%v", len(legacy), legacyErr)
	}
}

func TestDiscoverWithResponsesRejectsForeignLocationHost(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests++ }))
	defer server.Close()
	_, err := DiscoverWithResponses(context.Background(), []SSDPResponse{{
		Location:   server.URL + "/description.xml",
		SourceHost: "192.0.2.50",
	}}, server.Client())
	if err == nil || !strings.Contains(err.Error(), "source host") {
		t.Fatalf("err = %v, want location/source host mismatch", err)
	}
	if requests != 0 {
		t.Fatalf("description requests = %d, expected no request", requests)
	}
}

func TestParseDescriptionRequiresAVTransportMediaRenderer(t *testing.T) {
	withoutAVTransport := strings.Replace(testDescription, "urn:schemas-upnp-org:service:AVTransport:2", "urn:schemas-upnp-org:service:RenderingControl:1", 1)
	_, err := ParseDescription("http://127.0.0.1:1400/desc.xml", []byte(withoutAVTransport))
	if err == nil || !strings.Contains(err.Error(), "AVTransport") {
		t.Fatalf("err = %v, want missing AVTransport error", err)
	}

	notRenderer := strings.Replace(testDescription, "MediaRenderer:1", "MediaServer:1", 1)
	_, err = ParseDescription("http://127.0.0.1:1400/desc.xml", []byte(notRenderer))
	if err == nil || !strings.Contains(err.Error(), "MediaRenderer") {
		t.Fatalf("err = %v, want non-renderer error", err)
	}
}

func TestParseDescriptionRejectsCrossHostControlURL(t *testing.T) {
	crossHost := strings.Replace(testDescription, "control/AVTransport", "http://192.0.2.99/control/AVTransport", 1)
	_, err := ParseDescription("http://127.0.0.1:1400/desc.xml", []byte(crossHost))
	if err == nil || !strings.Contains(err.Error(), "differs from description host") {
		t.Fatalf("err = %v, want cross-host control URL rejection", err)
	}
}

func TestParseDescriptionRejectsMalformedServiceVersion(t *testing.T) {
	invalid := strings.Replace(testDescription, "AVTransport:2", "AVTransport:v2", 1)
	_, err := ParseDescription("http://127.0.0.1:1400/desc.xml", []byte(invalid))
	if err == nil || !strings.Contains(err.Error(), "invalid UPnP service type") {
		t.Fatalf("err = %v, want malformed service version rejection", err)
	}
}

func TestDiscoverWithResponsesDoesNotFollowRedirects(t *testing.T) {
	redirected := 0
	destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected++ }))
	defer destination.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL+"/description.xml", http.StatusFound)
	}))
	defer redirect.Close()
	_, err := DiscoverWithResponses(context.Background(), []SSDPResponse{{
		Location: redirect.URL + "/description.xml", SourceHost: "127.0.0.1",
	}}, redirect.Client())
	if err == nil || !strings.Contains(err.Error(), "HTTP 302") {
		t.Fatalf("err = %v, want redirect rejected as HTTP 302", err)
	}
	if redirected != 0 {
		t.Fatalf("redirect destination received %d requests", redirected)
	}
}

func TestParseSSDPResponseIsCaseInsensitiveForLocation(t *testing.T) {
	response, ok := parseSSDPResponse([]byte("HTTP/1.1 200 OK\r\nLoCaTiOn: http://192.0.2.10:1400/description.xml\r\n\r\n"), "192.0.2.10")
	if !ok || response.Location != "http://192.0.2.10:1400/description.xml" || response.SourceHost != "192.0.2.10" {
		t.Fatalf("response=%+v ok=%v", response, ok)
	}
}

func TestSSDPSearchMessageUsesExactTargetAndRejectsHeaderInjection(t *testing.T) {
	message, err := ssdpSearchMessage("urn:lge-com:service:webos-second-screen:1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(message, "ST: urn:lge-com:service:webos-second-screen:1\r\n") {
		t.Fatalf("M-SEARCH message has wrong target: %q", message)
	}
	if _, err := ssdpSearchMessage("urn:example:service\r\nST: ssdp:all"); err == nil {
		t.Fatal("M-SEARCH target with header injection was accepted")
	}
	targeted, err := ssdpSearchMessageTo(MediaRendererDeviceType, "192.0.2.34:1900")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(targeted, "HOST: 192.0.2.34:1900\r\n") || !strings.Contains(targeted, "ST: "+MediaRendererDeviceType+"\r\n") {
		t.Fatalf("targeted M-SEARCH message = %q", targeted)
	}
	if _, err := SearchSSDPAt(context.Background(), "192.0.2.0/24", MediaRendererDeviceType); err == nil {
		t.Fatal("targeted SSDP accepted a network range instead of one IPv4 host")
	}
}

func TestParseSSDPResponseCapturesTargetAndUSN(t *testing.T) {
	response, ok := parseSSDPResponse([]byte("HTTP/1.1 200 OK\r\n"+
		"LOCATION: http://192.0.2.10:3000/description.xml\r\n"+
		"ST: urn:lge-com:service:webos-second-screen:1\r\n"+
		"USN: uuid:tv-001::urn:lge-com:service:webos-second-screen:1\r\n\r\n"), "192.0.2.10")
	if !ok || response.ServiceType != "urn:lge-com:service:webos-second-screen:1" ||
		response.USN != "uuid:tv-001::urn:lge-com:service:webos-second-screen:1" {
		t.Fatalf("response=%+v ok=%v", response, ok)
	}
}

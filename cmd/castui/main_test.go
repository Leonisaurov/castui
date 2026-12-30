package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/dlna"
	"github.com/leonisauro/castui/internal/streaming"
)

func TestOpenDebugLogOffWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "castui.log")
	t.Setenv("CASTUI_LOG", path)

	lg, closeLog, err := openDebugLog(false)
	if err != nil {
		t.Fatal(err)
	}
	defer closeLog()
	if lg != nil {
		t.Fatal("logger != nil without debug")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("log file created without debug: %v", err)
	}
}

func TestOpenDebugLogOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "castui.log")
	t.Setenv("CASTUI_LOG", path)

	lg, closeLog, err := openDebugLog(true)
	if err != nil {
		t.Fatal(err)
	}
	if lg == nil {
		t.Fatal("logger == nil with debug")
	}
	lg.Printf("hola %s", "mundo")
	closeLog()

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "hola mundo") {
		t.Fatalf("log content = %q", b)
	}
}

func TestStreamingServiceRegistersCastRokuAndDLNACapabilities(t *testing.T) {
	service, err := newStreamingService()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		device   device.Device
		protocol string
	}{
		{"Cast", device.Device{Kind: device.KindCast, Name: "Cast", Host: "192.0.2.1", Port: device.CastPort}, "cast"},
		{"Roku", device.Device{Kind: device.KindRoku, Name: "Roku", Host: "192.0.2.2", Port: device.RokuPort}, "roku-ecp"},
		{"DLNA", device.FromDLNA(dlna.Device{
			UDN: "uuid:renderer-1", Name: "Renderer", Host: "192.0.2.3", Port: 1400,
			AVTransportControlURL:       "http://192.0.2.3:1400/avtransport",
			ConnectionManagerControlURL: "http://192.0.2.3:1400/connectionmanager",
		}), dlna.Protocol},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			protocols := service.Protocols(streamingTarget(tc.device))
			if len(protocols) != 1 || protocols[0] != tc.protocol {
				t.Fatalf("streaming protocols = %v, want %q", protocols, tc.protocol)
			}
		})
	}

	remoteOnly := device.Device{Kind: device.KindAndroidTV, Name: "Remote only", Host: "192.0.2.4"}
	if _, _, err := openStreamingSession(context.Background(), service, remoteOnly); err == nil {
		t.Fatal("remote-only endpoint was routed to a streaming connector")
	}
	unknown := device.Device{Kind: device.Kind("future-stream"), Name: "Unknown", Host: "192.0.2.5"}
	if _, _, err := openStreamingSession(context.Background(), service, unknown); err == nil {
		t.Fatal("unknown Kind was routed to a streaming connector")
	}
}

func TestStreamingFactoryUsesDiscoveredUPnPServiceVersions(t *testing.T) {
	var actions []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := strings.Trim(r.Header.Get("SOAPACTION"), `"`)
		actions = append(actions, action)
		serviceType := "urn:schemas-upnp-org:service:AVTransport:2"
		inner := ""
		if strings.HasSuffix(action, "#GetProtocolInfo") {
			serviceType = "urn:schemas-upnp-org:service:ConnectionManager:3"
			inner = `<Source></Source><Sink>http-get:*:video/mp4:*</Sink>`
		}
		name := action[strings.LastIndex(action, "#")+1:]
		w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
		_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:%sResponse xmlns:u="%s">%s</u:%sResponse></s:Body></s:Envelope>`, name, serviceType, inner, name)
	}))
	defer server.Close()
	address := strings.TrimPrefix(server.URL, "http://")
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	dev := device.FromDLNA(dlna.Device{
		UDN: "uuid:renderer-versions", Name: "Renderer", Host: host, Port: port,
		AVTransportServiceType:       "urn:schemas-upnp-org:service:AVTransport:2",
		AVTransportControlURL:        server.URL + "/avtransport",
		ConnectionManagerServiceType: "urn:schemas-upnp-org:service:ConnectionManager:3",
		ConnectionManagerControlURL:  server.URL + "/connectionmanager",
	})
	service, err := newStreamingService()
	if err != nil {
		t.Fatal(err)
	}
	session, _, err := openStreamingSession(context.Background(), service, dev)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Load(context.Background(), streaming.Media{
		URL: "http://127.0.0.1:9000/media.mp4", MIME: "video/mp4", Local: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`urn:schemas-upnp-org:service:ConnectionManager:3#GetProtocolInfo`,
		`urn:schemas-upnp-org:service:AVTransport:2#SetAVTransportURI`,
		`urn:schemas-upnp-org:service:AVTransport:2#Play`,
	}
	if len(actions) != len(want) {
		t.Fatalf("SOAP actions = %v, want %v", actions, want)
	}
	for i := range want {
		if actions[i] != want[i] {
			t.Fatalf("SOAP actions = %v, want %v", actions, want)
		}
	}
}

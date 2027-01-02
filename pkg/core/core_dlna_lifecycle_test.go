package core

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/dlna"
)

func TestBuiltInDLNASessionLivesAfterOpenCallAndStopsOnClose(t *testing.T) {
	var transportQueries atomic.Int32
	var transportState atomic.Value
	transportState.Store("STOPPED")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)
		action := req.Header.Get("SOAPACTION")
		switch {
		case strings.Contains(action, "#GetProtocolInfo"):
			writeCoreSOAP(w, "GetProtocolInfo", `<Sink>http-get:*:video/mp4:*</Sink>`)
		case strings.Contains(action, "#GetTransportInfo"):
			transportQueries.Add(1)
			writeCoreSOAP(w, "GetTransportInfo", `<CurrentTransportState>`+transportState.Load().(string)+`</CurrentTransportState><CurrentTransportStatus>OK</CurrentTransportStatus><CurrentSpeed>1</CurrentSpeed>`)
		case strings.Contains(action, "#GetPositionInfo"):
			writeCoreSOAP(w, "GetPositionInfo", `<TrackDuration>00:00:10.000</TrackDuration><RelTime>00:00:00.000</RelTime>`)
		case strings.Contains(action, "#GetMediaInfo"):
			writeCoreSOAP(w, "GetMediaInfo", `<CurrentURI>http://fixture.invalid/owned.mp4</CurrentURI><MediaDuration>00:00:10.000</MediaDuration>`)
		case strings.Contains(action, "#SetAVTransportURI"):
			transportState.Store("STOPPED")
			writeCoreSOAP(w, "SetAVTransportURI", "")
		case strings.Contains(action, "#Play"):
			transportState.Store("PLAYING")
			writeCoreSOAP(w, "Play", "")
		default:
			writeCoreSOAP(w, "Action", "")
		}
	}))
	defer server.Close()

	app, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	native := device.FromDLNA(dlna.Device{
		UDN: "uuid:core-loopback-renderer", Name: "Core loopback fixture", Host: "127.0.0.1", Port: 80,
		AVTransportServiceType:       dlna.AVTransportServiceType,
		AVTransportControlURL:        server.URL + "/avtransport",
		ConnectionManagerServiceType: dlna.ConnectionManagerServiceType,
		ConnectionManagerControlURL:  server.URL + "/connectionmanager",
	})
	selected := publicDevice(native.Physical())
	app.replaceDevices([]Device{selected}, []device.Device{native})

	openCtx, cancelOpen := context.WithCancel(context.Background())
	session, err := app.OpenPlayback(openCtx, selected.ID)
	if err != nil {
		t.Fatalf("open built-in DLNA session: %v", err)
	}
	cancelOpen()
	// DLNA's production poll interval is two seconds. A successful explicit
	// Open must leave the adapter-owned poller alive beyond the caller stack.
	deadline := time.Now().Add(2500 * time.Millisecond)
	for transportQueries.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := transportQueries.Load(); got == 0 {
		t.Fatal("built-in DLNA session stopped polling when OpenPlayback returned")
	}
	media := Media{URL: "http://fixture.invalid/owned.mp4", MIME: "video/mp4", Duration: 10 * time.Second}
	if err := session.Load(context.Background(), media); err != nil {
		t.Fatalf("first public load: %v", err)
	}
	state, err := session.Status(context.Background())
	if err != nil || state.LoadGeneration != 1 {
		t.Fatalf("first public load generation=%d err=%v", state.LoadGeneration, err)
	}
	if err := session.Load(context.Background(), media); err != nil {
		t.Fatalf("replacement public load: %v", err)
	}
	state, err = session.Status(context.Background())
	if err != nil || state.LoadGeneration != 2 {
		t.Fatalf("replacement public load generation=%d err=%v", state.LoadGeneration, err)
	}
	if err := session.Close(); err != nil {
		t.Fatalf("close playback session: %v", err)
	}
	queriesAtClose := transportQueries.Load()
	time.Sleep(100 * time.Millisecond)
	if got := transportQueries.Load(); got != queriesAtClose {
		t.Fatalf("DLNA poll continued after session Close: before=%d after=%d", queriesAtClose, got)
	}
}

func writeCoreSOAP(w http.ResponseWriter, action, body string) {
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	_, _ = io.WriteString(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:`+action+`Response xmlns:u="urn:schemas-upnp-org:service:ConnectionManager:1">`+body+`</u:`+action+`Response></s:Body></s:Envelope>`)
}

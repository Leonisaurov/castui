package dlna

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/streaming"
)

type testSOAPAction struct {
	XMLName            xml.Name
	CurrentURI         string `xml:"CurrentURI"`
	CurrentURIMetaData string `xml:"CurrentURIMetaData"`
	Unit               string `xml:"Unit"`
	Target             string `xml:"Target"`
}

type testSOAPEnvelope struct {
	Body struct {
		Action testSOAPAction `xml:",any"`
	} `xml:"Body"`
}

func TestSessionLoadBuildsDIDLAndKeepsCloseSeparateFromStop(t *testing.T) {
	var mu sync.Mutex
	var actions []string
	currentURI := ""
	currentMetadata := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := strings.Trim(strings.Trim(r.Header.Get("SOAPACTION"), `"`), " ")
		action = action[strings.LastIndex(action, "#")+1:]
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read SOAP: %v", err)
			return
		}
		var request testSOAPEnvelope
		if err := xml.Unmarshal(body, &request); err != nil {
			t.Errorf("decode %s request: %v", action, err)
			return
		}
		mu.Lock()
		actions = append(actions, action)
		if action == "SetAVTransportURI" {
			currentURI = request.Body.Action.CurrentURI
			currentMetadata = request.Body.Action.CurrentURIMetaData
		}
		mu.Unlock()
		switch action {
		case "GetProtocolInfo":
			writeSOAPResponse(w, action, `<Source></Source><Sink>http-get:*:video/mp4:*,http-get:*:audio/mpeg:*</Sink>`)
		case "GetTransportInfo":
			writeSOAPResponse(w, action, `<CurrentTransportState>PLAYING</CurrentTransportState><CurrentTransportStatus>OK</CurrentTransportStatus><CurrentSpeed>1</CurrentSpeed>`)
		case "GetPositionInfo":
			writeSOAPResponse(w, action, `<TrackDuration>00:10:00.000</TrackDuration><RelTime>00:01:02.500</RelTime>`)
		case "GetMediaInfo":
			mu.Lock()
			uri := currentURI
			mu.Unlock()
			writeSOAPResponse(w, action, fmt.Sprintf(`<CurrentURI>%s</CurrentURI>`, xmlEscape(uri)))
		default:
			writeSOAPResponse(w, action, "")
		}
	}))
	defer server.Close()

	session, err := NewSession(context.Background(), SessionConfig{
		AVTransportControlURL:       server.URL + "/avtransport",
		ConnectionManagerControlURL: server.URL + "/connectionmanager",
		Client:                      server.Client(),
		PollInterval:                time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	media := streaming.Media{
		URL:      "http://127.0.0.1:9000/movie.mp4?token=opaque",
		MIME:     "video/mp4",
		Title:    `Film & <friends>`,
		Size:     123456,
		Duration: 62*time.Minute + 9*time.Second + 602*time.Millisecond,
		Bitrate:  3000000,
		Width:    1920,
		Height:   1080,
		Local:    true,
	}
	if err := session.Load(context.Background(), media); err != nil {
		t.Fatal(err)
	}
	if !session.OwnsPlayback() {
		t.Fatal("Load must establish playback ownership")
	}
	if got := session.Capabilities().SupportedMIMETypes; len(got) != 2 || got[0] != "video/mp4" || got[1] != "audio/mpeg" {
		t.Fatalf("supported MIME types = %v", got)
	}
	if session.Capabilities().AutoAdvance {
		t.Fatal("DLNA must not infer natural completion from STOPPED")
	}

	mu.Lock()
	gotActions := append([]string(nil), actions...)
	metadata := currentMetadata
	mu.Unlock()
	if len(gotActions) != 3 || gotActions[0] != "GetProtocolInfo" || gotActions[1] != "SetAVTransportURI" || gotActions[2] != "Play" {
		t.Fatalf("SOAP action order = %v", gotActions)
	}
	var didl struct {
		Item struct {
			Title    string `xml:"title"`
			Class    string `xml:"class"`
			Resource struct {
				URL          string `xml:",chardata"`
				ProtocolInfo string `xml:"protocolInfo,attr"`
				Size         string `xml:"size,attr"`
				Duration     string `xml:"duration,attr"`
				Bitrate      string `xml:"bitrate,attr"`
				Resolution   string `xml:"resolution,attr"`
			} `xml:"res"`
		} `xml:"item"`
	}
	if err := xml.Unmarshal([]byte(metadata), &didl); err != nil {
		t.Fatalf("invalid DIDL-Lite metadata: %v\n%s", err, metadata)
	}
	if didl.Item.Title != media.Title || didl.Item.Class != "object.item.videoItem" ||
		didl.Item.Resource.URL != media.URL || didl.Item.Resource.ProtocolInfo != "http-get:*:video/mp4:*" ||
		didl.Item.Resource.Size != "123456" || didl.Item.Resource.Duration != "01:02:09.602" ||
		didl.Item.Resource.Bitrate != "3000000" || didl.Item.Resource.Resolution != "1920x1080" {
		t.Fatalf("DIDL-Lite metadata = %+v", didl.Item)
	}

	// Close releases the poller/client but must not stop media by itself; the
	// TUI's ownership policy explicitly issues Stop before Close when needed.
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got := actions[len(actions)-1]; got != "Play" {
		t.Fatalf("Close unexpectedly issued %q", got)
	}
}

func TestSessionLoadRejectsUnsupportedSinkMIME(t *testing.T) {
	var mu sync.Mutex
	var actions []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := r.Header.Get("SOAPACTION")
		mu.Lock()
		actions = append(actions, action)
		mu.Unlock()
		writeSOAPResponse(w, "GetProtocolInfo", `<Source></Source><Sink>http-get:*:audio/mpeg:*</Sink>`)
	}))
	defer server.Close()
	session, err := NewSession(context.Background(), SessionConfig{
		AVTransportControlURL:       server.URL + "/avtransport",
		ConnectionManagerControlURL: server.URL + "/connectionmanager",
		Client:                      server.Client(),
		PollInterval:                time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	err = session.Load(context.Background(), streaming.Media{
		URL: "http://127.0.0.1/movie.mkv", MIME: "video/x-matroska", Local: true,
	})
	if err == nil || !strings.Contains(err.Error(), "not advertised") {
		t.Fatalf("Load error = %v, want unsupported sink MIME", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(actions) != 1 || !strings.Contains(actions[0], "GetProtocolInfo") {
		t.Fatalf("actions = %v, unsupported media must not be sent", actions)
	}
}

func TestSessionLoadRejectsNonHTTPURLBeforeTransportAction(t *testing.T) {
	var actions int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actions++
		writeSOAPResponse(w, "GetProtocolInfo", `<Source></Source><Sink>http-get:*:video/mp4:*</Sink>`)
	}))
	defer server.Close()
	session, err := NewSession(context.Background(), SessionConfig{
		AVTransportControlURL:       server.URL + "/avtransport",
		ConnectionManagerControlURL: server.URL + "/connectionmanager",
		Client:                      server.Client(),
		PollInterval:                time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	err = session.Load(context.Background(), streaming.Media{URL: "file:///etc/passwd", MIME: "video/mp4", Local: true})
	if err == nil || !strings.Contains(err.Error(), "HTTP(S)") {
		t.Fatalf("Load error = %v, want HTTP URL validation error", err)
	}
	if actions != 1 {
		t.Fatalf("SOAP requests = %d, want only GetProtocolInfo", actions)
	}
}

func TestNewSessionPropagatesSOAPFault(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprint(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnP failure</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>714</errorCode><errorDescription>Illegal MIME type</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
	}))
	defer server.Close()
	_, err := NewSession(context.Background(), SessionConfig{
		AVTransportControlURL:       server.URL + "/avtransport",
		ConnectionManagerControlURL: server.URL + "/connectionmanager",
		Client:                      server.Client(),
		PollInterval:                time.Hour,
	})
	if err == nil || !strings.Contains(err.Error(), "Illegal MIME type") {
		t.Fatalf("NewSession error = %v, want UPnP SOAP error description", err)
	}
}

func TestStoppedTransportStateIsNotNaturalCompletion(t *testing.T) {
	if got := mapTransportState("STOPPED"); got != "IDLE" || got == "FINISHED" {
		t.Fatalf("STOPPED mapped to %q, want non-finished IDLE", got)
	}
}

func TestSessionTransportActionsAndSeekArguments(t *testing.T) {
	var mu sync.Mutex
	var actions []string
	seekUnit, seekTarget := "", ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := strings.Trim(r.Header.Get("SOAPACTION"), `"`)
		action = action[strings.LastIndex(action, "#")+1:]
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read SOAP: %v", err)
			return
		}
		var request testSOAPEnvelope
		if err := xml.Unmarshal(body, &request); err != nil {
			t.Errorf("decode %s request: %v", action, err)
			return
		}
		mu.Lock()
		actions = append(actions, action)
		if action == "Seek" {
			seekUnit, seekTarget = request.Body.Action.Unit, request.Body.Action.Target
		}
		mu.Unlock()
		if action == "GetProtocolInfo" {
			writeSOAPResponse(w, action, `<Source></Source><Sink>http-get:*:video/mp4:*</Sink>`)
		} else {
			writeSOAPResponse(w, action, "")
		}
	}))
	defer server.Close()
	session, err := NewSession(context.Background(), SessionConfig{
		AVTransportControlURL:       server.URL + "/avtransport",
		ConnectionManagerControlURL: server.URL + "/connectionmanager",
		Client:                      server.Client(),
		PollInterval:                time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Load(context.Background(), streaming.Media{URL: "http://127.0.0.1/movie.mp4", MIME: "video/mp4", Local: true}); err != nil {
		t.Fatal(err)
	}
	if err := session.Pause(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := session.Seek(context.Background(), 90*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := session.Play(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := session.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if session.OwnsPlayback() {
		t.Fatal("explicit Stop must clear session ownership")
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{"GetProtocolInfo", "SetAVTransportURI", "Play", "Pause", "Seek", "Play", "Stop"}
	if len(actions) != len(want) {
		t.Fatalf("actions = %v, want %v", actions, want)
	}
	for i := range want {
		if actions[i] != want[i] {
			t.Fatalf("actions = %v, want %v", actions, want)
		}
	}
	if seekUnit != "REL_TIME" || seekTarget != "00:01:30.000" {
		t.Fatalf("Seek unit=%q target=%q", seekUnit, seekTarget)
	}
}

func TestLoadFailureCleanupRevalidatesOwnership(t *testing.T) {
	for _, test := range []struct {
		name            string
		replaceURI      bool
		failURIRecheck  bool
		wantStopCalls   int
		wantOwnPlayback bool
	}{
		{name: "external URI is not stopped", replaceURI: true},
		{name: "owned URI is stopped", wantStopCalls: 1},
		{name: "failed recheck preserves ownership", failURIRecheck: true, wantOwnPlayback: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			const externalURI = "http://127.0.0.1/external.mp4"
			var actions []string
			currentURI := ""
			stopCalls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				action := strings.Trim(r.Header.Get("SOAPACTION"), `"`)
				action = action[strings.LastIndex(action, "#")+1:]
				actions = append(actions, action)
				switch action {
				case "GetProtocolInfo":
					writeSOAPResponse(w, action, `<Source></Source><Sink>http-get:*:video/mp4:*</Sink>`)
				case "SetAVTransportURI":
					body, err := io.ReadAll(r.Body)
					if err != nil {
						t.Errorf("read SetAVTransportURI: %v", err)
						return
					}
					var request testSOAPEnvelope
					if err := xml.Unmarshal(body, &request); err != nil {
						t.Errorf("decode SetAVTransportURI: %v", err)
						return
					}
					currentURI = request.Body.Action.CurrentURI
					writeSOAPResponse(w, action, "")
				case "Play":
					// Model another controller taking over after URI assignment
					// and a renderer refusing Play during a transition.
					if test.replaceURI {
						currentURI = externalURI
					}
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnP failure</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>701</errorCode><errorDescription>Transition not available</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
				case "GetMediaInfo":
					if test.failURIRecheck {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					writeSOAPResponse(w, action, `<CurrentURI>`+xmlEscape(currentURI)+`</CurrentURI>`)
				case "Stop":
					stopCalls++
					writeSOAPResponse(w, action, "")
				default:
					writeSOAPResponse(w, action, "")
				}
			}))
			defer server.Close()

			session, err := NewSession(context.Background(), SessionConfig{
				AVTransportControlURL:       server.URL + "/avtransport",
				ConnectionManagerControlURL: server.URL + "/connectionmanager",
				Client:                      server.Client(),
				PollInterval:                time.Hour,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()

			err = session.Load(context.Background(), streaming.Media{
				URL: "http://127.0.0.1/ours.mp4", MIME: "video/mp4", Local: true,
			})
			if err == nil || !strings.Contains(err.Error(), "Transition not available") {
				t.Fatalf("Load error = %v, want propagated UPnP 701 description", err)
			}
			if stopCalls != test.wantStopCalls {
				t.Fatalf("cleanup Stop calls=%d, want %d; actions=%v", stopCalls, test.wantStopCalls, actions)
			}
			if got := session.OwnsPlayback(); got != test.wantOwnPlayback {
				t.Fatalf("OwnsPlayback() = %v, want %v", got, test.wantOwnPlayback)
			}
			checkedCurrentURI := false
			for _, action := range actions {
				if action == "GetMediaInfo" {
					checkedCurrentURI = true
					break
				}
			}
			if !checkedCurrentURI {
				t.Fatalf("cleanup did not revalidate CurrentURI before Stop; actions=%v", actions)
			}
		})
	}
}

func TestLoadPlayTimeoutKeepsAcceptedURIBuffering(t *testing.T) {
	var mu sync.Mutex
	var actions []string
	currentURI := ""
	playRelease := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := strings.Trim(r.Header.Get("SOAPACTION"), `"`)
		action = action[strings.LastIndex(action, "#")+1:]
		mu.Lock()
		actions = append(actions, action)
		mu.Unlock()
		switch action {
		case "GetProtocolInfo":
			writeSOAPResponse(w, action, `<Source></Source><Sink>http-get:*:video/mp4:*</Sink>`)
		case "SetAVTransportURI":
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read SetAVTransportURI: %v", err)
				return
			}
			var request testSOAPEnvelope
			if err := xml.Unmarshal(body, &request); err != nil {
				t.Errorf("decode SetAVTransportURI: %v", err)
				return
			}
			mu.Lock()
			currentURI = request.Body.Action.CurrentURI
			mu.Unlock()
			writeSOAPResponse(w, action, "")
		case "Play":
			<-playRelease
		case "GetMediaInfo":
			mu.Lock()
			uri := currentURI
			mu.Unlock()
			writeSOAPResponse(w, action, `<CurrentURI>`+xmlEscape(uri)+`</CurrentURI>`)
		case "Stop":
			writeSOAPResponse(w, action, "")
		default:
			writeSOAPResponse(w, action, "")
		}
	}))
	defer server.Close()
	defer close(playRelease)

	client := &http.Client{Timeout: 100 * time.Millisecond}
	session, err := NewSession(context.Background(), SessionConfig{
		AVTransportControlURL:       server.URL + "/avtransport",
		ConnectionManagerControlURL: server.URL + "/connectionmanager",
		Client:                      client,
		PollInterval:                time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	media := streaming.Media{URL: "http://127.0.0.1/ours.mp4", MIME: "video/mp4", Local: true}
	if err := session.Load(context.Background(), media); err != nil {
		t.Fatalf("Load() returned error for pending Play timeout: %v", err)
	}
	if !session.OwnsPlayback() {
		t.Fatal("Load() lost ownership after the renderer accepted CurrentURI")
	}
	if got := session.Snapshot(time.Now()).PlayerState; got != "BUFFERING" {
		t.Fatalf("state after Play timeout = %q, want BUFFERING", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if currentURI != media.URL {
		t.Fatalf("CurrentURI = %q, want %q", currentURI, media.URL)
	}
	for _, action := range actions {
		if action == "Stop" || action == "GetMediaInfo" {
			t.Fatalf("Play timeout unexpectedly triggered cleanup actions: %v", actions)
		}
	}
}

func TestStatusBoundsStartupAndReconcilesLateAndExternalPlayback(t *testing.T) {
	var mu sync.Mutex
	currentURI := ""
	transportState := "STOPPED"
	transportStatus := "OK"
	stopCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := strings.Trim(r.Header.Get("SOAPACTION"), `"`)
		action = action[strings.LastIndex(action, "#")+1:]
		switch action {
		case "GetProtocolInfo":
			writeSOAPResponse(w, action, `<Source></Source><Sink>http-get:*:video/mp4:*</Sink>`)
		case "SetAVTransportURI":
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read SetAVTransportURI: %v", err)
				return
			}
			var request testSOAPEnvelope
			if err := xml.Unmarshal(body, &request); err != nil {
				t.Errorf("decode SetAVTransportURI: %v", err)
				return
			}
			mu.Lock()
			currentURI = request.Body.Action.CurrentURI
			mu.Unlock()
			writeSOAPResponse(w, action, "")
		case "GetTransportInfo":
			mu.Lock()
			state := transportState
			status := transportStatus
			mu.Unlock()
			writeSOAPResponse(w, action, `<CurrentTransportState>`+state+`</CurrentTransportState><CurrentTransportStatus>`+status+`</CurrentTransportStatus>`)
		case "GetPositionInfo":
			writeSOAPResponse(w, action, `<RelTime>00:00:00</RelTime><TrackDuration>00:00:10</TrackDuration>`)
		case "GetMediaInfo":
			mu.Lock()
			uri := currentURI
			mu.Unlock()
			writeSOAPResponse(w, action, `<CurrentURI>`+xmlEscape(uri)+`</CurrentURI><MediaDuration>00:00:10</MediaDuration>`)
		case "Stop":
			mu.Lock()
			stopCalls++
			mu.Unlock()
			writeSOAPResponse(w, action, "")
		default:
			writeSOAPResponse(w, action, "")
		}
	}))
	defer server.Close()

	session, err := NewSession(context.Background(), SessionConfig{
		AVTransportControlURL:       server.URL + "/avtransport",
		ConnectionManagerControlURL: server.URL + "/connectionmanager",
		Client:                      server.Client(),
		PollInterval:                time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	media := streaming.Media{URL: "http://127.0.0.1/ours.mp4", MIME: "video/mp4", Local: true}
	if err := session.Load(context.Background(), media); err != nil {
		t.Fatal(err)
	}

	state, err := session.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.PlayerState != "BUFFERING" || state.ErrorMessage != "" {
		t.Fatalf("before startup deadline state = %+v, want inconclusive BUFFERING", state)
	}
	mu.Lock()
	transportStatus = "ERROR_OCCURRED"
	mu.Unlock()
	state, err = session.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.PlayerState != "IDLE" || state.IdleReason != "ERROR" || !strings.Contains(state.ErrorMessage, "ERROR_OCCURRED") {
		t.Fatalf("definitive renderer error state = %+v", state)
	}
	mu.Lock()
	transportStatus = "OK"
	mu.Unlock()
	session.mu.Lock()
	session.startPending = true
	session.startDeadline = time.Now().Add(time.Second)
	session.state.ErrorMessage = ""
	session.mu.Unlock()
	state, err = session.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.PlayerState != "BUFFERING" || state.ErrorMessage != "" {
		t.Fatalf("before startup deadline after error state = %+v", state)
	}
	session.mu.Lock()
	session.startDeadline = time.Now().Add(-time.Second)
	session.mu.Unlock()
	state, err = session.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.PlayerState != "IDLE" || state.IdleReason != "START_TIMEOUT" || !strings.Contains(state.ErrorMessage, "no confirmado") || !session.OwnsPlayback() {
		t.Fatalf("after startup deadline state = %+v owned=%v", state, session.OwnsPlayback())
	}

	mu.Lock()
	transportState = "PLAYING"
	mu.Unlock()
	state, err = session.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.PlayerState != "PLAYING" || state.ErrorMessage != "" || !session.OwnsPlayback() {
		t.Fatalf("late playback state = %+v owned=%v", state, session.OwnsPlayback())
	}

	mu.Lock()
	currentURI = "http://external.example/other.mp4"
	transportState = "STOPPED"
	mu.Unlock()
	state, err = session.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if session.OwnsPlayback() || state.ErrorMessage != "" {
		t.Fatalf("external URI replacement retained ownership/error: state=%+v owned=%v", state, session.OwnsPlayback())
	}
	mu.Lock()
	defer mu.Unlock()
	if stopCalls != 0 {
		t.Fatalf("status reconciliation sent %d Stop commands", stopCalls)
	}
}

func TestStopIfOwnedRevalidatesCurrentURI(t *testing.T) {
	for _, external := range []bool{false, true} {
		name := "same URI"
		if external {
			name = "external URI"
		}
		t.Run(name, func(t *testing.T) {
			currentURI := ""
			var actions []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				action := strings.Trim(r.Header.Get("SOAPACTION"), `"`)
				action = action[strings.LastIndex(action, "#")+1:]
				actions = append(actions, action)
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read SOAP: %v", err)
					return
				}
				var request testSOAPEnvelope
				if err := xml.Unmarshal(body, &request); err != nil {
					t.Errorf("decode %s request: %v", action, err)
					return
				}
				switch action {
				case "GetProtocolInfo":
					writeSOAPResponse(w, action, `<Source></Source><Sink>http-get:*:video/mp4:*</Sink>`)
				case "SetAVTransportURI":
					currentURI = request.Body.Action.CurrentURI
					writeSOAPResponse(w, action, "")
				case "GetCurrentTransportActions":
					writeSOAPResponse(w, action, "<Actions>Play, Seek</Actions>")
				case "GetMediaInfo":
					if external {
						writeSOAPResponse(w, action, `<CurrentURI>http://127.0.0.1/external.mp4</CurrentURI>`)
					} else {
						writeSOAPResponse(w, action, `<CurrentURI>`+xmlEscape(currentURI)+`</CurrentURI>`)
					}
				default:
					writeSOAPResponse(w, action, "")
				}
			}))
			defer server.Close()
			session, err := NewSession(context.Background(), SessionConfig{
				AVTransportControlURL:       server.URL + "/avtransport",
				ConnectionManagerControlURL: server.URL + "/connectionmanager",
				Client:                      server.Client(),
				PollInterval:                time.Hour,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := session.Load(context.Background(), streaming.Media{
				URL: "http://127.0.0.1/ours.mp4", MIME: "video/mp4", Local: true,
			}); err != nil {
				t.Fatal(err)
			}
			seekErr := session.SeekIfOwned(context.Background(), "http://127.0.0.1/ours.mp4", time.Second)
			if (seekErr != nil) != external {
				t.Fatalf("seek external=%v err=%v", external, seekErr)
			}
			seekCount := 0
			for _, a := range actions {
				if a == "Seek" {
					seekCount++
				}
			}
			if (external && seekCount != 0) || (!external && seekCount != 1) {
				t.Fatalf("actions: %v", actions)
			}
			stopped, err := session.StopIfOwned(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			wantStopped := !external
			if stopped != wantStopped || session.OwnsPlayback() {
				t.Fatalf("stopped=%v owns=%v external=%v", stopped, session.OwnsPlayback(), external)
			}
			stopCount := 0
			for _, action := range actions {
				if action == "Stop" {
					stopCount++
				}
			}
			wantStopCount := 1
			if external {
				wantStopCount = 0
			}
			if stopCount != wantStopCount {
				t.Fatalf("Stop calls=%d, want %d; actions=%v", stopCount, wantStopCount, actions)
			}
			if err := session.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSessionStatusMapsUPnPStateAndPosition(t *testing.T) {
	currentURI := "http://127.0.0.1/movie.mp4"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := strings.Trim(r.Header.Get("SOAPACTION"), `"`)
		action = action[strings.LastIndex(action, "#")+1:]
		switch action {
		case "GetProtocolInfo":
			writeSOAPResponse(w, action, `<Source></Source><Sink>http-get:*:video/mp4:*</Sink>`)
		case "GetTransportInfo":
			writeSOAPResponse(w, action, `<CurrentTransportState>PAUSED_PLAYBACK</CurrentTransportState><CurrentTransportStatus>OK</CurrentTransportStatus><CurrentSpeed>1</CurrentSpeed>`)
		case "GetPositionInfo":
			writeSOAPResponse(w, action, `<TrackDuration>00:00:00.000</TrackDuration><RelTime>00:01:02.500</RelTime>`)
		case "GetMediaInfo":
			writeSOAPResponse(w, action, `<CurrentURI>`+xmlEscape(currentURI)+`</CurrentURI><MediaDuration>00:10:00.000</MediaDuration>`)
		}
	}))
	defer server.Close()
	session, err := NewSession(context.Background(), SessionConfig{
		AVTransportControlURL:       server.URL + "/avtransport",
		ConnectionManagerControlURL: server.URL + "/connectionmanager",
		Client:                      server.Client(),
		PollInterval:                time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Load(context.Background(), streaming.Media{URL: currentURI, MIME: "video/mp4", Local: true}); err != nil {
		t.Fatal(err)
	}
	state, err := session.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.PlayerState != "PAUSED" || state.Position != 62*time.Second+500*time.Millisecond || state.Duration != 10*time.Minute {
		t.Fatalf("state = %+v", state)
	}
	if !session.OwnsPlayback() {
		t.Fatal("matching current URI should retain ownership")
	}
	currentURI = "http://127.0.0.1/external.mp4"
	if _, err := session.Status(context.Background()); err != nil {
		t.Fatal(err)
	}
	if session.OwnsPlayback() {
		t.Fatal("session must relinquish ownership after the renderer URI changes")
	}
}

func TestStatusDistinguishesExplicitZeroFromMissingPosition(t *testing.T) {
	for _, tc := range []struct {
		name, relTime string
		unknown       bool
	}{
		{name: "explicit zero", relTime: `<RelTime>00:00:00</RelTime>`, unknown: false},
		{name: "missing", relTime: "", unknown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				action := strings.Trim(r.Header.Get("SOAPACTION"), `"`)
				action = action[strings.LastIndex(action, "#")+1:]
				switch action {
				case "GetProtocolInfo":
					writeSOAPResponse(w, action, `<Sink>http-get:*:video/mp4:*</Sink>`)
				case "GetTransportInfo":
					writeSOAPResponse(w, action, `<CurrentTransportState>PLAYING</CurrentTransportState><CurrentTransportStatus>OK</CurrentTransportStatus>`)
				case "GetPositionInfo":
					writeSOAPResponse(w, action, `<TrackDuration>00:01:00</TrackDuration>`+tc.relTime)
				case "GetMediaInfo":
					writeSOAPResponse(w, action, `<CurrentURI>http://127.0.0.1/fixture.mp4</CurrentURI><MediaDuration>00:01:00</MediaDuration>`)
				default:
					writeSOAPResponse(w, action, "")
				}
			}))
			defer server.Close()
			session, err := NewSession(context.Background(), SessionConfig{
				AVTransportControlURL:       server.URL + "/avtransport",
				ConnectionManagerControlURL: server.URL + "/connectionmanager",
				Client:                      server.Client(),
				PollInterval:                time.Hour,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			state, err := session.Status(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if state.PositionUnknown != tc.unknown || (!tc.unknown && state.Position != 0) {
				t.Fatalf("status position=%s unknown=%v; want zero/unknown=%v", state.Position, state.PositionUnknown, tc.unknown)
			}
		})
	}
}

func TestParseDIDLTitleForObservedPlayback(t *testing.T) {
	metadata := `<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/"><item><dc:title>External &amp; Shared Movie</dc:title></item></DIDL-Lite>`
	if got := parseDIDLTitle(metadata); got != "External & Shared Movie" {
		t.Fatalf("parsed title = %q", got)
	}
	for _, invalid := range []string{"", `<DIDL-Lite><item>`, strings.Repeat("x", maxDIDLMetadataSize+1)} {
		if got := parseDIDLTitle(invalid); got != "" {
			t.Fatalf("invalid or oversized metadata yielded title %q", got)
		}
	}
}

func writeSOAPResponse(w http.ResponseWriter, action, inner string) {
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:%sResponse xmlns:u="%s">%s</u:%sResponse></s:Body></s:Envelope>`, action, AVTransportServiceType, inner, action)
}

func xmlEscape(value string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(value))
	return b.String()
}

func TestNaturalFinishRequiresOwnedURIAndConfirmedNearEnd(t *testing.T) {
	transportState := "PLAYING"
	currentURI := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := strings.Trim(strings.Trim(r.Header.Get("SOAPACTION"), `"`), " ")
		action = action[strings.LastIndex(action, "#")+1:]
		switch action {
		case "GetProtocolInfo":
			writeSOAPResponse(w, action, `<Sink>http-get:*:video/mp4:*</Sink>`)
		case "SetAVTransportURI":
			var request testSOAPEnvelope
			body, _ := io.ReadAll(r.Body)
			if err := xml.Unmarshal(body, &request); err != nil {
				t.Errorf("decode SetAVTransportURI: %v", err)
			}
			currentURI = request.Body.Action.CurrentURI
			writeSOAPResponse(w, action, "")
		case "GetTransportInfo":
			writeSOAPResponse(w, action, `<CurrentTransportState>`+transportState+`</CurrentTransportState><CurrentTransportStatus>OK</CurrentTransportStatus><CurrentSpeed>1</CurrentSpeed>`)
		case "GetPositionInfo":
			writeSOAPResponse(w, action, `<TrackDuration>00:00:10.000</TrackDuration><RelTime>00:00:10.000</RelTime>`)
		case "GetMediaInfo":
			writeSOAPResponse(w, action, `<CurrentURI>`+xmlEscape(currentURI)+`</CurrentURI>`)
		default:
			writeSOAPResponse(w, action, "")
		}
	}))
	defer server.Close()
	s, err := NewSession(context.Background(), SessionConfig{
		AVTransportControlURL: server.URL + "/avtransport", ConnectionManagerControlURL: server.URL + "/connectionmanager",
		Client: server.Client(), PollInterval: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Load(context.Background(), streaming.Media{URL: "http://127.0.0.1/owned.mp4", MIME: "video/mp4", Duration: 10 * time.Second, LoadGeneration: 73}); err != nil {
		t.Fatal(err)
	}
	state, err := s.Status(context.Background())
	if err != nil || state.PlayerState != "PLAYING" {
		t.Fatalf("playing sample=%+v err=%v", state, err)
	}
	transportState = "STOPPED"
	state, err = s.Status(context.Background())
	if err != nil || state.PlayerState != "IDLE" || state.IdleReason != "FINISHED" || state.LoadGeneration != 73 {
		t.Fatalf("owned natural end=%+v err=%v", state, err)
	}
	finished := 0
	for {
		select {
		case ev := <-s.Events():
			if ev.Type == streaming.EventFinished {
				finished++
			}
		default:
			goto drained
		}
	}
drained:
	if finished != 1 {
		t.Fatalf("natural finish events=%d", finished)
	}
	_, err = s.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case ev := <-s.Events():
			if ev.Type == streaming.EventFinished {
				t.Fatal("duplicate natural finish")
			}
		default:
			return
		}
	}
}

func TestExplicitStopCannotBecomeDLNANaturalFinish(t *testing.T) {
	transportState := "PLAYING"
	currentURI := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := strings.Trim(strings.Trim(r.Header.Get("SOAPACTION"), `"`), " ")
		action = action[strings.LastIndex(action, "#")+1:]
		switch action {
		case "GetProtocolInfo":
			writeSOAPResponse(w, action, `<Sink>http-get:*:video/mp4:*</Sink>`)
		case "SetAVTransportURI":
			var request testSOAPEnvelope
			body, _ := io.ReadAll(r.Body)
			_ = xml.Unmarshal(body, &request)
			currentURI = request.Body.Action.CurrentURI
			writeSOAPResponse(w, action, "")
		case "Stop":
			transportState = "STOPPED"
			writeSOAPResponse(w, action, "")
		case "GetTransportInfo":
			writeSOAPResponse(w, action, `<CurrentTransportState>`+transportState+`</CurrentTransportState><CurrentTransportStatus>OK</CurrentTransportStatus><CurrentSpeed>1</CurrentSpeed>`)
		case "GetPositionInfo":
			writeSOAPResponse(w, action, `<TrackDuration>00:00:10.000</TrackDuration><RelTime>00:00:10.000</RelTime>`)
		case "GetMediaInfo":
			writeSOAPResponse(w, action, `<CurrentURI>`+xmlEscape(currentURI)+`</CurrentURI>`)
		default:
			writeSOAPResponse(w, action, "")
		}
	}))
	defer server.Close()
	s, err := NewSession(context.Background(), SessionConfig{AVTransportControlURL: server.URL + "/avtransport", ConnectionManagerControlURL: server.URL + "/connectionmanager", Client: server.Client(), PollInterval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Load(context.Background(), streaming.Media{URL: "http://127.0.0.1/owned.mp4", MIME: "video/mp4", Duration: 10 * time.Second, LoadGeneration: 74}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Status(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	state, err := s.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.IdleReason == "FINISHED" || state.LoadGeneration != 0 {
		t.Fatalf("manual stop became natural finish: %+v", state)
	}
	for {
		select {
		case ev := <-s.Events():
			if ev.Type == streaming.EventFinished {
				t.Fatalf("manual stop emitted FINISHED: %+v", ev)
			}
		default:
			return
		}
	}
}

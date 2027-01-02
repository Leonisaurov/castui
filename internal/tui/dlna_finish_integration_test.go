package tui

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

	"github.com/leonisauro/castui/internal/dlna"
	"github.com/leonisauro/castui/internal/queue"
	"github.com/leonisauro/castui/internal/streaming"
)

type tuiDLNAFinishRenderer struct {
	mu       sync.Mutex
	uri      string
	state    string
	status   string
	position string
	duration string
	loads    []string
}

type tuiDLNASOAPEnvelope struct {
	Body struct {
		Action struct {
			CurrentURI string `xml:"CurrentURI"`
		} `xml:",any"`
	} `xml:"Body"`
}

func writeTUIDLNASOAPResponse(w http.ResponseWriter, action, inner string) {
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:%sResponse xmlns:u="urn:schemas-upnp-org:service:AVTransport:1">%s</u:%sResponse></s:Body></s:Envelope>`, action, inner, action)
}

func (r *tuiDLNAFinishRenderer) handler(w http.ResponseWriter, req *http.Request) {
	action := strings.Trim(strings.Trim(req.Header.Get("SOAPACTION"), `"`), " ")
	action = action[strings.LastIndex(action, "#")+1:]
	r.mu.Lock()
	defer r.mu.Unlock()
	switch action {
	case "GetProtocolInfo":
		writeTUIDLNASOAPResponse(w, action, `<Sink>http-get:*:video/mp4:*</Sink>`)
	case "SetAVTransportURI":
		var body tuiDLNASOAPEnvelope
		b, _ := io.ReadAll(req.Body)
		if err := xml.Unmarshal(b, &body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		r.uri = body.Body.Action.CurrentURI
		r.loads = append(r.loads, r.uri)
		r.state, r.status = "STOPPED", "OK"
		writeTUIDLNASOAPResponse(w, action, "")
	case "Play":
		r.state, r.status = "PLAYING", "OK"
		writeTUIDLNASOAPResponse(w, action, "")
	case "Pause":
		r.state = "PAUSED_PLAYBACK"
		writeTUIDLNASOAPResponse(w, action, "")
	case "Stop":
		r.state = "STOPPED"
		writeTUIDLNASOAPResponse(w, action, "")
	case "GetTransportInfo":
		writeTUIDLNASOAPResponse(w, action, `<CurrentTransportState>`+r.state+`</CurrentTransportState><CurrentTransportStatus>`+r.status+`</CurrentTransportStatus><CurrentSpeed>1</CurrentSpeed>`)
	case "GetPositionInfo":
		writeTUIDLNASOAPResponse(w, action, `<TrackDuration>`+r.duration+`</TrackDuration><RelTime>`+r.position+`</RelTime>`)
		// This loopback renderer advances its receiver clock on every fresh
		// PLAYING observation so the real poller cannot consume one fixture
		// sample and leave the test's later read looking like a stale duplicate.
		if r.state == "PLAYING" {
			if position, err := time.Parse("15:04:05.000", r.position); err == nil {
				r.position = position.Add(100 * time.Millisecond).Format("15:04:05.000")
			}
		}
	case "GetMediaInfo":
		writeTUIDLNASOAPResponse(w, action, `<CurrentURI>`+xmlEscapeTUI(r.uri)+`</CurrentURI><MediaDuration>`+r.duration+`</MediaDuration>`)
	default:
		writeTUIDLNASOAPResponse(w, action, "")
	}
}

func xmlEscapeTUI(value string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(value))
	return b.String()
}

func (r *tuiDLNAFinishRenderer) finishAtEnd() {
	r.mu.Lock()
	r.state, r.status, r.position = "STOPPED", "OK", r.duration
	r.mu.Unlock()
}

func (r *tuiDLNAFinishRenderer) loadURLs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.loads...)
}

func TestDLNASessionEventPumpAutoAdvancePolicies(t *testing.T) {
	tests := []struct {
		name       string
		auto       bool
		repeat     repeatMode
		items      int
		wantLoads  []string
		wantNotice string
	}{
		{name: "one next load", auto: true, items: 3, wantLoads: []string{"http://192.0.2.5:4000/media.mp4?t=1", "http://192.0.2.5:4000/media.mp4?t=2"}},
		{name: "opt out", auto: false, items: 2, wantLoads: []string{"http://192.0.2.5:4000/media.mp4?t=1"}},
		{name: "repeat one", auto: true, repeat: repeatOne, items: 2, wantLoads: []string{"http://192.0.2.5:4000/media.mp4?t=1", "http://192.0.2.5:4000/media.mp4?t=2"}},
		{name: "end of queue", auto: true, items: 1, wantLoads: []string{"http://192.0.2.5:4000/media.mp4?t=1"}, wantNotice: "fin de la cola"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			renderer := &tuiDLNAFinishRenderer{state: "STOPPED", status: "OK", position: "00:00:00.000", duration: "00:00:02.000"}
			server := httptest.NewServer(http.HandlerFunc(renderer.handler))
			defer server.Close()
			session, err := dlna.NewSession(context.Background(), dlna.SessionConfig{
				AVTransportControlURL: server.URL + "/avtransport", ConnectionManagerControlURL: server.URL + "/connectionmanager",
				Client: server.Client(), PollInterval: 5 * time.Millisecond, AssumeNearEndStopIsFinish: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()

			m, _ := newTestModel(t)
			m.autoAdvance = tc.auto
			tb := m.tab()
			tb.session, tb.events, tb.media = session, session.Events(), &fakeMedia{}
			// Drive the same production receive command manually so every
			// emitted event traverses Model.Update, without starting a background
			// subscription command that the synchronous fixture cannot own.
			tb.connected = false
			tb.repeat = tc.repeat
			items := make([]queue.Item, tc.items)
			for i := range items {
				name := string(rune('A' + i))
				items[i] = queue.Item{ID: name, Title: name, Source: queue.Source{Path: "/fixture/" + strings.ToLower(name) + ".mp4", MIME: "video/mp4"}}
			}
			tb.q.Replace(items...)

			firstCmd := m.playItemCmd(tb, items[0])
			firstResult := firstCmd()
			update(t, m, firstResult)
			if got := renderer.loadURLs(); len(got) != 1 {
				t.Fatalf("initial TUI Load count=%d, want 1: %v", len(got), got)
			}

			// Seed a real receiver-observed PLAYING sample, then make the
			// renderer report STOPPED at the end. The production DLNA poller
			// emits the one-shot FINISHED event consumed by the TUI pump below.
			renderer.mu.Lock()
			renderer.state, renderer.position = "PLAYING", "00:00:01.000"
			renderer.mu.Unlock()
			for i := 0; i < 4; i++ {
				if _, err := session.Status(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			renderer.finishAtEnd()

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			foundFinish := false
			for !foundFinish {
				msg := waitCastEvent(ctx, session.Events(), tb.id)()
				if msg == nil {
					t.Fatal("timed out waiting for production DLNA event pump")
				}
				if event, ok := msg.(castEventMsg); ok && event.ev.Type == streaming.EventFinished {
					foundFinish = true
				}
				_, cmd := m.Update(msg)
				runCmdUpdate(t, m, cmd)
			}

			want := len(tc.wantLoads)
			if got := renderer.loadURLs(); len(got) != want {
				t.Fatalf("Session→TUI event pump produced %d actual SetAVTransportURI loads, want %d: %v", len(got), want, got)
			}
			for i, expected := range tc.wantLoads {
				if got := renderer.loadURLs()[i]; got != expected {
					t.Fatalf("Load %d URL=%q want %q", i, got, expected)
				}
			}
			if tc.wantNotice != "" && !strings.Contains(m.notice, tc.wantNotice) {
				t.Fatalf("queue-end notice=%q want %q", m.notice, tc.wantNotice)
			}

			// A duplicate terminal event for the old generation must not turn
			// the next queue item into another receiver Load.
			finish := streaming.Event{Type: streaming.EventFinished, State: streaming.State{PlayerState: "IDLE", IdleReason: "FINISHED", LoadGeneration: firstResult.(playResultMsg).loadGeneration}}
			update(t, m, castEventMsg{tabID: tb.id, ev: finish})
			if got := renderer.loadURLs(); len(got) != want {
				t.Fatalf("duplicate FINISHED caused extra receiver Load: %v", got)
			}
		})
	}
}

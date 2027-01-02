package dlna

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/streaming"
)

type ambiguousFinishRenderer struct {
	mu              sync.Mutex
	uri             string
	transport       string
	transportStatus string
	position        string
	duration        string
	mediaDuration   string
	trackURI        string
	failNextAction  string
	stopCount       int
}

func (r *ambiguousFinishRenderer) set(transport, status, position, duration, uri string) {
	r.mu.Lock()
	r.transport, r.transportStatus, r.position, r.duration = transport, status, position, duration
	if uri != "" {
		r.uri = uri
	}
	r.mu.Unlock()
}

func (r *ambiguousFinishRenderer) setMediaDuration(duration string) {
	r.mu.Lock()
	r.mediaDuration = duration
	r.mu.Unlock()
}

func (r *ambiguousFinishRenderer) setTrackURI(uri string) {
	r.mu.Lock()
	r.trackURI = uri
	r.mu.Unlock()
}

func (r *ambiguousFinishRenderer) failNext(action string) {
	r.mu.Lock()
	r.failNextAction = action
	r.mu.Unlock()
}

func (r *ambiguousFinishRenderer) handler(w http.ResponseWriter, req *http.Request) {
	action := strings.Trim(strings.Trim(req.Header.Get("SOAPACTION"), `"`), " ")
	action = action[strings.LastIndex(action, "#")+1:]
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failNextAction == action {
		r.failNextAction = ""
		http.Error(w, "synthetic SOAP query failure", http.StatusServiceUnavailable)
		return
	}
	switch action {
	case "GetProtocolInfo":
		writeSOAPResponse(w, action, `<Sink>http-get:*:video/mp4:*</Sink>`)
	case "SetAVTransportURI":
		var body testSOAPEnvelope
		b, _ := io.ReadAll(req.Body)
		if err := xml.Unmarshal(b, &body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		r.uri = body.Body.Action.CurrentURI
		r.transport = "STOPPED"
		r.transportStatus = "OK"
		r.mediaDuration = ""
		writeSOAPResponse(w, action, "")
	case "Play":
		r.transport = "PLAYING"
		writeSOAPResponse(w, action, "")
	case "Stop":
		r.stopCount++
		r.transport = "STOPPED"
		writeSOAPResponse(w, action, "")
	case "GetTransportInfo":
		writeSOAPResponse(w, action, `<CurrentTransportState>`+r.transport+`</CurrentTransportState><CurrentTransportStatus>`+r.transportStatus+`</CurrentTransportStatus><CurrentSpeed>1</CurrentSpeed>`)
	case "GetPositionInfo":
		trackURI := ""
		if r.trackURI != "" {
			trackURI = `<TrackURI>` + xmlEscape(r.trackURI) + `</TrackURI>`
		}
		writeSOAPResponse(w, action, trackURI+`<TrackDuration>`+r.duration+`</TrackDuration><RelTime>`+r.position+`</RelTime>`)
	case "GetMediaInfo":
		mediaDuration := r.mediaDuration
		if mediaDuration == "" {
			mediaDuration = r.duration
		}
		writeSOAPResponse(w, action, `<CurrentURI>`+xmlEscape(r.uri)+`</CurrentURI><MediaDuration>`+mediaDuration+`</MediaDuration>`)
	default:
		writeSOAPResponse(w, action, "")
	}
}

func newAmbiguousFinishFixture(t *testing.T, optIn bool, pollIntervals ...time.Duration) (*Session, *ambiguousFinishRenderer) {
	t.Helper()
	renderer := &ambiguousFinishRenderer{transport: "STOPPED", transportStatus: "OK", position: "00:00:00.000", duration: "00:00:10.000"}
	pollInterval := 5 * time.Millisecond
	if len(pollIntervals) > 0 && pollIntervals[0] > 0 {
		pollInterval = pollIntervals[0]
	}
	server := httptest.NewServer(http.HandlerFunc(renderer.handler))
	t.Cleanup(server.Close)
	s, err := NewSession(context.Background(), SessionConfig{
		AVTransportControlURL: server.URL + "/avtransport", ConnectionManagerControlURL: server.URL + "/connectionmanager",
		Client: server.Client(), PollInterval: pollInterval, AssumeNearEndStopIsFinish: optIn,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Load(context.Background(), streaming.Media{URL: "http://127.0.0.1/owned.mp4", MIME: "video/mp4", Duration: 10 * time.Second, LoadGeneration: 73}); err != nil {
		t.Fatal(err)
	}
	renderer.set("PLAYING", "OK", "00:00:08.000", "00:00:10.000", "")
	if state, err := s.Status(context.Background()); err != nil || state.PlayerState != "PLAYING" || state.LoadGeneration != 73 {
		t.Fatalf("owned PLAYING sample=%+v err=%v", state, err)
	}
	// Require actual position movement within the newly loaded generation.
	renderer.set("PLAYING", "OK", "00:00:09.000", "00:00:10.000", "")
	if state, err := s.Status(context.Background()); err != nil || state.PlayerState != "PLAYING" || state.LoadGeneration != 73 {
		t.Fatalf("owned advancing PLAYING sample=%+v err=%v", state, err)
	}
	return s, renderer
}

func waitForDLNAFinish(t *testing.T, s *Session, generation uint64) int {
	t.Helper()
	deadline := time.After(time.Second)
	count := 0
	for {
		select {
		case ev := <-s.Events():
			if ev.Type == streaming.EventFinished {
				count++
				if ev.State.LoadGeneration != generation || ev.State.IdleReason != "FINISHED" {
					t.Fatalf("finish event lost owned generation: %+v", ev)
				}
				return count
			}
		case <-deadline:
			return count
		}
	}
}

func assertNoDLNAFinish(t *testing.T, s *Session) {
	t.Helper()
	deadline := time.After(25 * time.Millisecond)
	for {
		select {
		case ev := <-s.Events():
			if ev.Type == streaming.EventFinished {
				t.Fatalf("unexpected FINISHED event: %+v", ev)
			}
		case <-deadline:
			return
		}
	}
}

func TestDLNANearEndStopFinishIsOptInAndDeduplicated(t *testing.T) {
	s, renderer := newAmbiguousFinishFixture(t, true)
	renderer.set("STOPPED", "OK", "00:00:10.000", "00:00:10.000", "")
	state, err := s.Status(context.Background())
	if err != nil || state.IdleReason != "FINISHED" || state.LoadGeneration != 73 {
		t.Fatalf("opt-in natural-finish candidate=%+v err=%v", state, err)
	}
	if got := waitForDLNAFinish(t, s, 73); got != 1 {
		t.Fatalf("finish event count=%d, want exactly one", got)
	}
	if !s.ConfirmsFinish(73) {
		t.Fatal("session does not confirm the emitted terminal generation")
	}
	time.Sleep(30 * time.Millisecond)
	for {
		select {
		case ev := <-s.Events():
			if ev.Type == streaming.EventFinished {
				t.Fatalf("duplicate finish event: %+v", ev)
			}
		default:
			s.SetNearEndStopAsFinish(false)
			if s.ConfirmsFinish(73) {
				t.Fatal("opt-out did not invalidate a queued finish confirmation")
			}
			renderer.mu.Lock()
			stops := renderer.stopCount
			renderer.mu.Unlock()
			if stops != 0 {
				t.Fatalf("status poll sent a Stop command: %d", stops)
			}
			return
		}
	}
}

func TestDLNAAmbiguousStopFailsClosedByDefault(t *testing.T) {
	s, renderer := newAmbiguousFinishFixture(t, false)
	renderer.set("STOPPED", "OK", "00:00:10.000", "00:00:10.000", "")
	state, err := s.Status(context.Background())
	if err != nil || state.IdleReason == "FINISHED" {
		t.Fatalf("default policy inferred natural completion: %+v err=%v", state, err)
	}
	assertNoDLNAFinish(t, s)
}

func TestDLNAOptInStillRejectsEarlyErrorReplacementAndManualStop(t *testing.T) {
	cases := []struct {
		name        string
		transport   string
		status      string
		position    string
		duration    string
		externalURI bool
		manualStop  bool
	}{
		{name: "early stop", transport: "STOPPED", status: "OK", position: "00:00:04.000"},
		{name: "unknown position", transport: "STOPPED", status: "OK", position: "unknown"},
		{name: "unknown duration", transport: "STOPPED", status: "OK", position: "00:00:10.000", duration: "unknown"},
		{name: "transport error", transport: "STOPPED", status: "ERROR_OCCURRED", position: "00:00:10.000"},
		{name: "external replacement", transport: "STOPPED", status: "OK", position: "00:00:10.000", externalURI: true},
		{name: "manual stop", transport: "STOPPED", status: "OK", position: "00:00:10.000", manualStop: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, renderer := newAmbiguousFinishFixture(t, true)
			if tc.manualStop {
				renderer.set("PLAYING", "OK", "00:00:10.000", "00:00:10.000", "")
				if err := s.Stop(context.Background()); err != nil {
					t.Fatal(err)
				}
			} else {
				uri := ""
				if tc.externalURI {
					uri = "http://127.0.0.1/external.mp4"
				}
				duration := tc.duration
				if duration == "" {
					duration = "00:00:10.000"
				}
				renderer.set(tc.transport, tc.status, tc.position, duration, uri)
			}
			state, err := s.Status(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if state.IdleReason == "FINISHED" {
				t.Fatalf("ambiguous/error/foreign/explicit stop qualified: %+v", state)
			}
			assertNoDLNAFinish(t, s)
		})
	}
}

func TestDLNAPausedAndReplacedLoadsCannotQualifyAsNaturalFinish(t *testing.T) {
	t.Run("pause then stopped", func(t *testing.T) {
		s, renderer := newAmbiguousFinishFixture(t, true)
		if err := s.Pause(context.Background()); err != nil {
			t.Fatal(err)
		}
		// Even if the renderer reports a delayed PLAYING state after the
		// accepted Pause, that observation cannot restore natural-finish
		// eligibility without an explicit Play command.
		renderer.set("PLAYING", "OK", "00:00:09.000", "00:00:10.000", "")
		if state, err := s.Status(context.Background()); err != nil || state.PlayerState != "PLAYING" {
			t.Fatalf("delayed PLAYING sample after Pause=%+v err=%v", state, err)
		}
		renderer.set("STOPPED", "OK", "00:00:10.000", "00:00:10.000", "")
		state, err := s.Status(context.Background())
		if err != nil || state.IdleReason == "FINISHED" {
			t.Fatalf("paused media was treated as a natural finish: %+v err=%v", state, err)
		}
		assertNoDLNAFinish(t, s)
	})
	t.Run("replacement has new generation and no playing evidence", func(t *testing.T) {
		// Keep the poller out of this specific assertion. Load sends Play; a
		// background Status sample could otherwise observe the new generation
		// before the fixture stops it, contradicting the test's stated
		// "no playing evidence" precondition and making the assertion scheduler
		// dependent under race instrumentation.
		s, renderer := newAmbiguousFinishFixture(t, true, time.Hour)
		if err := s.Load(context.Background(), streaming.Media{URL: "http://127.0.0.1/replacement.mp4", MIME: "video/mp4", Duration: 10 * time.Second, LoadGeneration: 74}); err != nil {
			t.Fatal(err)
		}
		renderer.set("STOPPED", "OK", "00:00:10.000", "00:00:10.000", "")
		state, err := s.Status(context.Background())
		if err != nil || state.IdleReason == "FINISHED" || state.LoadGeneration != 74 {
			t.Fatalf("replacement load inherited a stale natural-finish claim: %+v err=%v", state, err)
		}
	})
}

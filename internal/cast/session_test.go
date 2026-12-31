package cast

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"math/big"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newBareSession() *Session {
	return &Session{events: make(chan Event, 8)}
}

func push(t *testing.T, s *Session, payload string) {
	t.Helper()
	s.onMediaMessage("", json.RawMessage(payload))
}

func TestSparseMediaStatusKeepsDurationAndPosition(t *testing.T) {
	s := newBareSession()
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":1,"playerState":"PLAYING","currentTime":10,"media":{"duration":66.4}}]}`)
	// A rebuffer push that omits the media object and reports 0 must not wipe
	// the known duration nor jump the position back to the start.
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":1,"playerState":"BUFFERING","currentTime":0}]}`)

	st := s.Snapshot(time.Now())
	if st.Duration < 66*time.Second || st.Duration > 67*time.Second {
		t.Fatalf("Duration = %v, want ~66.4s", st.Duration)
	}
	if st.Position < 10*time.Second {
		t.Fatalf("Position = %v, want >= 10s", st.Position)
	}
	if st.PlayerState != "BUFFERING" {
		t.Fatalf("PlayerState = %q", st.PlayerState)
	}
}

func TestSnapshotRetainsObservedCastMediaTitle(t *testing.T) {
	s := newBareSession()
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":1,"playerState":"PLAYING","media":{"metadata":{"title":"Shared Receiver Movie"}}}]}`)
	if got := s.Snapshot(time.Now()).MediaTitle; got != "Shared Receiver Movie" {
		t.Fatalf("observed media title = %q", got)
	}
}

func TestOwnershipIsLostWhenCastSessionChangesExternally(t *testing.T) {
	s := newBareSession()
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":6,"playerState":"PLAYING","media":{"contentId":"https://other.example/initial.mp4"}}]}`)
	if s.OwnsPlayback() {
		t.Fatal("an existing receiver session must not be claimed before CastUI loads media")
	}
	s.ownedContentID = "http://castui.local/ours.mp4"
	s.ownedMediaSessionID = 7
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":7,"playerState":"PLAYING","media":{"contentId":"http://castui.local/ours.mp4"}}]}`)
	if !s.OwnsPlayback() {
		t.Fatal("matching loaded content and media session should remain owned")
	}
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":8,"playerState":"PLAYING","media":{"contentId":"https://other.example/movie.mp4"}}]}`)
	if s.OwnsPlayback() {
		t.Fatal("external content/session replacement must relinquish ownership")
	}
}

func TestSnapshotExtrapolatesWhilePlaying(t *testing.T) {
	s := newBareSession()
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":1,"playerState":"PLAYING","currentTime":5,"media":{"duration":60}}]}`)
	now := time.Now()
	base := s.Snapshot(now)
	later := s.Snapshot(now.Add(3 * time.Second))
	if d := later.Position - base.Position; d < 2*time.Second || d > 4*time.Second {
		t.Fatalf("extrapolated by %v, want ~3s", d)
	}
	// Clamped at duration.
	far := s.Snapshot(now.Add(10 * time.Minute))
	if !far.Stale || far.Position != 12*time.Second {
		t.Fatalf("unbounded extrapolation: %+v", far)
	}
}

func TestMediaEventsFinishedAndFailed(t *testing.T) {
	s := newBareSession()
	push(t, s, `{"type":"MEDIA_STATUS","status":[{"mediaSessionId":2,"playerState":"IDLE","idleReason":"FINISHED"}]}`)
	if ev := <-s.events; ev.Type != EventStatus {
		t.Fatalf("first event = %v, want status", ev.Type)
	}
	ev := <-s.events
	if ev.Type != EventFinished || ev.State.IdleReason != "FINISHED" || ev.State.MediaSessionID != 2 {
		t.Fatalf("second event = %+v, want finished", ev)
	}

	push(t, s, `{"type":"ERROR","detailedErrorCode":101}`)
	ev = <-s.events
	if ev.Type != EventFailed || ev.State.ErrorCode != 101 {
		t.Fatalf("error event = %+v, want failed with code 101", ev)
	}
}

func TestEmitDropsStatusWhenFullButKeepsTerminal(t *testing.T) {
	s := &Session{events: make(chan Event, 1)}
	s.events <- Event{Type: EventStatus}
	s.emit(Event{Type: EventStatus}) // dropped: buffer full, coalescible
	if ev := <-s.events; ev.Type != EventStatus {
		t.Fatalf("unexpected %v", ev.Type)
	}

	s.events <- Event{Type: EventStatus}
	s.emit(Event{Type: EventFinished}) // evicts the status
	if ev := <-s.events; ev.Type != EventFinished {
		t.Fatalf("terminal event was not kept: %v", ev.Type)
	}
}

func TestConnectionDoesNotLaunchReceiverUntilExplicitLoad(t *testing.T) {
	addr, fixture := startCastReceiverFixture(t, "YouTube")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	session, err := NewSessionAddr(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if got := fixture.launches.Load(); got != 0 {
		t.Fatalf("connection launched %d receiver apps before explicit playback", got)
	}
	if session.transportID != "" {
		t.Fatalf("connection adopted unexpected app transport %q while another app was running", session.transportID)
	}

	if err := session.Load(ctx, Media{URL: "http://127.0.0.1:8765/movie.mp4", MIME: "video/mp4", Title: "movie"}); err != nil {
		t.Fatalf("explicit Load: %v", err)
	}
	if !session.OwnsPlayback() {
		t.Fatal("successful Load with matching receiver identity was not recorded as owned")
	}
	fixture.setMedia("https://external.example/movie.mp4", 2)
	stopped, err := session.StopIfOwned(ctx)
	if err == nil {
		t.Fatal("StopIfOwned did not report that ownership changed")
	}
	if stopped || fixture.stops.Load() != 0 {
		t.Fatalf("external media was stopped: stopped=%v stopRequests=%d", stopped, fixture.stops.Load())
	}
	if session.OwnsPlayback() {
		t.Fatal("ownership remained after a different receiver media session replaced CastUI's load")
	}
	if got := fixture.launches.Load(); got != 1 {
		t.Fatalf("explicit Load launched %d receiver apps, want 1", got)
	}
	if got := fixture.invalidMediaRequests.Load(); got != 0 {
		t.Fatalf("fixture observed %d media requests with incorrect transport/session routing", got)
	}
}

func TestConnectionAdoptsExistingDefaultReceiverWithoutLaunching(t *testing.T) {
	addr, fixture := startCastReceiverFixture(t, defaultMediaAppID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	session, err := NewSessionAddr(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if got := fixture.launches.Load(); got != 0 {
		t.Fatalf("connecting to an existing media session launched %d apps, want 0", got)
	}
	if session.sessionID != "external-session" || session.transportID != "external-transport" {
		t.Fatalf("attached session = (%q, %q), want existing receiver session", session.sessionID, session.transportID)
	}
	if err := session.Load(ctx, Media{URL: "http://127.0.0.1:8765/movie.mp4", MIME: "video/mp4", Title: "movie"}); err != nil {
		t.Fatalf("Load on adopted receiver: %v", err)
	}
	if stopped, err := session.StopIfOwned(ctx); err != nil || !stopped {
		t.Fatalf("StopIfOwned on matching loaded session = (%v, %v), want (true, nil)", stopped, err)
	}
	if got := fixture.stops.Load(); got != 1 {
		t.Fatalf("matching owned media received %d STOP requests, want 1", got)
	}
	if session.OwnsPlayback() {
		t.Fatal("successful owned Stop retained CastUI ownership")
	}
	if got := fixture.launches.Load(); got != 0 {
		t.Fatalf("Load relaunched an already-running media app %d times, want 0", got)
	}
	if got := fixture.invalidMediaRequests.Load(); got != 0 {
		t.Fatalf("fixture observed %d media requests with incorrect transport/session routing", got)
	}
}

func TestObservationAndCloseDoNotReplaceOrStopExternalMedia(t *testing.T) {
	addr, fixture := startCastReceiverFixture(t, defaultMediaAppID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	session, err := NewSessionAddr(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Status(ctx); err != nil {
		t.Fatalf("observe receiver status: %v", err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	if got := fixture.loads.Load(); got != 0 {
		t.Fatalf("observation sent %d LOAD requests, want 0", got)
	}
	if got := fixture.stops.Load(); got != 0 {
		t.Fatalf("closing observational session sent %d STOP requests, want 0", got)
	}
}

func TestLoadSerializesMediaRequests(t *testing.T) {
	addr, fixture := startCastReceiverFixtureWithLoadGate(t, defaultMediaAppID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	session, err := NewSessionAddr(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	defer fixture.releaseLoadReply()

	loadDone := make(chan error, 1)
	go func() {
		loadDone <- session.Load(ctx, Media{URL: "http://127.0.0.1:8765/movie.mp4", MIME: "video/mp4", Title: "movie"})
	}()
	select {
	case <-fixture.loadReceived:
	case <-ctx.Done():
		t.Fatal("fixture did not receive LOAD")
	}

	if session.appMu.TryLock() {
		session.appMu.Unlock()
		fixture.releaseLoadReply()
		if err := <-loadDone; err != nil {
			t.Fatalf("Load before serialization assertion: %v", err)
		}
		t.Fatal("app/request mutex was released before the LOAD response")
	}

	fixture.releaseLoadReply()
	if err := <-loadDone; err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !session.appMu.TryLock() {
		t.Fatal("app/request mutex remained locked after Load")
	}
	session.appMu.Unlock()
}

type castReceiverFixture struct {
	seeks, commands      atomic.Int32
	launches             atomic.Int32
	loads                atomic.Int32
	stops                atomic.Int32
	invalidMediaRequests atomic.Int32
	mediaStateMu         sync.Mutex
	mediaContentID       string
	mediaSessionID       int
	loadReceived         chan struct{}
	loadRelease          chan struct{}
	releaseLoadOnce      sync.Once
}

func startCastReceiverFixture(t *testing.T, initialAppID string) (string, *castReceiverFixture) {
	return startCastReceiverFixtureWithGate(t, initialAppID, false)
}

func startCastReceiverFixtureWithLoadGate(t *testing.T, initialAppID string) (string, *castReceiverFixture) {
	return startCastReceiverFixtureWithGate(t, initialAppID, true)
}

func startCastReceiverFixtureWithGate(t *testing.T, initialAppID string, gateLoad bool) (string, *castReceiverFixture) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certificate := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{certificate}})
	if err != nil {
		t.Fatal(err)
	}

	fixture := &castReceiverFixture{
		loadReceived: make(chan struct{}),
		loadRelease:  make(chan struct{}),
	}
	done := make(chan struct{})
	var connMu sync.Mutex
	var active net.Conn
	t.Cleanup(func() {
		fixture.releaseLoadReply()
		_ = listener.Close()
		connMu.Lock()
		if active != nil {
			_ = active.Close()
		}
		connMu.Unlock()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("Cast receiver fixture did not stop")
		}
	})

	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		connMu.Lock()
		active = conn
		connMu.Unlock()
		defer conn.Close()

		applications := []map[string]string{{"appId": initialAppID, "sessionId": "external-session", "transportId": "external-transport"}}
		for {
			request, err := readFrame(conn)
			if err != nil {
				return
			}
			var payload struct {
				Type           string `json:"type"`
				RequestID      int    `json:"requestId"`
				AppID          string `json:"appId"`
				MediaSessionID int    `json:"mediaSessionId"`
				Media          struct {
					ContentID string `json:"contentId"`
				} `json:"media"`
			}
			if err := json.Unmarshal([]byte(request.payloadUTF8), &payload); err != nil {
				return
			}
			switch payload.Type {
			case "LAUNCH":
				fixture.launches.Add(1)
				applications = []map[string]string{{"appId": payload.AppID, "sessionId": "castui-session", "transportId": "castui-transport"}}
			}
			if request.namespace == nsMedia && payload.Type == "LOAD" {
				fixture.loads.Add(1)
				var load struct {
					SessionID string `json:"sessionId"`
				}
				if json.Unmarshal([]byte(request.payloadUTF8), &load) != nil || len(applications) == 0 ||
					request.destinationID != applications[0]["transportId"] || load.SessionID != applications[0]["sessionId"] {
					fixture.invalidMediaRequests.Add(1)
				}
			}
			if request.namespace == nsMedia && payload.Type == "STOP" {
				fixture.stops.Add(1)
				fixture.mediaStateMu.Lock()
				matchesCurrent := payload.MediaSessionID == fixture.mediaSessionID
				fixture.mediaStateMu.Unlock()
				if !matchesCurrent {
					fixture.invalidMediaRequests.Add(1)
				}
			}
			if payload.RequestID == 0 {
				continue
			}
			if payload.Type == "LOAD" && gateLoad {
				close(fixture.loadReceived)
				<-fixture.loadRelease
			}

			var response any
			switch payload.Type {
			case "SEEK":
				fixture.seeks.Add(1)
				response = map[string]any{"type": "MEDIA_STATUS", "requestId": payload.RequestID, "status": []any{map[string]any{"mediaSessionId": payload.MediaSessionID, "playerState": "PLAYING"}}}
			case "GET_STATUS":
				if request.namespace == nsMedia {
					fixture.mediaStateMu.Lock()
					contentID, mediaSessionID := fixture.mediaContentID, fixture.mediaSessionID
					fixture.mediaStateMu.Unlock()
					response = map[string]any{
						"type": "MEDIA_STATUS", "requestId": payload.RequestID,
						"status": []any{map[string]any{"mediaSessionId": mediaSessionID, "supportedMediaCommands": fixture.commands.Load(), "playerState": "PLAYING", "media": map[string]any{"contentId": contentID}}},
					}
				} else {
					response = map[string]any{
						"type": "RECEIVER_STATUS", "requestId": payload.RequestID,
						"status": map[string]any{"applications": applications, "volume": map[string]any{"level": 0.4, "muted": false}},
					}
				}
			case "LAUNCH":
				response = map[string]any{
					"type": "RECEIVER_STATUS", "requestId": payload.RequestID,
					"status": map[string]any{"applications": applications},
				}
			case "LOAD":
				fixture.setMedia(payload.Media.ContentID, 1)
				response = map[string]any{
					"type": "MEDIA_STATUS", "requestId": payload.RequestID,
					"status": []any{map[string]any{"mediaSessionId": 1, "playerState": "BUFFERING", "media": map[string]any{"contentId": payload.Media.ContentID, "duration": 60}}},
				}
			default:
				response = map[string]any{"type": payload.Type + "_DONE", "requestId": payload.RequestID}
			}
			encoded, err := json.Marshal(response)
			if err != nil {
				return
			}
			if err := writeFrame(conn, &message{
				protocolVersion: castV2_1_0,
				sourceID:        receiverID,
				destinationID:   senderID,
				namespace:       request.namespace,
				payloadType:     payloadTypeString,
				payloadUTF8:     string(encoded),
			}); err != nil {
				return
			}
		}
	}()
	return listener.Addr().String(), fixture
}

func (f *castReceiverFixture) setMedia(contentID string, mediaSessionID int) {
	f.mediaStateMu.Lock()
	f.mediaContentID = contentID
	f.mediaSessionID = mediaSessionID
	f.mediaStateMu.Unlock()
}

func (f *castReceiverFixture) releaseLoadReply() {
	f.releaseLoadOnce.Do(func() { close(f.loadRelease) })
}

func TestHistorySeekRequiresCurrentSessionAndCommands(t *testing.T) {
	addr, f := startCastReceiverFixture(t, "Other")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := NewSessionAddr(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.IdleForHistory(ctx) {
		t.Fatal("would replace another app")
	}
	const url = "http://127.0.0.1/fixture.mp4"
	if err := s.Load(ctx, Media{URL: url, MIME: "video/mp4"}); err != nil {
		t.Fatal(err)
	}
	if s.SeekIfOwned(ctx, url, time.Second) == nil {
		t.Fatal("missing seek capability")
	}
	f.commands.Store(2)
	if err := s.SeekIfOwned(ctx, url, time.Second); err != nil {
		t.Fatal(err)
	}
	f.setMedia(url, 2)
	if s.SeekIfOwned(ctx, url, time.Second) == nil || f.seeks.Load() != 1 {
		t.Fatal("seek reached replacement session")
	}
}

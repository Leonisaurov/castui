package streaming

import (
	"context"
	"errors"
	"testing"
	"time"
)

type testSession struct {
	protocol string
	caps     Capabilities
	closed   bool
}

func (s *testSession) Protocol() string                          { return s.protocol }
func (s *testSession) Capabilities() Capabilities                { return s.caps }
func (s *testSession) Load(context.Context, Media) error         { return nil }
func (s *testSession) Play(context.Context) error                { return nil }
func (s *testSession) Pause(context.Context) error               { return nil }
func (s *testSession) Stop(context.Context) error                { return nil }
func (s *testSession) Seek(context.Context, time.Duration) error { return nil }
func (s *testSession) Status(context.Context) (State, error)     { return State{}, nil }
func (s *testSession) Snapshot(time.Time) State                  { return State{} }
func (s *testSession) Events() <-chan Event                      { return nil }
func (s *testSession) Close() error                              { s.closed = true; return nil }

func TestServiceOpensAdvertisedProtocolAndReturnsEndpoint(t *testing.T) {
	service := New()
	opened := ""
	for _, protocol := range []string{"cast", "roku-ecp", "upnp-avtransport"} {
		protocol := protocol
		if err := service.Register(protocol, func(_ context.Context, _ Target, endpoint Endpoint) (Session, error) {
			opened = endpoint.Protocol
			return &testSession{protocol: protocol, caps: Capabilities{LoadLocal: true}}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	target := Target{ID: "device-1", Endpoints: []Endpoint{
		{Protocol: "roku-remote-only", Host: "192.0.2.4", Port: 8060},
		{Protocol: "upnp-avtransport", Host: "192.0.2.4", Port: 1400, Metadata: map[string]string{"control": "/av"}},
	}}
	protocols := service.Protocols(target)
	if len(protocols) != 1 || protocols[0] != "upnp-avtransport" {
		t.Fatalf("available streaming protocols = %v", protocols)
	}
	session, endpoint, err := service.Open(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	if opened != "upnp-avtransport" || endpoint.Port != 1400 || session.Protocol() != "upnp-avtransport" {
		t.Fatalf("opened=%q endpoint=%+v session=%q", opened, endpoint, session.Protocol())
	}
}

func TestServiceRejectsUnknownProtocolWithoutCastFallback(t *testing.T) {
	service := New()
	called := false
	if err := service.Register("cast", func(context.Context, Target, Endpoint) (Session, error) {
		called = true
		return nil, errors.New("must not be selected")
	}); err != nil {
		t.Fatal(err)
	}
	target := Target{ID: "dlna-device", Endpoints: []Endpoint{{Protocol: "upnp-avtransport", Host: "192.0.2.20", Port: 1400}}}
	if _, _, err := service.Open(context.Background(), target); err == nil {
		t.Fatal("Open succeeded without a connector for the advertised protocol")
	}
	if called {
		t.Fatal("unknown protocol was routed through the Cast connector")
	}
}

func TestServiceClosesSessionWhenConnectorReturnsWrongProtocol(t *testing.T) {
	service := New()
	returned := &testSession{protocol: "cast", caps: Capabilities{LoadURL: true}}
	if err := service.Register("roku-ecp", func(context.Context, Target, Endpoint) (Session, error) {
		return returned, nil
	}); err != nil {
		t.Fatal(err)
	}
	target := Target{ID: "roku", Endpoints: []Endpoint{{Protocol: "roku-ecp", Host: "192.0.2.30"}}}
	if _, _, err := service.Open(context.Background(), target); err == nil {
		t.Fatal("Open accepted a connector session with a mismatched protocol")
	}
	if !returned.closed {
		t.Fatal("mismatched session was not closed")
	}
}

func TestCapabilitiesMatchMIMEAndSourceKind(t *testing.T) {
	caps := Capabilities{LoadLocal: true, LoadURL: false, SupportedMIMETypes: []string{"video/*", "audio/mpeg"}}
	if !caps.SupportsMedia(Media{URL: "http://host/video.mp4", MIME: "video/mp4", Local: true}) {
		t.Fatal("video wildcard was not matched")
	}
	if caps.SupportsMedia(Media{URL: "http://host/audio.mp3", MIME: "audio/mpeg"}) {
		t.Fatal("URL source was accepted without LoadURL capability")
	}
	if caps.SupportsMedia(Media{URL: "http://host/file.bin", MIME: "application/octet-stream", Local: true}) {
		t.Fatal("unadvertised MIME type was accepted")
	}
}

func TestProgressAtPreservesAuthoritativeSampleAcrossProjection(t *testing.T) {
	at := time.Date(2026, 12, 31, 7, 0, 0, 0, time.UTC)
	sample := State{PlayerState: "PLAYING", Position: 24 * time.Second, Duration: time.Minute, UpdatedAt: at}
	projected := sample.ProgressAt(at.Add(5 * time.Second))
	if projected.Position != 29*time.Second || projected.ObservedPosition != 24*time.Second || !projected.PositionProjected {
		t.Fatalf("projected state lost sample identity: %+v", projected)
	}
	projectedAgain := projected.ProgressAt(at.Add(5 * time.Second))
	if projectedAgain.Position != 29*time.Second || projectedAgain.ObservedPosition != 24*time.Second {
		t.Fatalf("projection was applied twice: %+v", projectedAgain)
	}
	paused := sample
	paused.PlayerState = "PAUSED"
	if got := paused.ProgressAt(at.Add(5 * time.Second)); got.Position != 24*time.Second {
		t.Fatalf("paused progress moved: %+v", got)
	}
}

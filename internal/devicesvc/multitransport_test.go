package devicesvc

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
)

type mtSession struct {
	deviceID string
	protocol string
	caps     remote.Caps

	mu     sync.Mutex
	state  remote.SessionState
	closed int
	sent   []string
	err    error
}

func (s *mtSession) DeviceID() string { return s.deviceID }
func (s *mtSession) Protocol() string { return s.protocol }
func (s *mtSession) State() remote.SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}
func (s *mtSession) Caps() remote.Caps { return s.caps }
func (s *mtSession) Send(_ context.Context, cmd remote.Command, arg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.sent = append(s.sent, string(cmd)+":"+arg)
	return nil
}
func (s *mtSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed++
	s.state = remote.SessionState("closed")
	return nil
}
func (s *mtSession) sentList() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.sent...)
}

type mtConnector struct {
	protocol string
	mu       sync.Mutex
	calls    []string
	ports    []int
	verCalls int
	mac      string
	verErr   error
	sessions []*mtSession
}

func (c *mtConnector) Connect(_ context.Context, deviceID, host string, port int) (remote.Session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, host)
	c.ports = append(c.ports, port)
	caps := remote.Caps{Commands: []remote.Command{remote.CmdUp}}
	if c.protocol == "androidtv-remote-v2" {
		caps = remote.Caps{
			Commands:   []remote.Command{remote.CmdUp, remote.CmdOK, remote.CmdText, remote.CmdLaunchApp},
			Navigation: true, TextInput: true, AppLaunch: true,
		}
	}
	s := &mtSession{deviceID: deviceID, protocol: c.protocol, caps: caps, state: remote.StateConnected}
	c.sessions = append(c.sessions, s)
	return s, nil
}

func (c *mtConnector) VerifyEndpoint(_ context.Context, host string, port int) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.verCalls++
	if c.verErr != nil {
		return "", c.verErr
	}
	return c.mac, nil
}

func (c *mtConnector) sessionCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.sessions)
}

func multiTransportDevice(remoteVerified, adbVerified bool) device.PhysicalDevice {
	return device.PhysicalDevice{
		ID:          "physical:multitransport",
		DisplayName: "Sala",
		Type:        device.TypeTelevision,
		Capabilities: []device.EndpointCapability{
			{
				Protocol: "androidtv-adb", Kind: device.CapRemoteControl,
				Endpoint: device.Endpoint{Host: "192.0.2.20", Port: 5555},
				Verified: adbVerified,
			},
			{
				Protocol: "androidtv-remote-v2", Kind: device.CapRemoteControl,
				Endpoint: device.Endpoint{Host: "192.0.2.20", Port: 6466},
				Verified: remoteVerified,
			},
		},
	}
}

func TestMultiTransportCoexistenceAndExplicitRouting(t *testing.T) {
	svc := New(nil)
	remoteConn := &mtConnector{protocol: "androidtv-remote-v2"}
	adbConn := &mtConnector{protocol: "androidtv-adb"}
	if err := svc.RegisterConnector("androidtv-remote-v2", remoteConn); err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterConnector("androidtv-adb", adbConn); err != nil {
		t.Fatal(err)
	}
	dev := multiTransportDevice(true, true)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// Automatic selection prefers the conventional native remote over ADB.
	sess, err := svc.OpenRemote(ctx, dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Protocol() != "androidtv-remote-v2" {
		t.Fatalf("automatic protocol = %q", sess.Protocol())
	}
	if remoteConn.sessionCount() != 1 || adbConn.sessionCount() != 0 {
		t.Fatalf("auto open sessions remote=%d adb=%d", remoteConn.sessionCount(), adbConn.sessionCount())
	}

	// Opening ADB explicitly coexists with the remote-v2 session.
	adbSess, err := svc.OpenRemoteTransport(ctx, dev.ID, "androidtv-adb")
	if err != nil {
		t.Fatal(err)
	}
	if adbSess.Protocol() != "androidtv-adb" {
		t.Fatalf("explicit protocol = %q", adbSess.Protocol())
	}
	if remoteConn.sessionCount() != 1 || adbConn.sessionCount() != 1 {
		t.Fatalf("coexist sessions remote=%d adb=%d", remoteConn.sessionCount(), adbConn.sessionCount())
	}
	if got, ok := svc.RemoteSessionFor(dev.ID, "androidtv-remote-v2"); !ok || got.Protocol() != "androidtv-remote-v2" {
		t.Fatalf("remote-v2 session lost: ok=%v got=%v", ok, got)
	}
	if got, ok := svc.RemoteSessionFor(dev.ID, "androidtv-adb"); !ok || got.Protocol() != "androidtv-adb" {
		t.Fatalf("adb session missing: ok=%v got=%v", ok, got)
	}
	// The same explicit open returns the existing session (no duplicate).
	if again, err := svc.OpenRemoteTransport(ctx, dev.ID, "androidtv-remote-v2"); err != nil || again != sess {
		t.Fatalf("re-open = %v err=%v", again, err)
	}
	if remoteConn.sessionCount() != 1 {
		t.Fatalf("duplicate sessions opened: %d", remoteConn.sessionCount())
	}

	// Per-transport capability routing: text only reaches remote v2.
	if err := svc.SendRemoteTransport(ctx, dev.ID, "androidtv-remote-v2", remote.CmdText, "hola"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendRemoteTransport(ctx, dev.ID, "androidtv-adb", remote.CmdText, "hola"); !errors.Is(err, remote.ErrUnsupported) {
		t.Fatalf("adb text err = %v, want ErrUnsupported", err)
	}
	if got := remoteConn.sessions[0].sentList(); len(got) != 1 || got[0] != "text:hola" {
		t.Fatalf("remote-v2 sends = %v", got)
	}
	if got := adbConn.sessions[0].sentList(); len(got) != 0 {
		t.Fatalf("adb received routed command: %v", got)
	}
	if err := svc.SendRemoteTransport(ctx, dev.ID, "androidtv-adb", remote.CmdUp, ""); err != nil {
		t.Fatal(err)
	}
	if got := adbConn.sessions[0].sentList(); len(got) != 1 || got[0] != "up:" {
		t.Fatalf("adb sends = %v", got)
	}

	// Inspection reports both transports with independent capability sets.
	transports, err := svc.RemoteTransports(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(transports) != 2 {
		t.Fatalf("transports = %+v", transports)
	}
	if transports[0].Protocol != "androidtv-remote-v2" || !transports[0].Connected ||
		!transports[0].Caps.Supported(remote.CmdText) || !transports[0].Caps.Supported(remote.CmdLaunchApp) {
		t.Fatalf("remote-v2 transport info = %+v", transports[0])
	}
	if transports[1].Protocol != "androidtv-adb" || !transports[1].Connected ||
		transports[1].Caps.Supported(remote.CmdText) {
		t.Fatalf("adb transport info = %+v", transports[1])
	}

	// Closing one transport must not touch the other.
	if err := svc.CloseRemoteTransport(dev.ID, "androidtv-adb"); err != nil {
		t.Fatal(err)
	}
	if adbConn.sessions[0].closed != 1 || remoteConn.sessions[0].closed != 0 {
		t.Fatalf("close counts adb=%d remote=%d", adbConn.sessions[0].closed, remoteConn.sessions[0].closed)
	}
	if _, ok := svc.RemoteSessionFor(dev.ID, "androidtv-remote-v2"); !ok {
		t.Fatal("closing adb closed remote-v2")
	}
	if err := svc.SendRemoteTransport(ctx, dev.ID, "androidtv-adb", remote.CmdUp, ""); !errors.Is(err, remote.ErrNotConnected) {
		t.Fatalf("send after close err = %v, want ErrNotConnected", err)
	}
	if err := svc.SendRemoteTransport(ctx, dev.ID, "androidtv-remote-v2", remote.CmdOK, ""); err != nil {
		t.Fatalf("remote-v2 send after adb close: %v", err)
	}

	// Reopening ADB creates a fresh independent session.
	if _, err := svc.OpenRemoteTransport(ctx, dev.ID, "androidtv-adb"); err != nil {
		t.Fatal(err)
	}
	if adbConn.sessionCount() != 2 {
		t.Fatalf("adb session count = %d, want 2", adbConn.sessionCount())
	}
	// Closing the whole device closes every transport.
	if err := svc.CloseRemote(dev.ID); err != nil {
		t.Fatal(err)
	}
	if adbConn.sessions[1].closed != 1 || remoteConn.sessions[0].closed != 1 {
		t.Fatalf("CloseRemote missed a transport: adb=%d remote=%d", adbConn.sessions[1].closed, remoteConn.sessions[0].closed)
	}
	if _, ok := svc.RemoteSessionFor(dev.ID, "androidtv-remote-v2"); ok {
		t.Fatal("session still registered after CloseRemote")
	}
}

func TestMultiTransportVerificationIsPerProtocol(t *testing.T) {
	svc := New(nil)
	remoteConn := &mtConnector{protocol: "androidtv-remote-v2", mac: "aa:bb:cc:dd:ee:ff"}
	adbConn := &mtConnector{protocol: "androidtv-adb", mac: "SERIAL9"}
	if err := svc.RegisterConnector("androidtv-remote-v2", remoteConn); err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterConnector("androidtv-adb", adbConn); err != nil {
		t.Fatal(err)
	}
	dev := multiTransportDevice(false, false)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	got, err := svc.VerifyRemoteTransport(ctx, dev.ID, "androidtv-remote-v2")
	if err != nil {
		t.Fatal(err)
	}
	rEp, ok := got.RemoteEndpointFor("androidtv-remote-v2")
	if !ok || !rEp.Verified || rEp.Metadata[device.SerialMetadataKey] != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("remote-v2 endpoint = %+v ok=%v", rEp, ok)
	}
	aEp, ok := got.RemoteEndpointFor("androidtv-adb")
	if !ok || aEp.Verified {
		t.Fatalf("adb endpoint unexpectedly verified by remote verification: %+v ok=%v", aEp, ok)
	}
	if remoteConn.verCalls != 1 || adbConn.verCalls != 0 {
		t.Fatalf("verify calls remote=%d adb=%d", remoteConn.verCalls, adbConn.verCalls)
	}
	if _, err := svc.VerifyRemoteTransport(ctx, dev.ID, "androidtv-adb"); err != nil {
		t.Fatal(err)
	}
	if adbConn.verCalls != 1 {
		t.Fatalf("adb verify calls = %d", adbConn.verCalls)
	}
	// Preferred/automatic protocol is the verified native remote.
	if _, err := svc.OpenRemote(ctx, dev.ID); err != nil {
		t.Fatal(err)
	}
	if remoteConn.sessionCount() != 1 || adbConn.sessionCount() != 0 {
		t.Fatalf("auto-open counts remote=%d adb=%d", remoteConn.sessionCount(), adbConn.sessionCount())
	}
}

type mtStarterConnector struct {
	mtConnector
	pairReq remote.PairRequest
}

func (c *mtStarterConnector) StartPair(_ context.Context, req remote.PairRequest) (remote.PairSession, []remote.PairField, error) {
	c.mu.Lock()
	c.pairReq = req
	c.mu.Unlock()
	return &mtPairSession{deviceID: req.DeviceID}, []remote.PairField{{ID: "code", Secret: true, Required: true}}, nil
}

type mtPairSession struct {
	deviceID string
	finished bool
	closed   bool
	input    map[string]string
}

func (p *mtPairSession) Finish(_ context.Context, input map[string]string) error {
	p.finished = true
	p.input = input
	return nil
}
func (p *mtPairSession) Close() error { p.closed = true; return nil }

func TestMultiTransportPairSessionRouting(t *testing.T) {
	svc := New(nil)
	starter := &mtStarterConnector{mtConnector: mtConnector{protocol: "androidtv-remote-v2"}}
	adb := &fakeInputPairer{fields: []remote.PairField{{ID: "code", Secret: true, Required: true}}}
	if err := svc.RegisterConnector("androidtv-remote-v2", starter); err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterConnector("androidtv-adb", adb); err != nil {
		t.Fatal(err)
	}
	dev := multiTransportDevice(true, true)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	ps, fields, err := svc.StartPairSessionFor(ctx, dev.ID, "androidtv-remote-v2")
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 1 || fields[0].ID != "code" || starter.pairReq.Host != "192.0.2.20" || starter.pairReq.Port != 6466 {
		t.Fatalf("start pair req=%+v fields=%+v", starter.pairReq, fields)
	}
	if err := ps.Finish(ctx, map[string]string{"code": "AB12CD"}); err != nil {
		t.Fatal(err)
	}
	// Non-starter connectors report ErrUnsupported so UIs fall back to the
	// classic fields flow on the explicitly selected transport.
	if _, _, err := svc.StartPairSessionFor(ctx, dev.ID, "androidtv-adb"); !errors.Is(err, remote.ErrUnsupported) {
		t.Fatalf("adb StartPairSession err = %v", err)
	}
	adbFields, err := svc.PairFieldsFor(dev.ID, "androidtv-adb")
	if err != nil || len(adbFields) != 1 {
		t.Fatalf("adb PairFieldsFor = %+v err=%v", adbFields, err)
	}
	if err := svc.PairRemoteWithInputFor(ctx, dev.ID, "androidtv-adb", map[string]string{"code": "123456"}); err != nil {
		t.Fatal(err)
	}
	if adb.req == nil || adb.req.Host != "192.0.2.20" || adb.req.Port != 5555 {
		t.Fatalf("adb pair req = %+v", adb.req)
	}
	// Unverified/unknown transport is rejected before opening a pair session.
	if _, _, err := svc.StartPairSessionFor(ctx, dev.ID, "lg-ssap"); !errors.Is(err, remote.ErrUnsupported) {
		t.Fatalf("unknown protocol err = %v", err)
	}
}

func TestMultiTransportRemoveClosesAllAndCleansCredentials(t *testing.T) {
	svc := New(nil)
	remoteConn := &mtConnector{protocol: "androidtv-remote-v2"}
	adbConn := &mtConnector{protocol: "androidtv-adb"}
	_ = svc.RegisterConnector("androidtv-remote-v2", remoteConn)
	_ = svc.RegisterConnector("androidtv-adb", adbConn)
	dev := multiTransportDevice(true, true)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	var cleaned []string
	svc.SetCredentialCleanup(func(deviceID string) { cleaned = append(cleaned, deviceID) })
	ctx := context.Background()
	if _, err := svc.OpenRemoteTransport(ctx, dev.ID, "androidtv-remote-v2"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.OpenRemoteTransport(ctx, dev.ID, "androidtv-adb"); err != nil {
		t.Fatal(err)
	}
	if !svc.Remove(dev.ID) {
		t.Fatal("Remove returned false")
	}
	if remoteConn.sessions[0].closed != 1 || adbConn.sessions[0].closed != 1 {
		t.Fatalf("Remove did not close all transports: remote=%d adb=%d",
			remoteConn.sessions[0].closed, adbConn.sessions[0].closed)
	}
	if len(cleaned) != 1 || cleaned[0] != dev.ID {
		t.Fatalf("credential cleanup calls = %v", cleaned)
	}
	if _, ok := svc.RemoteSessionFor(dev.ID, "androidtv-remote-v2"); ok {
		t.Fatal("session survived Remove")
	}
}

// TestExpireEndpointsActuallyDropsAndClosesOnlyExpiredTransport pins the
// expiry contract: capabilities not observed since the cutoff are really
// removed from the device record, and only the session targeting the
// dropped endpoint is closed — a fresh sibling transport keeps working.
func TestExpireEndpointsActuallyDropsAndClosesOnlyExpiredTransport(t *testing.T) {
	svc := New(nil)
	remoteConn := &mtConnector{protocol: "androidtv-remote-v2"}
	adbConn := &mtConnector{protocol: "androidtv-adb"}
	_ = svc.RegisterConnector("androidtv-remote-v2", remoteConn)
	_ = svc.RegisterConnector("androidtv-adb", adbConn)
	old := time.Now().Add(-2 * time.Hour)
	fresh := time.Now()
	dev := device.PhysicalDevice{
		ID:          "physical:expire",
		DisplayName: "ExpireTV",
		Type:        device.TypeTelevision,
		Capabilities: []device.EndpointCapability{
			{Protocol: "androidtv-remote-v2", Kind: device.CapRemoteControl,
				Endpoint: device.Endpoint{Host: "192.0.2.30", Port: 6466}, Verified: true, ObservedAt: old},
			{Protocol: "androidtv-adb", Kind: device.CapRemoteControl,
				Endpoint: device.Endpoint{Host: "192.0.2.30", Port: 5555}, Verified: true, ObservedAt: fresh},
		},
	}
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := svc.OpenRemoteTransport(ctx, dev.ID, "androidtv-remote-v2"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.OpenRemoteTransport(ctx, dev.ID, "androidtv-adb"); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().Add(-time.Hour)
	if dropped := svc.ExpireEndpointsOlderThan(cutoff); dropped != 1 {
		t.Fatalf("dropped = %d, want 1", dropped)
	}
	got, ok := svc.Device(dev.ID)
	if !ok {
		t.Fatal("device record lost on endpoint expiry")
	}
	if _, has := got.RemoteEndpointFor("androidtv-remote-v2"); has {
		t.Fatalf("expired capability still present: %+v", got.Capabilities)
	}
	if _, has := got.RemoteEndpointFor("androidtv-adb"); !has {
		t.Fatalf("fresh capability dropped: %+v", got.Capabilities)
	}
	if remoteConn.sessions[0].closed != 1 {
		t.Fatalf("expired-transport session not closed: %d", remoteConn.sessions[0].closed)
	}
	if adbConn.sessions[0].closed != 0 {
		t.Fatalf("fresh-transport session closed by sibling expiry: %d", adbConn.sessions[0].closed)
	}
	// The healthy transport still routes commands after the other's expiry.
	if err := svc.SendRemoteTransport(ctx, dev.ID, "androidtv-adb", remote.CmdUp, ""); err != nil {
		t.Fatalf("send on surviving transport: %v", err)
	}
}

// TestRemoteSessionFallsBackOnlyToUsableSibling pins transport-failure
// isolation: when the selected transport's session is dead, RemoteSession
// returns the healthy sibling instead of masking it with the dead one.
func TestRemoteSessionFallsBackOnlyToUsableSibling(t *testing.T) {
	svc := New(nil)
	remoteConn := &mtConnector{protocol: "androidtv-remote-v2"}
	adbConn := &mtConnector{protocol: "androidtv-adb"}
	_ = svc.RegisterConnector("androidtv-remote-v2", remoteConn)
	_ = svc.RegisterConnector("androidtv-adb", adbConn)
	dev := multiTransportDevice(true, true)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// Open ADB first (becomes selected), then remote-v2 explicitly.
	if _, err := svc.OpenRemoteTransport(ctx, dev.ID, "androidtv-adb"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.OpenRemoteTransport(ctx, dev.ID, "androidtv-remote-v2"); err != nil {
		t.Fatal(err)
	}
	// Selecting ADB explicitly makes it the default target.
	if _, err := svc.OpenRemoteTransport(ctx, dev.ID, "androidtv-adb"); err != nil {
		t.Fatal(err)
	}
	if sess, ok := svc.RemoteSession(dev.ID); !ok || sess.Protocol() != "androidtv-adb" {
		t.Fatalf("selected session = %v ok=%v, want androidtv-adb", sess, ok)
	}
	// Kill the selected transport: the sibling must take over.
	adbConn.sessions[0].mu.Lock()
	adbConn.sessions[0].state = remote.StateDisconnected
	adbConn.sessions[0].mu.Unlock()
	if sess, ok := svc.RemoteSession(dev.ID); !ok || sess.Protocol() != "androidtv-remote-v2" {
		t.Fatalf("fallback session = %v ok=%v, want usable androidtv-remote-v2", sess, ok)
	}
	// Commands via the default API reach the healthy sibling.
	if err := svc.SendRemote(ctx, dev.ID, remote.CmdUp, ""); err != nil {
		t.Fatalf("SendRemote via fallback: %v", err)
	}
	if got := remoteConn.sessions[0].sentList(); len(got) != 1 {
		t.Fatalf("fallback sibling sends = %v", got)
	}
	// With both dead, there is no session to return.
	remoteConn.sessions[0].mu.Lock()
	remoteConn.sessions[0].state = remote.StateDisconnected
	remoteConn.sessions[0].mu.Unlock()
	if sess, ok := svc.RemoteSession(dev.ID); ok || sess != nil {
		t.Fatalf("both-dead session = %v ok=%v, want none", sess, ok)
	}
}

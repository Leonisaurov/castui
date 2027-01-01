package devicesvc

import (
	"context"
	"errors"
	"fmt"
	"strings"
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
	pairReq  remote.PairRequest
	session  remote.PairSession
	startErr error
}

func (c *mtStarterConnector) StartPair(_ context.Context, req remote.PairRequest) (remote.PairSession, []remote.PairField, error) {
	c.mu.Lock()
	c.pairReq = req
	c.mu.Unlock()
	if c.session != nil {
		return c.session, []remote.PairField{{ID: "code", Secret: true, Required: true}}, c.startErr
	}
	return &mtPairSession{deviceID: req.DeviceID}, []remote.PairField{{ID: "code", Secret: true, Required: true}}, c.startErr
}

func TestStartPairClosesSessionReturnedWithError(t *testing.T) {
	svc := New(nil)
	startedSession := &mtPairSession{}
	startErr := errors.New("mock pairing start failed")
	starter := &mtStarterConnector{
		mtConnector: mtConnector{protocol: "androidtv-remote-v2"},
		session:     startedSession,
		startErr:    startErr,
	}
	if err := svc.RegisterConnector("androidtv-remote-v2", starter); err != nil {
		t.Fatal(err)
	}
	dev := multiTransportDevice(true, false)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StartPairSessionFor(context.Background(), dev.ID, "androidtv-remote-v2"); !errors.Is(err, startErr) {
		t.Fatalf("StartPairSessionFor err = %v, want %v", err, startErr)
	}
	if !startedSession.closed {
		t.Fatal("session returned with start error was not closed")
	}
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

type blockingPairSession struct {
	finishStarted chan struct{}
	finishEnded   chan struct{}
	release       chan struct{}
	closed        chan struct{}
	closeOnce     sync.Once
}

type blockingInputPairer struct {
	started  chan struct{}
	returned chan struct{}
}

type latePairStarter struct {
	mtConnector
	started        chan struct{}
	cancelObserved chan struct{}
	release        chan struct{}
	releaseOnce    sync.Once
	returned       chan struct{}
	session        *mtPairSession
}

func (c *latePairStarter) StartPair(ctx context.Context, req remote.PairRequest) (remote.PairSession, []remote.PairField, error) {
	close(c.started)
	go func() {
		<-ctx.Done()
		close(c.cancelObserved)
	}()
	<-c.release
	c.session.deviceID = req.DeviceID
	close(c.returned)
	return c.session, []remote.PairField{{ID: "code", Secret: true, Required: true}}, nil
}

func (p *blockingInputPairer) Connect(context.Context, string, string, int) (remote.Session, error) {
	return nil, remote.Unsupported("androidtv-adb", remote.CmdUp)
}
func (p *blockingInputPairer) PairFields() []remote.PairField {
	return []remote.PairField{{ID: "code", Secret: true, Required: true}}
}
func (p *blockingInputPairer) PairWithInput(ctx context.Context, _ remote.PairRequest) error {
	close(p.started)
	<-ctx.Done()
	close(p.returned)
	return ctx.Err()
}

func (p *blockingPairSession) Finish(ctx context.Context, _ map[string]string) error {
	defer close(p.finishEnded)
	close(p.finishStarted)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.release:
		return nil
	}
}

func (p *blockingPairSession) Close() error {
	p.closeOnce.Do(func() { close(p.closed) })
	return nil
}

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

func TestRemoveCancelsPairSessionBeforeCredentialCleanup(t *testing.T) {
	svc := New(nil)
	blocked := &blockingPairSession{
		finishStarted: make(chan struct{}),
		finishEnded:   make(chan struct{}),
		release:       make(chan struct{}),
		closed:        make(chan struct{}),
	}
	defer close(blocked.release)
	starter := &mtStarterConnector{
		mtConnector: mtConnector{protocol: "androidtv-remote-v2"},
		session:     blocked,
	}
	if err := svc.RegisterConnector("androidtv-remote-v2", starter); err != nil {
		t.Fatal(err)
	}
	dev := multiTransportDevice(true, false)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	cleanupDrained := make(chan bool, 1)
	svc.SetCredentialCleanup(func(string) error {
		select {
		case <-blocked.finishEnded:
			cleanupDrained <- true
		default:
			cleanupDrained <- false
		}
		return nil
	})
	pairSession, _, err := svc.StartPairSessionFor(context.Background(), dev.ID, "androidtv-remote-v2")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = pairSession.Finish(context.Background(), map[string]string{"code": "123456"})
	}()
	select {
	case <-blocked.finishStarted:
	case <-time.After(time.Second):
		t.Fatal("pairing Finish did not start")
	}
	if !svc.Remove(dev.ID) {
		t.Fatal("Remove returned false")
	}
	select {
	case drained := <-cleanupDrained:
		if !drained {
			t.Fatal("credential cleanup ran before pairing Finish returned")
		}
	case <-time.After(time.Second):
		t.Fatal("credential cleanup did not run")
	}
	select {
	case <-blocked.closed:
	default:
		t.Fatal("Remove did not close the active pair session")
	}
}

func TestRemoveWaitsForLatePairSessionStartBeforeCredentialCleanup(t *testing.T) {
	svc := New(nil)
	late := &latePairStarter{
		mtConnector:    mtConnector{protocol: "androidtv-remote-v2"},
		started:        make(chan struct{}),
		cancelObserved: make(chan struct{}),
		release:        make(chan struct{}),
		returned:       make(chan struct{}),
		session:        &mtPairSession{},
	}
	defer late.releaseOnce.Do(func() { close(late.release) })
	if err := svc.RegisterConnector("androidtv-remote-v2", late); err != nil {
		t.Fatal(err)
	}
	dev := multiTransportDevice(true, false)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	cleanupAfterClose := make(chan bool, 1)
	svc.SetCredentialCleanup(func(string) error {
		select {
		case <-late.returned:
			cleanupAfterClose <- late.session.closed
		default:
			cleanupAfterClose <- false
		}
		return nil
	})
	startDone := make(chan error, 1)
	go func() {
		_, _, err := svc.StartPairSessionFor(context.Background(), dev.ID, "androidtv-remote-v2")
		startDone <- err
	}()
	select {
	case <-late.started:
	case <-time.After(time.Second):
		t.Fatal("StartPair did not begin")
	}
	removeDone := make(chan bool, 1)
	go func() { removeDone <- svc.Remove(dev.ID) }()
	select {
	case <-late.cancelObserved:
	case <-time.After(time.Second):
		t.Fatal("Remove did not cancel the in-progress StartPair")
	}
	late.releaseOnce.Do(func() { close(late.release) })
	if err := <-startDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("late StartPair result err = %v, want context.Canceled", err)
	}
	if !<-removeDone {
		t.Fatal("Remove returned false")
	}
	if closed := <-cleanupAfterClose; !closed {
		t.Fatal("credential cleanup ran before late PairSession was closed")
	}
}

func TestRemoveCancelsSynchronousPairingBeforeCredentialCleanup(t *testing.T) {
	svc := New(nil)
	pairer := &blockingInputPairer{started: make(chan struct{}), returned: make(chan struct{})}
	if err := svc.RegisterConnector("androidtv-adb", pairer); err != nil {
		t.Fatal(err)
	}
	dev := multiTransportDevice(false, true)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	cleanupDrained := make(chan bool, 1)
	svc.SetCredentialCleanup(func(string) error {
		select {
		case <-pairer.returned:
			cleanupDrained <- true
		default:
			cleanupDrained <- false
		}
		return nil
	})
	pairDone := make(chan error, 1)
	go func() {
		pairDone <- svc.PairRemoteWithInputFor(context.Background(), dev.ID, "androidtv-adb", map[string]string{"code": "000000"})
	}()
	select {
	case <-pairer.started:
	case <-time.After(time.Second):
		t.Fatal("synchronous pairing did not start")
	}
	if !svc.Remove(dev.ID) {
		t.Fatal("Remove returned false")
	}
	if err := <-pairDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled synchronous pairing err = %v", err)
	}
	if drained := <-cleanupDrained; !drained {
		t.Fatal("credential cleanup ran before synchronous pairing returned")
	}
}

func TestRemoveCanRetryFailedCredentialCleanupBeforeReregister(t *testing.T) {
	svc := New(nil)
	dev := multiTransportDevice(true, false)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	cleanupCalls := 0
	svc.SetCredentialCleanup(func(string) error {
		cleanupCalls++
		if cleanupCalls == 1 {
			return errors.New("private backend detail")
		}
		return nil
	})
	if !svc.Remove(dev.ID) {
		t.Fatal("first Remove returned false")
	}
	if _, err := svc.Register(dev); !errors.Is(err, remote.ErrInvalid) {
		t.Fatalf("re-registration during failed cleanup err = %v", err)
	}
	if svc.Remove(dev.ID) {
		t.Fatal("cleanup retry should not report an existing device")
	}
	if cleanupCalls != 2 {
		t.Fatalf("cleanup attempts = %d, want 2", cleanupCalls)
	}
	if _, err := svc.Register(dev); err != nil {
		t.Fatalf("registration after successful cleanup retry: %v", err)
	}
}

func TestExpireSweepRetriesPendingCredentialCleanup(t *testing.T) {
	svc := New(nil)
	dev := multiTransportDevice(true, false)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	cleanupCalls := 0
	svc.SetCredentialCleanup(func(string) error {
		cleanupCalls++
		if cleanupCalls == 1 {
			return errors.New("private backend detail")
		}
		return nil
	})
	cutoff := time.Now().Add(time.Hour)
	if expired := svc.ExpireOlderThan(cutoff); expired != 1 {
		t.Fatalf("first expiration count = %d, want 1", expired)
	}
	if _, err := svc.Register(dev); !errors.Is(err, remote.ErrInvalid) {
		t.Fatalf("re-registration before expiry cleanup retry err = %v", err)
	}
	if expired := svc.ExpireOlderThan(cutoff); expired != 0 {
		t.Fatalf("retry sweep expiration count = %d, want 0", expired)
	}
	if cleanupCalls != 2 {
		t.Fatalf("cleanup attempts = %d, want 2", cleanupCalls)
	}
	if _, err := svc.Register(dev); err != nil {
		t.Fatalf("registration after successful expiry cleanup retry: %v", err)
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
	svc.SetCredentialCleanup(func(deviceID string) error {
		cleaned = append(cleaned, deviceID)
		return nil
	})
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

func TestRemoveReportsCredentialCleanupFailureWithoutDetails(t *testing.T) {
	svc := New(nil)
	dev := multiTransportDevice(true, false)
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	var logs []string
	svc.SetDebugf(func(format string, args ...any) {
		logs = append(logs, fmt.Sprintf(format, args...))
	})
	svc.SetCredentialCleanup(func(string) error { return errors.New("private credential detail") })
	if !svc.Remove(dev.ID) {
		t.Fatal("Remove returned false")
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "credentials may remain") || strings.Contains(logs[0], "private credential") {
		t.Fatalf("credential cleanup failure log = %v", logs)
	}
}

// Endpoint expiry is per capability and never interrupts an open session.
// After that user-owned session is closed, a later pass can drop its stale
// capability while retaining fresh sibling transports and the device record.
func TestExpireEndpointsDefersActiveTransportAndThenDropsStaleCapability(t *testing.T) {
	svc := New(nil)
	remoteConn := &mtConnector{protocol: "androidtv-remote-v2"}
	adbConn := &mtConnector{protocol: "androidtv-adb"}
	_ = svc.RegisterConnector("androidtv-remote-v2", remoteConn)
	_ = svc.RegisterConnector("androidtv-adb", adbConn)
	base := time.Date(2026, 12, 31, 7, 0, 0, 0, time.UTC)
	old := base.Add(-2 * time.Hour)
	fresh := base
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
	cutoff := base.Add(-time.Hour)
	if dropped := svc.ExpireEndpointsOlderThan(cutoff); dropped != 0 {
		t.Fatalf("dropped = %d while stale remote is active, want 0", dropped)
	}
	got, ok := svc.Device(dev.ID)
	if !ok {
		t.Fatal("device record lost on endpoint expiry")
	}
	if _, has := got.RemoteEndpointFor("androidtv-remote-v2"); !has {
		t.Fatalf("active capability was removed: %+v", got.Capabilities)
	}
	if _, has := got.RemoteEndpointFor("androidtv-adb"); !has {
		t.Fatalf("fresh capability dropped: %+v", got.Capabilities)
	}
	if remoteConn.sessions[0].closed != 0 {
		t.Fatalf("active transport session closed by expiry: %d", remoteConn.sessions[0].closed)
	}
	if adbConn.sessions[0].closed != 0 {
		t.Fatalf("fresh-transport session closed by sibling expiry: %d", adbConn.sessions[0].closed)
	}
	// Neither the active stale transport nor its fresh sibling is interrupted.
	if err := svc.SendRemoteTransport(ctx, dev.ID, "androidtv-adb", remote.CmdUp, ""); err != nil {
		t.Fatalf("send on surviving transport: %v", err)
	}
	if err := svc.SendRemoteTransport(ctx, dev.ID, "androidtv-remote-v2", remote.CmdUp, ""); err != nil {
		t.Fatalf("send on active stale transport: %v", err)
	}
	if err := svc.CloseRemoteTransport(dev.ID, "androidtv-remote-v2"); err != nil {
		t.Fatalf("close stale transport: %v", err)
	}
	if dropped := svc.ExpireEndpointsOlderThan(cutoff); dropped != 1 {
		t.Fatalf("dropped after close = %d, want 1", dropped)
	}
	got, ok = svc.Device(dev.ID)
	if !ok {
		t.Fatal("device record lost after stale capability expiry")
	}
	if _, has := got.RemoteEndpointFor("androidtv-remote-v2"); has {
		t.Fatalf("stale capability remains after inactive expiry: %+v", got.Capabilities)
	}
	if _, has := got.RemoteEndpointFor("androidtv-adb"); !has {
		t.Fatalf("fresh sibling capability was dropped: %+v", got.Capabilities)
	}
}

func TestExpireEndpointsPinsActiveStreamingCapability(t *testing.T) {
	svc := New(nil)
	base := time.Date(2026, 12, 31, 7, 0, 0, 0, time.UTC)
	active := device.PhysicalDevice{
		ID: "physical:active-stream", DisplayName: "Active Stream", Type: device.TypeTelevision,
		Capabilities: []device.EndpointCapability{{
			Protocol: "cast-v2", Kind: device.CapCastStreaming,
			Endpoint: device.Endpoint{Host: "192.0.2.90", Port: 8009}, Verified: true,
			ObservedAt: base.Add(-time.Hour),
		}},
	}
	if _, err := svc.Register(active); err != nil {
		t.Fatal(err)
	}
	cutoff := base.Add(-30 * time.Minute)
	if dropped := svc.ExpireEndpointsOlderThan(cutoff, active); dropped != 0 {
		t.Fatalf("active stream capability dropped = %d, want 0", dropped)
	}
	got, ok := svc.Device(active.ID)
	if !ok || len(got.Capabilities) != 1 {
		t.Fatalf("active streaming capability disappeared: %+v, found=%v", got, ok)
	}
	if dropped := svc.ExpireEndpointsOlderThan(cutoff); dropped != 1 {
		t.Fatalf("inactive stale capability dropped = %d, want 1", dropped)
	}
}

func TestExpireEndpointsPinsPairingProtocolUntilOperationCompletes(t *testing.T) {
	svc := New(nil)
	base := time.Date(2026, 12, 31, 7, 0, 0, 0, time.UTC)
	dev := device.PhysicalDevice{
		ID: "physical:pairing-expiry", DisplayName: "Pairing TV", Type: device.TypeTelevision,
		Capabilities: []device.EndpointCapability{{
			Protocol: "roku-ecp", Kind: device.CapRemoteControl,
			Endpoint: device.Endpoint{Host: "192.0.2.91", Port: 8060}, Verified: true,
			ObservedAt: base.Add(-time.Hour),
		}},
	}
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	op, err := svc.beginPairingOperation(context.Background(), dev.ID, "roku-ecp")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		op.cancel()
		svc.unregisterPairingOperation(op)
	}()
	cutoff := base.Add(-30 * time.Minute)
	if dropped := svc.ExpireEndpointsOlderThan(cutoff); dropped != 0 {
		t.Fatalf("pairing capability dropped while operation active = %d, want 0", dropped)
	}
	op.cancel()
	svc.unregisterPairingOperation(op)
	if dropped := svc.ExpireEndpointsOlderThan(cutoff); dropped != 1 {
		t.Fatalf("pairing capability dropped after operation = %d, want 1", dropped)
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

package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/devicesvc"
	"github.com/leonisauro/castui/internal/remote"
)

// tuiTransportSession is a small remote.Session double keyed by protocol.
type tuiTransportSession struct {
	deviceID string
	protocol string
	caps     remote.Caps
	appsErr  error

	mu     sync.Mutex
	state  remote.SessionState
	sent   []string
	args   []string
	closed int
}

func (s *tuiTransportSession) DeviceID() string { return s.deviceID }
func (s *tuiTransportSession) Protocol() string { return s.protocol }
func (s *tuiTransportSession) State() remote.SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}
func (s *tuiTransportSession) Caps() remote.Caps { return s.caps }
func (s *tuiTransportSession) Apps(_ context.Context) ([]remote.App, error) {
	if s.appsErr != nil {
		return nil, s.appsErr
	}
	return nil, remote.ErrUnsupported
}
func (s *tuiTransportSession) Send(_ context.Context, cmd remote.Command, arg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, string(cmd))
	s.args = append(s.args, arg)
	return nil
}
func (s *tuiTransportSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed++
	s.state = remote.StateDisconnected
	return nil
}
func (s *tuiTransportSession) sentList() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.sent...)
}

type tuiTransportConnector struct {
	protocol   string
	caps       remote.Caps
	appsErr    error
	connectErr error
	mu         sync.Mutex
	sessions   []*tuiTransportSession
}

func (c *tuiTransportConnector) Connect(_ context.Context, deviceID, _ string, _ int) (remote.Session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.connectErr != nil {
		return nil, c.connectErr
	}
	s := &tuiTransportSession{
		deviceID: deviceID,
		protocol: c.protocol,
		caps:     c.caps,
		appsErr:  c.appsErr,
		state:    remote.StateConnected,
	}
	c.sessions = append(c.sessions, s)
	return s, nil
}

func (c *tuiTransportConnector) VerifyEndpoint(_ context.Context, _ string, _ int) (string, error) {
	return "hw-" + c.protocol, nil
}

func (c *tuiTransportConnector) sessionCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.sessions)
}

type tuiStarterConnector struct {
	*tuiTransportConnector
	pair *tuiPairSession
}

func (c *tuiStarterConnector) StartPair(_ context.Context, req remote.PairRequest) (remote.PairSession, []remote.PairField, error) {
	c.pair = &tuiPairSession{deviceID: req.DeviceID, onFinish: func() {
		c.mu.Lock()
		c.connectErr = nil
		c.mu.Unlock()
	}}
	// Until the code is submitted, Connect behaves like an unpaired TV.
	c.mu.Lock()
	c.connectErr = remote.ErrAuthRequired
	c.mu.Unlock()
	return c.pair, []remote.PairField{{ID: "code", Label: "código de la TV", Secret: true, Required: true}}, nil
}

type tuiPairSession struct {
	deviceID string
	onFinish func()
	finished bool
	closed   bool
	input    map[string]string
	err      error
}

func (p *tuiPairSession) Finish(_ context.Context, input map[string]string) error {
	p.finished = true
	p.input = input
	if p.err != nil {
		return p.err
	}
	if p.onFinish != nil {
		p.onFinish()
	}
	return nil
}
func (p *tuiPairSession) Close() error { p.closed = true; return nil }

func tuiMultiTransportDevice() device.PhysicalDevice {
	return device.PhysicalDevice{
		ID:          "physical:tui-multi",
		DisplayName: "Sala",
		Type:        device.TypeTelevision,
		Capabilities: []device.EndpointCapability{
			{
				Protocol: "androidtv-remote-v2", Kind: device.CapRemoteControl,
				Endpoint: device.Endpoint{Host: "192.0.2.20", Port: 6466},
				Verified: false,
			},
			{
				Protocol: "androidtv-adb", Kind: device.CapRemoteControl,
				Endpoint: device.Endpoint{Host: "192.0.2.20", Port: 5555},
				Verified: false,
			},
		},
	}
}

func openTestRemote(t *testing.T, m *Model, deviceID string, protocol string) {
	t.Helper()
	_, openCmd := m.openRemoteForDeviceProto(deviceID, protocol)
	if openCmd == nil {
		t.Fatal("open produced no command")
	}
	update(t, m, openCmd())
	if m.remoteErr != "" {
		t.Fatalf("open failed: %s", m.remoteErr)
	}
}

func TestRemoteTransportPanelListsVerificationAndCapabilities(t *testing.T) {
	m, _ := newTestModel(t)
	svc := devicesvc.New(nil)
	remoteCaps := remote.Caps{
		Commands:   []remote.Command{remote.CmdUp, remote.CmdHome, remote.CmdLaunchApp, remote.CmdText},
		Navigation: true, HomeBackInfo: true, TextInput: true, AppLaunch: true,
	}
	adbCaps := remote.Caps{
		Commands:   []remote.Command{remote.CmdUp},
		Navigation: true,
	}
	remoteConn := &tuiTransportConnector{protocol: "androidtv-remote-v2", caps: remoteCaps}
	adbConn := &tuiTransportConnector{protocol: "androidtv-adb", caps: adbCaps}
	if err := svc.RegisterConnector("androidtv-remote-v2", remoteConn); err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterConnector("androidtv-adb", adbConn); err != nil {
		t.Fatal(err)
	}
	dev := tuiMultiTransportDevice()
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	m.devicesSvc = svc
	t.Cleanup(func() { _ = svc.CloseAll() })

	openTestRemote(t, m, dev.ID, "androidtv-remote-v2")
	if remoteConn.sessionCount() != 1 || adbConn.sessionCount() != 0 {
		t.Fatalf("explicit open sessions remote=%d adb=%d", remoteConn.sessionCount(), adbConn.sessionCount())
	}

	// 'v' opens the transport panel with both transports, verification
	// states and explicit capability groups.
	update(t, m, key("v"))
	if !m.remoteTransportOpen {
		t.Fatal("v did not open the transport panel")
	}
	view := m.remoteTransportView()
	for _, want := range []string{
		"androidtv-remote-v2", "androidtv-adb",
		"provisional (sin verificar)", "verificado",
		"capacidades:", "no disponibles:",
		"volumen", "reproducción", "encendido", "dígitos",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("transport view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "androidtv-remote-v2") && !strings.Contains(view, "seleccionado") {
		t.Errorf("selected transport not marked:\n%s", view)
	}

	// Selecting the other transport opens only that transport's session;
	// the existing remote-v2 session is untouched (coexistence).
	if len(m.remoteTransportList) != 2 {
		t.Fatalf("transport list = %+v", m.remoteTransportList)
	}
	idxADB := -1
	for i, rt := range m.remoteTransportList {
		if rt.Protocol == "androidtv-adb" {
			idxADB = i
		}
	}
	if idxADB < 0 {
		t.Fatal("adb transport missing from list")
	}
	m.remoteTransportIdx = idxADB
	cmd := update(t, m, key("enter"))
	if cmd == nil {
		t.Fatal("enter on transport produced no open command")
	}
	if m.remoteTransportOpen {
		t.Fatal("transport panel must close after selection")
	}
	msg := cmd()
	update(t, m, msg)
	if m.remoteTransportProto != "androidtv-adb" {
		t.Fatalf("explicit protocol = %q", m.remoteTransportProto)
	}
	if remoteConn.sessionCount() != 1 || adbConn.sessionCount() != 1 {
		t.Fatalf("coexist sessions remote=%d adb=%d", remoteConn.sessionCount(), adbConn.sessionCount())
	}
	caps := m.liveRemoteCaps()
	if caps == nil || !caps.Supported(remote.CmdUp) || caps.Supported(remote.CmdText) {
		t.Fatalf("live caps for adb = %+v", caps)
	}
	if m.remoteProvider() != "androidtv-adb" {
		t.Fatalf("provider = %q", m.remoteProvider())
	}
}

func TestRemoteManualAppInputWhenEnumerationUnsupported(t *testing.T) {
	m, _ := newTestModel(t)
	svc := devicesvc.New(nil)
	caps := remote.Caps{
		Commands:  []remote.Command{remote.CmdLaunchApp},
		AppLaunch: true,
	}
	conn := &tuiTransportConnector{protocol: "androidtv-remote-v2", caps: caps, appsErr: remote.ErrUnsupported}
	if err := svc.RegisterConnector("androidtv-remote-v2", conn); err != nil {
		t.Fatal(err)
	}
	dev := device.PhysicalDevice{
		ID:          "physical:tui-apps",
		DisplayName: "Sala",
		Type:        device.TypeTelevision,
		Capabilities: []device.EndpointCapability{{
			Protocol: "androidtv-remote-v2", Kind: device.CapRemoteControl,
			Endpoint: device.Endpoint{Host: "192.0.2.20", Port: 6466},
		}},
	}
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	m.devicesSvc = svc
	t.Cleanup(func() { _ = svc.CloseAll() })
	openTestRemote(t, m, dev.ID, "androidtv-remote-v2")

	// 'l' asks for enumeration; the transport says unsupported, so the TUI
	// switches to a manual app-link entry instead of failing silently.
	cmd := update(t, m, key("l"))
	if cmd == nil {
		t.Fatal("l produced no enumeration command")
	}
	update(t, m, cmd())
	if !m.remoteAppManual || m.remoteAppMode {
		t.Fatalf("manual=%v appMode=%v", m.remoteAppManual, m.remoteAppMode)
	}
	update(t, m, key("com.example.tv"))
	if m.remoteAppInput != "com.example.tv" {
		t.Fatalf("manual input = %q", m.remoteAppInput)
	}
	// Backspace edits, esc cancels without sending.
	update(t, m, key("backspace"))
	if m.remoteAppInput != "com.example.t" {
		t.Fatalf("after backspace = %q", m.remoteAppInput)
	}
	send := update(t, m, key("enter"))
	if send == nil {
		t.Fatal("enter in manual app mode produced no send command")
	}
	update(t, m, send())
	if m.remoteAppManual {
		t.Fatal("manual app mode must close after enter")
	}
	sess := conn.sessions[0]
	if got := sess.sentList(); len(got) != 1 || got[0] != string(remote.CmdLaunchApp) {
		t.Fatalf("sent = %v", got)
	}
	sess.mu.Lock()
	arg := sess.args[0]
	sess.mu.Unlock()
	if arg != "com.example.t" {
		t.Fatalf("launch arg = %q", arg)
	}

	// Esc discards the manual input and sends nothing.
	cmd2 := update(t, m, key("l"))
	if cmd2 == nil {
		t.Fatal("second l produced no enumeration command")
	}
	update(t, m, cmd2())
	if !m.remoteAppManual {
		t.Fatal("second enumeration did not return to manual mode")
	}
	update(t, m, key("xyz"))
	update(t, m, key("esc"))
	if m.remoteAppManual || m.remoteAppInput != "" {
		t.Fatalf("esc did not clear manual mode: manual=%v input=%q", m.remoteAppManual, m.remoteAppInput)
	}
	if len(sess.sentList()) != 1 {
		t.Fatalf("esc sent unexpected command: %v", sess.sentList())
	}
}

func TestRemoteInteractivePairingFlow(t *testing.T) {
	m, _ := newTestModel(t)
	svc := devicesvc.New(nil)
	base := &tuiTransportConnector{
		protocol:   "androidtv-remote-v2",
		caps:       remote.Caps{Commands: []remote.Command{remote.CmdUp}, Navigation: true},
		connectErr: remote.ErrAuthRequired,
	}
	starter := &tuiStarterConnector{tuiTransportConnector: base}
	if err := svc.RegisterConnector("androidtv-remote-v2", starter); err != nil {
		t.Fatal(err)
	}
	dev := device.PhysicalDevice{
		ID:          "physical:tui-pair",
		DisplayName: "Sala",
		Type:        device.TypeTelevision,
		Capabilities: []device.EndpointCapability{{
			Protocol: "androidtv-remote-v2", Kind: device.CapRemoteControl,
			Endpoint: device.Endpoint{Host: "192.0.2.20", Port: 6466},
		}},
	}
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	m.devicesSvc = svc
	t.Cleanup(func() { _ = svc.CloseAll() })

	// Opening an unpaired transport surfaces ErrAuthRequired and offers
	// interactive pairing instead of retrying Connect or inventing creds.
	_, openCmd := m.openRemoteForDeviceProto(dev.ID, "androidtv-remote-v2")
	if openCmd == nil {
		t.Fatal("open produced no command")
	}
	if cmd := update(t, m, openCmd()); cmd != nil || starter.pair != nil || m.remotePairStarting {
		t.Fatal("authentication failure must not initiate pairing")
	}
	pairStart := update(t, m, key("b"))
	if pairStart == nil {
		t.Fatal("explicit pairing did not start")
	}
	if m.remoteErr == "" {
		t.Fatal("auth failure should remain visible while pairing")
	}
	update(t, m, pairStart())
	if !m.remotePairOpen || m.remotePairLive == nil || len(m.remotePairFields) != 1 {
		t.Fatalf("pairing form not open: open=%v live=%v fields=%+v err=%q",
			m.remotePairOpen, m.remotePairLive, m.remotePairFields, m.remotePairErr)
	}
	if starter.pair == nil {
		t.Fatal("StartPair was not called")
	}
	if !strings.Contains(m.remotePairView(), "código de la TV") {
		t.Fatalf("pairing form missing field label:\n%s", m.remotePairView())
	}
	// Secret input is masked in the view.
	update(t, m, key("AB12CD"))
	if strings.Contains(m.remotePairView(), "AB12CD") {
		t.Fatal("pairing secret leaked in view")
	}
	finish := update(t, m, key("enter"))
	if finish == nil {
		t.Fatal("enter did not submit pairing")
	}
	if got := m.remotePairValues[0]; got != "" {
		t.Fatalf("secret remained in model state after submit: %q", got)
	}
	reconnect := update(t, m, finish())
	if reconnect == nil {
		t.Fatal("successful pairing did not trigger reconnect")
	}
	if !starter.pair.finished || starter.pair.input["code"] != "AB12CD" {
		t.Fatalf("pair session finished=%v input=%v", starter.pair.finished, starter.pair.input)
	}
	update(t, m, reconnect())
	if m.remoteErr != "" {
		t.Fatalf("reconnect after pairing failed: %s", m.remoteErr)
	}
	if base.sessionCount() != 1 {
		t.Fatalf("reconnect sessions = %d, want 1", base.sessionCount())
	}
	if m.remoteTransportProto != "androidtv-remote-v2" {
		t.Fatalf("reconnect protocol = %q", m.remoteTransportProto)
	}
	if m.liveRemoteCaps() == nil {
		t.Fatal("caps missing after reconnect")
	}
}

func TestRemotePairingFallsBackToStaticFields(t *testing.T) {
	m, _ := newTestModel(t)
	svc := devicesvc.New(nil)
	conn := &tuiFieldsConnector{}
	if err := svc.RegisterConnector("androidtv-adb", conn); err != nil {
		t.Fatal(err)
	}
	dev := device.PhysicalDevice{
		ID:          "physical:tui-fields",
		DisplayName: "Sala",
		Type:        device.TypeTelevision,
		Capabilities: []device.EndpointCapability{{
			Protocol: "androidtv-adb", Kind: device.CapRemoteControl,
			Endpoint: device.Endpoint{Host: "192.0.2.20", Port: 5555},
			Verified: true,
		}},
	}
	if _, err := svc.Register(dev); err != nil {
		t.Fatal(err)
	}
	m.devicesSvc = svc
	t.Cleanup(func() { _ = svc.CloseAll() })

	m.remoteDeviceID = dev.ID
	m.remoteTransportProto = "androidtv-adb"
	m.remoteOpen = true
	start := update(t, m, key("b"))
	if start == nil {
		t.Fatal("b produced no pairing command")
	}
	update(t, m, start())
	if !m.remotePairOpen || m.remotePairLive != nil || len(m.remotePairFields) != 1 {
		t.Fatalf("fallback form not open: open=%v live=%v fields=%+v err=%q",
			m.remotePairOpen, m.remotePairLive, m.remotePairFields, m.remotePairErr)
	}
	update(t, m, key("123456"))
	submit := update(t, m, key("enter"))
	if submit == nil {
		t.Fatal("enter produced no pair command")
	}
	_ = submit()
	if conn.input["code"] != "123456" || conn.port != 5555 {
		t.Fatalf("pair input=%v port=%d", conn.input, conn.port)
	}
}

type tuiFieldsConnector struct {
	input map[string]string
	port  int
}

func (c *tuiFieldsConnector) Connect(_ context.Context, deviceID, _ string, _ int) (remote.Session, error) {
	return &tuiTransportSession{
		deviceID: deviceID,
		protocol: "androidtv-adb",
		caps:     remote.Caps{Commands: []remote.Command{remote.CmdUp}},
		state:    remote.StateConnected,
	}, nil
}
func (c *tuiFieldsConnector) PairFields() []remote.PairField {
	return []remote.PairField{{ID: "code", Secret: true, Required: true}}
}
func (c *tuiFieldsConnector) PairWithInput(_ context.Context, req remote.PairRequest) error {
	c.input = req.Input
	c.port = req.Port
	return errors.New("not used")
}

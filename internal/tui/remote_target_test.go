package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/devicesvc"
	"github.com/leonisauro/castui/internal/remote"
)

type unverifiedRemoteConnector struct{}

func (unverifiedRemoteConnector) Connect(context.Context, string, string, int) (remote.Session, error) {
	return nil, remote.Unsupported("unverifiable-remote", remote.CmdUp)
}

func newRemoteTargetTestService(t *testing.T) (*devicesvc.Service, *tuiTransportConnector) {
	t.Helper()
	svc := devicesvc.New(nil)
	conn := &tuiTransportConnector{
		protocol: "test-remote",
		caps:     remote.Caps{Commands: []remote.Command{remote.CmdUp}, Navigation: true},
	}
	if err := svc.RegisterConnector("test-remote", conn); err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterConnector("unverifiable-remote", unverifiedRemoteConnector{}); err != nil {
		t.Fatal(err)
	}
	for _, d := range []device.PhysicalDevice{
		{
			ID: "physical:target-alpha", DisplayName: "AlphaTestReceiver", Type: device.TypeTelevision,
			Capabilities: []device.EndpointCapability{{
				Protocol: "test-remote", Kind: device.CapRemoteControl,
				Endpoint: device.Endpoint{Host: "192.0.2.31", Port: 9001}, Verified: true,
			}},
		},
		{
			ID: "physical:target-beta", DisplayName: "BetaTestReceiver", Type: device.TypeTelevision,
			Capabilities: []device.EndpointCapability{{
				Protocol: "test-remote", Kind: device.CapRemoteControl,
				Endpoint: device.Endpoint{Host: "192.0.2.32", Port: 9001}, Verified: true,
			}},
		},
		{
			ID: "physical:target-pending", DisplayName: "PendingTestReceiver", Type: device.TypeTelevision,
			Capabilities: []device.EndpointCapability{{
				Protocol: "test-remote", Kind: device.CapRemoteControl,
				Endpoint: device.Endpoint{Host: "192.0.2.33", Port: 9001}, Verified: false,
			}},
		},
		{
			ID: "physical:target-unavailable", DisplayName: "UnavailableTestReceiver", Type: device.TypeTelevision,
			Capabilities: []device.EndpointCapability{{
				Protocol: "missing-remote", Kind: device.CapRemoteControl,
				Endpoint: device.Endpoint{Host: "receiver.example", Port: 9002}, Verified: true,
			}},
		},
		{
			ID: "physical:target-unverified", DisplayName: "UnverifiedTestReceiver", Type: device.TypeTelevision,
			Capabilities: []device.EndpointCapability{{
				Protocol: "unverifiable-remote", Kind: device.CapRemoteControl,
				Endpoint: device.Endpoint{Host: "receiver.example", Port: 9003}, Verified: false,
			}},
		},
	} {
		if _, err := svc.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = svc.CloseAll() })
	return svc, conn
}

func TestWorkspaceRemoteRegistersActivePhysicalDevice(t *testing.T) {
	m, castSession := newTestModel(t)
	alpha := device.PhysicalDevice{
		ID: "physical:target-alpha", DisplayName: "AlphaTestReceiver", Type: device.TypeTelevision,
		Capabilities: []device.EndpointCapability{{
			Protocol: "test-remote", Kind: device.CapRemoteControl,
			Endpoint: device.Endpoint{Host: "192.0.2.31", Port: 9001}, Verified: true,
		}},
	}
	m.tab().dev = device.Device{Kind: device.KindAndroidTVRemote, Name: alpha.DisplayName, ID: alpha.ID, PhysicalDevice: &alpha}
	svc, conn := newRemoteTargetTestService(t)
	m.devicesSvc = svc

	cmd := m.switchWorkspaceMode(workspaceRemote)
	if cmd == nil {
		t.Fatal("entering Remote Control did not attempt workspace endpoint registration/open")
	}
	runCmdUpdate(t, m, cmd)
	if m.remoteDeviceID != alpha.ID || conn.sessionCount() != 1 {
		t.Fatalf("remote workspace target=%q sessions=%d, want %q/1", m.remoteDeviceID, conn.sessionCount(), alpha.ID)
	}
	if len(castSession.calls) != 0 {
		t.Fatalf("remote workspace entry touched Cast playback: %v", castSession.calls)
	}
}

func TestRemoteTargetChooserIsBoundToActiveDeviceWorkspace(t *testing.T) {
	m, _ := newTestModel(t)
	m.width, m.height = 120, 32
	alpha := device.PhysicalDevice{
		ID: "physical:target-alpha", DisplayName: "AlphaTestReceiver", Type: device.TypeTelevision,
		Capabilities: []device.EndpointCapability{{
			Protocol: "test-remote", Kind: device.CapRemoteControl,
			Endpoint: device.Endpoint{Host: "192.0.2.31", Port: 9001}, Verified: true,
		}},
	}
	m.tab().dev = device.Device{Kind: device.KindAndroidTVRemote, Name: alpha.DisplayName, ID: alpha.ID, PhysicalDevice: &alpha}
	connected := 0
	m.opts.Connect = func(context.Context, device.Device) (Target, error) {
		connected++
		return Target{}, nil
	}
	svc, conn := newRemoteTargetTestService(t)
	m.devicesSvc = svc
	m.remoteOpen = true

	update(t, m, key("d"))
	view := renderString(m)
	for _, want := range []string{
		"destinos remotos", "AlphaTestReceiver", "enter abre", "esc volver",
	} {
		if !strings.Contains(strings.ToLower(view), strings.ToLower(want)) {
			t.Errorf("remote target view missing %q:\n%s", want, view)
		}
	}
	for _, forbidden := range []string{"BetaTestReceiver", "PendingTestReceiver", "UnavailableTestReceiver", "UnverifiedTestReceiver"} {
		if strings.Contains(view, forbidden) {
			t.Errorf("active workspace exposed another physical target %q:\n%s", forbidden, view)
		}
	}
	if m.remoteDeviceID != "" || conn.sessionCount() != 0 {
		t.Fatalf("opening or browsing target chooser opened a session: target=%q sessions=%d", m.remoteDeviceID, conn.sessionCount())
	}
	if len(m.tabs) != 1 || connected != 0 {
		t.Fatalf("remote target browsing affected streaming: tabs=%d connects=%d", len(m.tabs), connected)
	}

	if cmd := update(t, m, key("down")); cmd != nil {
		t.Fatal("target navigation unexpectedly dispatched a remote command")
	}
	if m.remoteDeviceID != "" || conn.sessionCount() != 0 {
		t.Fatal("target navigation opened a remote session")
	}
	cmd := update(t, m, key("enter"))
	if cmd == nil {
		t.Fatal("enter on an available target did not open its remote session")
	}
	runCmdUpdate(t, m, cmd)
	if m.remoteDeviceID != "physical:target-alpha" || conn.sessionCount() != 1 {
		t.Fatalf("explicit target selection = %q sessions=%d, want active Alpha/1", m.remoteDeviceID, conn.sessionCount())
	}
	if targetID, _ := m.remoteTarget(); targetID != "physical:target-alpha" {
		t.Fatalf("remote target did not match active workspace: got %q", targetID)
	}
	m.remoteDeviceID = "physical:target-beta"
	if got := m.inlineRemoteTargetID(); got != "physical:target-alpha" {
		t.Fatalf("stale global remote target escaped the active workspace: got %q", got)
	}
	m.remoteDeviceID = "physical:target-alpha"
	conn.mu.Lock()
	openedSession := conn.sessions[0]
	conn.mu.Unlock()
	if openedSession.deviceID != "physical:target-alpha" || len(openedSession.sentList()) != 0 {
		t.Fatalf("target open routed to %q and sent commands %v", openedSession.deviceID, openedSession.sentList())
	}
	if len(m.tabs) != 1 || connected != 0 {
		t.Fatalf("opening a remote target affected streaming: tabs=%d connects=%d", len(m.tabs), connected)
	}

}

func TestNoTabRemoteOpenRequiresExplicitTargetSelection(t *testing.T) {
	m, _ := newTestModel(t)
	svc, conn := newRemoteTargetTestService(t)
	m.devicesSvc = svc
	m.tabs = nil

	_, cmd := m.openRemote(nil)
	if cmd != nil || m.remoteDeviceID != "" || conn.sessionCount() != 0 {
		t.Fatalf("remote open silently selected a target: cmd=%v target=%q sessions=%d", cmd, m.remoteDeviceID, conn.sessionCount())
	}
	update(t, m, key("d"))
	if view := renderString(m); !strings.Contains(view, "AlphaTestReceiver") {
		t.Fatalf("no-tab remote target chooser missing:\n%s", view)
	}
	update(t, m, key("esc"))
	if !m.remoteOpen || m.remoteDeviceID != "" || conn.sessionCount() != 0 {
		t.Fatal("closing the target chooser changed the remote target or opened a session")
	}
}

func TestInlineRemoteTargetSelectionStaysInline(t *testing.T) {
	m, _ := newTestModel(t)
	svc, conn := newRemoteTargetTestService(t)
	m.devicesSvc = svc
	m.tabs = nil
	if _, cmd := m.openInlineRemote(); cmd != nil {
		t.Fatal("an inline remote with no selected target must not open a session")
	}

	update(t, m, key("d"))
	cmd := update(t, m, key("enter"))
	if cmd == nil {
		t.Fatal("inline target confirmation did not open a session")
	}
	runCmdUpdate(t, m, cmd)
	if !m.showRemoteInline || m.remoteOpen || m.remoteDeviceID != "physical:target-alpha" {
		t.Fatalf("inline remote changed presentation or target: inline=%v overlay=%v target=%q", m.showRemoteInline, m.remoteOpen, m.remoteDeviceID)
	}
	if conn.sessionCount() != 1 || len(conn.sessions[0].sentList()) != 0 {
		t.Fatalf("inline selection sessions=%d commands=%v", conn.sessionCount(), conn.sessions[0].sentList())
	}
}

func TestRemoteTargetRefreshRegistersDevicesWithoutOpeningSessions(t *testing.T) {
	m, _ := newTestModel(t)
	m.width, m.height = 120, 32
	svc, conn := newRemoteTargetTestService(t)
	m.devicesSvc = svc
	m.tabs = nil
	connected := 0
	m.opts.Connect = func(context.Context, device.Device) (Target, error) {
		connected++
		return Target{}, nil
	}
	scanCalls := 0
	physical := device.PhysicalDevice{
		ID: "physical:discovered", DisplayName: "DiscoveredTestReceiver", Type: device.TypeTelevision,
		Capabilities: []device.EndpointCapability{{
			Protocol: "test-remote", Kind: device.CapRemoteControl,
			Endpoint: device.Endpoint{Host: "192.0.2.40", Port: 9001}, Verified: true,
		}},
	}
	m.opts.Scan = func(context.Context) ([]device.Device, error) {
		scanCalls++
		return []device.Device{{PhysicalDevice: &physical}}, nil
	}
	if _, cmd := m.openRemote(nil); cmd != nil {
		t.Fatal("opening the target picker must not scan or connect")
	}
	update(t, m, key("d"))
	if scanCalls != 0 || strings.Contains(renderString(m), "DiscoveredTestReceiver") {
		t.Fatal("opening or browsing the target picker started discovery")
	}
	cmd := update(t, m, key("r"))
	if cmd == nil {
		t.Fatal("explicit refresh did not start discovery")
	}
	runCmdUpdate(t, m, cmd)
	if scanCalls != 1 || m.deviceScanning || !strings.Contains(renderString(m), "DiscoveredTestReceiver") {
		t.Fatalf("refresh result: calls=%d scanning=%v view:\n%s", scanCalls, m.deviceScanning, renderString(m))
	}
	if m.remoteDeviceID != "" || conn.sessionCount() != 0 || len(m.tabs) != 0 || connected != 0 {
		t.Fatalf("refresh opened a session or affected streaming: target=%q remotes=%d tabs=%d connects=%d", m.remoteDeviceID, conn.sessionCount(), len(m.tabs), connected)
	}
	m.opts.Scan = func(context.Context) ([]device.Device, error) {
		return nil, errors.New("fixture discovery error")
	}
	cmd = update(t, m, key("r"))
	runCmdUpdate(t, m, cmd)
	if m.deviceScanning || !strings.Contains(m.remoteTargetErr, "fixture discovery error") {
		t.Fatalf("refresh failure state: scanning=%v err=%q", m.deviceScanning, m.remoteTargetErr)
	}
	if conn.sessionCount() != 0 || connected != 0 {
		t.Fatal("failed refresh opened a device session")
	}
}

func TestSwitchingRemoteTargetsRetainsOtherSessionsAndPlayback(t *testing.T) {
	m, playback := newTestModel(t)
	svc, conn := newRemoteTargetTestService(t)
	m.devicesSvc = svc

	for _, deviceID := range []string{"physical:target-alpha", "physical:target-beta"} {
		_, cmd := m.openRemoteForDevice(deviceID)
		if cmd == nil {
			t.Fatalf("opening remote target %q returned no command", deviceID)
		}
		runCmdUpdate(t, m, cmd)
	}
	if conn.sessionCount() != 2 {
		t.Fatalf("switching targets left %d remote sessions, want 2", conn.sessionCount())
	}
	if sess, ok := svc.RemoteSessionFor("physical:target-alpha", "test-remote"); !ok || sess == nil || !sess.State().Usable() {
		t.Fatal("switching to beta closed or replaced alpha's remote session")
	}
	if m.remoteDeviceID != "physical:target-beta" {
		t.Fatalf("active remote target = %q, want beta", m.remoteDeviceID)
	}
	if len(m.tabs) != 1 || m.tab().session != playback || !m.tab().connected {
		t.Fatal("switching remote targets changed the unrelated playback session")
	}
}

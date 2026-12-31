package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/devicesvc"
	"github.com/leonisauro/castui/internal/remote"
)

func TestRemoteLifecycleIsolation(t *testing.T) {
	m, stream := newTestModel(t)
	svc, c := newRemoteTargetTestService(t)
	m.devicesSvc = svc
	const a, b, proto = "physical:target-alpha", "physical:target-beta", "test-remote"
	openTestRemote(t, m, a, proto)
	pending := update(t, m, key("up"))
	if pending == nil {
		t.Fatal("missing command")
	}
	openTestRemote(t, m, b, proto)
	openTestRemote(t, m, a, proto)
	update(t, m, pending())
	if m.remoteErr != "" || m.remoteLast != "" || len(c.sessions[0].sentList()) != 0 {
		t.Fatal("late command applied")
	}
	closeCmd := update(t, m, tea.KeyMsg{Type: tea.KeyCtrlD})
	if closeCmd == nil || m.liveRemoteCaps() != nil {
		t.Fatal("did not detach")
	}
	if _, cmd := m.openRemoteForDeviceProto(a, proto); cmd != nil {
		t.Fatal("automatic reconnect")
	}
	retry := update(t, m, tea.KeyMsg{Type: tea.KeyCtrlR})
	if retry == nil {
		t.Fatal("retry missing")
	}
	update(t, m, retry())
	closeCmd()
	if m.liveRemoteCaps() == nil || c.sessions[0].closed != 1 || c.sessions[1].closed != 0 || c.sessions[2].closed != 0 || len(stream.calls) != 0 {
		t.Fatal("cross-session change")
	}
}

func TestRemoteLifecycleTimeoutAndLateResult(t *testing.T) {
	m, _ := newTestModel(t)
	m.devicesSvc, _ = newRemoteTargetTestService(t)
	_, old := m.openRemoteForDevice("physical:target-alpha")
	m.expireRemoteWork(m.remoteDeadline.Add(time.Second))
	if m.remoteOpening || !strings.Contains(m.remoteErr, "agotado") {
		t.Fatal(m.remoteErr)
	}
	retry := update(t, m, tea.KeyMsg{Type: tea.KeyCtrlR})
	update(t, m, old())
	if !m.remoteOpening || m.remoteErr != "" {
		t.Fatal("late result changed retry")
	}
	update(t, m, retry())
	if m.liveRemoteCaps() == nil {
		t.Fatal(m.remoteErr)
	}
}

func TestRemoteLifecyclePairCancellation(t *testing.T) {
	m, stream := newTestModel(t)
	svc := devicesvc.New(nil)
	defer svc.CloseAll()
	m.devicesSvc = svc
	d := tuiMultiTransportDevice()
	c := &tuiStarterConnector{tuiTransportConnector: &tuiTransportConnector{protocol: "androidtv-remote-v2", connectErr: remote.ErrAuthRequired}}
	if err := svc.RegisterConnector(c.protocol, c); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(d); err != nil {
		t.Fatal(err)
	}
	_, cmd := m.openRemoteForDeviceProto(d.ID, c.protocol)
	if update(t, m, cmd()) != nil || c.pair != nil {
		t.Fatal("auto pairing")
	}
	late := update(t, m, key("b"))()
	update(t, m, key("esc"))
	update(t, m, late)
	if !c.pair.closed || m.remotePairOpen {
		t.Fatal("stale pairing")
	}
	update(t, m, update(t, m, key("b"))())
	update(t, m, key("private"))
	m.expireRemoteWork(m.remotePairDeadline)
	if !c.pair.closed || m.remotePairOpen || len(m.remotePairValues) != 0 {
		t.Fatal("form retained")
	}
	update(t, m, update(t, m, key("b"))())
	update(t, m, key("private"))
	finish := update(t, m, key("enter"))
	update(t, m, key("esc"))
	if update(t, m, finish()) != nil || c.pair.finished || !c.pair.closed {
		t.Fatal("finish after cancel")
	}
	update(t, m, update(t, m, key("b"))())
	c.pair.err = errors.New("private")
	update(t, m, key("private"))
	update(t, m, update(t, m, key("enter"))())
	if strings.Contains(m.remoteView(), "private") || m.remotePairOpen || len(stream.calls) != 0 {
		t.Fatal("unredacted pairing error or touched playback")
	}
}

func TestRemoteLifecycleLateConnector(t *testing.T) {
	m, _ := newTestModel(t)
	d := tuiMultiTransportDevice()
	ep := &d.Capabilities[0]
	ep.Verified = true
	started, release := make(chan struct{}), make(chan struct{})
	sess := &tuiTransportSession{deviceID: d.ID, protocol: ep.Protocol, state: remote.StateConnected}
	svc := devicesvc.New(map[string]devicesvc.RemoteConnector{ep.Protocol: func(context.Context, string, device.Endpoint) (remote.Session, error) {
		close(started)
		<-release
		return sess, nil
	}})
	defer svc.CloseAll()
	if _, err := svc.Register(d); err != nil {
		t.Fatal(err)
	}
	m.devicesSvc = svc
	_, cmd := m.openRemoteForDeviceProto(d.ID, ep.Protocol)
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("connector not called")
	}
	update(t, m, tea.KeyMsg{Type: tea.KeyCtrlD})
	close(release)
	update(t, m, <-done)
	if _, ok := svc.RemoteSessionFor(d.ID, ep.Protocol); ok || sess.closed != 1 || m.remoteOpening {
		t.Fatal("cancelled session published")
	}
}

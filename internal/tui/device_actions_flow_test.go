package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/dlna"
)

func pickerActionModel(t *testing.T, devices []device.Device, connects *int) *Model {
	t.Helper()
	m := New(context.Background(), Options{
		Devices: devices,
		State:   &config.State{},
		Connect: func(context.Context, device.Device) (Target, error) {
			*connects++
			return Target{Session: newFakeSession(), Media: &fakeMedia{}}, nil
		},
		Debugf: func(string, ...any) {},
	})
	m.width, m.height = 100, 30
	t.Cleanup(func() { m.Shutdown() })
	return m
}

func TestPickerEnterOpensActionStepNotStreaming(t *testing.T) {
	connects := 0
	m := pickerActionModel(t, []device.Device{
		{Kind: device.KindCast, Name: "CastTestReceiver", Host: "192.0.2.10", Port: 8009},
	}, &connects)

	update(t, m, key("enter"))
	if !m.deviceActionOpen {
		t.Fatal("enter on the picker must open the action step")
	}
	if len(m.tabs) != 0 || connects != 0 {
		t.Fatalf("selecting a device must not stream: tabs=%d connects=%d", len(m.tabs), connects)
	}
	v := renderString(m)
	for _, want := range []string{"acciones para", "Reproducir en la TV", "Ver información", "Ver capacidades", "no anuncia control remoto"} {
		if !strings.Contains(v, want) {
			t.Errorf("action step view missing %q:\n%s", want, v)
		}
	}

	// Cast default action is Reproducir; choosing it is the explicit action.
	cmd := update(t, m, key("enter"))
	if cmd == nil {
		t.Fatal("Reproducir did not start a connection")
	}
	runCmd(t, cmd)
	if len(m.tabs) != 1 || connects != 1 {
		t.Fatalf("tabs=%d connects=%d, want 1/1", len(m.tabs), connects)
	}
}

func TestDeviceActionRemoteCreatesDeviceWorkspaceWithoutStreaming(t *testing.T) {
	connects := 0
	m := pickerActionModel(t, []device.Device{
		{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.11", Port: 8060, ID: "SERIAL-TEST-1"},
	}, &connects)

	update(t, m, key("enter"))
	if !m.deviceActionOpen {
		t.Fatal("enter must open the action step")
	}
	if m.deviceActionList[m.deviceActionIdx].Kind != DeviceActionRemote {
		t.Fatalf("default action for a remote-capable device = %v, want remote", m.deviceActionList[m.deviceActionIdx].Kind)
	}
	update(t, m, key("enter"))
	if !m.remoteOpen {
		t.Fatal("choosing Abrir mando must open the remote overlay")
	}
	if len(m.tabs) != 1 || connects != 0 || m.tabs[0].session != nil {
		t.Fatalf("remote action must create a dormant workspace, not stream: tabs=%d connects=%d session=%v", len(m.tabs), connects, m.tabs[0].session)
	}
	if m.tabs[0].workspace.mode != workspaceRemote || m.tab() != m.tabs[0] {
		t.Fatalf("remote action did not activate that device's Remote Control workspace: active=%v mode=%v", m.tab(), m.tabs[0].workspace.mode)
	}
}

func TestDeviceActionInfoAndCapabilitiesPages(t *testing.T) {
	connects := 0
	m := pickerActionModel(t, []device.Device{
		{Kind: device.KindCast, Name: "CastTestReceiver", Host: "192.0.2.10", Port: 8009, Model: "Test Cast Model"},
	}, &connects)

	update(t, m, key("enter")) // action step, default Stream (idx 1)
	update(t, m, key("down"))  // -> Info
	if m.deviceActionList[m.deviceActionIdx].Kind != DeviceActionInfo {
		t.Fatalf("selection = %v, want Info", m.deviceActionList[m.deviceActionIdx].Kind)
	}
	update(t, m, key("enter"))
	if m.deviceActionView != 1 {
		t.Fatalf("deviceActionView = %d, want info", m.deviceActionView)
	}
	if v := renderString(m); !strings.Contains(v, "INFORMACIÓN") || !strings.Contains(v, "192.0.2.10:8009") {
		t.Fatalf("info page missing fields:\n%s", v)
	}
	update(t, m, key("esc"))
	if m.deviceActionView != 0 || !m.deviceActionOpen {
		t.Fatal("esc from info must return to the action list")
	}

	update(t, m, key("down")) // -> Capabilities
	if m.deviceActionList[m.deviceActionIdx].Kind != DeviceActionCapabilities {
		t.Fatalf("selection = %v, want Capabilities", m.deviceActionList[m.deviceActionIdx].Kind)
	}
	update(t, m, key("enter"))
	if m.deviceActionView != 2 {
		t.Fatalf("deviceActionView = %d, want capabilities", m.deviceActionView)
	}
	if v := renderString(m); !strings.Contains(v, "CAPACIDADES") || !strings.Contains(v, "cast") {
		t.Fatalf("capabilities page missing capabilities:\n%s", v)
	}
	update(t, m, key("esc")) // back to list
	update(t, m, key("esc")) // back to picker
	if m.deviceActionOpen || !m.picker {
		t.Fatalf("closing actions must return to the picker: open=%v picker=%v", m.deviceActionOpen, m.picker)
	}
	if len(m.tabs) != 0 || connects != 0 {
		t.Fatalf("info/capabilities must not stream: tabs=%d connects=%d", len(m.tabs), connects)
	}
}

func TestDeviceSelectorEnterOpensActionStep(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().state = cast.State{PlayerState: "IDLE"}
	m.devices = []device.Device{{Kind: device.KindCast, Name: "AnotherTestReceiver", Host: "192.0.2.77", Port: 8009}}
	m.opts.Scan = func(context.Context) ([]device.Device, error) { return m.devices, nil }
	m.opts.Connect = func(context.Context, device.Device) (Target, error) {
		return Target{Session: newFakeSession(), Media: &fakeMedia{}}, nil
	}
	cmd := update(t, m, key("d"))
	update(t, m, cmd())
	update(t, m, key("enter"))
	if !m.deviceActionOpen || !m.deviceOpen {
		t.Fatalf("enter must open the action step inside the selector: action=%v deviceOpen=%v", m.deviceActionOpen, m.deviceOpen)
	}
	if len(m.tabs) != 1 {
		t.Fatalf("selecting a device must not open a tab: tabs=%d", len(m.tabs))
	}
	view := renderString(m)
	if !strings.Contains(view, "acciones para") {
		t.Fatalf("selector action step view missing actions:\n%s", view)
	}
	// Esc returns to the device list, not closing the modal.
	update(t, m, key("esc"))
	if m.deviceActionOpen || !m.deviceOpen {
		t.Fatalf("esc must return to the selector list: action=%v deviceOpen=%v", m.deviceActionOpen, m.deviceOpen)
	}
	update(t, m, key("enter")) // action step again
	cmd = update(t, m, key("enter"))
	if cmd == nil || len(m.tabs) != 2 {
		t.Fatalf("Reproducir must create the tab: cmd=%v tabs=%d", cmd, len(m.tabs))
	}
}

func TestDeviceSelectorAddsExplicitDLNAIPWithoutConnecting(t *testing.T) {
	m, _ := newTestModel(t)
	resolved := 0
	m.opts.Scan = func(context.Context) ([]device.Device, error) { return nil, nil }
	m.opts.ResolveDevice = func(_ context.Context, raw string) (device.Device, error) {
		resolved++
		if raw != "192.0.2.34" {
			t.Fatalf("resolved target = %q, want explicit IP", raw)
		}
		return device.FromDLNA(dlna.Device{
			UDN: "uuid:living-room", Name: "Living Room TV", Host: raw, Port: 1400,
			AVTransportServiceType:       "urn:schemas-upnp-org:service:AVTransport:1",
			AVTransportControlURL:        "http://" + raw + ":1400/avtransport",
			ConnectionManagerServiceType: "urn:schemas-upnp-org:service:ConnectionManager:1",
			ConnectionManagerControlURL:  "http://" + raw + ":1400/connectionmanager",
		}), nil
	}
	cmd := update(t, m, key("d"))
	runCmdUpdate(t, m, cmd)
	update(t, m, key("i"))
	if !m.deviceInputOpen {
		t.Fatal("i in the device selector did not open the IP field")
	}
	for _, r := range "192.0.2.34" {
		update(t, m, key(string(r)))
	}
	cmd = update(t, m, key("enter"))
	if cmd == nil || !m.deviceInputBusy {
		t.Fatalf("submitting the IP did not start bounded resolution: cmd=%v busy=%v", cmd, m.deviceInputBusy)
	}
	runCmdUpdate(t, m, cmd)
	if resolved != 1 || !m.deviceActionOpen || m.deviceActionDev.Name != "Living Room TV" {
		t.Fatalf("resolved=%d actionOpen=%v target=%+v", resolved, m.deviceActionOpen, m.deviceActionDev)
	}
	if len(m.deviceActionDev.Physical().StreamingEndpoints()) != 1 || m.deviceActionDev.Kind != device.KindDLNA {
		t.Fatalf("DLNA capability not retained in device action target: %+v", m.deviceActionDev)
	}
	if len(m.tabs) != 1 || m.tab().dev.Name != "CastTestReceiverA" {
		t.Fatalf("adding a discovered target must not connect or replace the active tab: tabs=%d active=%q", len(m.tabs), m.tab().dev.Name)
	}
}

func TestInitialPickerCanAddDLNAByIPThenChooseStreamExplicitly(t *testing.T) {
	connects := 0
	m := pickerActionModel(t, nil, &connects)
	m.opts.Scan = func(context.Context) ([]device.Device, error) { return nil, nil }
	m.opts.ResolveDevice = func(_ context.Context, raw string) (device.Device, error) {
		if raw != "192.0.2.35" {
			t.Fatalf("resolved target = %q", raw)
		}
		return device.FromDLNA(dlna.Device{
			UDN: "uuid:initial-picker", Name: "Bedroom TV", Host: raw, Port: 1400,
			AVTransportServiceType:       "urn:schemas-upnp-org:service:AVTransport:1",
			AVTransportControlURL:        "http://" + raw + ":1400/avtransport",
			ConnectionManagerServiceType: "urn:schemas-upnp-org:service:ConnectionManager:1",
			ConnectionManagerControlURL:  "http://" + raw + ":1400/connectionmanager",
		}), nil
	}
	update(t, m, key("i"))
	for _, r := range "192.0.2.35" {
		update(t, m, key(string(r)))
	}
	cmd := update(t, m, key("enter"))
	runCmdUpdate(t, m, cmd)
	if !m.deviceActionOpen || m.deviceActionDev.Name != "Bedroom TV" || m.deviceActionFrom != "picker" {
		t.Fatalf("manual target did not enter the initial picker action step: %+v", m.deviceActionDev)
	}
	if connects != 0 || len(m.tabs) != 0 {
		t.Fatalf("device addition connected without explicit Play Now: connects=%d tabs=%d", connects, len(m.tabs))
	}
	if got := m.deviceActionList[m.deviceActionIdx].Kind; got != DeviceActionStream {
		t.Fatalf("default DLNA action = %v, want Stream", got)
	}
}

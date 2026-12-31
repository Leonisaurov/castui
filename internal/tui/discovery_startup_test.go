package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/dlna"
)

func TestInitialPickerIsReadyBeforeDiscoveryStarts(t *testing.T) {
	started := false
	m := New(context.Background(), Options{
		State: &config.State{},
		Scan: func(context.Context) ([]device.Device, error) {
			started = true
			time.Sleep(250 * time.Millisecond)
			return nil, nil
		},
	})
	defer m.Shutdown()

	start := time.Now()
	cmd := m.Init()
	view := renderString(m)
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("initial TUI rendering took %s before discovery ran", elapsed)
	}
	if cmd == nil {
		t.Fatal("initial picker did not schedule device discovery")
	}
	if started {
		t.Fatal("discovery ran synchronously during initial TUI setup")
	}
	if !m.scanning || !strings.Contains(view, "buscando dispositivos") {
		t.Fatalf("initial picker lacks a discovery indicator: scanning=%v view=%q", m.scanning, view)
	}
}

func TestProgressScanUpdatesPickerBeforeDiscoveryCompletes(t *testing.T) {
	release := make(chan struct{})
	physical := device.FromCastDevice("Living Room", "192.0.2.42", "Receiver", "cast-id", device.CastPort)
	secondPhysical := device.FromCastDevice("Office", "192.0.2.46", "Receiver", "cast-id-2", device.CastPort)
	dev := device.Device{
		Kind: device.KindCast, Name: physical.DisplayName, Host: "192.0.2.42", Port: device.CastPort,
		ID: physical.ID, Source: "cast", PhysicalDevice: &physical,
	}
	second := device.Device{
		Kind: device.KindCast, Name: secondPhysical.DisplayName, Host: "192.0.2.46", Port: device.CastPort,
		ID: secondPhysical.ID, Source: "cast", PhysicalDevice: &secondPhysical,
	}
	m := New(context.Background(), Options{
		State: &config.State{},
		ProgressScan: func(ctx context.Context, publish func([]device.Device)) error {
			publish([]device.Device{dev})
			select {
			case <-release:
				publish([]device.Device{second})
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	defer m.Shutdown()
	m.scanning = true

	first, ok := m.scanCmd("picker")().(devicesMsg)
	if !ok || first.done {
		t.Fatalf("first scan message = %#v, want an incremental device batch", first)
	}
	updated, next := m.Update(first)
	m = updated.(*Model)
	if len(m.devices) != 1 || !m.scanning {
		t.Fatalf("picker did not show the partial result while scanning: devices=%v scanning=%v", m.devices, m.scanning)
	}
	if next == nil {
		t.Fatal("incremental result did not wait for the next scan event")
	}
	manual := device.FromDLNA(dlna.Device{UDN: "uuid:manual", Name: "Manually Added", Host: "192.0.2.47", Port: 1400})
	m.deviceInputGen = 7
	m.deviceInputOpen = true
	m.deviceInputBusy = true
	m.deviceInputSource = "picker"
	updated, _ = m.Update(deviceResolvedMsg{gen: 7, source: "picker", device: manual})
	m = updated.(*Model)
	if !deviceInList(manual, m.scanResults) {
		t.Fatal("explicitly resolved device was not included in the in-progress scan snapshot")
	}
	close(release)
	secondBatch, ok := next().(devicesMsg)
	if !ok || secondBatch.done {
		t.Fatalf("second scan message = %#v, want another incremental batch", secondBatch)
	}
	updated, finalCmd := m.Update(secondBatch)
	m = updated.(*Model)
	if len(m.devices) != 3 || !m.scanning {
		t.Fatalf("later scan batch dropped a device or ended discovery early: devices=%v scanning=%v", m.devices, m.scanning)
	}
	final, ok := finalCmd().(devicesMsg)
	if !ok || !final.done {
		t.Fatalf("final scan message = %#v, want completion", final)
	}
	updated, _ = m.Update(final)
	m = updated.(*Model)
	if m.scanning {
		t.Fatal("picker remained in discovery state after completion")
	}
}

func TestCanceledScanDrainsBufferedDiscoveryResultsBeforeCompletion(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan devicesMsg, 1)
	events <- devicesMsg{source: "picker", gen: 3, devices: []device.Device{{Name: "Ready TV"}}}
	cancel()
	msg, ok := scanResultCmd(ctx, events, "picker", 3)().(devicesMsg)
	if !ok || msg.done || len(msg.devices) != 1 || msg.devices[0].Name != "Ready TV" {
		t.Fatalf("buffered result lost at cancellation: %#v", msg)
	}
}

func TestUnifiedDeviceShowsStreamingAndRemoteCapabilities(t *testing.T) {
	stream := device.FromCastDevice("Android TV", "192.0.2.43", "Model X", "cast-id", device.CastPort)
	remote := device.FromAndroidTVRemoteDevice("Android TV", "192.0.2.43", "Model X", "aa:bb:cc:dd:ee:ff", device.AndroidTVRemotePort)
	stream.HardwareID = remote.HardwareID
	streamDevice := device.Device{Kind: device.KindCast, Name: stream.DisplayName, Host: "192.0.2.43", Port: device.CastPort, ID: stream.ID, Source: "cast", PhysicalDevice: &stream}
	remoteDevice := device.Device{Kind: device.KindAndroidTVRemote, Name: remote.DisplayName, Host: "192.0.2.43", Port: device.AndroidTVRemotePort, ID: remote.ID, Source: "androidtv-remote-v2", PhysicalDevice: &remote}
	merged := device.MergeDiscoveredDevices(nil, []device.Device{streamDevice, remoteDevice})
	if len(merged) != 1 {
		t.Fatalf("unified identity produced %d picker entries, want one", len(merged))
	}
	m, _ := newTestModel(t)
	m.ascii = true
	if got := m.deviceCapabilityIcons(merged[0]); got != "SR" {
		t.Fatalf("capability indicator = %q, want both streaming and remote", got)
	}
	rows := m.devicePickerRows(merged, 0, 60, false)
	if len(rows) != 1 || !strings.Contains(rows[0], "SR?") {
		t.Fatalf("unknown device row should show both capabilities and unknown status: %v", rows)
	}
	m.lastScanResults = merged
	rows = m.devicePickerRows(merged, 0, 60, false)
	if strings.Contains(rows[0], "SR?") {
		t.Fatalf("device seen in the latest scan still has an unknown marker: %v", rows)
	}
	detail := m.devicePickerDetail(merged[0], 60)
	for _, protocol := range []string{"cast", "androidtv-remote-v2"} {
		if !strings.Contains(detail, protocol) {
			t.Errorf("selected-device details missing %q: %s", protocol, detail)
		}
	}
	session := newFakeSession()
	mediaServer := &fakeMedia{}
	workspace := &tab{dev: remoteDevice, session: session, media: mediaServer, mediaURL: "http://active", mediaTitle: "Playing"}
	m.tabs = append(m.tabs, workspace)
	if m.tabForDevice(merged[0]) != workspace {
		t.Fatal("an entry with shared hardware identity did not focus the existing device tab")
	}
	if m.tabForDevice(remoteDevice) != workspace {
		t.Fatal("the correlated remote endpoint did not resolve to the same device tab")
	}
	m.mergeDeviceIntoTabs(streamDevice)
	if !workspace.dev.Physical().HasCapability(device.CapCastStreaming, "cast") {
		t.Fatal("existing workspace did not acquire the newly discovered streaming capability")
	}
	if workspace.dev.Kind != device.KindCast || workspace.dev.Port != device.CastPort {
		t.Fatalf("existing workspace still points at the stale endpoint: %+v", workspace.dev)
	}
	if workspace.session != session || workspace.media != mediaServer || workspace.mediaURL != "http://active" || workspace.mediaTitle != "Playing" {
		t.Fatal("capability reconciliation replaced active playback or its owning session")
	}
	uncorrelatedStream := device.FromCastDevice("Android TV", "192.0.2.44", "Model X", "cast-other", device.CastPort)
	uncorrelatedRemote := device.FromAndroidTVRemoteDevice("Android TV", "192.0.2.44", "Model X", "", device.AndroidTVRemotePort)
	streamEntry := device.Device{Kind: device.KindCast, Name: uncorrelatedStream.DisplayName, Host: "192.0.2.44", Port: device.CastPort, ID: uncorrelatedStream.ID, PhysicalDevice: &uncorrelatedStream}
	remoteEntry := device.Device{Kind: device.KindAndroidTVRemote, Name: uncorrelatedRemote.DisplayName, Host: "192.0.2.44", Port: device.AndroidTVRemotePort, ID: uncorrelatedRemote.ID, PhysicalDevice: &uncorrelatedRemote}
	if got := device.MergeDiscoveredDevices(nil, []device.Device{streamEntry, remoteEntry}); len(got) != 2 {
		t.Fatalf("same-name, same-address observations without a shared ID merged into %d entries, want two", len(got))
	}
	m.devices = []device.Device{streamEntry, remoteEntry}
	m.lastScanResults = m.devices
	rows = m.devicePickerRows(m.devices, 0, 60, false)
	if len(rows) != 2 || !strings.Contains(rows[0], "~") || !strings.Contains(rows[1], "~") {
		t.Fatalf("unconfirmed same-address relationship was not marked in the picker: %v", rows)
	}
	if !strings.Contains(m.devicePickerDetail(streamEntry, 80), "identidad no confirmada") {
		t.Fatal("unconfirmed same-address relationship was not disclosed in device details")
	}
}

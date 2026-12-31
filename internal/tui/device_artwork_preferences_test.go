package tui

import (
	"testing"

	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
)

func TestDeviceArtworkPreferencesInheritAndPersistByStableID(t *testing.T) {
	m, _ := newTestModel(t)
	a := m.tab()
	a.dev = device.Device{Kind: device.KindRoku, ID: "fixture-device-a", Name: "Fixture A"}
	b := addTab(t, m, device.Device{Kind: device.KindRoku, ID: "fixture-device-b", Name: "Fixture B"}, newFakeRoku())
	if got := m.videoArtworkPreference(a); got != "auto" {
		t.Fatalf("device A default = %q, want inherited auto", got)
	}
	if got := m.imageBackendPreference(b); got != "auto" {
		t.Fatalf("device B default = %q, want inherited auto", got)
	}

	m.cfgDeviceAppearance = map[string]config.DeviceAppearance{
		a.dev.PhysicalID(): {VideoArtwork: "off", ImageBackend: "none"},
	}
	if got := m.videoArtworkPreference(a); got != "off" {
		t.Fatalf("device A video override = %q", got)
	}
	if got := m.imageBackendPreference(a); got != "none" {
		t.Fatalf("device A backend override = %q", got)
	}
	if got := m.videoArtworkPreference(b); got != "auto" || m.currentVideoArtwork() != "auto" {
		t.Fatalf("device override leaked globally: B=%q global=%q", got, m.currentVideoArtwork())
	}

	m.active = tabIndex(m, a)
	m.fullSettingsOpen = true
	m.fullSettingsTab, m.fullSettingsIdx = fullTabAppearance, 3
	if got := m.currentDeviceVideoArtwork(); got != "off" {
		t.Fatalf("Settings did not show active-device value: %q", got)
	}
	m.fullSettingsAdjust(1) // off -> global
	if got := m.currentDeviceVideoArtwork(); got != "global" {
		t.Fatalf("Settings reset did not restore inheritance: %q", got)
	}
	if got := m.videoArtworkPreference(a); got != "auto" {
		t.Fatalf("reset did not inherit global auto: %q", got)
	}
	m.fullSettingsAdjust(-1) // global -> off
	if got := m.videoArtworkPreference(a); got != "off" {
		t.Fatalf("Settings did not apply per-device opt-out: %q", got)
	}
	state, err := config.Load()
	if err != nil || state.DeviceAppearance[a.dev.PhysicalID()].VideoArtwork != "off" {
		t.Fatalf("per-device setting did not persist: %#v err=%v", state.DeviceAppearance, err)
	}
	m.fullSettingsAdjust(1) // off -> global
	if got := m.videoArtworkPreference(b); got != "auto" || a.mediaURL != "" || b.mediaURL != "" {
		t.Fatalf("preference edit affected another tab or started media: B=%q A=%q BURL=%q", got, a.mediaURL, b.mediaURL)
	}
	state, err = config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := state.DeviceAppearance[a.dev.PhysicalID()]; got.VideoArtwork != "" || got.ImageBackend != "none" {
		t.Fatalf("video inheritance did not remove only its override: %#v", got)
	}
	if restored := New(m.ctx, Options{State: &state}); restored.currentVideoArtwork() != "auto" {
		restored.Shutdown()
		t.Fatal("global default did not survive restored configuration")
	} else {
		restored.Shutdown()
	}
}

func TestDeviceAppearanceSettingsRequireStableIdentity(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().dev = device.Device{Name: "provisional label only"}
	m.fullSettingsOpen = true
	m.fullSettingsTab, m.fullSettingsIdx = fullTabAppearance, 3
	m.fullSettingsAdjust(1)
	if len(m.cfgDeviceAppearance) != 0 || m.currentDeviceVideoArtwork() != "global" {
		t.Fatalf("override persisted without stable identity: %#v", m.cfgDeviceAppearance)
	}
}

func TestDeviceAppearanceOverrideSurvivesCapabilityMerge(t *testing.T) {
	stream := device.FromCastDevice("Fixture TV", "192.0.2.43", "Model X", "cast-fixture", device.CastPort)
	remote := device.FromAndroidTVRemoteDevice("Fixture TV", "192.0.2.43", "Model X", "aa:bb:cc:dd:ee:ff", device.AndroidTVRemotePort)
	stream.HardwareID = remote.HardwareID
	streamDevice := device.Device{Kind: device.KindCast, Name: stream.DisplayName, Host: "192.0.2.43", Port: device.CastPort, ID: stream.ID, Source: "cast", PhysicalDevice: &stream}
	remoteDevice := device.Device{Kind: device.KindAndroidTVRemote, Name: remote.DisplayName, Host: "192.0.2.43", Port: device.AndroidTVRemotePort, ID: remote.ID, Source: "androidtv-remote-v2", PhysicalDevice: &remote}

	m, _ := newTestModel(t)
	tb := &tab{dev: remoteDevice, session: newFakeSession(), media: &fakeMedia{}, mediaURL: "http://fixture.invalid/active.mp4", mediaTitle: "Active fixture"}
	m.tabs = append(m.tabs, tb)
	stableID := tb.dev.PhysicalID()
	m.cfgDeviceAppearance = map[string]config.DeviceAppearance{stableID: {VideoArtwork: "off", ImageBackend: "none"}}
	beforeSession, beforeMedia, beforeURL, beforeTitle := tb.session, tb.media, tb.mediaURL, tb.mediaTitle

	merged := m.mergeDeviceIntoTabs(streamDevice)
	if merged.PhysicalID() != stableID || tb.dev.PhysicalID() != stableID {
		t.Fatalf("capability merge changed physical identity: merged=%q tab=%q original=%q", merged.PhysicalID(), tb.dev.PhysicalID(), stableID)
	}
	if got := m.videoArtworkPreference(tb); got != "off" {
		t.Fatalf("merged identity lost video artwork override: %q", got)
	}
	if got := m.imageBackendPreference(tb); got != "none" {
		t.Fatalf("merged identity lost image backend override: %q", got)
	}
	if tb.session != beforeSession || tb.media != beforeMedia || tb.mediaURL != beforeURL || tb.mediaTitle != beforeTitle {
		t.Fatal("capability merge replaced the active session or media")
	}
}

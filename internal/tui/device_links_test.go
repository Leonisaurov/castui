package tui

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/queue"
)

func presentationFixtureDevices() (device.Device, device.Device) {
	cast := device.FromCastDevice("Living Room", "192.0.2.40", "Fixture Cast", "cast-fixture-1", 8009)
	roku := device.FromRokuDevice("Living Room", "192.0.2.40", "Fixture Roku", "roku-fixture-1", 8060)
	return device.Device{Kind: device.KindCast, Name: "Living Room", Host: "192.0.2.40", Port: 8009, ID: "cast-fixture-1", PhysicalDevice: &cast},
		device.Device{Kind: device.KindRoku, Name: "Living Room", Host: "192.0.2.40", Port: 8060, ID: "roku-fixture-1", PhysicalDevice: &roku}
}

func findActionIndex(actions []deviceAction, kind deviceActionKind) int {
	for i, action := range actions {
		if action.Kind == kind {
			return i
		}
	}
	return -1
}

func TestDevicePresentationLinkExplicitFlowPersistsAndUnlinksOnlyPresentation(t *testing.T) {
	m, _ := newTestModel(t)
	fixtureCast, fixtureRoku := presentationFixtureDevices()
	m.devices = []device.Device{fixtureCast, fixtureRoku}
	m.picker = true
	m.cfgDevices = []config.RegisteredDevice{{ID: fixtureCast.PhysicalID(), DisplayName: "Cast fixture"}, {ID: fixtureRoku.PhysicalID(), DisplayName: "Roku fixture"}}
	m.cfgAdapterSettings = map[string]map[string]string{"roku-ecp": {"fixture": "preserved"}}
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 17 * time.Second, Duration: time.Minute}
	m.tab().mediaURL = "http://fixture.invalid/active.mp4"
	m.tab().q.Replace(queue.Item{ID: "active-item", Title: "Active fixture"})
	queueBefore := m.tab().q.Items()
	stateBefore, mediaBefore := m.tab().state, m.tab().mediaURL
	deviceBefore := m.tab().dev.PhysicalID()
	remoteBefore := m.remoteDeviceID
	m.openDeviceActions(fixtureCast, "picker")
	idx := findActionIndex(m.deviceActionList, DeviceActionPresentationLink)
	if idx < 0 || !m.deviceActionList[idx].Enabled {
		t.Fatalf("presentation link action unavailable: %+v", m.deviceActionList)
	}
	m.deviceActionIdx = idx
	_, _ = m.deviceActionKey("enter")
	if m.deviceActionView != 3 || len(m.deviceActionLinkTargets) != 1 || m.deviceActionLinkTargets[0].PhysicalID() != fixtureRoku.PhysicalID() {
		t.Fatalf("explicit target selection did not open: view=%d targets=%+v", m.deviceActionView, m.deviceActionLinkTargets)
	}
	_, _ = m.deviceActionKey("enter")
	if m.deviceActionView != 4 {
		t.Fatalf("explicit confirmation not shown: view=%d", m.deviceActionView)
	}
	_, _ = m.deviceActionKey("enter")
	if len(m.cfgDeviceLinks) != 1 || !strings.Contains(m.presentationLinkSummary(fixtureCast), "Living Room") {
		t.Fatalf("link was not persisted/displayed: links=%+v summary=%q", m.cfgDeviceLinks, m.presentationLinkSummary(fixtureCast))
	}
	if fixtureCast.PhysicalID() == fixtureRoku.PhysicalID() || m.remoteDeviceID != remoteBefore || m.tab().dev.PhysicalID() != deviceBefore ||
		m.tab().state != stateBefore || m.tab().mediaURL != mediaBefore || !reflect.DeepEqual(m.tab().q.Items(), queueBefore) {
		t.Fatal("presentation link changed protocol identity, active remote, playback, media, or queue")
	}
	loaded, err := config.Load()
	if err != nil || len(loaded.DeviceLinks) != 1 {
		t.Fatalf("link did not survive config reload: links=%+v err=%v", loaded.DeviceLinks, err)
	}
	// Rediscovery with the same verified stable identities and endpoints keeps
	// the presentation association without merging protocol records.
	m.devices = []device.Device{fixtureCast, fixtureRoku}
	if summary := m.presentationLinkSummary(fixtureRoku); !strings.Contains(summary, "Living Room") {
		t.Fatalf("rediscovered counterpart not presented: %q", summary)
	}
	link := actionByKind(t, m.devicePresentationActions(fixtureCast), DeviceActionPresentationUnlink)
	if !link.Enabled {
		t.Fatal("linked device must expose explicit unlink")
	}
	m.deviceActionDev = fixtureCast
	m.deviceActionList = append(deviceActionsFor(fixtureCast), m.devicePresentationActions(fixtureCast)...)
	m.deviceActionIdx = findActionIndex(m.deviceActionList, DeviceActionPresentationUnlink)
	_, _ = m.deviceActionKey("enter")
	if m.deviceActionView != 4 {
		t.Fatal("unlink did not require confirmation")
	}
	_, _ = m.deviceActionKey("enter")
	loaded, err = config.Load()
	if err != nil || len(loaded.DeviceLinks) != 0 {
		t.Fatalf("unlink not persisted: %+v err=%v", loaded.DeviceLinks, err)
	}
	if len(loaded.Devices) != 2 || loaded.Devices[0].ID != fixtureCast.PhysicalID() || loaded.Devices[1].ID != fixtureRoku.PhysicalID() ||
		loaded.AdapterSettings["roku-ecp"]["fixture"] != "preserved" {
		t.Fatalf("unlink altered registered identities/settings: %+v", loaded)
	}
}

func TestDevicePresentationConfirmationRejectsChangedEndpoint(t *testing.T) {
	m, _ := newTestModel(t)
	cast, roku := presentationFixtureDevices()
	m.devices = []device.Device{cast, roku}
	m.picker = true
	m.openDeviceActions(cast, "picker")
	m.deviceActionIdx = findActionIndex(m.deviceActionList, DeviceActionPresentationLink)
	if m.deviceActionIdx < 0 {
		t.Fatal("link action missing")
	}
	_, _ = m.deviceActionKey("enter")
	_, _ = m.deviceActionKey("enter")
	if m.deviceActionView != 4 {
		t.Fatalf("confirmation not reached: %d", m.deviceActionView)
	}
	changed := roku
	changed.Host = "192.0.2.41"
	physical := changed.Physical()
	for i := range physical.Capabilities {
		physical.Capabilities[i].Endpoint.Host = changed.Host
	}
	changed.PhysicalDevice = &physical
	m.devices[1] = changed
	_, _ = m.deviceActionKey("enter")
	if len(m.cfgDeviceLinks) != 0 {
		t.Fatalf("stale endpoint was linked: %+v", m.cfgDeviceLinks)
	}
}

func TestDevicePresentationRequiresPersistentVerifiedUnconflictedIdentity(t *testing.T) {
	cast, roku := presentationFixtureDevices()
	if _, err := presentationMemberForDevice(cast); err != nil {
		t.Fatalf("stable Cast fixture rejected: %v", err)
	}
	provisional := device.Device{Kind: device.KindCast, Name: "same", Host: "192.0.2.40", Port: 8009}
	if _, err := presentationMemberForDevice(provisional); err == nil {
		t.Fatal("endpoint-derived identity was accepted")
	}
	unverifiedPhysical := roku.Physical()
	for i := range unverifiedPhysical.Capabilities {
		unverifiedPhysical.Capabilities[i].Verified = false
	}
	unverified := roku
	unverified.PhysicalDevice = &unverifiedPhysical
	if _, err := presentationMemberForDevice(unverified); err == nil {
		t.Fatal("unverified endpoint was accepted")
	}
	conflictingPhysical := roku.Physical()
	conflictingPhysical.HardwareID = "shared-hardware-fixture"
	castPhysical := cast.Physical()
	castPhysical.HardwareID = "shared-hardware-fixture"
	a, _ := presentationMemberForDevice(device.Device{PhysicalDevice: &castPhysical})
	b, _ := presentationMemberForDevice(device.Device{PhysicalDevice: &conflictingPhysical})
	if !presentationIdentityConflict(device.Device{PhysicalDevice: &castPhysical}, device.Device{PhysicalDevice: &conflictingPhysical}, a, b) {
		t.Fatal("shared hardware identity conflict was not rejected")
	}
	m, _ := newTestModel(t)
	m.devices = []device.Device{{PhysicalDevice: &castPhysical}, {PhysicalDevice: &conflictingPhysical}}
	m.picker = true
	m.openDeviceActions(m.devices[0], "picker")
	if candidates := m.presentationLinkCandidates(m.deviceActionDev); len(candidates) != 0 {
		t.Fatalf("conflicting shared hardware identity was offered: %+v", candidates)
	}
	m.devices = []device.Device{cast, roku, roku}
	m.deviceActionDev = cast
	if candidates := m.presentationLinkCandidates(cast); len(candidates) != 0 {
		t.Fatalf("duplicate runtime stable ID was offered: %+v", candidates)
	}
}

func TestDevicePresentationConfigSurvivesLoadWithoutIdentityMerge(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	fixtureCast, fixtureRoku := presentationFixtureDevices()
	a, err := presentationMemberForDevice(fixtureCast)
	if err != nil {
		t.Fatal(err)
	}
	b, err := presentationMemberForDevice(fixtureRoku)
	if err != nil {
		t.Fatal(err)
	}
	state := config.State{Devices: []config.RegisteredDevice{{ID: fixtureCast.PhysicalID()}, {ID: fixtureRoku.PhysicalID()}}}
	if err := state.LinkPresentationDevices(a, b); err != nil {
		t.Fatal(err)
	}
	state = config.Migrate(state)
	if err := config.Save(state); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Devices) != 2 || loaded.Devices[0].ID == loaded.Devices[1].ID || len(loaded.DeviceLinks) != 1 {
		t.Fatalf("link changed identity registry: %+v", loaded)
	}
	if !loaded.DeviceLinks[0].Matches(a, b) {
		t.Fatalf("exact rediscovery did not match saved link: %+v", loaded.DeviceLinks[0])
	}
}

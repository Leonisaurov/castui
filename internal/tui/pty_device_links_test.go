package tui

import (
	"fmt"
	"os"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
)

// TestPTYDevicePresentationLinkFlow runs the production selector in a real
// controlling PTY when explicitly enabled by the caller. The fixture devices
// are synthetic; no discovery or network call is made.
func TestPTYDevicePresentationLinkFlow(t *testing.T) {
	if os.Getenv("CASTUI_PTY_DEVICE_LINK") != "1" {
		t.Skip("requires an explicitly allocated controlling PTY")
	}
	m, _ := newTestModel(t)
	cast, roku := presentationFixtureDevices()
	m.devices = []device.Device{cast, roku}
	m.lastScanResults = []device.Device{cast, roku}
	m.cfgDevices = []config.RegisteredDevice{{ID: cast.PhysicalID(), DisplayName: "Living Room Cast"}, {ID: roku.PhysicalID(), DisplayName: "Living Room Roku"}}
	m.picker = true
	m.openDeviceActions(cast, "picker")
	m.deviceActionIdx = findActionIndex(m.deviceActionList, DeviceActionPresentationLink)
	if m.deviceActionIdx < 0 || !m.deviceActionList[m.deviceActionIdx].Enabled {
		t.Fatal("verified fixture link action unavailable")
	}
	p := tea.NewProgram(m)
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	if expected := os.Getenv("CASTUI_PTY_EXPECT_SIZE"); expected != "" && expected != fmt.Sprintf("%dx%d", m.width, m.height) {
		t.Fatalf("PTY reported %dx%d, expected %s", m.width, m.height, expected)
	}
	if !m.quitting || m.deviceActionOpen {
		t.Fatal("PTY did not complete the link flow and return to the picker")
	}
	state, err := config.Load()
	if err != nil || len(state.DeviceLinks) != 1 {
		t.Fatalf("visible PTY flow did not persist one link: links=%+v err=%v", state.DeviceLinks, err)
	}
	if len(state.Devices) != 2 || state.Devices[0].ID == state.Devices[1].ID || cast.PhysicalID() == roku.PhysicalID() {
		t.Fatalf("presentation flow merged protocol identities: devices=%+v", state.Devices)
	}
	t.Logf("production selector PTY %dx%d; Enter target and confirmation, Esc return, q exit; one presentation pair persisted; protocol identities distinct", m.width, m.height)
}

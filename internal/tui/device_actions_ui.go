package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonisauro/castui/internal/device"
)

// Device-selection action step wiring.
//
// Selecting a device in the picker or the add-tab selector no longer starts
// streaming. It opens an explicit action list derived from the device's real
// capabilities (device_actions.go). Streaming and remote control stay
// independent: each is a separate, explicit choice.

// openDeviceActions opens the explicit action step for one selected device.
// from is "picker" (initial picker) or "device" (add-tab selector).
func (m *Model) openDeviceActions(dev device.Device, from string) {
	m.deviceActionOpen = true
	m.deviceActionFrom = from
	m.deviceActionDev = dev
	m.deviceActionList = deviceActionsFor(dev)
	m.deviceActionIdx = deviceActionDefaultIndex(m.deviceActionList)
	m.deviceActionView = 0
	m.errLine = ""
	if from == "device" {
		m.deviceErr = ""
	}
}

// closeDeviceActions returns to the device list that opened the step.
func (m *Model) closeDeviceActions() {
	m.deviceActionOpen = false
	m.deviceActionFrom = ""
	m.deviceActionDev = device.Device{}
	m.deviceActionList = nil
	m.deviceActionIdx = 0
	m.deviceActionView = 0
}

// deviceActionSetErr surfaces an error in the surface that owns the step.
func (m *Model) deviceActionSetErr(msg string) {
	if m.deviceActionFrom == "device" {
		m.deviceErr = msg
		return
	}
	m.errLine = msg
}

// deviceActionText renders the current action page (choose, info or
// capabilities) at the given panel text width.
func (m *Model) deviceActionText(inner int) string {
	if !m.deviceActionOpen {
		return ""
	}
	switch m.deviceActionView {
	case 1:
		return renderDeviceInfo(m.deviceActionDev, inner+4, m.isASCII())
	case 2:
		return renderDeviceCapabilities(m.deviceActionDev, inner+4, m.isASCII())
	default:
		return renderDeviceActions(deviceDisplayName(m.deviceActionDev), m.deviceActionList, m.deviceActionIdx, inner+4, m.isASCII())
	}
}

// deviceActionHint is the footer hint for the action step.
func (m *Model) deviceActionHint(inner int) string {
	var hint string
	switch {
	case m.deviceActionView != 0:
		if m.isASCII() {
			hint = "esc/enter volver"
		} else {
			hint = "esc/enter volver"
		}
	case m.deviceActionFrom == "device":
		if m.isASCII() {
			hint = "up/down elegir - enter ejecutar - esc volver"
		} else {
			hint = "↑/↓ elegir · enter ejecutar · esc volver"
		}
	default:
		if m.isASCII() {
			hint = "up/down elegir - enter ejecutar - esc volver al selector"
		} else {
			hint = "↑/↓ elegir · enter ejecutar · esc volver al selector"
		}
	}
	return hint
}

// deviceActionKey handles the action step. Esc returns to the device list
// (or from an info page back to the action list); it never closes the whole
// modal by accident.
func (m *Model) deviceActionKey(key string) (tea.Model, tea.Cmd) {
	if m.deviceActionView != 0 {
		switch key {
		case "esc", "enter", "backspace", "h", "left":
			m.deviceActionView = 0
			return m, nil
		}
		return m, nil
	}
	switch key {
	case "esc":
		m.closeDeviceActions()
	case "up", "k":
		m.deviceActionIdx = deviceActionMove(m.deviceActionList, m.deviceActionIdx, -1)
	case "down", "j":
		m.deviceActionIdx = deviceActionMove(m.deviceActionList, m.deviceActionIdx, +1)
	case "enter", " ":
		if len(m.deviceActionList) == 0 {
			return m, nil
		}
		a := m.deviceActionList[m.deviceActionIdx]
		if !a.Enabled {
			m.deviceActionSetErr("no disponible: " + a.Reason)
			return m, nil
		}
		switch a.Kind {
		case DeviceActionInfo:
			m.deviceActionView = 1
		case DeviceActionCapabilities:
			m.deviceActionView = 2
		case DeviceActionRemote:
			return m.deviceActionOpenRemote()
		case DeviceActionStream:
			return m.deviceActionStream()
		}
	}
	return m, nil
}

// deviceActionOpenRemote opens the autonomous remote session without
// creating or connecting a streaming tab.
func (m *Model) deviceActionOpenRemote() (tea.Model, tea.Cmd) {
	dev := m.deviceActionDev
	id := dev.Physical().ID
	if m.devicesSvc != nil {
		phys, err := m.devicesSvc.Register(dev.Physical())
		if err != nil {
			m.deviceActionSetErr("registro: " + err.Error())
			return m, nil
		}
		id = phys.ID
	}
	m.closeDeviceActions()
	m.picker = false
	m.deviceOpen = false
	m.errLine = ""
	m.deviceErr = ""
	return m.openRemoteForDevice(id)
}

// deviceActionStream is the explicit streaming choice. It reproduces the
// historical picker (always a new tab) and selector (focus an already open
// tab instead of duplicating it) behaviour.
func (m *Model) deviceActionStream() (tea.Model, tea.Cmd) {
	dev := m.deviceActionDev
	from := m.deviceActionFrom
	m.closeDeviceActions()
	if from == "device" {
		if tb := m.tabForDevice(dev); tb != nil {
			for i, t := range m.tabs {
				if t == tb {
					m.active = i
					break
				}
			}
			m.deviceOpen = false
			return m, nil
		}
		tb := m.newTab(dev)
		m.active = len(m.tabs) - 1
		m.deviceOpen = false
		m.picker = false
		m.debugf("TAB open from selector dev=%s", dev.String())
		return m, m.connectCmd(tb)
	}
	tb := m.newTab(dev)
	m.active = len(m.tabs) - 1
	m.picker = false
	m.errLine = ""
	if m.opts.FilePath != "" {
		tb.q.Add(m.localItem(m.opts.FilePath))
		tb.autoplay = true
	}
	return m, m.connectCmd(tb)
}

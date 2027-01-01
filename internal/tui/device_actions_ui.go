package tui

import (
	tea "charm.land/bubbletea/v2"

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
	dev = m.mergeDeviceIntoTabs(dev)
	m.deviceActionOpen = true
	m.deviceActionFrom = from
	m.deviceActionDev = dev
	m.deviceActionList = append(deviceActionsFor(dev), m.devicePresentationActions(dev)...)
	m.deviceActionIdx = deviceActionDefaultIndex(m.deviceActionList)
	m.deviceActionView = 0
	m.clearDeviceLinkFlow()
	m.errLine = ""
	if from == "device" {
		m.deviceErr = ""
	}
}

func (m *Model) openDeviceRemoteAction(dev device.Device, from string) (tea.Model, tea.Cmd) {
	for i, action := range deviceActionsFor(dev) {
		if action.Kind == DeviceActionRemote {
			m.openDeviceActions(dev, from)
			m.deviceActionIdx = i
			return m, nil
		}
	}
	return m, nil
}

// closeDeviceActions returns to the device list that opened the step.
func (m *Model) closeDeviceActions() {
	m.deviceActionOpen = false
	m.deviceActionFrom = ""
	m.deviceActionDev = device.Device{}
	m.deviceActionList = nil
	m.deviceActionIdx = 0
	m.deviceActionView = 0
	m.clearDeviceLinkFlow()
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
		body := renderDeviceInfo(m.deviceActionDev, inner+4, m.isASCII())
		if link := m.presentationLinkSummary(m.deviceActionDev); link != "" {
			body += "\n" + mutedStyle.Render(truncateWidthMode(link, inner, !m.isASCII()))
		}
		return body
	case 2:
		return renderDeviceCapabilities(m.deviceActionDev, inner+4, m.isASCII())
	case 3:
		return renderDevicePresentationTargets(m.deviceActionLinkTargets, m.deviceActionLinkIdx, inner+4, m.isASCII())
	case 4:
		return renderDevicePresentationConfirmation(deviceDisplayName(m.deviceActionDev), m.deviceActionLinkTargets,
			m.deviceActionLinkIdx, m.deviceActionPendingUnlink, inner+4, m.isASCII())
	default:
		return renderDeviceActions(deviceDisplayName(m.deviceActionDev), m.deviceActionList, m.deviceActionIdx, inner+4, m.isASCII())
	}
}

// deviceActionHint is the footer hint for the action step.
func (m *Model) deviceActionHint(inner int) string {
	var hint string
	switch {
	case m.deviceActionView == 3:
		if m.isASCII() {
			hint = "up/down elegir · enter continuar · esc cancelar"
		} else {
			hint = "↑/↓ elegir · enter continuar · esc cancelar"
		}
	case m.deviceActionView == 4:
		hint = "enter confirmar · esc cancelar"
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
	if m.deviceActionView == 3 {
		switch key {
		case "esc", "backspace":
			m.deviceActionView = 0
			m.clearDeviceLinkFlow()
		case "up", "k":
			m.deviceActionLinkIdx = deviceActionMoveForCount(len(m.deviceActionLinkTargets), m.deviceActionLinkIdx, -1)
		case "down", "j":
			m.deviceActionLinkIdx = deviceActionMoveForCount(len(m.deviceActionLinkTargets), m.deviceActionLinkIdx, +1)
		case "enter", " ", "space":
			m.selectDevicePresentationLinkTarget()
		}
		return m, nil
	}
	if m.deviceActionView == 4 {
		switch key {
		case "esc", "backspace":
			m.deviceActionView = 0
			m.clearDeviceLinkFlow()
		case "enter", "y":
			m.confirmDevicePresentationChange()
		}
		return m, nil
	}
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
	case "enter", " ", "space":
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
		case DeviceActionPresentationLink:
			m.beginDevicePresentationLink()
		case DeviceActionPresentationUnlink:
			m.clearDeviceLinkFlow()
			m.deviceActionPendingUnlink = true
			m.deviceActionUnlinkID = m.deviceActionDev.Physical().ID
			m.deviceActionView = 4
		case DeviceActionRemote:
			return m.deviceActionOpenRemote()
		case DeviceActionStream:
			return m.deviceActionStream()
		}
	}
	return m, nil
}

// deviceActionOpenRemote opens the device workspace in Remote Control without
// connecting a Cast session. Remote and playback lifecycles stay independent.
func (m *Model) deviceActionOpenRemote() (tea.Model, tea.Cmd) {
	dev := m.deviceActionDev
	if m.devicesSvc != nil {
		phys, err := m.devicesSvc.Register(dev.Physical())
		if err != nil {
			m.deviceActionSetErr("registro: " + err.Error())
			return m, nil
		}
		originalID := dev.Physical().ID
		registered := *phys
		dev.PhysicalDevice = &registered
		for _, existing := range m.tabs {
			if existing.dev.Physical().ID == originalID {
				existing.dev.PhysicalDevice = &registered
			}
		}
	}
	m.closeDeviceActions()
	m.picker = false
	m.deviceOpen = false
	m.errLine = ""
	m.deviceErr = ""
	tb := m.tabForDevice(dev)
	var cmd tea.Cmd
	if tb == nil {
		tb = m.newTab(dev)
		tb.connecting = false
		m.activateTab(len(m.tabs) - 1)
		m.initializeNewTabContent(tb)
		m.saveWorkspace(tb)
	} else {
		for i, existing := range m.tabs {
			if existing == tb {
				cmd = m.activateTab(i)
				break
			}
		}
	}
	if tb.workspace.mode != workspaceRemote {
		cmd = m.switchWorkspaceMode(workspaceRemote)
	}
	return m, cmd
}

// deviceActionStream is the explicit streaming choice. It focuses an existing
// physical-device workspace when present, otherwise creating one before Cast
// connection.
func (m *Model) deviceActionStream() (tea.Model, tea.Cmd) {
	dev := m.deviceActionDev
	from := m.deviceActionFrom
	m.closeDeviceActions()
	if from == "device" {
		if tb := m.tabForDevice(dev); tb != nil {
			for i, t := range m.tabs {
				if t == tb {
					if i == m.active {
						cmd := m.switchWorkspaceMode(workspaceCast)
						m.deviceOpen = false
						if tb.session == nil && !tb.connecting {
							tb.connecting = true
							return m, m.connectCmd(tb)
						}
						return m, cmd
					}
					tb.workspace.mode = workspaceCast
					cmd := m.activateTab(i)
					m.deviceOpen = false
					if tb.session == nil && !tb.connecting {
						tb.connecting = true
						return m, m.connectCmd(tb)
					}
					return m, cmd
				}
			}
		}
		tb := m.newTab(dev)
		m.activateTab(len(m.tabs) - 1)
		m.initializeNewTabContent(tb)
		m.deviceOpen = false
		m.picker = false
		m.debugf("TAB open from selector dev=%s", dev.String())
		return m, m.connectCmd(tb)
	}
	if tb := m.tabForDevice(dev); tb != nil {
		for i, existing := range m.tabs {
			if existing == tb {
				var cmd tea.Cmd
				if i == m.active {
					cmd = m.switchWorkspaceMode(workspaceCast)
				} else {
					tb.workspace.mode = workspaceCast
					cmd = m.activateTab(i)
				}
				m.picker = false
				if tb.session == nil && !tb.connecting {
					tb.connecting = true
					return m, m.connectCmd(tb)
				}
				return m, cmd
			}
		}
	}
	tb := m.newTab(dev)
	m.activateTab(len(m.tabs) - 1)
	m.initializeNewTabContent(tb)
	m.picker = false
	m.errLine = ""
	return m, m.connectCmd(tb)
}

func (m *Model) initializeNewTabContent(tb *tab) {
	if tb == nil {
		return
	}
	if m.opts.FilePath != "" {
		tb.q.Add(m.localItem(m.opts.FilePath))
		tb.autoplay = true
		return
	}
	m.openBrowser(tb)
}

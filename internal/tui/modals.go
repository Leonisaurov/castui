package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonisauro/castui/internal/device"
)

// helpKey handles the help overlay: ? or Esc closes, q quits.
func (m *Model) helpKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "?", "esc":
		m.showHelp = false
	case "q":
		return m.quit()
	}
	return m, nil
}

func (m *Model) openURLInput(tb *tab) {
	if tb == nil || tb.session == nil {
		m.setNotice("pestaña sin conexión", noticeWarn)
		return
	}
	m.urlOpen = true
	m.urlInput = ""
	m.urlErr = ""
	m.urlBusy = false
}

// urlKey is a small text field: runes append, backspace deletes, Enter
// resolves, Esc cancels.
func (m *Model) urlKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	switch key {
	case "esc":
		m.urlOpen = false
		m.urlInput = ""
		m.urlErr = ""
		m.urlBusy = false
	case "enter":
		if m.urlBusy {
			return m, nil
		}
		raw := strings.TrimSpace(m.urlInput)
		if raw == "" {
			m.urlErr = "escribe una URL"
			return m, nil
		}
		tb := m.tab()
		if tb == nil {
			m.urlErr = "pestaña cerrada"
			return m, nil
		}
		m.urlBusy = true
		m.urlErr = ""
		return m, m.resolveCmd(tb, raw)
	case "backspace":
		if r := []rune(m.urlInput); len(r) > 0 {
			m.urlInput = string(r[:len(r)-1])
		}
	case "ctrl+u":
		m.urlInput = ""
	case " ":
		m.urlInput += " "
	default:
		if k.Type == tea.KeyRunes {
			m.urlInput += string(k.Runes)
		}
	}
	return m, nil
}

func (m *Model) resolveCmd(tb *tab, raw string) tea.Cmd {
	fn := m.opts.Resolve
	id := tb.id
	return func() tea.Msg {
		ctx, cancel := m.timeoutCtx(tb, 30*time.Second)
		defer cancel()
		item, err := fn(ctx, raw)
		return resolveResultMsg{tabID: id, raw: raw, item: item, err: err}
	}
}

// openDeviceSelector opens the modal and re-scans both protocols immediately.
func (m *Model) openDeviceSelector() (tea.Model, tea.Cmd) {
	m.deviceOpen = true
	m.deviceErr = ""
	m.deviceList = append([]device.Device(nil), m.devices...)
	m.deviceIdx = m.preselectDevice(m.deviceList)
	if !m.canScan() {
		m.deviceScanning = false
		return m, nil
	}
	m.deviceScanning = true
	return m, m.scanCmd("device")
}

func (m *Model) openDeviceIPInput(source string) {
	m.deviceInputOpen = true
	m.deviceInputValue = ""
	m.deviceInputBusy = false
	m.deviceInputSource = source
	if source == "device" {
		m.deviceErr = ""
	} else {
		m.errLine = ""
	}
}

func (m *Model) resolveDeviceCmd(raw string) tea.Cmd {
	m.deviceInputGen++
	gen, source, resolveDevice := m.deviceInputGen, m.deviceInputSource, m.opts.ResolveDevice
	ctx, cancel := context.WithTimeout(m.ctx, 18*time.Second)
	m.deviceInputCancel = cancel
	return func() tea.Msg {
		defer cancel()
		dev, err := resolveDevice(ctx, raw)
		return deviceResolvedMsg{gen: gen, source: source, raw: raw, device: dev, err: err}
	}
}

func (m *Model) deviceInputKey(key string) (tea.Model, tea.Cmd) {
	if m.deviceInputBusy && key != "esc" {
		return m, nil
	}
	switch key {
	case "esc":
		m.deviceInputGen++
		if m.deviceInputCancel != nil {
			m.deviceInputCancel()
			m.deviceInputCancel = nil
		}
		m.deviceInputOpen = false
		m.deviceInputBusy = false
		m.deviceInputValue = ""
	case "enter":
		if m.deviceInputBusy {
			return m, nil
		}
		raw := strings.TrimSpace(m.deviceInputValue)
		if raw == "" {
			m.deviceInputValue = ""
			if m.deviceInputSource == "device" {
				m.deviceErr = "escribe una IP o nombre de dispositivo"
			} else {
				m.errLine = "escribe una IP o nombre de dispositivo"
			}
			return m, nil
		}
		m.deviceInputBusy = true
		return m, m.resolveDeviceCmd(raw)
	case "backspace":
		if runes := []rune(m.deviceInputValue); len(runes) > 0 {
			m.deviceInputValue = string(runes[:len(runes)-1])
		}
	case "ctrl+u":
		m.deviceInputValue = ""
	default:
		if len(key) == 1 && (key[0] >= 'a' && key[0] <= 'z' || key[0] >= 'A' && key[0] <= 'Z' || key[0] >= '0' && key[0] <= '9' || strings.ContainsRune(".-:%", rune(key[0]))) {
			m.deviceInputValue += key
		}
	}
	return m, nil
}

func appendDeviceUnique(devices []device.Device, candidate device.Device) []device.Device {
	if indexOfDevice(devices, candidate) >= 0 {
		return devices
	}
	return append(devices, candidate)
}

func indexOfDevice(devices []device.Device, candidate device.Device) int {
	identity := candidate.Physical()
	for i, existing := range devices {
		physical := existing.Physical()
		if physical.ID == identity.ID || identity.HardwareID != "" && physical.HardwareID == identity.HardwareID {
			return i
		}
	}
	return -1
}

// preselectIndex is the single device-preselection rule shared by the
// picker and the device selector: an explicit active-tab device wins,
// then the pinned stable ID, then (legacy states only, when no pinned
// ID exists) the display name. A pinned ID that no longer resolves
// preselects *nothing* (index 0 default, no name guessing): a renamed
// or IP-orphaned device must not silently preselect a different TV.
// Returns the index, or -1 when the list is empty.
func (m *Model) preselectIndex(devices []device.Device, activeID string) int {
	if len(devices) == 0 {
		return -1
	}
	if activeID != "" {
		for i, d := range devices {
			if d.Physical().ID == activeID {
				return i
			}
		}
	}
	if m.lastDeviceID != "" {
		for i, d := range devices {
			if d.Physical().ID == m.lastDeviceID {
				return i
			}
		}
		return 0 // pinned but absent: no name fallback (see above)
	}
	if m.lastDevice != "" {
		for i, d := range devices {
			if strings.EqualFold(d.Name, m.lastDevice) {
				return i
			}
		}
	}
	return 0
}

func (m *Model) preselectDevice(devices []device.Device) int {
	activeID := ""
	if tb := m.tab(); tb != nil {
		activeID = tb.dev.Physical().ID
	}
	if i := m.preselectIndex(devices, activeID); i >= 0 {
		return i
	}
	return 0
}

// deviceKey adds or focuses tabs. It never closes the current session or media
// server: choosing another TV opens a new tab (or jumps to the existing one).
func (m *Model) deviceKey(key string) (tea.Model, tea.Cmd) {
	if m.deviceInputOpen {
		return m.deviceInputKey(key)
	}
	if m.deviceActionOpen {
		return m.deviceActionKey(key)
	}
	switch key {
	case "esc", "?":
		m.deviceOpen = false
	case "r":
		if m.canScan() && !m.deviceScanning {
			m.deviceScanning = true
			m.deviceErr = ""
			return m, m.scanCmd("device")
		}
	case "m":
		// Keep the remote shortcut within the explicit action flow so it
		// creates or focuses the matching device workspace.
		if len(m.deviceList) == 0 {
			return m, nil
		}
		return m.openDeviceRemoteAction(m.deviceList[m.deviceIdx], "device")
	case "i":
		m.openDeviceIPInput("device")
	case "up", "k":
		if m.deviceIdx > 0 {
			m.deviceIdx--
		}
	case "down", "j":
		if m.deviceIdx < len(m.deviceList)-1 {
			m.deviceIdx++
		}
	case "enter":
		if len(m.deviceList) == 0 {
			return m, nil
		}
		// Selecting a device opens the explicit action step; opening a
		// streaming tab only happens when the user chooses Reproducir there.
		m.openDeviceActions(m.deviceList[m.deviceIdx], "device")
		return m, nil
	}
	return m, nil
}

// preselectPicker points the picker at the persisted device when present,
// without connecting. Stable physical identity wins; the legacy display
// name is only a fallback for states persisted before LastDeviceID
// (preselectIndex is the single rule; the selector adds the active tab).
func (m *Model) preselectPicker() {
	if i := m.preselectIndex(m.devices, ""); i >= 0 {
		m.pickerIdx = i
	}
}

// The physical remote (openRemote, remoteKey, dispatch) lives in remote.go
// and remote_view.go; it is available for both providers now, with
// provider-specific capability handling.

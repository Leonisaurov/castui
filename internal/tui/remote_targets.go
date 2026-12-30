package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/devicesvc"
)

type remoteTargetOption struct {
	device     *device.PhysicalDevice
	transports []devicesvc.RemoteTransport
	openable   bool
	openReason string
}

func (m *Model) openRemoteTarget(deviceID string) (tea.Model, tea.Cmd) {
	inline := m.showRemoteInline && !m.remoteOpen
	model, cmd := m.openRemoteForDevice(deviceID)
	if inline {
		m.remoteOpen = false
		m.focusArea = focusRemote
	}
	return model, cmd
}

func (m *Model) remoteTargetsStart() {
	m.remoteTargetOpen = true
	m.remoteTargetList = nil
	m.remoteTargetIdx = 0
	m.remoteTargetErr = ""
	if m.devicesSvc == nil {
		m.remoteTargetErr = "servicio remoto no disponible"
		return
	}
	workspaceID := ""
	if tb := m.tab(); tb != nil && !m.picker {
		workspaceID = tb.dev.Physical().ID
	}

	for _, physical := range m.devicesSvc.List() {
		if workspaceID != "" && physical.ID != workspaceID {
			continue
		}
		transports, err := m.devicesSvc.RemoteTransports(physical.ID)
		if err != nil || len(transports) == 0 {
			continue
		}
		option := remoteTargetOption{device: physical, transports: transports}
		for _, transport := range transports {
			if transport.Openable {
				option.openable = true
			} else if option.openReason == "" {
				option.openReason = transport.OpenReason
			}
		}
		m.remoteTargetList = append(m.remoteTargetList, option)
	}

	if len(m.remoteTargetList) == 0 {
		return
	}
	for i, option := range m.remoteTargetList {
		if option.device.ID == m.remoteDeviceID {
			m.remoteTargetIdx = i
			return
		}
	}
}

func (m *Model) remoteTargetKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc", "d":
		m.remoteTargetOpen = false
		m.remoteTargetList = nil
		m.remoteTargetErr = ""
		return m, nil
	case "up", "k":
		if m.remoteTargetIdx > 0 {
			m.remoteTargetIdx--
		}
		return m, nil
	case "down", "j":
		if m.remoteTargetIdx < len(m.remoteTargetList)-1 {
			m.remoteTargetIdx++
		}
		return m, nil
	case "r":
		if m.deviceScanning {
			return m, nil
		}
		if !m.canScan() {
			m.remoteTargetErr = "escaneo no disponible"
			return m, nil
		}
		m.remoteTargetErr = ""
		m.deviceErr = ""
		m.deviceScanning = true
		return m, m.scanCmd("device")
	case "enter":
		if m.remoteTargetIdx < 0 || m.remoteTargetIdx >= len(m.remoteTargetList) {
			return m, nil
		}
		option := m.remoteTargetList[m.remoteTargetIdx]
		if !option.openable {
			m.remoteTargetErr = option.openReason
			if m.remoteTargetErr == "" {
				m.remoteTargetErr = "ningún transporte remoto puede abrirse"
			}
			return m, nil
		}
		m.remoteTargetOpen = false
		m.remoteTargetList = nil
		m.remoteTargetErr = ""
		return m.openRemoteTarget(option.device.ID)
	}
	return m, nil
}

func (m *Model) remoteTargetView() string {
	if !m.remoteTargetOpen {
		return ""
	}
	width := m.width
	if width < 1 {
		width = 80
	}
	sep := " · "
	if m.isASCII() {
		sep = " - "
	}
	var b strings.Builder
	heading := "destinos remotos"
	remaining := max(0, width-lipgloss.Width(heading)-lipgloss.Width(sep))
	b.WriteString("\n" + infoStyle.Render(m.truncate(heading, width)))
	if remaining > 0 {
		b.WriteString(mutedStyle.Render(sep + m.truncate("selector independiente; navegar no envía comandos", remaining)))
	}
	if m.remoteTargetErr != "" {
		b.WriteString("\n" + errorStyle.Render(m.truncate("! "+m.remoteTargetErr, width)))
	}
	if m.deviceScanning {
		b.WriteString("\n" + infoStyle.Render(m.truncate("buscando destinos remotos…", width)))
	}
	if len(m.remoteTargetList) == 0 {
		if m.remoteTargetErr == "" && !m.deviceScanning {
			b.WriteString("\n" + mutedStyle.Render(m.truncate("sin destinos remotos disponibles; esc vuelve", width)))
		}
		hint := "r actualizar · esc volver"
		if m.isASCII() {
			hint = "r actualizar - esc volver"
		}
		b.WriteString("\n" + mutedStyle.Render(m.truncate(hint, width)))
		return b.String()
	}

	visibleRows := max(1, m.height-12)
	start := max(0, m.remoteTargetIdx-visibleRows+1)
	end := min(len(m.remoteTargetList), start+visibleRows)
	if start > 0 {
		b.WriteString("\n" + mutedStyle.Render(m.truncate("… destinos anteriores", width)))
	}
	for i := start; i < end; i++ {
		option := m.remoteTargetList[i]
		name := option.device.PreferredName()
		if name == "" {
			name = option.device.ID
		}
		protocols := make([]string, 0, len(option.transports))
		for _, transport := range option.transports {
			state := "provisional; verifica al abrir"
			switch {
			case !transport.Openable:
				state = transport.OpenReason
				if state == "" {
					state = "no disponible"
				}
			case transport.Connected:
				state = "conectado"
			case transport.Verified:
				state = "verificado"
			}
			protocols = append(protocols, fmt.Sprintf("%s (%s)", providerLabel(transport.Protocol), state))
		}
		status := "disponible"
		if !option.openable {
			status = option.openReason
			if status == "" {
				status = "transporte no disponible"
			}
		} else if option.device.ID == m.remoteDeviceID {
			status = "objetivo actual"
		}
		marker := "  "
		if i == m.remoteTargetIdx {
			marker = "> "
		}
		line := fmt.Sprintf("%s%s%s%s%s", marker, name, sep, strings.Join(protocols, ", "), sep+status)
		if i == m.remoteTargetIdx {
			line = marker + btnFocus.Render(m.truncate(strings.TrimPrefix(line, marker), max(0, width-2)))
		} else {
			line = m.truncate(line, width)
		}
		b.WriteString("\n" + line)
	}
	if end < len(m.remoteTargetList) {
		b.WriteString("\n" + mutedStyle.Render(m.truncate("… más destinos abajo", width)))
	}
	hint := "↑↓ elegir · enter abre · r actualizar · esc volver"
	if m.isASCII() {
		hint = "arriba/abajo elegir - enter abre - r actualizar - esc volver"
	}
	b.WriteString("\n" + mutedStyle.Render(m.truncate(hint, width)))
	return b.String()
}

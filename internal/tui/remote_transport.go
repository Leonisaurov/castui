package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonisauro/castui/internal/devicesvc"
	"github.com/leonisauro/castui/internal/remote"
)

// Transport selection / capability inspection panel.
//
// A logical device may expose several independent remote transports (for
// example Android TV Remote Protocol v2 and ADB). This panel lists each
// transport with its own verification and session state, exposes the
// capabilities that transport advertised, and states which common
// capabilities are unavailable. Choosing a transport opens only that
// transport's session; streaming sessions are never involved.

func (m *Model) remoteTransportsStart() {
	if m.devicesSvc == nil || m.remoteDeviceID == "" {
		m.setNotice("transportes: no disponible — sin dispositivo remoto seleccionado", noticeWarn)
		return
	}
	list, err := m.devicesSvc.RemoteTransports(m.remoteDeviceID)
	m.remoteTransportOpen = true
	m.remoteTransportList = list
	m.remoteTransportIdx = 0
	m.remoteTransportErr = ""
	if err != nil {
		m.remoteTransportErr = err.Error()
		return
	}
	for i, t := range list {
		if m.remoteTransportProto != "" && t.Protocol == m.remoteTransportProto {
			m.remoteTransportIdx = i
			return
		}
	}
	for i, t := range list {
		if t.Selected {
			m.remoteTransportIdx = i
			return
		}
	}
}

func (m *Model) remoteTransportKey(k tea.KeyMsg, key string) (tea.Model, tea.Cmd) {
	_ = k
	switch key {
	case "esc", "v":
		m.remoteTransportOpen = false
		return m, nil
	case "up", "k":
		if m.remoteTransportIdx > 0 {
			m.remoteTransportIdx--
		}
		return m, nil
	case "down", "j":
		if m.remoteTransportIdx < len(m.remoteTransportList)-1 {
			m.remoteTransportIdx++
		}
		return m, nil
	case "r":
		m.remoteTransportsStart()
		return m, nil
	case "enter":
		if m.remoteTransportIdx < 0 || m.remoteTransportIdx >= len(m.remoteTransportList) {
			return m, nil
		}
		rt := m.remoteTransportList[m.remoteTransportIdx]
		m.remoteTransportOpen = false
		return m.openRemoteForDeviceProto(m.remoteDeviceID, rt.Protocol)
	}
	return m, nil
}

func (m *Model) remoteTransportView() string {
	if !m.remoteTransportOpen {
		return ""
	}
	sep := " · "
	if m.isASCII() {
		sep = " - "
	}
	var b strings.Builder
	b.WriteString("\n" + infoStyle.Render("transportes") + mutedStyle.Render(sep+"cada uno con su sesión y verificación"))
	if m.remoteTransportErr != "" {
		b.WriteString(errorStyle.Render(" ! " + m.remoteTransportErr))
	}
	b.WriteString("\n")
	if len(m.remoteTransportList) == 0 {
		b.WriteString(mutedStyle.Render("sin transportes remotos registrados para este dispositivo"))
	} else {
		for i, t := range m.remoteTransportList {
			marker := "  "
			if i == m.remoteTransportIdx {
				marker = "> "
			}
			verify := "provisional (sin verificar)"
			if t.Verified {
				verify = "verificado"
			}
			state := "sin sesión"
			if t.Connected {
				state = "conectada"
			} else if t.State != "" {
				state = string(t.State)
			}
			sel := ""
			if t.Selected {
				sel = sep + "seleccionado"
			}
			line := fmt.Sprintf("%s%s  %s:%d  [%s]  %s%s",
				marker, providerLabel(t.Protocol), t.Endpoint.Host, t.Endpoint.Port, verify, state, sel)
			if i == m.remoteTransportIdx {
				line = btnFocus.Render(strings.TrimPrefix(line, marker))
				line = marker + line
			}
			b.WriteString(line + "\n")
			b.WriteString("   " + mutedStyle.Render(capsSummary(t.Caps)) + "\n")
		}
	}
	hint := "↑↓ elegir · enter abrir esa sesión · r recargar · v cerrar"
	if m.isASCII() {
		hint = "arriba/abajo elegir - enter abrir esa sesion - r recargar - v cerrar"
	}
	b.WriteString(mutedStyle.Render(hint))
	return b.String()
}

// capsSummary renders a compact, explicit per-transport capability report:
// advertised commands, then common capability groups that were NOT
// advertised (named as unavailable rather than silently hidden).
func capsSummary(c remote.Caps) string {
	cmds := make([]string, 0, len(c.Commands))
	for _, cmd := range c.Commands {
		cmds = append(cmds, string(cmd))
	}
	have := "capacidades: ninguna anunciada"
	if len(cmds) > 0 {
		have = "capacidades: " + strings.Join(cmds, ", ")
	}
	type group struct {
		name string
		cmd  remote.Command
	}
	groups := []group{
		{"navegación", remote.CmdUp},
		{"home/back/info", remote.CmdHome},
		{"volumen", remote.CmdVolUp},
		{"reproducción", remote.CmdPlay},
		{"encendido", remote.CmdPower},
		{"texto", remote.CmdText},
		{"apps", remote.CmdLaunchApp},
		{"dígitos", remote.CmdDigit},
	}
	var missing []string
	for _, g := range groups {
		if !c.Supported(g.cmd) {
			missing = append(missing, g.name)
		}
	}
	if len(missing) == 0 {
		return have
	}
	return have + "  |  no disponibles: " + strings.Join(missing, ", ")
}

var _ = devicesvc.RemoteTransport{}

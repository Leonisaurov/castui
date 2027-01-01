package tui

import (
	"fmt"
	"strings"

	"github.com/leonisauro/castui/internal/device"
)

// Isolated device-action selection component.
//
// Requirement: selecting a device must NOT implicitly start Cast/streaming.
// A user may want to open remote control, inspect the device, or check its
// capabilities without streaming anything. This file is a self-contained
// proposal for the "device -> choose action" step and is deliberately NOT
// wired into model.go (shared integration file). See
// docs/tui-audit.md §"Device selector integration" for the exact hooks.
//
// Capability honesty: every action is enabled only when the physical device
// actually exposes the capability it needs (device.Physical()). Nothing here
// invents remote or streaming support, and no action starts a streaming tab
// on its own unless the user chooses DeviceActionStream.

type deviceActionKind int

const (
	// DeviceActionRemote opens the autonomous remote-control session
	// (devicesvc.OpenRemote). It never creates a streaming tab.
	DeviceActionRemote deviceActionKind = iota
	// DeviceActionStream opens/creates a streaming tab for the device.
	DeviceActionStream
	// DeviceActionInfo shows device information (identity, endpoints).
	DeviceActionInfo
	// DeviceActionCapabilities lists the capabilities the device exposes.
	DeviceActionCapabilities
	// DeviceActionPresentationLink edits a local presentation-only pair.
	DeviceActionPresentationLink
	// DeviceActionPresentationUnlink removes only that local pair.
	DeviceActionPresentationUnlink
)

// deviceAction is one choosable action for a selected device.
type deviceAction struct {
	Kind    deviceActionKind
	Label   string
	Hint    string
	Enabled bool
	Reason  string // why it is disabled (empty when enabled)
}

// deviceActionKinds lists every action in display order. Remote comes first
// so the default selection never implies streaming.
func deviceActionKinds() []deviceActionKind {
	return []deviceActionKind{
		DeviceActionRemote,
		DeviceActionStream,
		DeviceActionInfo,
		DeviceActionCapabilities,
	}
}

// deviceActionLabels returns the display label and hint for an action kind.
func deviceActionLabels(kind deviceActionKind, ascii bool) (label, hint string) {
	sep := " · "
	if ascii {
		sep = " - "
	}
	_ = sep
	switch kind {
	case DeviceActionRemote:
		return "Abrir mando", "control remoto sin reproducir nada"
	case DeviceActionStream:
		return "Reproducir en la TV", "abrir pestaña y empezar a transmitir"
	case DeviceActionInfo:
		return "Ver información", "identidad, modelo y direcciones"
	case DeviceActionCapabilities:
		return "Ver capacidades", "qué protocolos y controles ofrece"
	case DeviceActionPresentationLink:
		return "Vincular para presentación", "solo organiza la vista; no cambia rutas"
	case DeviceActionPresentationUnlink:
		return "Separar vínculo visual", "conserva sesiones y credenciales"
	}
	return "?", ""
}

// deviceActionsFor derives the available actions for one device from its
// physical capabilities. It does not perform any I/O and does not start a
// session. An action whose capability is absent is still listed, disabled
// with a short reason, so the UI explains the limitation instead of hiding
// it (consistent with the remote overlay's disabled-button treatment).
func deviceActionsFor(d device.Device) []deviceAction {
	p := d.Physical()
	hasRemote := len(p.RemoteEndpoints()) > 0
	streaming := false
	if _, ok := p.StreamingEndpoint(); ok {
		streaming = true
	}
	out := make([]deviceAction, 0, len(deviceActionKinds()))
	for _, kind := range deviceActionKinds() {
		label, hint := deviceActionLabels(kind, false)
		a := deviceAction{Kind: kind, Label: label, Hint: hint, Enabled: true}
		switch kind {
		case DeviceActionRemote:
			if !hasRemote {
				a.Enabled = false
				a.Reason = "este dispositivo no anuncia control remoto"
			}
		case DeviceActionStream:
			if !streaming {
				a.Enabled = false
				a.Reason = "este dispositivo no anuncia reproducción/streaming"
			}
		case DeviceActionInfo, DeviceActionCapabilities:
			// Always available: identity and capability inspection never
			// require a protocol session.
		}
		out = append(out, a)
	}
	return out
}

// deviceActionDefaultIndex returns the index to preselect when the action
// list opens. It prefers remote control first, then the first enabled action
// (streaming for Cast). Opening the list never starts anything: the user must
// still press enter on the chosen action.
func deviceActionDefaultIndex(actions []deviceAction) int {
	for i, a := range actions {
		if a.Enabled && a.Kind == DeviceActionRemote {
			return i
		}
	}
	for i, a := range actions {
		if a.Enabled {
			return i
		}
	}
	return 0
}

// deviceActionMove returns the next enabled index in direction delta (+1/-1),
// wrapping. It returns the current index when there is no other enabled item.
func deviceActionMove(actions []deviceAction, cur, delta int) int {
	n := len(actions)
	if n == 0 {
		return 0
	}
	for step := 1; step <= n; step++ {
		idx := ((cur+delta*step)%n + n) % n
		if actions[idx].Enabled {
			return idx
		}
	}
	return cur
}

// deviceCapabilityKindLabel is the Spanish label for a physical capability.
func deviceCapabilityKindLabel(k device.CapabilityKind) string {
	switch k {
	case device.CapStreaming:
		return "reproducción multimedia"
	case device.CapCastStreaming:
		return "reproducción Cast"
	case device.CapRemoteControl:
		return "control remoto"
	case device.CapMediaPlayback:
		return "reproducción ECP"
	case device.CapDeviceInfo:
		return "información del dispositivo"
	default:
		return string(k)
	}
}

// renderDeviceInfo draws the identity and endpoints the device exposes. It
// performs no I/O and starts no session.
func renderDeviceInfo(d device.Device, width int, ascii bool) string {
	if width < 24 {
		width = 24
	}
	inner := width - 4
	if inner < 16 {
		inner = 16
	}
	p := d.Physical()
	line := func(label, value string) string {
		if value == "" {
			return ""
		}
		return truncateWidthMode(label+": "+value, inner, !ascii)
	}
	lines := []string{
		labelStyle.Render("INFORMACIÓN"),
		truncateWidthMode(deviceDisplayName(d), inner, !ascii),
	}
	for _, s := range []string{
		line("protocolo", d.ProtocolLabel()),
		line("dirección", d.Addr()),
		line("modelo", d.Model),
		line("fabricante", p.Manufacturer),
		line("id", p.ID),
		line("nota", d.Hint),
	} {
		if s != "" {
			lines = append(lines, mutedStyle.Render(s))
		}
	}
	if len(p.Capabilities) == 0 {
		lines = append(lines, mutedStyle.Render("sin capacidades anunciadas"))
	}
	return strings.Join(lines, "\n")
}

// renderDeviceCapabilities lists every capability the physical device
// advertises (protocol, kind, endpoint, verification). It only reads the
// device model: no connection is opened.
func renderDeviceCapabilities(d device.Device, width int, ascii bool) string {
	if width < 24 {
		width = 24
	}
	inner := width - 4
	if inner < 16 {
		inner = 16
	}
	p := d.Physical()
	lines := []string{labelStyle.Render("CAPACIDADES")}
	if len(p.Capabilities) == 0 {
		lines = append(lines, mutedStyle.Render("este dispositivo no anuncia capacidades"))
		return strings.Join(lines, "\n")
	}
	for _, c := range p.Capabilities {
		state := "sin verificar"
		if c.Verified {
			state = "verificado"
		}
		head := fmt.Sprintf("%s · %s", c.Protocol, deviceCapabilityKindLabel(c.Kind))
		lines = append(lines, truncateWidthMode(head, inner, !ascii))
		addr := c.Endpoint.Host
		if c.Endpoint.Port != 0 {
			addr = fmt.Sprintf("%s:%d", addr, c.Endpoint.Port)
		}
		lines = append(lines, mutedStyle.Render(truncateWidthMode("  "+addr+" · "+state, inner, !ascii)))
	}
	return strings.Join(lines, "\n")
}

// renderDeviceActions draws the action list for one selected device using the
// same visual language as the rest of the TUI (selected row, muted disabled
// rows with reason). Pure: no model state, so it is independently testable.
func renderDeviceActions(deviceName string, actions []deviceAction, selected, width int, ascii bool) string {
	if width < 24 {
		width = 24
	}
	inner := width - 4
	if inner < 16 {
		inner = 16
	}
	var lines []string
	lines = append(lines, mutedStyle.Render("acciones para ")+titleStyle.Render(truncateWidthMode(deviceName, inner-14, !ascii)))
	lines = append(lines, "")
	for i, a := range actions {
		marker := "  "
		if i == selected {
			marker = "> "
			if !ascii {
				marker = "▸ "
			}
		}
		line := marker + a.Label
		if !a.Enabled {
			line += "  — " + a.Reason
		} else if a.Hint != "" {
			line += "  (" + a.Hint + ")"
		}
		line = truncateWidthMode(line, inner, !ascii)
		if i == selected {
			if a.Enabled {
				lines = append(lines, selectedStyle.Render(padTo(line, inner)))
			} else {
				lines = append(lines, mutedStyle.Render(padTo(line, inner)))
			}
		} else {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func renderDevicePresentationTargets(targets []device.Device, selected, width int, ascii bool) string {
	if width < 24 {
		width = 24
	}
	inner := width - 4
	if inner < 16 {
		inner = 16
	}
	lines := []string{labelStyle.Render("VINCULAR SOLO EN LA VISTA"),
		mutedStyle.Render("Elige otra identidad estable verificada."), ""}
	for i, target := range targets {
		marker := "  "
		if i == selected {
			marker = "> "
			if !ascii {
				marker = "▸ "
			}
		}
		row := truncateWidthMode(marker+deviceDisplayName(target)+" · "+target.ProtocolLabel(), inner, !ascii)
		if i == selected {
			lines = append(lines, selectedStyle.Render(padTo(row, inner)))
		} else {
			lines = append(lines, row)
		}
	}
	if len(targets) == 0 {
		lines = append(lines, mutedStyle.Render("No hay otra identidad disponible."))
	}
	lines = append(lines, "", mutedStyle.Render("No se cambian sesiones ni rutas."))
	return strings.Join(lines, "\n")
}

func renderDevicePresentationConfirmation(sourceName string, targets []device.Device, selected int, unlink bool, width int, ascii bool) string {
	if width < 24 {
		width = 24
	}
	inner := width - 4
	if inner < 16 {
		inner = 16
	}
	lines := []string{labelStyle.Render("CONFIRMAR VÍNCULO VISUAL"), ""}
	if unlink {
		lines = append(lines, "Separar de:", titleStyle.Render(truncateWidthMode(sourceName, inner, !ascii)))
	} else if selected >= 0 && selected < len(targets) {
		lines = append(lines, "Vincular solo en la vista:", titleStyle.Render(truncateWidthMode(sourceName, inner, !ascii)),
			truncateWidthMode("↔ "+deviceDisplayName(targets[selected]), inner, !ascii))
	}
	lines = append(lines, "", mutedStyle.Render(truncateWidthMode("Identidades, sesiones, rutas, credenciales, cola y ajustes siguen separados.", inner, !ascii)),
		mutedStyle.Render("El cambio se puede deshacer desde el selector."), "", "Enter confirmar · Esc cancelar")
	return strings.Join(lines, "\n")
}

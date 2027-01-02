package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/devicesvc"
)

// Full settings screen (key "C"). It edits the real v2 configuration fields
// the model already loads and persists through saveConfig: appearance image
// backend, keybindings, registered devices and alignment. It is distinct from
// the legacy "o" alignment overlay, which remains a quick alignment editor.
//
// Navigation: ↑/↓ (or k/j) move rows · ←/→/enter/space change value ·
// tab/shift+tab switch group · 1..5 jump to group · enter on a keybinding
// captures the next key · backspace/delete resets/resets-to-default/removes ·
// esc or C closes (q quits) · all changes persist immediately via saveConfig.

const (
	fullTabAppearance = iota
	fullTabKeybindings
	fullTabDevices
	fullTabAlignment
	fullTabPlayback
	fullTabCount
)

var fullSettingsTabs = []string{"Apariencia", "Teclas", "Dispositivos", "Alineación", "Avance"}

func onOff(value bool) string {
	if value {
		return "activado"
	}
	return "desactivado"
}

// keybindingActions is the display order of editable actions. Every entry is
// a real config.Keybindings key resolved by effectiveKey.
var keybindingActions = []string{
	config.KeyQuit,
	config.KeyOpenRemote,
	config.KeyToggleRemote,
	config.KeyRemoteHome,
	config.KeyRemotePlay,
	config.KeyRemoteFF,
	config.KeyRemoteRewind,
	config.KeyRemoteVolUp,
	config.KeyRemoteVolDown,
	config.KeyRemoteMute,
	config.KeyRemoteInfo,
	config.KeyRemoteNext,
	config.KeyRemoteStop,
	config.KeyRemoteReplay,
	config.KeyQueue,
	config.KeyBrowser,
	config.KeyURL,
	config.KeyDevicePicker,
	config.KeyHelp,
	config.KeyOpenSettings,
	config.KeyAlignment,
	config.KeySeekBack,
	config.KeySeekForward,
	config.KeySeekFineBack,
	config.KeySeekFineAhead,
}

func keybindingLabel(action string) string {
	switch action {
	case config.KeyQuit:
		return "salir"
	case config.KeyOpenRemote:
		return "abrir mando"
	case config.KeyToggleRemote:
		return "remoto en línea"
	case config.KeyRemoteHome:
		return "mando: inicio"
	case config.KeyRemotePlay:
		return "mando: reproducir/pausa"
	case config.KeyRemoteFF:
		return "mando: avance rápido"
	case config.KeyRemoteRewind:
		return "mando: rebobinar"
	case config.KeySeekBack:
		return "retroceder 10 s"
	case config.KeySeekForward:
		return "avanzar 10 s"
	case config.KeySeekFineBack:
		return "retroceso fino 1 s"
	case config.KeySeekFineAhead:
		return "avance fino 1 s"
	case config.KeyRemoteVolUp:
		return "mando: volumen +"
	case config.KeyRemoteVolDown:
		return "mando: volumen -"
	case config.KeyRemoteMute:
		return "mando: silencio"
	case config.KeyRemoteInfo:
		return "mando: información"
	case config.KeyRemoteNext:
		return "mando: siguiente"
	case config.KeyRemoteStop:
		return "mando: detener"
	case config.KeyRemoteReplay:
		return "mando: repetir"
	case config.KeyQueue:
		return "cola"
	case config.KeyBrowser:
		return "archivos"
	case config.KeyURL:
		return "URL"
	case config.KeyDevicePicker:
		return "elegir dispositivo"
	case config.KeyHelp:
		return "ayuda"
	case config.KeyOpenSettings:
		return "ajustes completos"
	case config.KeyAlignment:
		return "alineación"
	}
	return action
}

var imageBackends = []string{"auto", "none", "unicode", "sixel", "kitty"}

func (m *Model) currentImageBackend() string {
	return config.NormalizeImageBackend(m.cfgAppearance.ImageBackend)
}

func (m *Model) currentVideoArtwork() string {
	return config.NormalizeVideoArtwork(m.cfgAppearance.VideoArtwork)
}

func (m *Model) currentRemoteLayout() string {
	return config.NormalizeRemoteLayout(m.cfgAppearance.RemoteLayout)
}

func (m *Model) currentRemoteAppsView() string {
	return config.NormalizeRemoteAppsView(m.cfgAppearance.RemoteAppsView)
}

func (m *Model) currentWorkbenchLayout() string {
	return config.NormalizeWorkbenchLayout(m.cfgAppearance.WorkbenchLayout)
}

func (m *Model) currentRemoteSectionLabels() string {
	if m.cfgAppearance.RemoteSectionLabels {
		return "sí"
	}
	return "no"
}

func (m *Model) currentRemoteGalleryDividers() string {
	if m.cfgAppearance.RemoteGalleryDividers {
		return "sí"
	}
	return "no"
}

func cycleWorkbenchLayout(cur string, delta int) string {
	values := []string{"classic", "modular"}
	idx := 0
	for i, value := range values {
		if value == config.NormalizeWorkbenchLayout(cur) {
			idx = i
			break
		}
	}
	idx = ((idx+delta)%len(values) + len(values)) % len(values)
	return values[idx]
}

func (m *Model) activeVisualDeviceID() string {
	if tb := m.tab(); tb != nil {
		physical := tb.dev.Physical()
		if physical.Provisional() {
			return ""
		}
		return physical.ID
	}
	return ""
}

func (m *Model) activeDeviceAppearance() config.DeviceAppearance {
	id := m.activeVisualDeviceID()
	if id == "" {
		return config.DeviceAppearance{}
	}
	return m.cfgDeviceAppearance[id]
}

func (m *Model) currentDeviceVideoArtwork() string {
	if value := m.activeDeviceAppearance().VideoArtwork; value != "" {
		return config.NormalizeVideoArtwork(value)
	}
	return "global"
}

func (m *Model) currentDeviceImageBackend() string {
	if value := m.activeDeviceAppearance().ImageBackend; value != "" {
		return config.NormalizeImageBackend(value)
	}
	return "global"
}

func cycleSetting(cur string, values []string, delta int) string {
	idx := 0
	for i, value := range values {
		if value == cur {
			idx = i
			break
		}
	}
	idx = ((idx+delta)%len(values) + len(values)) % len(values)
	return values[idx]
}

func (m *Model) setActiveDeviceAppearance(field, value string) bool {
	id := m.activeVisualDeviceID()
	if id == "" {
		m.fullSettingsMsg = "sin identidad estable: se usa el ajuste global"
		return false
	}
	if m.cfgDeviceAppearance == nil {
		m.cfgDeviceAppearance = make(map[string]config.DeviceAppearance)
	}
	appearance := m.cfgDeviceAppearance[id]
	switch field {
	case "image_backend":
		appearance.ImageBackend = value
	case "video_artwork":
		appearance.VideoArtwork = value
	default:
		return false
	}
	if appearance.ImageBackend == "" && appearance.VideoArtwork == "" {
		delete(m.cfgDeviceAppearance, id)
	} else {
		m.cfgDeviceAppearance[id] = appearance
	}
	return true
}

func cycleImageBackend(cur string, delta int) string {
	idx := 0
	for i, v := range imageBackends {
		if v == cur {
			idx = i
			break
		}
	}
	idx = ((idx+delta)%len(imageBackends) + len(imageBackends)) % len(imageBackends)
	return imageBackends[idx]
}

func cycleVideoArtwork(cur string, delta int) string {
	values := []string{"auto", "off"}
	idx := 0
	for i, value := range values {
		if value == config.NormalizeVideoArtwork(cur) {
			idx = i
			break
		}
	}
	idx = ((idx+delta)%len(values) + len(values)) % len(values)
	return values[idx]
}

func cycleRemoteLayout(cur string, delta int) string {
	values := []string{"physical", "compact"}
	idx := 0
	for i, value := range values {
		if value == config.NormalizeRemoteLayout(cur) {
			idx = i
			break
		}
	}
	idx = ((idx+delta)%len(values) + len(values)) % len(values)
	return values[idx]
}

func cycleRemoteAppsView(cur string, delta int) string {
	values := []string{"auto", "grid", "list"}
	idx := 0
	for i, value := range values {
		if value == config.NormalizeRemoteAppsView(cur) {
			idx = i
			break
		}
	}
	idx = ((idx+delta)%len(values) + len(values)) % len(values)
	return values[idx]
}

func (m *Model) openFullSettings() {
	m.fullSettingsOpen = true
	m.fullSettingsTab = 0
	m.fullSettingsIdx = 0
	m.fullSettingsErr = ""
	m.fullSettingsMsg = ""
	m.fullSettingsCapture = false
	m.fullSettingsAction = ""
}

func (m *Model) closeFullSettings() {
	m.fullSettingsOpen = false
	m.fullSettingsCapture = false
	m.fullSettingsAction = ""
	m.fullSettingsErr = ""
	m.fullSettingsMsg = ""
}

// fullSettingsRowCount returns the number of selectable rows in the active
// group.
func (m *Model) fullSettingsRowCount() int {
	switch m.fullSettingsTab {
	case fullTabAppearance:
		return 9
	case fullTabPlayback:
		return 2
	case fullTabKeybindings:
		return len(keybindingActions)
	case fullTabDevices:
		if len(m.cfgDevices) == 0 {
			return 1 // placeholder row so navigation never points nowhere
		}
		return len(m.cfgDevices)
	case fullTabAlignment:
		return settingsRowCount()
	}
	return 1
}

func (m *Model) clampFullSettingsIdx() {
	n := m.fullSettingsRowCount()
	if m.fullSettingsIdx < 0 {
		m.fullSettingsIdx = 0
	}
	if m.fullSettingsIdx >= n {
		m.fullSettingsIdx = n - 1
	}
	if m.fullSettingsIdx < 0 {
		m.fullSettingsIdx = 0
	}
}

func (m *Model) switchFullSettingsTab(delta int) {
	m.fullSettingsTab = ((m.fullSettingsTab+delta)%fullTabCount + fullTabCount) % fullTabCount
	m.fullSettingsIdx = 0
	m.fullSettingsErr = ""
	m.fullSettingsMsg = ""
}

func (m *Model) fullSettingsAdjust(delta int) tea.Cmd {
	var cmd tea.Cmd
	switch m.fullSettingsTab {
	case fullTabAppearance:
		if m.fullSettingsIdx == 0 {
			next := cycleImageBackend(m.currentImageBackend(), delta)
			m.cfgAppearance.ImageBackend = next
			m.fullSettingsMsg = "backend de imágenes: " + next
		} else if m.fullSettingsIdx == 1 {
			next := cycleVideoArtwork(m.currentVideoArtwork(), delta)
			m.cfgAppearance.VideoArtwork = next
			m.fullSettingsMsg = "fotograma de vídeo automático: " + next
			cmd = m.reloadActiveVideoArtwork()
		} else if m.fullSettingsIdx == 2 {
			next := cycleRemoteLayout(m.currentRemoteLayout(), delta)
			m.cfgAppearance.RemoteLayout = next
			m.fullSettingsMsg = "diseño remoto: " + next
		} else if m.fullSettingsIdx == 3 {
			next := cycleRemoteAppsView(m.currentRemoteAppsView(), delta)
			m.cfgAppearance.RemoteAppsView = next
			m.fullSettingsMsg = "vista de aplicaciones: " + next
		} else if m.fullSettingsIdx == 4 {
			next := cycleSetting(m.currentDeviceVideoArtwork(), []string{"global", "auto", "off"}, delta)
			value := next
			if next == "global" {
				value = ""
			}
			if m.setActiveDeviceAppearance("video_artwork", value) {
				m.fullSettingsMsg = "fotograma de este dispositivo: " + next
				cmd = m.reloadActiveVideoArtwork()
			}
		} else if m.fullSettingsIdx == 5 {
			next := cycleSetting(m.currentDeviceImageBackend(), []string{"global", "auto", "none", "unicode", "sixel", "kitty"}, delta)
			value := next
			if next == "global" {
				value = ""
			}
			if m.setActiveDeviceAppearance("image_backend", value) {
				m.fullSettingsMsg = "backend de este dispositivo: " + next
			}
		} else if m.fullSettingsIdx == 6 {
			next := cycleWorkbenchLayout(m.currentWorkbenchLayout(), delta)
			m.cfgAppearance.WorkbenchLayout = next
			if next == "modular" {
				m.fullSettingsMsg = "distribución principal: modular ancha"
			} else {
				m.fullSettingsMsg = "distribución principal: clásica"
			}
		} else if m.fullSettingsIdx == 7 {
			m.cfgAppearance.RemoteSectionLabels = !m.cfgAppearance.RemoteSectionLabels
			m.fullSettingsMsg = "rótulos agrupados del mando: " + m.currentRemoteSectionLabels()
		} else if m.fullSettingsIdx == 8 {
			m.cfgAppearance.RemoteGalleryDividers = !m.cfgAppearance.RemoteGalleryDividers
			m.fullSettingsMsg = "separadores de aplicaciones: " + m.currentRemoteGalleryDividers()
		}
		m.saveConfig()
		if m.fullSettingsErr != "" {
			m.fullSettingsMsg = ""
		}
	case fullTabAlignment:
		m.settingsSet(m.fullSettingsIdx, cycleAlignment(m.settingsCurrent(m.fullSettingsIdx), delta))
	case fullTabPlayback:
		if m.fullSettingsIdx == 0 {
			old := m.autoAdvance
			m.autoAdvance = !old
			if m.saveConfig() {
				m.fullSettingsMsg = "autoavance de cola: " + onOff(m.autoAdvance)
			} else {
				m.autoAdvance = old
			}
		} else if m.fullSettingsIdx == 1 {
			m.settingsSetDLNANearEndStopAsFinish(!m.dlnaNearEndStopAsFinish)
			if m.fullSettingsErr == "" {
				m.fullSettingsMsg = "fin DLNA ambiguo: " + onOff(m.dlnaNearEndStopAsFinish)
			}
		}
	}
	return cmd
}

func (m *Model) settingsSetDLNANearEndStopAsFinish(enabled bool) {
	old := m.dlnaNearEndStopAsFinish
	m.dlnaNearEndStopAsFinish = enabled
	if !m.saveConfig() {
		m.dlnaNearEndStopAsFinish = old
		return
	}
	if m.setDLNANearEndStopAsFinish != nil {
		m.setDLNANearEndStopAsFinish(enabled)
	}
	for _, tb := range m.tabs {
		if session, ok := tb.session.(interface{ SetNearEndStopAsFinish(bool) }); ok {
			session.SetNearEndStopAsFinish(enabled)
		}
	}
}

func (m *Model) fullSettingsResetRow() {
	switch m.fullSettingsTab {
	case fullTabAlignment:
		m.settingsResetRow(m.fullSettingsIdx)
		m.fullSettingsMsg = "alineación restablecida"
		if m.fullSettingsErr != "" {
			m.fullSettingsMsg = ""
		}
	case fullTabKeybindings:
		if m.fullSettingsIdx < 0 || m.fullSettingsIdx >= len(keybindingActions) {
			return
		}
		action := keybindingActions[m.fullSettingsIdx]
		if m.cfgKeybindings != nil {
			delete(m.cfgKeybindings, action)
		}
		m.fullSettingsMsg = keybindingLabel(action) + " restablecido"
		m.saveConfig()
		if m.fullSettingsErr != "" {
			m.fullSettingsMsg = ""
		}
	case fullTabPlayback:
		if m.fullSettingsIdx == 0 {
			old := m.autoAdvance
			m.autoAdvance = true
			if !m.saveConfig() {
				m.autoAdvance = old
			} else {
				m.fullSettingsMsg = "autoavance de cola: activado"
			}
		} else if m.fullSettingsIdx == 1 {
			m.settingsSetDLNANearEndStopAsFinish(false)
			if m.fullSettingsErr == "" {
				m.fullSettingsMsg = "fin DLNA ambiguo: desactivado"
			}
		}
	}
}

func (m *Model) fullSettingsRemoveDevice() {
	if m.fullSettingsTab != fullTabDevices || len(m.cfgDevices) == 0 {
		return
	}
	if m.fullSettingsIdx < 0 || m.fullSettingsIdx >= len(m.cfgDevices) {
		return
	}
	id := m.cfgDevices[m.fullSettingsIdx].ID
	cleanupPending := false
	if m.devicesSvc != nil {
		if err := m.devicesSvc.ForgetDevice(id); err != nil {
			if err == devicesvc.ErrCredentialCleanupPending {
				cleanupPending = true
			} else {
				m.fullSettingsErr = "no se pudo borrar de forma segura: " + err.Error()
				return
			}
		}
	}
	m.forgetDevice(id)
	m.fullSettingsMsg = "dispositivo eliminado: " + id
	m.saveConfig()
	if m.fullSettingsErr != "" {
		m.fullSettingsMsg = ""
	} else if cleanupPending {
		m.fullSettingsMsg = "dispositivo eliminado; borrado de credenciales pendiente"
	}
	m.clampFullSettingsIdx()
}

// applyKeybinding validates and stores a new key for one action. Conflict or
// reserved-key errors leave the stored binding untouched.
func (m *Model) applyKeybinding(action, key string) {
	key = strings.TrimSpace(key)
	if key == "" {
		m.fullSettingsErr = "tecla vacía: no se cambió nada"
		return
	}
	if isRemoteShortcutAction(action) && reservedRemoteShortcut(key) {
		m.fullSettingsErr = "tecla reservada por la navegación del mando"
		return
	}
	if key == "ctrl+c" {
		m.fullSettingsErr = "ctrl+c está reservado para salir"
		return
	}
	for _, other := range keybindingActions {
		if other == action {
			continue
		}
		if m.effectiveKey(other) == key {
			m.fullSettingsErr = "tecla en uso por " + keybindingLabel(other)
			return
		}
	}
	if m.cfgKeybindings == nil {
		m.cfgKeybindings = config.DefaultKeybindings()
	}
	m.cfgKeybindings[action] = key
	m.fullSettingsErr = ""
	m.fullSettingsMsg = keybindingLabel(action) + " → " + key
	m.saveConfig()
	if m.fullSettingsErr != "" {
		m.fullSettingsMsg = ""
	}
}

func isRemoteShortcutAction(action string) bool {
	switch action {
	case config.KeyRemoteHome, config.KeyRemotePlay, config.KeyRemoteFF,
		config.KeyRemoteRewind, config.KeyRemoteVolUp, config.KeyRemoteVolDown,
		config.KeyRemoteMute, config.KeyRemoteInfo, config.KeyRemoteNext, config.KeyRemoteStop, config.KeyRemoteReplay:
		return true
	default:
		return false
	}
}

func reservedRemoteShortcut(key string) bool {
	switch key {
	case "a", "b", "d", "esc", "k", "l", "t", "v", "tab", "shift+tab",
		"ctrl+left", "ctrl+up", "ctrl+right", "ctrl+down",
		"ctrl+u", "up", "down", "left", "right", "enter", "backspace",
		"0", "1", "2", "3", "4", "5", "6", "7", "8", "9":
		return true
	default:
		return false
	}
}

func (m *Model) fullSettingsKey(key string) (tea.Model, tea.Cmd) {
	if m.fullSettingsCapture {
		if key == "esc" {
			m.fullSettingsCapture = false
			m.fullSettingsAction = ""
			m.fullSettingsMsg = "captura de tecla cancelada"
			return m, nil
		}
		action := m.fullSettingsAction
		m.fullSettingsCapture = false
		m.fullSettingsAction = ""
		m.applyKeybinding(action, key)
		return m, nil
	}
	switch key {
	case "esc", "C":
		m.closeFullSettings()
		return m, nil
	case "?":
		m.closeFullSettings()
		return m, nil
	case "q":
		return m.quit()
	case "tab":
		m.switchFullSettingsTab(1)
		return m, nil
	case "shift+tab":
		m.switchFullSettingsTab(-1)
		return m, nil
	case "1", "2", "3", "4", "5":
		idx := int(key[0] - '1')
		if idx >= 0 && idx < fullTabCount {
			m.fullSettingsTab = idx
			m.fullSettingsIdx = 0
			m.fullSettingsErr = ""
			m.fullSettingsMsg = ""
		}
		return m, nil
	case "up", "k":
		if m.fullSettingsIdx > 0 {
			m.fullSettingsIdx--
		}
		return m, nil
	case "down", "j":
		if m.fullSettingsIdx < m.fullSettingsRowCount()-1 {
			m.fullSettingsIdx++
		}
		return m, nil
	case "left", "h":
		return m, m.fullSettingsAdjust(-1)
	case "right", "l":
		return m, m.fullSettingsAdjust(+1)
	case "enter", " ", "space":
		switch m.fullSettingsTab {
		case fullTabKeybindings:
			if m.fullSettingsIdx >= 0 && m.fullSettingsIdx < len(keybindingActions) {
				m.fullSettingsCapture = true
				m.fullSettingsAction = keybindingActions[m.fullSettingsIdx]
				m.fullSettingsErr = ""
				m.fullSettingsMsg = ""
			}
		default:
			return m, m.fullSettingsAdjust(+1)
		}
		return m, nil
	case "backspace", "delete":
		m.fullSettingsResetRow()
		return m, nil
	case "x":
		m.fullSettingsRemoveDevice()
		return m, nil
	}
	return m, nil
}

// fullSettingsRow renders one selectable row with left label and right value.
func (m *Model) fullSettingsRow(selected bool, label, value string, inner int) string {
	lineW := inner - 2
	if lineW < 12 {
		lineW = 12
	}
	val := m.truncate(value, max(8, lineW/2))
	nameW := lineW - lipgloss.Width(val) - 2
	if nameW < 8 {
		nameW = 8
	}
	lbl := m.truncate(label, nameW)
	line := lbl + strings.Repeat(" ", max(0, nameW-lipgloss.Width(lbl))) + "  " + val
	if selected {
		return selectedStyle.Render(padTo("> "+line, inner))
	}
	return "  " + line
}

func (m *Model) fullSettingsRows(inner int) []string {
	var rows []string
	switch m.fullSettingsTab {
	case fullTabAppearance:
		rows = append(rows, m.fullSettingsRow(m.fullSettingsIdx == 0, "backend de imágenes", m.currentImageBackend(), inner))
		rows = append(rows, m.fullSettingsRow(m.fullSettingsIdx == 1, "fotograma de vídeo", m.currentVideoArtwork(), inner))
		rows = append(rows, m.fullSettingsRow(m.fullSettingsIdx == 2, "diseño remoto", m.currentRemoteLayout(), inner))
		rows = append(rows, m.fullSettingsRow(m.fullSettingsIdx == 3, "vista de aplicaciones", m.currentRemoteAppsView(), inner))
		rows = append(rows, m.fullSettingsRow(m.fullSettingsIdx == 4, "fotograma del dispositivo", m.currentDeviceVideoArtwork(), inner))
		rows = append(rows, m.fullSettingsRow(m.fullSettingsIdx == 5, "backend del dispositivo", m.currentDeviceImageBackend(), inner))
		rows = append(rows, m.fullSettingsRow(m.fullSettingsIdx == 6, "distribución principal", m.currentWorkbenchLayout(), inner))
		rows = append(rows, m.fullSettingsRow(m.fullSettingsIdx == 7, "rótulos del mando", m.currentRemoteSectionLabels(), inner))
		rows = append(rows, m.fullSettingsRow(m.fullSettingsIdx == 8, "separadores de apps", m.currentRemoteGalleryDividers(), inner))
		// Keep preference rows as compact content. The
		// old renderer hint consumed the last line at 40x18 and pushed Settings
		// outside the viewport; global inheritance is already explicit in both
		// per-device row values.
	case fullTabPlayback:
		rows = append(rows, m.fullSettingsRow(m.fullSettingsIdx == 0, "autoavance de cola", onOff(m.autoAdvance), inner))
		dlnaValue := "no (por defecto)"
		if m.dlnaNearEndStopAsFinish {
			dlnaValue = "sí (acepta ambigüedad)"
		}
		rows = append(rows, m.fullSettingsRow(m.fullSettingsIdx == 1, "fin DLNA detenido cerca del final", dlnaValue, inner))
	case fullTabKeybindings:
		for i, action := range keybindingActions {
			val := m.effectiveKey(action)
			rows = append(rows, m.fullSettingsRow(i == m.fullSettingsIdx, keybindingLabel(action), val, inner))
		}
	case fullTabDevices:
		if len(m.cfgDevices) == 0 {
			rows = append(rows, m.fullSettingsRow(true, "sin dispositivos registrados", "", inner))
		} else {
			for i, d := range m.cfgDevices {
				label := d.DisplayName
				if label == "" {
					label = d.ID
				}
				meta := d.Model
				if meta == "" && len(d.Endpoints) > 0 {
					meta = fmt.Sprintf("%s · %s", d.Endpoints[0].Protocol, d.Endpoints[0].Host)
				}
				if meta == "" {
					meta = d.ID
				}
				if meta != "" {
					meta += " · "
				}
				meta += m.registeredDeviceStatus(d.ID)
				rows = append(rows, m.fullSettingsRow(i == m.fullSettingsIdx, label, meta, inner))
			}
		}
	case fullTabAlignment:
		for row := 0; row < settingsRowCount(); row++ {
			screen := settingsRowScreen(row)
			label := "todas las pantallas"
			if screen != "" {
				label = screenLabel(screen)
			}
			val := m.alignLabel(m.settingsCurrent(row))
			if screen != "" && !m.settingsHasOverride(row) {
				val += " (global)"
			}
			rows = append(rows, m.fullSettingsRow(row == m.fullSettingsIdx, label, val, inner))
		}
	}
	return rows
}

func (m *Model) registeredDeviceStatus(id string) string {
	if m.scanning || m.deviceScanning {
		if m.deviceIdentitySeen(id, true) {
			return "visto en esta búsqueda"
		}
		return "comprobando"
	}
	if m.deviceIdentitySeen(id, false) {
		return "visto en esta sesión"
	}
	return "no visto; disponibilidad desconocida"
}

func (m *Model) fullSettingsHint() string {
	if m.fullSettingsCapture {
		if m.isASCII() {
			return "pulsa una tecla para " + keybindingLabel(m.fullSettingsAction) + " - esc cancela"
		}
		return "pulsa una tecla para " + keybindingLabel(m.fullSettingsAction) + " · esc cancela"
	}
	if tb := m.tab(); tb != nil && tb.workspace.mode == workspaceSettings {
		if m.isASCII() {
			return "up/down mover - left/right/enter cambiar - tab pestana - esc volver a Cast"
		}
		return "↑/↓ mover · ←/→/enter cambiar · tab pestaña · esc volver a Cast"
	}
	if m.isASCII() {
		return "up/down mover - left/right/enter cambiar - tab pestana - esc cerrar"
	}
	return "↑/↓ mover · ←/→/enter cambiar · tab pestaña · esc cerrar"
}

func (m *Model) fullSettingsView() string {
	cardW := m.pickerCardWidth()
	if cardW < 52 && m.width >= 52 {
		cardW = 52
	}
	inner := cardW - 4
	compact := m.width > 0 && m.width < 56 || m.height > 0 && m.height <= 20
	var b strings.Builder
	if compact {
		b.WriteString(titleStyle.Render("Ajustes") + "\n")
	} else {
		b.WriteString(titleStyle.Render("castui") + mutedStyle.Render("  ajustes") + "\n")
	}

	if compact {
		short := []string{"Apariencia", "Teclas", "Dispositivos", "Alineación", "Avance"}
		var first, second []string
		for i, label := range short {
			item := fmt.Sprintf("%d %s", i+1, label)
			if i == m.fullSettingsTab {
				item = selectedStyle.Render("[" + item + "]")
			} else {
				item = mutedStyle.Render(item)
			}
			if i < 2 || i == 4 {
				first = append(first, item)
			} else {
				second = append(second, item)
			}
		}
		b.WriteString(m.truncate(strings.Join(first, "   "), cardW) + "\n")
		b.WriteString(m.truncate(strings.Join(second, "   "), cardW) + "\n")
	} else {
		var parts []string
		for i, t := range fullSettingsTabs {
			if i == m.fullSettingsTab {
				parts = append(parts, selectedStyle.Render("["+t+"]"))
			} else {
				parts = append(parts, mutedStyle.Render(t))
			}
		}
		b.WriteString(m.truncate(strings.Join(parts, "  "), cardW) + "\n")
	}
	scope := "configuración v2 · los cambios se guardan al instante"
	if tb := m.tab(); tb != nil && tb.workspace.mode == workspaceSettings {
		scope = "preferencias de aplicación · compartidas entre espacios de dispositivo"
	}
	if compact {
		scope = "Preferencias · guardado automático"
	}
	b.WriteString(mutedStyle.Render(m.truncate(scope, cardW)) + "\n\n")

	rows := m.fullSettingsRows(inner)
	start, end := 0, len(rows)
	if compact {
		chrome := 0
		if tb := m.tab(); tb != nil && tb.workspace.mode == workspaceSettings {
			chrome = m.workspaceChromeLineCount(tb)
		}
		statusRows := 0
		if m.fullSettingsErr != "" || m.fullSettingsMsg != "" || m.fullSettingsCapture {
			statusRows = 1
		}
		// Keep four preference rows visible at 40x18; the explicit row-range
		// hint accounts for the remainder without pushing the footer offscreen.
		available := m.height - chrome - 1 - 2 - 1 - 2 - 4 - statusRows
		if available < 1 {
			available = 1
		}
		if available < len(rows) {
			end = min(len(rows), m.fullSettingsIdx+1)
			start = max(0, end-available)
			if end == 0 {
				end = min(available, len(rows))
			}
		}
	}
	b.WriteString(m.panelStyle(false).Width(cardW).Render(strings.Join(rows[start:end], "\n")) + "\n")
	if start > 0 || end < len(rows) {
		b.WriteString(mutedStyle.Render(fmt.Sprintf("filas %d–%d de %d", start+1, end, len(rows))) + "\n")
	}

	if m.fullSettingsErr != "" {
		b.WriteString(errorStyle.Render("! "+m.fullSettingsErr) + "\n")
	}
	if m.fullSettingsMsg != "" {
		b.WriteString(infoStyle.Render(m.fullSettingsMsg) + "\n")
	}
	if m.fullSettingsCapture {
		b.WriteString(infoStyle.Render(m.truncate(m.fullSettingsHint(), cardW)) + "\n")
	}
	configPath := config.Path()
	configHint := configPath + " · se guarda solo"
	if lipgloss.Width(configHint) > cardW {
		configHint = filepath.Join("…", filepath.Base(configPath)) + " · se guarda solo"
	}
	b.WriteString(mutedStyle.Render(m.truncate(configHint, cardW)) + "\n")
	if compact {
		hint := "↑/↓ mover · ←/→ editar · tab pestaña"
		back := "esc volver"
		if m.isASCII() {
			hint, back = "up/down mover - left/right editar - tab grupos", "esc volver"
		}
		b.WriteString(footerStyle.Render(m.truncate(hint, cardW)) + "\n" + footerStyle.Render(back))
	} else {
		b.WriteString(footerStyle.Render(m.truncate(m.fullSettingsHint(), cardW)))
	}
	return b.String()
}

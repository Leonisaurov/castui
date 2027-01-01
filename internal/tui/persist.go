package tui

import (
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
)

// pinDevice records the physical device just used into the in-memory v2
// document (identity + labels + last known endpoint hints). Endpoints
// are hints only: identity is the stable ID, rediscovery by ID wins at
// runtime. The caller saves via saveConfig (which surfaces failures).
func (m *Model) pinDevice(dev device.Device) {
	st := config.State{Devices: m.cfgDevices}
	st.UpsertDevice(registeredDeviceOf(dev))
	m.cfgDevices = st.Devices
}

// forgetDevice drops a device's pinned record (explicit removal). If it
// was the last-used device, the identity pin is cleared so the next run
// preselects nothing rather than a removed device. Caller saves.
func (m *Model) forgetDevice(id string) {
	st := config.State{Devices: m.cfgDevices}
	st.RemoveDevice(id)
	m.cfgDevices = st.Devices
	if m.lastDeviceID == id {
		m.lastDeviceID = ""
		m.lastDevice, m.lastHost = "", ""
	}
}

// registeredDeviceOf maps a legacy device to its identity pin. Shared by
// the TUI connect path and available to headless via the same rule:
// manufacturer/model are labels, the ID is identity, endpoints are the
// last-known hints (protocol, host, port).
func registeredDeviceOf(dev device.Device) config.RegisteredDevice {
	p := dev.Physical()
	rd := config.RegisteredDevice{
		ID:           p.ID,
		DisplayName:  p.DisplayName,
		Manufacturer: p.Manufacturer,
		Model:        p.Model,
	}
	for _, c := range p.Capabilities {
		rd.Endpoints = append(rd.Endpoints, config.DeviceEndpoint{
			Protocol: c.Protocol, Host: c.Endpoint.Host, Port: c.Endpoint.Port,
		})
	}
	return rd
}

// saveConfig persists the last device/directory plus alignment settings
// and the versioned v2 document fields the model carries in memory.
// Failures are logged AND surfaced in the notice line: the settings UI
// must never claim changes were safely saved when persistence failed
// (e.g. a corrupt pre-existing state.json is preserved, not overwritten).
func (m *Model) saveConfig() bool {
	st := config.State{
		LastDevice:   m.lastDevice,
		LastHost:     m.lastHost,
		LastDir:      m.lastDir,
		LastDeviceID: m.lastDeviceID,
	}
	st.Devices = m.cfgDevices
	st.DeviceLinks = config.SanitizeDevicePresentationLinks(m.cfgDeviceLinks)
	st.Playlists = m.playlists
	st.History = m.history
	st.LibraryFolders = append([]config.LibraryFolder(nil), m.cfgLibraryFolders...)
	st.Keybindings = m.cfgKeybindings
	st.Appearance = m.cfgAppearance
	st.DeviceAppearance = config.SanitizeDeviceAppearance(m.cfgDeviceAppearance)
	st.RemoteLayouts = m.cfgRemoteLayouts
	st.AdapterSettings = m.cfgAdapterSettings
	autoAdvance := m.autoAdvance
	st.AutoAdvance = &autoAdvance
	st.DLNANearEndStopAsFinish = m.dlnaNearEndStopAsFinish
	// Stamp explicitly (Save also migrates/stamps; doing it here keeps the
	// in-memory model honest): a TUI save must never regress a v2 file to
	// a version-less one (audit P1-3). A corrupt pre-existing file makes
	// Save refuse; that failure is logged below and the file preserved.
	st = config.Migrate(st)
	if m.alignment != "" {
		st.Alignment = m.alignment
	}
	if len(m.perScreenAlign) > 0 {
		st.PerScreenAlignment = make(map[string]config.Alignment, len(m.perScreenAlign))
		for k, v := range m.perScreenAlign {
			st.PerScreenAlignment[k] = v
		}
	}
	if err := config.Save(st); err != nil {
		m.debugf("CONFIG save: %v", err)
		m.setNotice("no se pudo guardar la configuración: "+err.Error(), noticeWarn)
		if m.settingsOpen {
			m.settingsErr = "no guardado: " + err.Error()
		}
		if m.fullSettingsOpen {
			m.fullSettingsErr = "no guardado: " + err.Error()
		}
		return false
	}
	if m.fullSettingsOpen {
		m.fullSettingsErr = ""
	}
	m.debugf("CONFIG saved align=%q perScreen=%d", st.Alignment, len(st.PerScreenAlignment))
	return true
}

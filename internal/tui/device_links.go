package tui

import (
	"fmt"

	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
)

// presentationMemberForDevice accepts only a persistent protocol ID whose
// currently advertised capability proves the same ID and has a verified
// endpoint. The endpoint itself is reduced to a digest by config.
func presentationMemberForDevice(dev device.Device) (config.DevicePresentationMember, error) {
	physical := dev.Physical()
	if physical.Provisional() {
		return config.DevicePresentationMember{}, fmt.Errorf("la identidad es provisional")
	}
	seen := make(map[config.DevicePresentationMember]bool)
	for _, capability := range physical.Capabilities {
		persistentID := capability.Metadata[device.SerialMetadataKey]
		if !capability.Verified || persistentID == "" || capability.Protocol == "" ||
			device.StableID(capability.Protocol, persistentID, capability.Endpoint.Host) != physical.ID {
			continue
		}
		member, err := config.NewDevicePresentationMember(physical.ID, capability.Protocol,
			capability.Endpoint.Host, capability.Endpoint.Port, capability.Verified)
		if err == nil {
			seen[member] = true
		}
	}
	if len(seen) != 1 {
		return config.DevicePresentationMember{}, fmt.Errorf("se requiere una sola identidad de protocolo estable y endpoint verificado")
	}
	for member := range seen {
		return member, nil
	}
	return config.DevicePresentationMember{}, fmt.Errorf("endpoint no verificable")
}

func (m *Model) presentationDevices() []device.Device {
	// The visible list accumulates prior observations so a device can remain
	// discoverable for explanation. Associations, however, must be grounded in
	// the latest scan snapshot; a stale row cannot re-activate a stored link.
	if m.scanning || m.deviceScanning {
		return m.scanResults
	}
	return m.lastScanResults
}

func uniqueDeviceByID(devices []device.Device, id string) (device.Device, bool) {
	var found device.Device
	count := 0
	for _, candidate := range devices {
		if candidate.Physical().ID == id {
			found = candidate
			count++
		}
	}
	return found, count == 1
}

func deviceActionMoveForCount(count, current, delta int) int {
	if count <= 0 {
		return 0
	}
	return ((current+delta)%count + count) % count
}

func presentationIdentityConflict(first, second device.Device, a, b config.DevicePresentationMember) bool {
	pa, pb := first.Physical(), second.Physical()
	if pa.ID == pb.ID {
		return true
	}
	if pa.HardwareID != "" && pa.HardwareID == pb.HardwareID {
		return true
	}
	for _, ca := range pa.Capabilities {
		if hardwareID := ca.Metadata[device.HardwareIDMetadataKey]; hardwareID != "" {
			for _, cb := range pb.Capabilities {
				if cb.Metadata[device.HardwareIDMetadataKey] == hardwareID {
					return true
				}
			}
		}
	}
	return a.Protocol == b.Protocol
}

func (m *Model) presentationLinkCandidates(anchor device.Device) []device.Device {
	devices := m.presentationDevices()
	counts := make(map[string]int, len(devices))
	for _, candidate := range devices {
		counts[candidate.Physical().ID]++
	}
	currentAnchor, unique := uniqueDeviceByID(devices, anchor.Physical().ID)
	if !unique {
		return nil
	}
	anchorMember, err := presentationMemberForDevice(currentAnchor)
	requestedAnchor, requestedErr := presentationMemberForDevice(anchor)
	if err != nil || requestedErr != nil || anchorMember != requestedAnchor {
		return nil
	}
	state := config.State{DeviceLinks: m.cfgDeviceLinks}
	var out []device.Device
	for _, candidate := range devices {
		p := candidate.Physical()
		if p.ID == anchorMember.DeviceID || counts[p.ID] != 1 {
			continue
		}
		if _, linked := state.PresentationLinkFor(p.ID); linked {
			continue
		}
		member, memberErr := presentationMemberForDevice(candidate)
		if memberErr != nil || presentationIdentityConflict(anchor, candidate, anchorMember, member) {
			continue
		}
		out = append(out, candidate)
	}
	return out
}

func (m *Model) devicePresentationActions(dev device.Device) []deviceAction {
	state := config.State{DeviceLinks: m.cfgDeviceLinks}
	if _, linked := state.PresentationLinkFor(dev.Physical().ID); linked {
		return []deviceAction{{Kind: DeviceActionPresentationUnlink, Label: "Separar vínculo visual", Hint: "conserva sesiones y credenciales", Enabled: true}}
	}
	devices := m.presentationDevices()
	if len(devices) < 2 {
		return nil // preserve the existing single-device action list
	}
	candidates := m.presentationLinkCandidates(dev)
	if _, err := presentationMemberForDevice(dev); err != nil {
		return []deviceAction{{Kind: DeviceActionPresentationLink, Label: "Vincular para presentación", Hint: "requiere identidad y endpoint verificados", Enabled: false, Reason: "identidad provisional o endpoint no verificado"}}
	}
	if len(candidates) == 0 {
		return []deviceAction{{Kind: DeviceActionPresentationLink, Label: "Vincular para presentación", Hint: "selección explícita de otro protocolo", Enabled: false, Reason: "no hay otra identidad estable compatible"}}
	}
	return []deviceAction{{Kind: DeviceActionPresentationLink, Label: "Vincular para presentación", Hint: "solo organiza la vista; no cambia rutas", Enabled: true}}
}

func (m *Model) presentationLinkSummary(dev device.Device) string {
	link, ok := (config.State{DeviceLinks: m.cfgDeviceLinks}).PresentationLinkFor(dev.Physical().ID)
	if !ok {
		return ""
	}
	self := link.First
	other := link.Second
	if self.DeviceID != dev.Physical().ID {
		self, other = other, self
	}
	devices := m.presentationDevices()
	currentSelf, selfUnique := uniqueDeviceByID(devices, self.DeviceID)
	if !selfUnique {
		return "vínculo visual pendiente: dispositivo no redescubierto o identidad duplicada"
	}
	currentSelfMember, selfErr := presentationMemberForDevice(currentSelf)
	requestedSelfMember, requestedErr := presentationMemberForDevice(dev)
	if selfErr != nil || requestedErr != nil || currentSelfMember != self || requestedSelfMember != self {
		return "vínculo visual pendiente: endpoint cambió o no está verificado"
	}
	candidate, otherUnique := uniqueDeviceByID(devices, other.DeviceID)
	if !otherUnique {
		return "vínculo visual pendiente: dispositivo no redescubierto o identidad duplicada"
	}
	currentOther, otherErr := presentationMemberForDevice(candidate)
	if otherErr != nil || currentOther != other || !link.Matches(currentSelfMember, currentOther) {
		return "vínculo visual pendiente: endpoint cambió o no está verificado"
	}
	return "vínculo visual con " + deviceDisplayName(candidate) + " (rutas independientes)"
}

func (m *Model) clearDeviceLinkFlow() {
	m.deviceActionLinkTargets = nil
	m.deviceActionLinkIdx = 0
	m.deviceActionLinkAnchor = config.DevicePresentationMember{}
	m.deviceActionLinkTarget = config.DevicePresentationMember{}
	m.deviceActionUnlinkID = ""
	m.deviceActionPendingUnlink = false
}

func (m *Model) beginDevicePresentationLink() {
	anchor, err := presentationMemberForDevice(m.deviceActionDev)
	if err != nil {
		m.deviceActionSetErr("no se puede vincular: identidad o endpoint sin verificar")
		return
	}
	targets := m.presentationLinkCandidates(m.deviceActionDev)
	if len(targets) == 0 {
		m.deviceActionSetErr("no hay otra identidad estable compatible")
		return
	}
	m.clearDeviceLinkFlow()
	m.deviceActionLinkAnchor = anchor
	m.deviceActionLinkTargets = targets
	m.deviceActionView = 3
}

func (m *Model) selectDevicePresentationLinkTarget() {
	if m.deviceActionLinkIdx < 0 || m.deviceActionLinkIdx >= len(m.deviceActionLinkTargets) {
		m.deviceActionSetErr("selección de identidad inválida")
		return
	}
	target := m.deviceActionLinkTargets[m.deviceActionLinkIdx]
	member, err := presentationMemberForDevice(target)
	if err != nil || presentationIdentityConflict(m.deviceActionDev, target, m.deviceActionLinkAnchor, member) {
		m.deviceActionSetErr("la identidad cambió o entra en conflicto; vuelve a seleccionar")
		m.clearDeviceLinkFlow()
		m.deviceActionView = 0
		return
	}
	m.deviceActionLinkTarget = member
	m.deviceActionView = 4
}

func (m *Model) confirmDevicePresentationChange() {
	if m.deviceActionPendingUnlink {
		st := config.State{DeviceLinks: append([]config.DevicePresentationLink(nil), m.cfgDeviceLinks...)}
		if !st.UnlinkPresentationDevice(m.deviceActionUnlinkID) {
			m.deviceActionSetErr("el vínculo ya no existe")
			m.deviceActionView = 0
			m.clearDeviceLinkFlow()
			return
		}
		previous := m.cfgDeviceLinks
		m.cfgDeviceLinks = st.DeviceLinks
		if !m.saveConfig() {
			m.cfgDeviceLinks = previous
			return
		}
		m.deviceActionSetErr("")
		m.setNotice("vínculo visual separado; dispositivos y sesiones intactos", noticeInfo)
		m.deviceActionView = 0
		m.clearDeviceLinkFlow()
		m.deviceActionList = deviceActionsFor(m.deviceActionDev)
		return
	}
	devices := m.presentationDevices()
	anchorDev, anchorOK := uniqueDeviceByID(devices, m.deviceActionLinkAnchor.DeviceID)
	targetDev, targetOK := uniqueDeviceByID(devices, m.deviceActionLinkTarget.DeviceID)
	if !anchorOK || !targetOK {
		m.deviceActionSetErr("la lista de dispositivos cambió; vuelve a confirmar la selección")
		m.deviceActionView = 0
		m.clearDeviceLinkFlow()
		return
	}
	anchorNow, anchorErr := presentationMemberForDevice(anchorDev)
	targetNow, targetErr := presentationMemberForDevice(targetDev)
	if anchorErr != nil || targetErr != nil || anchorNow != m.deviceActionLinkAnchor || targetNow != m.deviceActionLinkTarget ||
		presentationIdentityConflict(anchorDev, targetDev, anchorNow, targetNow) {
		m.deviceActionSetErr("endpoint cambió o identidad no verificada; no se guardó el vínculo")
		m.deviceActionView = 0
		m.clearDeviceLinkFlow()
		return
	}
	st := config.State{DeviceLinks: append([]config.DevicePresentationLink(nil), m.cfgDeviceLinks...)}
	if err := st.LinkPresentationDevices(anchorNow, targetNow); err != nil {
		m.deviceActionSetErr("no se pudo vincular: " + err.Error())
		m.deviceActionView = 0
		m.clearDeviceLinkFlow()
		return
	}
	previous := m.cfgDeviceLinks
	m.cfgDeviceLinks = st.DeviceLinks
	if !m.saveConfig() {
		m.cfgDeviceLinks = previous
		return
	}
	m.deviceActionSetErr("")
	m.setNotice("vínculo visual guardado; rutas y sesiones independientes", noticeInfo)
	m.deviceActionView = 0
	m.clearDeviceLinkFlow()
	m.deviceActionList = append(deviceActionsFor(m.deviceActionDev), m.devicePresentationActions(m.deviceActionDev)...)
}

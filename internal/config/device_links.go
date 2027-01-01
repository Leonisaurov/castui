package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// DevicePresentationMember identifies one stable protocol identity and pins
// only a digest of the endpoint that was explicitly verified when the user
// confirmed the link. Raw addresses and labels are not stored in this record.
type DevicePresentationMember struct {
	DeviceID            string `json:"device_id"`
	Protocol            string `json:"protocol"`
	EndpointFingerprint string `json:"endpoint_fingerprint"`
}

// DevicePresentationLink groups exactly two independently routed protocol
// identities in presentation. It is not physical-identity evidence.
type DevicePresentationLink struct {
	First  DevicePresentationMember `json:"first"`
	Second DevicePresentationMember `json:"second"`
}

// NewDevicePresentationMember creates a local member reference only from a
// verified, stable protocol identity and its current endpoint.
func NewDevicePresentationMember(deviceID, protocol, host string, port int, verified bool) (DevicePresentationMember, error) {
	deviceID = strings.TrimSpace(deviceID)
	protocol = strings.TrimSpace(protocol)
	host = strings.TrimSpace(host)
	if !verified {
		return DevicePresentationMember{}, fmt.Errorf("endpoint sin verificar")
	}
	if deviceID == "" || strings.Contains(deviceID, ":ep:") || strings.ContainsAny(deviceID, " \t\r\n/\\") {
		return DevicePresentationMember{}, fmt.Errorf("identidad estable requerida")
	}
	if protocol == "" || protocol != strings.ToLower(protocol) || strings.ContainsAny(protocol, " \t\r\n:/\\") {
		return DevicePresentationMember{}, fmt.Errorf("protocolo inválido")
	}
	if !strings.HasPrefix(deviceID, protocol+":") {
		return DevicePresentationMember{}, fmt.Errorf("identidad no pertenece al protocolo seleccionado")
	}
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\@") || strings.Contains(host, "://") || port < 1 || port > 65535 {
		return DevicePresentationMember{}, fmt.Errorf("endpoint actual inválido")
	}
	fingerprint := endpointFingerprint(protocol, host, port)
	return DevicePresentationMember{DeviceID: deviceID, Protocol: protocol, EndpointFingerprint: fingerprint}, nil
}

func endpointFingerprint(protocol, host string, port int) string {
	canonical := strings.ToLower(strings.TrimSpace(protocol)) + "\x00" + strings.ToLower(strings.TrimSpace(host)) + "\x00" + strconv.Itoa(port)
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

func validDevicePresentationMember(member DevicePresentationMember) bool {
	if member.DeviceID == "" || strings.TrimSpace(member.DeviceID) != member.DeviceID || strings.Contains(member.DeviceID, ":ep:") ||
		strings.ContainsAny(member.DeviceID, " \t\r\n/\\") || member.Protocol == "" || strings.TrimSpace(member.Protocol) != member.Protocol ||
		member.Protocol != strings.ToLower(member.Protocol) || strings.ContainsAny(member.Protocol, " \t\r\n:/\\") ||
		!strings.HasPrefix(member.DeviceID, member.Protocol+":") || len(member.EndpointFingerprint) != sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(member.EndpointFingerprint)
	return err == nil && len(decoded) == sha256.Size && hex.EncodeToString(decoded) == member.EndpointFingerprint
}

func validDevicePresentationLink(link DevicePresentationLink) bool {
	if !validDevicePresentationMember(link.First) || !validDevicePresentationMember(link.Second) || link.First.DeviceID == link.Second.DeviceID {
		return false
	}
	// Two records claiming the exact same protocol endpoint are conflicting
	// observations. A user may link distinct protocols on a shared host.
	if link.First.Protocol == link.Second.Protocol && link.First.EndpointFingerprint == link.Second.EndpointFingerprint {
		return false
	}
	return true
}

// SanitizeDevicePresentationLinks keeps only valid disjoint pairs and returns
// deterministic ordering. Invalid/duplicate links never become active after
// loading a hand-edited or older state document.
func SanitizeDevicePresentationLinks(links []DevicePresentationLink) []DevicePresentationLink {
	if len(links) == 0 {
		return nil
	}
	out := make([]DevicePresentationLink, 0, len(links))
	seenIDs := make(map[string]bool, len(links)*2)
	for _, link := range links {
		if !validDevicePresentationLink(link) || seenIDs[link.First.DeviceID] || seenIDs[link.Second.DeviceID] {
			continue
		}
		if link.Second.DeviceID < link.First.DeviceID {
			link.First, link.Second = link.Second, link.First
		}
		seenIDs[link.First.DeviceID] = true
		seenIDs[link.Second.DeviceID] = true
		out = append(out, link)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].First.DeviceID < out[j-1].First.DeviceID; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// LinkPresentationDevices records an explicit pair. A stable identity can
// belong to one presentation pair only; callers must confirm both current
// endpoint bindings before invoking this method.
func (st *State) LinkPresentationDevices(first, second DevicePresentationMember) error {
	link := DevicePresentationLink{First: first, Second: second}
	if !validDevicePresentationLink(link) {
		return fmt.Errorf("vínculo inválido o identidades conflictivas")
	}
	for _, existing := range st.DeviceLinks {
		if existing.First.DeviceID == first.DeviceID || existing.Second.DeviceID == first.DeviceID ||
			existing.First.DeviceID == second.DeviceID || existing.Second.DeviceID == second.DeviceID {
			return fmt.Errorf("una identidad ya pertenece a otro vínculo")
		}
	}
	st.DeviceLinks = SanitizeDevicePresentationLinks(append(st.DeviceLinks, link))
	return nil
}

// UnlinkPresentationDevice removes only the presentation pair containing id.
// Registered identities and every other state field remain untouched.
func (st *State) UnlinkPresentationDevice(id string) bool {
	for i, link := range st.DeviceLinks {
		if link.First.DeviceID == id || link.Second.DeviceID == id {
			st.DeviceLinks = append(st.DeviceLinks[:i], st.DeviceLinks[i+1:]...)
			if len(st.DeviceLinks) == 0 {
				st.DeviceLinks = nil
			}
			return true
		}
	}
	return false
}

// PresentationLinkFor returns the stored presentation pair for a stable ID.
func (st State) PresentationLinkFor(id string) (DevicePresentationLink, bool) {
	for _, link := range st.DeviceLinks {
		if link.First.DeviceID == id || link.Second.DeviceID == id {
			return link, true
		}
	}
	return DevicePresentationLink{}, false
}

// Matches verifies both current members against a stored link. A changed
// endpoint, unverified runtime identity, or identity mismatch makes the link
// presentation-pending; it never changes protocol routing.
func (link DevicePresentationLink) Matches(first, second DevicePresentationMember) bool {
	if !validDevicePresentationLink(link) || !validDevicePresentationMember(first) || !validDevicePresentationMember(second) {
		return false
	}
	return link.First == first && link.Second == second || link.First == second && link.Second == first
}

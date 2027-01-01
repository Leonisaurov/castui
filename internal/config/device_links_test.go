package config

import (
	"reflect"
	"testing"
)

func linkedMember(t *testing.T, id, protocol, host string, port int) DevicePresentationMember {
	t.Helper()
	member, err := NewDevicePresentationMember(id, protocol, host, port, true)
	if err != nil {
		t.Fatal(err)
	}
	return member
}

func TestDevicePresentationLinkPersistsAndRevalidatesRediscovery(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	first := linkedMember(t, "cast:stable-a", "cast", "192.0.2.10", 8009)
	second := linkedMember(t, "roku-ecp:stable-b", "roku-ecp", "192.0.2.10", 8060)
	st := State{
		LastDeviceID: "cast:stable-a",
		Devices: []RegisteredDevice{
			{ID: first.DeviceID, DisplayName: "Shared name"},
			{ID: second.DeviceID, DisplayName: "Shared name"},
		},
		AdapterSettings: map[string]map[string]string{"roku-ecp:stable-b": {"timeout_ms": "1200"}},
	}
	if err := st.LinkPresentationDevices(first, second); err != nil {
		t.Fatal(err)
	}
	if err := Save(st); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	link, ok := loaded.PresentationLinkFor(first.DeviceID)
	if !ok || len(loaded.DeviceLinks) != 1 || !link.Matches(first, second) {
		t.Fatalf("link did not survive save/load and exact rediscovery: %+v", loaded.DeviceLinks)
	}
	changedEndpoint := linkedMember(t, first.DeviceID, first.Protocol, "192.0.2.11", 8009)
	if link.Matches(changedEndpoint, second) {
		t.Fatal("changed endpoint silently reactivated an old presentation link")
	}
	unverified, err := NewDevicePresentationMember(first.DeviceID, first.Protocol, "192.0.2.10", 8009, false)
	if err == nil || link.Matches(unverified, second) {
		t.Fatal("unverified rediscovery silently reactivated the presentation link")
	}
}

func TestUnlinkPresentationPairOnlyChangesLinkPreference(t *testing.T) {
	first := linkedMember(t, "cast:stable-a", "cast", "192.0.2.10", 8009)
	second := linkedMember(t, "roku-ecp:stable-b", "roku-ecp", "192.0.2.10", 8060)
	before := State{
		LastDeviceID:     "cast:stable-a",
		Devices:          []RegisteredDevice{{ID: first.DeviceID}, {ID: second.DeviceID}},
		AdapterSettings:  map[string]map[string]string{"roku-ecp:stable-b": {"credential_key_ref": "opaque-test-reference"}},
		RemoteLayouts:    map[string]map[string]string{"roku-ecp:stable-b": {"home": "Inicio"}},
		DeviceAppearance: map[string]DeviceAppearance{first.DeviceID: {VideoArtwork: "off"}},
		AutoAdvance:      boolPointer(true),
	}
	st := before
	if err := st.LinkPresentationDevices(first, second); err != nil {
		t.Fatal(err)
	}
	if !st.UnlinkPresentationDevice(first.DeviceID) || len(st.DeviceLinks) != 0 {
		t.Fatalf("unlink did not remove only the pair: %+v", st.DeviceLinks)
	}
	if st.Devices[0].ID != first.DeviceID || st.Devices[1].ID != second.DeviceID ||
		!reflect.DeepEqual(st.AdapterSettings, before.AdapterSettings) || !reflect.DeepEqual(st.RemoteLayouts, before.RemoteLayouts) ||
		!reflect.DeepEqual(st.DeviceAppearance, before.DeviceAppearance) || st.LastDeviceID != before.LastDeviceID ||
		st.AutoAdvance == nil || *st.AutoAdvance != *before.AutoAdvance {
		t.Fatalf("unlink changed protocol identity or unrelated preferences: %+v", st)
	}
}

func TestPresentationLinkRejectsWeakDuplicateAndConflictingMembers(t *testing.T) {
	stable := linkedMember(t, "cast:stable-a", "cast", "192.0.2.10", 8009)
	other := linkedMember(t, "roku-ecp:stable-b", "roku-ecp", "192.0.2.10", 8060)
	if _, err := NewDevicePresentationMember("roku-ecp:ep:weak", "roku-ecp", "192.0.2.10", 8060, true); err == nil {
		t.Fatal("provisional identity accepted")
	}
	if _, err := NewDevicePresentationMember(other.DeviceID, other.Protocol, "192.0.2.10", 8060, false); err == nil {
		t.Fatal("unverified endpoint accepted")
	}
	if err := (&State{}).LinkPresentationDevices(stable, stable); err == nil {
		t.Fatal("duplicate identity accepted as a pair")
	}
	sameEndpoint := linkedMember(t, "cast:stable-c", "cast", "192.0.2.10", 8009)
	if err := (&State{}).LinkPresentationDevices(stable, sameEndpoint); err == nil {
		t.Fatal("conflicting same-protocol endpoint identities accepted")
	}
	st := State{}
	if err := st.LinkPresentationDevices(stable, other); err != nil {
		t.Fatal(err)
	}
	third := linkedMember(t, "androidtv-remote-v2:stable-c", "androidtv-remote-v2", "192.0.2.10", 6466)
	if err := st.LinkPresentationDevices(other, third); err == nil {
		t.Fatal("identity already in a pair was silently linked again")
	}
	if len(st.DeviceLinks) != 1 || !st.DeviceLinks[0].Matches(stable, other) {
		t.Fatalf("rejected link changed existing preference: %+v", st.DeviceLinks)
	}
}

func TestPresentationLinkRequiresDifferentProtocolsEverywhere(t *testing.T) {
	first := linkedMember(t, "cast:stable-a", "cast", "192.0.2.10", 8009)
	second := linkedMember(t, "cast:stable-b", "cast", "192.0.2.11", 8009)
	link := DevicePresentationLink{First: first, Second: second}
	if err := (&State{}).LinkPresentationDevices(first, second); err == nil {
		t.Fatal("same-protocol identities were accepted as a cross-protocol presentation link")
	}
	if got := SanitizeDevicePresentationLinks([]DevicePresentationLink{link}); len(got) != 0 {
		t.Fatalf("legacy same-protocol link survived sanitization: %+v", got)
	}
	if link.Matches(first, second) {
		t.Fatal("same-protocol link matched current observations")
	}
}

func TestSanitizePresentationLinksDropsCorruptAndOverlappingPairs(t *testing.T) {
	a := linkedMember(t, "cast:a", "cast", "192.0.2.10", 8009)
	b := linkedMember(t, "roku-ecp:b", "roku-ecp", "192.0.2.10", 8060)
	c := linkedMember(t, "androidtv-remote-v2:c", "androidtv-remote-v2", "192.0.2.10", 6466)
	got := SanitizeDevicePresentationLinks([]DevicePresentationLink{
		{First: a, Second: b},
		{First: b, Second: c},
		{First: a, Second: a},
	})
	if len(got) != 1 || !got[0].Matches(a, b) {
		t.Fatalf("sanitized links = %+v, want one disjoint valid pair", got)
	}
}

func boolPointer(value bool) *bool { return &value }

package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/devicesvc"
)

func TestFullSettingsKeyCDistinctFromAlignmentOverlay(t *testing.T) {
	m, _ := newTestModel(t)

	update(t, m, key("C"))
	if m.tab().workspace.mode != workspaceSettings || m.settingsOpen {
		t.Fatalf("C must open the Settings workspace only: mode=%v align=%v", m.tab().workspace.mode, m.settingsOpen)
	}
	v := renderString(m)
	for _, want := range []string{"ajustes", "Apariencia", "Teclas", "Dispositivos", "Alineación", "state.json"} {
		if !strings.Contains(v, want) {
			t.Errorf("full settings view missing %q:\n%s", want, v)
		}
	}
	update(t, m, key("esc"))
	if m.tab().workspace.mode != workspaceCast {
		t.Fatal("esc did not return from Settings to Cast")
	}

	update(t, m, key("o"))
	if !m.settingsOpen || m.fullSettingsOpen {
		t.Fatalf("o must open the alignment overlay only: align=%v full=%v", m.settingsOpen, m.fullSettingsOpen)
	}
	if !strings.Contains(renderString(m), "alineación del contenido") {
		t.Fatalf("alignment overlay view changed unexpectedly:\n%s", renderString(m))
	}
	update(t, m, key("esc"))
}

func TestAutoAdvanceSettingsDefaultsOnAndPersistsOff(t *testing.T) {
	m, _ := newTestModel(t)
	if !m.autoAdvance {
		t.Fatal("legacy/absent preference did not default automatic advance on")
	}
	m.openSettings()
	if !strings.Contains(m.settingsView(), "avance automático de cola") {
		t.Fatal("queue auto-advance is not visible in Settings")
	}
	update(t, m, key(" "))
	if m.autoAdvance {
		t.Fatal("Settings did not turn automatic advance off")
	}
	st, err := config.Load()
	if err != nil || st.AutoAdvance == nil || *st.AutoAdvance {
		t.Fatalf("persisted opt-out = %+v, err=%v", st.AutoAdvance, err)
	}
	restored := New(context.Background(), Options{State: &st})
	defer restored.Shutdown()
	if restored.autoAdvance {
		t.Fatal("explicit opt-out did not restore")
	}
	restored.openSettings()
	update(t, restored, key(" "))
	if !restored.autoAdvance {
		t.Fatal("Settings did not re-enable automatic advance")
	}
}

func TestRegisteredDeviceStatusKeepsUnavailableStateUnknown(t *testing.T) {
	m, _ := newTestModel(t)
	m.fullSettingsTab = fullTabDevices
	m.cfgDevices = []config.RegisteredDevice{{ID: "cast:saved", DisplayName: "Saved TV"}}
	if got := strings.Join(m.fullSettingsRows(120), "\n"); !strings.Contains(got, "no visto; disponibilidad desconocida") {
		t.Fatalf("unseen saved device was not shown as unknown:\n%s", got)
	}
	m.scanning = true
	if got := strings.Join(m.fullSettingsRows(120), "\n"); !strings.Contains(got, "comprobando") {
		t.Fatalf("saved device status did not indicate an active discovery:\n%s", got)
	}
	m.scanning = false
	physical := device.PhysicalDevice{ID: "cast:saved"}
	m.lastScanResults = []device.Device{{PhysicalDevice: &physical}}
	if got := strings.Join(m.fullSettingsRows(120), "\n"); !strings.Contains(got, "visto en esta sesión") {
		t.Fatalf("discovered saved device was not shown as seen:\n%s", got)
	}
}

func TestFullSettingsAppearancePersists(t *testing.T) {
	m, _ := newTestModel(t)
	update(t, m, key("C"))
	if got := m.currentImageBackend(); got != "auto" {
		t.Fatalf("default backend = %q, want auto", got)
	}
	update(t, m, key("right"))
	if got := m.cfgAppearance.ImageBackend; got != "none" {
		t.Fatalf("backend after right == %q, want none", got)
	}
	st, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if st.Appearance.ImageBackend != "none" {
		t.Fatalf("persisted backend = %q, want none", st.Appearance.ImageBackend)
	}
}

func TestFullSettingsVideoArtworkTogglePersistsAndRestores(t *testing.T) {
	m, _ := newTestModel(t)
	update(t, m, key("C"))
	if got := m.currentVideoArtwork(); got != "auto" {
		t.Fatalf("legacy video artwork preference = %q, want auto", got)
	}
	update(t, m, key("down"))
	update(t, m, key("right"))
	if got := m.currentVideoArtwork(); got != "off" {
		t.Fatalf("video artwork setting = %q, want off", got)
	}
	st, err := config.Load()
	if err != nil || st.Appearance.VideoArtwork != "off" {
		t.Fatalf("persisted setting = %+v, err=%v", st.Appearance, err)
	}
	restored := New(context.Background(), Options{State: &st})
	defer restored.Shutdown()
	if got := restored.currentVideoArtwork(); got != "off" {
		t.Fatalf("restored video artwork preference = %q, want off", got)
	}
}

func TestFullSettingsRemoteLayoutPersistsAndRestores(t *testing.T) {
	m, _ := newTestModel(t)
	if got := m.currentRemoteLayout(); got != "physical" {
		t.Fatalf("legacy/default remote layout = %q, want physical", got)
	}
	m.fullSettingsOpen = true
	m.fullSettingsTab = fullTabAppearance
	m.fullSettingsIdx = 2
	m.fullSettingsAdjust(1)
	if got := m.currentRemoteLayout(); got != "compact" {
		t.Fatalf("layout after Settings toggle = %q, want compact", got)
	}
	st, err := config.Load()
	if err != nil || st.Appearance.RemoteLayout != "compact" {
		t.Fatalf("layout did not persist: layout=%q err=%v", st.Appearance.RemoteLayout, err)
	}
	restored := New(context.Background(), Options{State: &st})
	defer restored.Shutdown()
	if got := restored.currentRemoteLayout(); got != "compact" {
		t.Fatalf("reloaded remote layout = %q, want compact", got)
	}
}

func TestFullSettingsRemoteAppsViewPersistsAndRestores(t *testing.T) {
	m, _ := newTestModel(t)
	if got := m.currentRemoteAppsView(); got != "auto" {
		t.Fatalf("legacy/default apps view = %q, want auto", got)
	}
	m.fullSettingsOpen = true
	m.fullSettingsTab = fullTabAppearance
	m.fullSettingsIdx = 3
	m.fullSettingsAdjust(1)
	if got := m.currentRemoteAppsView(); got != "grid" {
		t.Fatalf("apps view after Settings toggle = %q, want grid", got)
	}
	state, err := config.Load()
	if err != nil || state.Appearance.RemoteAppsView != "grid" {
		t.Fatalf("apps view did not persist: view=%q err=%v", state.Appearance.RemoteAppsView, err)
	}
	restored := New(context.Background(), Options{State: &state})
	defer restored.Shutdown()
	if got := restored.currentRemoteAppsView(); got != "grid" {
		t.Fatalf("reloaded apps view = %q, want grid", got)
	}
}

func TestFullSettingsWorkbenchLayoutPersistsAndRestores(t *testing.T) {
	m, _ := newTestModel(t)
	if got := m.currentWorkbenchLayout(); got != "classic" {
		t.Fatalf("legacy/default workbench layout = %q, want classic", got)
	}
	m.fullSettingsOpen = true
	m.fullSettingsTab = fullTabAppearance
	m.fullSettingsIdx = 6
	cmd := m.fullSettingsAdjust(1)
	if cmd != nil || m.currentWorkbenchLayout() != "modular" {
		t.Fatalf("layout switch should persist without starting a command: layout=%q cmd=%t", m.currentWorkbenchLayout(), cmd != nil)
	}
	state, err := config.Load()
	if err != nil || state.Appearance.WorkbenchLayout != "modular" {
		t.Fatalf("workbench setting did not persist: layout=%q err=%v", state.Appearance.WorkbenchLayout, err)
	}
	restored := New(context.Background(), Options{State: &state})
	defer restored.Shutdown()
	if got := restored.currentWorkbenchLayout(); got != "modular" {
		t.Fatalf("reloaded layout = %q, want modular", got)
	}
	restored.fullSettingsTab = fullTabAppearance
	restored.fullSettingsIdx = 6
	restored.fullSettingsAdjust(-1)
	state, err = config.Load()
	if err != nil || state.Appearance.WorkbenchLayout != "classic" {
		t.Fatalf("classic preset restore failed: layout=%q err=%v", state.Appearance.WorkbenchLayout, err)
	}
}

func TestFullSettingsCanToggleRemoteSectionLabels(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := newTestModel(t)
	m.fullSettingsTab = fullTabAppearance
	m.fullSettingsIdx = 7
	if m.cfgAppearance.RemoteSectionLabels {
		t.Fatal("decorative remote group labels should default off")
	}
	if cmd := m.fullSettingsAdjust(1); cmd != nil || !m.cfgAppearance.RemoteSectionLabels {
		t.Fatalf("Appearance setting did not enable remote group labels: cmd=%t labels=%t", cmd != nil, m.cfgAppearance.RemoteSectionLabels)
	}
	loaded, err := config.Load()
	if err != nil || !loaded.Appearance.RemoteSectionLabels {
		t.Fatalf("remote label preference did not persist: labels=%t err=%v", loaded.Appearance.RemoteSectionLabels, err)
	}
	if !strings.Contains(m.fullSettingsView(), "rótulos del mando") {
		t.Fatal("remote label preference is not visible in Appearance settings")
	}
}

func TestFullSettingsCanToggleGalleryDividers(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := newTestModel(t)
	m.fullSettingsTab = fullTabAppearance
	m.fullSettingsIdx = 8
	if m.cfgAppearance.RemoteGalleryDividers {
		t.Fatal("gallery dividers should default off")
	}
	if cmd := m.fullSettingsAdjust(1); cmd != nil || !m.cfgAppearance.RemoteGalleryDividers {
		t.Fatalf("Appearance setting did not enable gallery dividers: cmd=%t enabled=%t", cmd != nil, m.cfgAppearance.RemoteGalleryDividers)
	}
	loaded, err := config.Load()
	if err != nil || !loaded.Appearance.RemoteGalleryDividers {
		t.Fatalf("gallery divider preference did not persist: enabled=%t err=%v", loaded.Appearance.RemoteGalleryDividers, err)
	}
}

func TestFullSettingsKeybindingCaptureConflictAndReset(t *testing.T) {
	m, _ := newTestModel(t)
	update(t, m, key("C"))
	update(t, m, key("2")) // keybindings tab
	if m.fullSettingsTab != fullTabKeybindings {
		t.Fatalf("tab = %d, want keybindings", m.fullSettingsTab)
	}

	// Row 0 is quit (default q): capture a new key.
	update(t, m, key("enter"))
	if !m.fullSettingsCapture {
		t.Fatal("enter on a keybinding row must start key capture")
	}
	update(t, m, key("x"))
	if m.fullSettingsCapture {
		t.Fatal("capture must end after a key")
	}
	if got := m.effectiveKey(config.KeyQuit); got != "x" {
		t.Fatalf("quit key = %q, want x", got)
	}
	st, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if st.Keybindings[config.KeyQuit] != "x" {
		t.Fatalf("persisted quit binding = %q, want x", st.Keybindings[config.KeyQuit])
	}

	// Row 1 is open_remote (default k): binding it to x conflicts with quit.
	update(t, m, key("down"))
	update(t, m, key("enter"))
	update(t, m, key("x"))
	if got := m.effectiveKey(config.KeyOpenRemote); got != "k" {
		t.Fatalf("conflicting binding changed open_remote to %q", got)
	}
	if !strings.Contains(m.fullSettingsErr, "en uso") {
		t.Fatalf("expected conflict error, got %q", m.fullSettingsErr)
	}

	// Back to quit row; backspace resets the override to the default.
	update(t, m, key("up"))
	update(t, m, key("backspace"))
	if got := m.effectiveKey(config.KeyQuit); got != "q" {
		t.Fatalf("quit key after reset = %q, want q", got)
	}
}

func TestFullSettingsRemoteShortcutBindingAndReservedKey(t *testing.T) {
	m, _ := newTestModel(t)
	found := false
	for _, action := range keybindingActions {
		if action == config.KeyRemoteHome {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("remote home shortcut is not exposed in keybinding settings")
	}

	m.applyKeybinding(config.KeyRemoteHome, "d")
	if got := m.effectiveKey(config.KeyRemoteHome); got != "h" || !strings.Contains(m.fullSettingsErr, "reservada") {
		t.Fatalf("reserved remote-navigation key changed the binding: key=%q error=%q", got, m.fullSettingsErr)
	}
	m.applyKeybinding(config.KeyRemoteHome, "H")
	if got := m.effectiveKey(config.KeyRemoteHome); got != "H" {
		t.Fatalf("remote home shortcut = %q, want H", got)
	}
	st, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if st.Keybindings[config.KeyRemoteHome] != "H" {
		t.Fatalf("persisted remote home shortcut = %q, want H", st.Keybindings[config.KeyRemoteHome])
	}
}

func TestFullSettingsExposesSeekBindings(t *testing.T) {
	_, _ = newTestModel(t)
	for _, action := range []string{config.KeySeekBack, config.KeySeekForward, config.KeySeekFineBack, config.KeySeekFineAhead} {
		found := false
		for _, candidate := range keybindingActions {
			if candidate == action {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("seek key action %q missing from Settings", action)
		}
	}
}

func TestFullSettingsDevicesRemovalPersists(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	journal := devicesvc.NewFileCredentialCleanupJournal(t.TempDir())
	svc := devicesvc.New(nil)
	svc.SetCredentialCleanupJournal(journal)
	if err := svc.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	cleanupCalls := 0
	svc.SetCredentialCleanup(func(string) error {
		cleanupCalls++
		return nil
	})
	m := New(context.Background(), Options{
		State: &config.State{Devices: []config.RegisteredDevice{
			{ID: "dev-1", DisplayName: "CastTestReceiver", Model: "Test Cast Model"},
		}},
		Debugf:     func(string, ...any) {},
		DevicesSvc: svc,
	})
	t.Cleanup(func() { m.Shutdown() })
	m.saveConfig()

	update(t, m, key("C"))
	update(t, m, key("3")) // devices tab
	if m.fullSettingsTab != fullTabDevices {
		t.Fatalf("tab = %d, want devices", m.fullSettingsTab)
	}
	if !strings.Contains(renderString(m), "CastTestReceiver") {
		t.Fatalf("registered device missing from settings:\n%s", renderString(m))
	}
	update(t, m, key("x"))
	if len(m.cfgDevices) != 0 {
		t.Fatalf("device not removed: %v", m.cfgDevices)
	}
	st, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Devices) != 0 {
		t.Fatalf("persisted devices = %v, want none", st.Devices)
	}
	if cleanupCalls != 1 {
		t.Fatalf("credential cleanup calls = %d, want 1", cleanupCalls)
	}
	if got, err := journal.Pending(); err != nil || len(got) != 0 {
		t.Fatalf("pending cleanup after forget = %v, %v", got, err)
	}
}

type settingsFailureJournal struct{}

func (settingsFailureJournal) MarkPending(string) error   { return devicesvc.ErrCredentialCleanupJournal }
func (settingsFailureJournal) Pending() ([]string, error) { return nil, nil }
func (settingsFailureJournal) Complete(string) error      { return nil }

func TestFullSettingsRemovalPreservesConfigWhenMarkerCannotBeWritten(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	svc := devicesvc.New(nil)
	svc.SetCredentialCleanupJournal(settingsFailureJournal{})
	if err := svc.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	cleanupCalls := 0
	svc.SetCredentialCleanup(func(string) error {
		cleanupCalls++
		return nil
	})
	m := New(context.Background(), Options{
		State:      &config.State{Devices: []config.RegisteredDevice{{ID: "saved-device", DisplayName: "Fixture"}}},
		Debugf:     func(string, ...any) {},
		DevicesSvc: svc,
	})
	t.Cleanup(func() { m.Shutdown() })
	m.saveConfig()
	update(t, m, key("C"))
	update(t, m, key("3"))
	update(t, m, key("x"))
	if len(m.cfgDevices) != 1 || !strings.Contains(m.fullSettingsErr, "no se pudo borrar") {
		t.Fatalf("failed durable deletion changed settings: devices=%v error=%q", m.cfgDevices, m.fullSettingsErr)
	}
	if cleanupCalls != 0 {
		t.Fatalf("credential cleanup called %d times without marker", cleanupCalls)
	}
	st, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Devices) != 1 {
		t.Fatalf("persisted devices after marker failure = %v", st.Devices)
	}
}

func TestFullSettingsRemovalLeavesDurableWarningForPendingCleanup(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	journal := devicesvc.NewFileCredentialCleanupJournal(t.TempDir())
	svc := devicesvc.New(nil)
	svc.SetCredentialCleanupJournal(journal)
	if err := svc.RecoverCredentialCleanup(); err != nil {
		t.Fatal(err)
	}
	svc.SetCredentialCleanup(func(string) error { return errors.New("private credential backend detail") })
	m := New(context.Background(), Options{
		State:      &config.State{Devices: []config.RegisteredDevice{{ID: "saved-device", DisplayName: "Fixture"}}},
		Debugf:     func(string, ...any) {},
		DevicesSvc: svc,
	})
	t.Cleanup(func() { m.Shutdown() })
	m.saveConfig()
	update(t, m, key("C"))
	update(t, m, key("3"))
	update(t, m, key("x"))
	if len(m.cfgDevices) != 0 || !strings.Contains(m.fullSettingsMsg, "credenciales pendiente") {
		t.Fatalf("pending cleanup was not surfaced: devices=%v message=%q", m.cfgDevices, m.fullSettingsMsg)
	}
	if strings.Contains(m.fullSettingsMsg, "private credential") {
		t.Fatalf("credential backend detail leaked: %q", m.fullSettingsMsg)
	}
	if got, err := journal.Pending(); err != nil || len(got) != 1 || got[0] != "saved-device" {
		t.Fatalf("durable pending cleanup = %v, %v", got, err)
	}
}

func TestFullSettingsAlignmentGroupPersists(t *testing.T) {
	m, _ := newTestModel(t)
	update(t, m, key("C"))
	update(t, m, key("4")) // alignment tab
	if m.fullSettingsTab != fullTabAlignment {
		t.Fatalf("tab = %d, want alignment", m.fullSettingsTab)
	}
	update(t, m, key("right"))
	if m.alignment != config.AlignTopCenter {
		t.Fatalf("alignment = %q, want top-center", m.alignment)
	}
	st, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if st.Alignment != config.AlignTopCenter {
		t.Fatalf("persisted alignment = %q, want top-center", st.Alignment)
	}
}

func TestFullSettingsOpensFromPicker(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := New(context.Background(), Options{
		Devices: []device.Device{{Kind: device.KindCast, Name: "CastTestReceiver", Host: "192.0.2.10", Port: 8009}},
		Debugf:  func(string, ...any) {},
	})
	t.Cleanup(func() { m.Shutdown() })
	if !m.picker {
		t.Fatal("expected picker")
	}
	update(t, m, key("C"))
	if !m.fullSettingsOpen {
		t.Fatal("C in the picker must open full settings")
	}
	update(t, m, key("esc"))
	if m.fullSettingsOpen || !m.picker {
		t.Fatalf("closing full settings must return to picker: open=%v picker=%v", m.fullSettingsOpen, m.picker)
	}
}

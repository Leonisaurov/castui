package tui

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leonisauro/castui/internal/config"
)

func TestBubbleTeaV2TypedInputsAndViewModes(t *testing.T) {
	msg := tea.KeyPressMsg(tea.Key{Code: 'x', Text: "界x"})
	got := keyFromTea(msg)
	if got.Type != tuiKeyRunes || string(got.Runes) != "界x" || got.String() != msg.String() {
		t.Fatalf("typed Unicode input lost: normalized=%+v string=%q original=%q", got, got.String(), msg.String())
	}
	space := keyFromTea(tea.KeyPressMsg(tea.Key{Code: tea.KeySpace, Text: " "}))
	if space.String() != "space" {
		t.Fatalf("v2 space name = %q", space.String())
	}
	ctrl := keyFromTea(tea.KeyPressMsg(tea.Key{Code: 'r', Mod: tea.ModCtrl}))
	if ctrl.String() != "ctrl+r" || ctrl.Type != tuiKeyCtrlR {
		t.Fatalf("v2 ctrl+r = %+v %q", ctrl, ctrl.String())
	}

	for _, tc := range []struct {
		msg    tea.MouseMsg
		action tuiMouseAction
	}{
		{tea.MouseClickMsg(tea.Mouse{X: 2, Y: 3, Button: tea.MouseLeft}), tuiMousePress},
		{tea.MouseMotionMsg(tea.Mouse{X: 4, Y: 5, Button: tea.MouseLeft}), tuiMouseMotion},
		{tea.MouseReleaseMsg(tea.Mouse{X: 6, Y: 7, Button: tea.MouseLeft}), tuiMouseRelease},
		{tea.MouseWheelMsg(tea.Mouse{X: 8, Y: 9, Button: tea.MouseWheelDown}), tuiMouseWheel},
	} {
		if mouseFromTea(tc.msg).Action != tc.action {
			t.Fatalf("mouse event %T mapped to wrong action", tc.msg)
		}
	}

	m, _ := newTestModel(t)
	defer m.Shutdown()
	view := m.View()
	if !view.AltScreen || view.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("v2 view modes: alt-screen=%v mouse=%v", view.AltScreen, view.MouseMode)
	}
}

func TestBubbleTeaV2SpaceReachesRealInteractionHandlers(t *testing.T) {
	press := func(m *Model, code rune, text string) {
		t.Helper()
		_, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: code, Text: text}))
	}
	space := func(m *Model) { press(m, tea.KeySpace, " ") }

	t.Run("browser query retains spaces", func(t *testing.T) {
		m, _ := newTestModel(t)
		defer m.Shutdown()
		dir := t.TempDir()
		for _, name := range []string{"a b.mp4", "ab.mp4"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		m.opts.StartDir = dir
		m.openBrowser(m.tab())
		press(m, 'a', "a")
		space(m)
		press(m, 'b', "b")
		if m.browserQuery != "a b" {
			t.Fatalf("browser query = %q, want %q", m.browserQuery, "a b")
		}
	})

	t.Run("device action space opens selected info", func(t *testing.T) {
		m, _ := newTestModel(t)
		defer m.Shutdown()
		m.picker = true
		m.deviceActionOpen = true
		m.deviceActionList = []deviceAction{{Kind: DeviceActionInfo, Label: "Info", Enabled: true}}
		space(m)
		if m.deviceActionView != 1 {
			t.Fatalf("space selected deviceActionView=%d, want info view 1", m.deviceActionView)
		}
	})

	t.Run("settings space adjusts and captures persisted binding", func(t *testing.T) {
		m, _ := newTestModel(t)
		defer m.Shutdown()
		press(m, 'C', "C")
		before := m.currentImageBackend()
		space(m)
		if after := m.currentImageBackend(); after == before {
			t.Fatalf("space did not adjust Settings value: still %q", after)
		}
		m.fullSettingsTab = fullTabKeybindings
		m.fullSettingsIdx = 0
		press(m, tea.KeyEnter, "")
		if !m.fullSettingsCapture {
			t.Fatal("enter did not enable key capture")
		}
		space(m)
		if got := m.effectiveKey(config.KeyQuit); got != "space" {
			t.Fatalf("captured Space binding = %q, want canonical space", got)
		}
		st, err := config.Load()
		if err != nil || st.Keybindings[config.KeyQuit] != "space" {
			t.Fatalf("persisted Space binding=%q, err=%v", st.Keybindings[config.KeyQuit], err)
		}
	})

	t.Run("legacy persisted literal-space binding remains active", func(t *testing.T) {
		m, _ := newTestModel(t)
		defer m.Shutdown()
		m.cfgKeybindings = map[string]string{config.KeyQuit: " "}
		if got := m.effectiveKey(config.KeyQuit); got != "space" {
			t.Fatalf("legacy binding normalized to %q, want canonical space", got)
		}
		space(m)
		if !m.quitting {
			t.Fatal("real v2 Space did not dispatch the legacy persisted quit binding")
		}
	})
}

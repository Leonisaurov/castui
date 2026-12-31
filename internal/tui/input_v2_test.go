package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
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

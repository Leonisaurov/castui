package tui

import "testing"

func TestIndependentF2EnterActivatesFocusedButton(t *testing.T) {
	m, r := newRokuModel(t)
	m.width, m.height = 40, 18
	update(t, m, key("k"))
	for i := 0; i < 50 && m.remoteFocus != "home"; i++ {
		update(t, m, key("tab"))
	}
	if m.remoteFocus != "home" {
		t.Fatalf("cannot visit Home with Tab: %s", m.remoteFocus)
	}
	before := len(r.calls)
	runCmd(t, update(t, m, key("enter")))
	actual := r.calls[before:]
	t.Logf("focused_button=home user_key=enter actual_remote_commands=%v", actual)
	if len(actual) != 1 || actual[0] != "home" {
		t.Fatal("Enter on Home focus failed to activate the focused button")
	}
}

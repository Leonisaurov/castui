package tui

import (
	"os"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Run this test only from an isolated real PTY. It is skipped in ordinary
// package/CI runs so it never assumes a controlling terminal.
func TestPTYInteractiveResizeAndSettings(t *testing.T) {
	if os.Getenv("CASTUI_PTY_INTERACTION") != "1" {
		t.Skip("requires an explicitly allocated controlling PTY")
	}
	m, _ := newTestModel(t)
	p := tea.NewProgram(m)
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	if m.width != 100 || m.height != 40 {
		t.Fatalf("PTY resize = %dx%d, want 100x40", m.width, m.height)
	}
	if m.tab().workspace.mode != workspaceSettings {
		t.Fatalf("real PTY C key ended in workspace %v, want Settings", m.tab().workspace.mode)
	}
	if !m.quitting {
		t.Fatal("real PTY q key did not quit")
	}
}

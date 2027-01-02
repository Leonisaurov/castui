package tui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/leonisauro/castui/internal/config"
)

func TestModularWorkbenchUsesOneFramePlanWithoutResizeActions(t *testing.T) {
	for _, size := range [][2]int{{100, 40}, {120, 45}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, session := newInlineRemoteModel(t, size[0], size[1])
			m.tab().workspace.mode = workspaceCast
			m.cfgAppearance.WorkbenchLayout = "modular"
			m.browserList = []browserEntry{
				{name: "Paisaje sintetico.mp4", path: "/fixture/Paisaje sintetico.mp4", kind: kindVideo, size: 1024},
				{name: "Carpeta de prueba", path: "/fixture/Carpeta de prueba", dir: true},
			}
			m.browserIdx = 0
			m.tab().mediaTitle = "Paisaje de prueba"
			m.tab().state.Position = 23 * 60 * 1e9
			m.tab().state.Duration = 95 * 60 * 1e9
			session.calls = nil

			content := stripANSI(m.View().Content)
			plan := m.workbench
			if plan == nil || !plan.Active {
				t.Fatalf("modular layout did not activate: plan=%+v", plan)
			}
			if plan.Player.X != 0 || plan.Player.W < 50 || plan.Remote.X <= plan.Player.X || plan.Files.Y <= plan.Player.Y || plan.Files.H < 4 {
				t.Fatalf("unexpected panel regions: %+v", plan)
			}
			if l := m.layout(); l == nil || l.originX != plan.Remote.X || l.originY != plan.Remote.Y {
				t.Fatalf("remote hit geometry differs from the shared frame plan: remote=%+v plan=%+v", l, plan)
			}
			if m.mainSeek == nil || m.mainSeek.lineY < plan.Player.Y || m.mainSeek.lineY >= plan.Player.Y+plan.Player.H {
				t.Fatalf("seek geometry is outside player frame: seek=%+v plan=%+v", m.mainSeek, plan)
			}
			for _, want := range []string{"Paisaje de prueba", "ARCHIVOS", "Paisaje sintetico.mp4"} {
				if !strings.Contains(content, want) {
					t.Fatalf("modular frame missing %q: %q", want, content)
				}
			}
			lines := strings.Split(content, "\n")
			if len(lines) > size[1] {
				t.Fatalf("modular frame has %d rows for %dx%d terminal", len(lines), size[0], size[1])
			}
			for i, line := range lines {
				if got := lipgloss.Width(line); got > size[0] {
					t.Fatalf("row %d has width %d for %dx%d terminal: %q", i, got, size[0], size[1], line)
				}
			}

			// A click on the remote's visible Home cell must route through the
			// published remote child layout and must not act on playback.
			l := m.layout()
			var cell remoteCell
			bodyY := -1
			for _, row := range l.rows {
				for _, candidate := range row.items {
					if candidate.id == "home" {
						cell, bodyY = candidate, row.bodyY
					}
				}
			}
			if bodyY < 0 {
				t.Fatal("modular remote has no visible Home hit geometry")
			}
			remoteX := l.originX + 2 + cell.x0 + (cell.x1-cell.x0)/2
			remoteY := l.originY + 1 + bodyY
			_, cmd := m.Update(mouseToTea(tuiMouseMsg{X: remoteX, Y: remoteY, Action: tuiMousePress, Button: tuiMouseLeft}))
			runCmd(t, cmd)
			if len(session.calls) != 1 || session.calls[0] != "home" || m.tab().seek != nil || m.tab().state.Position != 23*60*1e9 {
				t.Fatalf("remote Home hit affected wrong state: remote=%v seek=%+v position=%s", session.calls, m.tab().seek, m.tab().state.Position)
			}

			session.calls = nil
			_, cmd = m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1] - 1})
			runCmd(t, cmd)
			if len(session.calls) != 0 {
				t.Fatalf("resize dispatched remote command: %v", session.calls)
			}
		})
	}
}

func TestModularWorkbenchFallsBackAtCompactSizesWithoutActions(t *testing.T) {
	for _, size := range [][2]int{{60, 24}, {40, 18}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, session := newInlineRemoteModel(t, size[0], size[1])
			m.tab().workspace.mode = workspaceCast
			m.cfgAppearance.WorkbenchLayout = "modular"
			session.calls = nil
			content := stripANSI(m.View().Content)
			if m.workbench != nil || !strings.Contains(content, "PLAYING") {
				t.Fatalf("compact layout did not fall back to the existing player view: plan=%+v content=%q", m.workbench, content)
			}
			_, cmd := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			runCmd(t, cmd)
			if len(session.calls) != 0 {
				t.Fatalf("compact fallback/resize dispatched remote action: %v", session.calls)
			}
		})
	}
}

func TestModularPresetCanBeSelectedWithoutOpeningRemote(t *testing.T) {
	m, _ := newTestModel(t)
	m.fullSettingsOpen = true
	m.fullSettingsTab = fullTabAppearance
	m.fullSettingsIdx = 6
	m.width, m.height = 100, 40
	if cmd := m.fullSettingsAdjust(1); cmd != nil {
		t.Fatalf("selecting layout started an async operation: %v", cmd)
	}
	if !m.showRemoteInline && m.remoteDeviceID == "" {
		// Selecting a layout is local: it must not open or select a remote.
	} else {
		t.Fatalf("layout preference changed remote session state: inline=%t id=%q", m.showRemoteInline, m.remoteDeviceID)
	}
	if m.currentWorkbenchLayout() != "modular" {
		t.Fatalf("preset was not selected: %q", m.currentWorkbenchLayout())
	}
	if strings.Contains(m.fullSettingsView(), "distribución principal") == false {
		t.Fatal("appearance settings do not expose the layout preset")
	}
	if config.NormalizeWorkbenchLayout("invalid") != "classic" {
		t.Fatal("invalid persisted preset did not fail back to classic")
	}
}

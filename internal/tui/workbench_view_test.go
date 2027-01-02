package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/termimage"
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
			if l := m.layout(); l == nil || l.compact || l.bodyH != config.DefaultWorkbenchPanels().RemoteHeight {
				t.Fatalf("tall modular controller did not use its available height: %+v", l)
			}
			layout := m.layout()
			remoteLines := strings.Split(stripANSI(m.remoteBodyWith(layout, m.tab())), "\n")
			labels := stripANSI(remoteLines[layout.yLabels])
			for _, label := range []string{"PARAR", "VOL", "MUDO", "AUDIO"} {
				if !strings.Contains(labels, label) {
					t.Fatalf("remote control label %q missing or overlapped: %q", label, labels)
				}
			}
			if strings.Contains(labels, "PARARVOL") {
				t.Fatalf("remote stop and volume labels ran together: %q", labels)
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

func TestWorkbenchSeekHitUsesVisibleBarWithInlineRemote(t *testing.T) {
	for _, inline := range []bool{false, true} {
		for _, projected := range []bool{false, true} {
			for _, size := range [][2]int{{100, 30}, {100, 40}, {120, 45}} {
				t.Run(fmt.Sprintf("%dx%d/inline=%t/projected=%t", size[0], size[1], inline, projected), func(t *testing.T) {
					m, _ := newInlineRemoteModel(t, size[0], size[1])
					m.cfgAppearance.WorkbenchLayout = "modular"
					m.showRemoteInline = inline
					tb := m.tab()
					tb.dev.Kind = device.KindCast
					tb.state.PlayerState = "PAUSED"
					tb.state.Duration = 100 * time.Second
					tb.state.Position = 23 * time.Second
					tb.state.PositionProjected = projected
					m.View()
					g := m.mainSeek
					if g == nil || g.lineY < 0 {
						t.Fatalf("visible seek bar has no geometry: %+v", g)
					}
					lines := strings.Split(stripANSI(m.View().Content), "\n")
					if g.lineY >= len(lines) || !strings.Contains(lines[g.lineY], "█") {
						t.Fatalf("seek geometry row %d does not point at rendered bar: row=%q geom=%+v", g.lineY, lines[min(g.lineY, len(lines)-1)], g)
					}
					if tb.seek != nil {
						t.Fatalf("unexpected pending seek before click: %+v", tb.seek)
					}
					x := g.barX0 + (g.barX1-g.barX0)/2
					_, _ = m.Update(mouseToTea(tuiMouseMsg{X: x, Y: g.lineY, Action: tuiMousePress, Button: tuiMouseLeft}))
					if tb.seek == nil || tb.seek.drag == nil {
						t.Fatalf("click on visible F1 bar was swallowed by inline remote: geom=%+v duration=%s capabilities=%+v layout=%+v", g, m.duration(tb), capabilitiesFor(tb), m.layout())
					}
					_, _ = m.Update(mouseToTea(tuiMouseMsg{X: x + 1, Y: g.lineY, Action: tuiMouseRelease, Button: tuiMouseLeft}))
					if tb.seek != nil && tb.seek.drag != nil {
						t.Fatalf("seek drag did not finish on release: %+v", tb.seek)
					}
					// Same-row artwork and margins must not be treated as a press
					// on the seek bar; only a drag begun on the bar may clamp later.
					for _, outside := range []int{4, g.barX0 - 1, g.barX1 + 1} {
						_, _ = m.Update(mouseToTea(tuiMouseMsg{X: outside, Y: g.lineY, Action: tuiMousePress, Button: tuiMouseLeft}))
						if tb.seek != nil && tb.seek.drag != nil {
							t.Fatalf("press outside painted bar x=%d started seek: geom=%+v", outside, g)
						}
					}
					// A nearby detail row is never a seek target.
					_, _ = m.Update(mouseToTea(tuiMouseMsg{X: x, Y: g.lineY - 1, Action: tuiMousePress, Button: tuiMouseLeft}))
					if tb.seek != nil && tb.seek.drag != nil {
						t.Fatal("click on player detail row started a seek drag")
					}
				})
			}
		}
	}
}

func TestWorkbenchHiddenFilesCannotOwnKeyboardOrMouse(t *testing.T) {
	m, session := newInlineRemoteModel(t, 100, 30)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.browserList = []browserEntry{{name: "HiddenTarget.mp4", path: "/fixture/HiddenTarget.mp4", kind: kindVideo}}
	m.browserIdx = 0
	m.tab().workspace.mode = workspaceCast
	m.View()
	// Exercise the production input arbitration with the frame publisher's
	// hidden-panel state, even though this size normally has room after the
	// player-first layout change.
	m.workbench.Files = workbenchRect{}
	m.workbench.FileHits = nil
	if m.workbench == nil || m.workbenchFilesVisible() {
		t.Fatalf("fixture should have no visible files panel: %+v", m.workbench)
	}
	if got := update(t, m, key("ctrl+f")); got != nil || !m.browserOpen || m.workbenchFilesFocus {
		t.Fatalf("Ctrl+F should open the full browser when files do not fit: cmd=%t browser=%t focus=%t", got != nil, m.browserOpen, m.workbenchFilesFocus)
	}
	if got := update(t, m, key("esc")); got != nil || m.browserOpen {
		t.Fatalf("fixture could not close full browser: cmd=%t open=%t", got != nil, m.browserOpen)
	}
	if len(session.calls) != 0 {
		t.Fatalf("hidden file interactions sent remote commands: %v", session.calls)
	}
}

func TestWorkbenchResizeAndModalInvalidateCachedFileHits(t *testing.T) {
	m, session := newInlineRemoteModel(t, 100, 40)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.browserList = []browserEntry{
		{name: "Visible.mp4", path: "/fixture/Visible.mp4", kind: kindVideo},
		{name: "HiddenTarget.mp4", path: "/fixture/HiddenTarget.mp4", kind: kindVideo},
	}
	m.browserIdx = 0
	m.tab().workspace.mode = workspaceCast
	m.View()
	if got := update(t, m, key("ctrl+f")); got != nil || !m.workbenchFilesFocus {
		t.Fatalf("visible panel did not accept focus: cmd=%t focus=%t", got != nil, m.workbenchFilesFocus)
	}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.workbenchFilesFocus {
		t.Fatal("resize retained file focus after invalidating the frame")
	}
	if got := update(t, m, key("enter")); m.tab().q.Len() != 0 {
		t.Fatalf("Enter after resize played hidden row: cmd=%t queue=%d", got != nil, m.tab().q.Len())
	}
	m.height = 40
	m.View()
	hit := m.workbench.FileHits[1]
	m.settingsOpen = true
	_, cmd := m.Update(mouseToTea(tuiMouseMsg{X: hit.X0 + 1, Y: hit.Y, Action: tuiMousePress, Button: tuiMouseLeft}))
	runCmd(t, cmd)
	if m.browserIdx != 0 || m.tab().q.Len() != 0 || len(session.calls) != 0 {
		t.Fatalf("stale file hit leaked through settings modal: idx=%d queue=%d remote=%v", m.browserIdx, m.tab().q.Len(), session.calls)
	}
}

func TestWorkbenchLayoutEditorPreviewCommitCancelAndReset(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, session := newInlineRemoteModel(t, 120, 45)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
	m.tab().workspace.mode = workspaceCast
	m.setWorkbenchPanelFocus(workbenchFocusFiles)
	m.View()
	if got := update(t, m, key("e")); got == nil || !m.layoutEditOpen {
		t.Fatalf("editor did not open and request a clear frame: cmd=%t open=%t", got != nil, m.layoutEditOpen)
	}
	if m.workbenchFilesFocus {
		t.Fatal("entering layout editor retained file focus")
	}
	update(t, m, key("right")) // move the remote to the left in the draft
	if m.layoutEditDraft.RemoteSide != "left" || m.cfgAppearance.WorkbenchPanels.RemoteSide != "right" {
		t.Fatalf("preview mutated saved layout: draft=%+v saved=%+v", m.layoutEditDraft, m.cfgAppearance.WorkbenchPanels)
	}
	if got := update(t, m, key("esc")); got != nil || m.layoutEditOpen || m.cfgAppearance.WorkbenchPanels.RemoteSide != "right" {
		t.Fatalf("cancel changed saved layout: cmd=%t open=%t saved=%+v", got != nil, m.layoutEditOpen, m.cfgAppearance.WorkbenchPanels)
	}
	if got := update(t, m, key("e")); got == nil || !m.layoutEditOpen {
		t.Fatalf("editor did not reopen and request a clear frame: cmd=%t", got != nil)
	}
	update(t, m, key("right"))
	update(t, m, key("tab"))
	update(t, m, key("right"))
	update(t, m, key("tab"))
	update(t, m, key("right")) // taller remote draft
	update(t, m, key("tab"))
	update(t, m, key("right")) // taller files panel draft
	if got := update(t, m, key("c")); got != nil || m.layoutEditOpen {
		t.Fatalf("confirm failed: cmd=%t open=%t err=%q", got != nil, m.layoutEditOpen, m.layoutEditErr)
	}
	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Appearance.WorkbenchPanels.RemoteSide != "left" || loaded.Appearance.WorkbenchPanels.RemoteWidth != 34 || loaded.Appearance.WorkbenchPanels.RemoteHeight != 23 || loaded.Appearance.WorkbenchPanels.FilesHeight != 11 {
		t.Fatalf("confirmed layout was not persisted: %+v", loaded.Appearance.WorkbenchPanels)
	}
	m.View()
	if m.workbench == nil || m.workbench.Remote.X != 0 || m.workbench.Player.X <= m.workbench.Remote.X || m.workbench.Files.Y >= m.workbench.Remote.Y+m.workbench.Remote.H {
		t.Fatalf("moved/resized preview did not affect shared frame geometry: %+v", m.workbench)
	}
	m.layoutEditOpen = true
	m.layoutEditDraft = config.NormalizeWorkbenchPanels(m.cfgAppearance.WorkbenchPanels)
	m.layoutEditSelected = 4
	update(t, m, key("enter"))
	if got := update(t, m, key("c")); got != nil || m.layoutEditOpen {
		t.Fatalf("hide-files confirmation failed: cmd=%t err=%q", got != nil, m.layoutEditErr)
	}
	m.View()
	if m.workbench.Files.H != 0 || m.workbenchFilesVisible() || m.workbenchFilesFocus {
		t.Fatalf("hidden files retained a visible/focusable region: %+v focus=%t", m.workbench, m.workbenchFilesFocus)
	}
	if got := update(t, m, key("ctrl+f")); got != nil || !m.browserOpen || m.workbenchFilesFocus {
		t.Fatalf("hidden files did not fall back to full browser: cmd=%t browser=%t focus=%t", got != nil, m.browserOpen, m.workbenchFilesFocus)
	}
	m.browserOpen = false
	m.layoutEditOpen = true
	m.layoutEditDraft = config.NormalizeWorkbenchPanels(m.cfgAppearance.WorkbenchPanels)
	m.layoutEditSelected = 5
	update(t, m, key("enter"))
	update(t, m, key("c"))
	m.View()
	if m.workbench.Remote.W != 0 || m.workbenchRemoteVisible() {
		t.Fatalf("hidden remote still owns geometry or input: %+v", m.workbench)
	}
	if len(session.calls) != 0 {
		t.Fatalf("editing layout issued remote actions: %v", session.calls)
	}
	m.layoutEditOpen = true
	m.layoutEditDraft = config.DefaultWorkbenchPanels()
	m.layoutEditSelected = 0
	for i := 0; i < 4; i++ {
		update(t, m, key("tab"))
	}
	update(t, m, key("enter"))
	if !m.layoutEditDraft.HideFiles {
		t.Fatal("Enter did not toggle the selected visibility option in draft")
	}
	update(t, m, key("r"))
	if m.layoutEditDraft != config.DefaultWorkbenchPanels() {
		t.Fatalf("reset did not restore the built-in arrangement: %+v", m.layoutEditDraft)
	}
	update(t, m, key("esc"))
	if len(session.calls) != 0 {
		t.Fatalf("preview/reset/cancel issued remote actions: %v", session.calls)
	}
}

func TestWorkbenchLayoutEditorMouseMovesAndResizesDraftOnly(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, session := newInlineRemoteModel(t, 120, 45)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
	m.tab().workspace.mode = workspaceCast
	update(t, m, key("e"))
	m.View()

	dragLabel := func(label string, dx, dy int) {
		t.Helper()
		x, y := workbenchEditorPoint(t, m, label)
		if got := update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMousePress, Button: tuiMouseLeft}); got != nil {
			t.Fatalf("mouse down for %q created a command", label)
		}
		if m.layoutEditDrag == nil {
			t.Fatalf("visible control %q did not start editor drag", label)
		}
		if got := update(t, m, tuiMouseMsg{X: x + dx, Y: y + dy, Action: tuiMouseMotion, Button: tuiMouseLeft}); got != nil {
			t.Fatalf("drag motion for %q created a command", label)
		}
		if got := update(t, m, tuiMouseMsg{X: x + dx, Y: y + dy, Action: tuiMouseRelease, Button: tuiMouseLeft}); got != nil {
			t.Fatalf("drag release for %q created a command", label)
		}
	}

	dragLabel("Mando:", -5, 0)
	if m.layoutEditDraft.RemoteSide != "left" {
		t.Fatalf("dragging the move handle left did not move the remote: %+v", m.layoutEditDraft)
	}
	dragLabel("Mando:", 5, 0)
	if m.layoutEditDraft.RemoteSide != "right" {
		t.Fatalf("dragging the move handle right did not move the remote: %+v", m.layoutEditDraft)
	}
	dragLabel("Ancho del mando:", -4, 0)
	if m.layoutEditDraft.RemoteWidth != config.DefaultWorkbenchPanels().RemoteWidth+scaleWorkbenchDragDelta(4, m.width, min(132, max(34, m.width-12))) {
		t.Fatalf("horizontal resize did not update remote width: %+v", m.layoutEditDraft)
	}
	dragLabel("Alto del mando:", 0, 1)
	if m.layoutEditDraft.RemoteHeight != config.DefaultWorkbenchPanels().RemoteHeight+scaleWorkbenchDragDelta(1, m.height, min(22, max(5, (m.height-12)/2))) {
		t.Fatalf("vertical resize did not update remote height: %+v", m.layoutEditDraft)
	}
	dragLabel("Alto de archivos:", 0, -1)
	if m.layoutEditDraft.FilesHeight != config.DefaultWorkbenchPanels().FilesHeight-scaleWorkbenchDragDelta(1, m.height, min(22, max(5, (m.height-12)/2))) {
		t.Fatalf("file-panel resize did not update its height: %+v", m.layoutEditDraft)
	}

	x, y := workbenchEditorPoint(t, m, "Panel de archivos:")
	update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMousePress, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMouseRelease, Button: tuiMouseLeft})
	if !m.layoutEditDraft.HideFiles {
		t.Fatal("primary click on visible checkbox did not toggle the draft")
	}

	before := m.layoutEditDraft
	for _, button := range []tuiMouseButton{tuiMouseRight, tuiMouseMiddle} {
		update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMousePress, Button: button})
		update(t, m, tuiMouseMsg{X: x + 8, Y: y, Action: tuiMouseMotion, Button: button})
		update(t, m, tuiMouseMsg{X: x + 8, Y: y, Action: tuiMouseRelease, Button: button})
	}
	update(t, m, tuiMouseMsg{X: 119, Y: 44, Action: tuiMousePress, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: 118, Y: 43, Action: tuiMouseMotion, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: 118, Y: 43, Action: tuiMouseRelease, Button: tuiMouseLeft})
	if m.layoutEditDraft != before {
		t.Fatalf("non-primary or outside drag changed draft: before=%+v after=%+v", before, m.layoutEditDraft)
	}
	resetX, resetY := workbenchEditorPoint(t, m, "[r] Restablecer")
	update(t, m, tuiMouseMsg{X: resetX, Y: resetY, Action: tuiMousePress, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: resetX, Y: resetY, Action: tuiMouseRelease, Button: tuiMouseLeft})
	if m.layoutEditDraft != config.DefaultWorkbenchPanels() {
		t.Fatalf("mouse reset did not restore the built-in draft: %+v", m.layoutEditDraft)
	}
	if m.cfgAppearance.WorkbenchPanels != config.DefaultWorkbenchPanels() {
		t.Fatalf("mouse preview persisted before confirm: %+v", m.cfgAppearance.WorkbenchPanels)
	}
	if len(session.calls) != 0 {
		t.Fatalf("editor mouse input sent remote actions: %v", session.calls)
	}
	dragX, dragY := workbenchEditorPoint(t, m, "Ancho del mando:")
	update(t, m, tuiMouseMsg{X: dragX, Y: dragY, Action: tuiMousePress, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: dragX + 4, Y: dragY, Action: tuiMouseMotion, Button: tuiMouseLeft})
	if m.layoutEditDrag == nil {
		t.Fatal("fixture did not retain pointer capture before Escape")
	}
	if got := update(t, m, key("esc")); got != nil || m.layoutEditOpen || m.cfgAppearance.WorkbenchPanels != config.DefaultWorkbenchPanels() {
		t.Fatalf("Escape failed to discard mouse draft: cmd=%t open=%t saved=%+v", got != nil, m.layoutEditOpen, m.cfgAppearance.WorkbenchPanels)
	}
	if m.layoutEditDrag != nil {
		t.Fatal("Escape retained pointer capture")
	}
	// A release arriving after cancellation is inert.
	update(t, m, tuiMouseMsg{X: dragX + 12, Y: dragY + 4, Action: tuiMouseRelease, Button: tuiMouseLeft})
	if len(session.calls) != 0 {
		t.Fatalf("late release reached remote: %v", session.calls)
	}
	update(t, m, key("e"))
	cancelX, cancelY := workbenchEditorPoint(t, m, "[Esc] Cancelar")
	if selected, ok := m.layoutEditorControlAt(cancelX, cancelY); !ok || selected != 9 {
		t.Fatalf("visible cancel button hit mismatch: point=%d,%d selected=%d ok=%t frame=%q", cancelX, cancelY, selected, ok, stripANSI(m.workbenchLayoutEditorView()))
	}
	update(t, m, tuiMouseMsg{X: cancelX, Y: cancelY, Action: tuiMousePress, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: cancelX, Y: cancelY, Action: tuiMouseRelease, Button: tuiMouseLeft})
	if m.layoutEditOpen || m.cfgAppearance.WorkbenchPanels != config.DefaultWorkbenchPanels() {
		t.Fatalf("mouse cancel did not discard preview: open=%t saved=%+v", m.layoutEditOpen, m.cfgAppearance.WorkbenchPanels)
	}
}

func TestWorkbenchLayoutEditorResizeCancelsPointerCaptureAndConfirmPersists(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, session := newInlineRemoteModel(t, 120, 45)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
	m.tab().workspace.mode = workspaceCast
	update(t, m, key("e"))
	x, y := workbenchEditorPoint(t, m, "Ancho del mando:")
	update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMousePress, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: x + 3, Y: y, Action: tuiMouseMotion, Button: tuiMouseLeft})
	wantDraft := m.layoutEditDraft
	if wantDraft.RemoteWidth == config.DefaultWorkbenchPanels().RemoteWidth {
		t.Fatal("fixture drag did not change draft")
	}
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 12})
	if m.layoutEditDrag != nil {
		t.Fatal("resize retained stale pointer capture")
	}
	update(t, m, tuiMouseMsg{X: x + 40, Y: y, Action: tuiMouseRelease, Button: tuiMouseLeft})
	if m.layoutEditDraft != wantDraft || m.cfgAppearance.WorkbenchPanels != config.DefaultWorkbenchPanels() {
		t.Fatalf("late release after resize changed draft or saved config: draft=%+v want=%+v saved=%+v", m.layoutEditDraft, wantDraft, m.cfgAppearance.WorkbenchPanels)
	}
	if len(session.calls) != 0 {
		t.Fatalf("resize/cancelled pointer capture sent remote actions: %v", session.calls)
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 45})
	saveX, saveY := workbenchEditorPoint(t, m, "[c] Guardar")
	if selected, ok := m.layoutEditorControlAt(saveX, saveY); !ok || selected != 8 {
		t.Fatalf("visible save button hit mismatch: point=%d,%d selected=%d ok=%t frame=%q", saveX, saveY, selected, ok, stripANSI(m.workbenchLayoutEditorView()))
	}
	update(t, m, tuiMouseMsg{X: saveX, Y: saveY, Action: tuiMousePress, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: saveX, Y: saveY, Action: tuiMouseRelease, Button: tuiMouseLeft})
	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if m.layoutEditOpen || loaded.Appearance.WorkbenchPanels != wantDraft {
		t.Fatalf("confirm did not persist preview: open=%t got=%+v want=%+v", m.layoutEditOpen, loaded.Appearance.WorkbenchPanels, wantDraft)
	}
	m.View()
	if m.workbench == nil || m.workbench.Remote.W != wantDraft.RemoteWidth+6 || m.workbench.Remote.H != wantDraft.RemoteHeight+2 || m.workbench.Files.H > wantDraft.FilesHeight {
		t.Fatalf("confirmed preview geometry did not match the live frame plan: plan=%+v draft=%+v", m.workbench, wantDraft)
	}
}

func workbenchEditorPoint(t *testing.T, m *Model, label string) (int, int) {
	t.Helper()
	lines := strings.Split(stripANSI(m.workbenchLayoutEditorView()), "\n")
	for y, line := range lines {
		if i := strings.Index(line, label); i >= 0 {
			return lipgloss.Width(line[:i]) + 1, y
		}
	}
	t.Fatalf("editor did not render control %q: %q", label, strings.Join(lines, "\n"))
	return 0, 0
}

func TestWorkbenchLayoutEditorSmallResizeKeepsCancelVisible(t *testing.T) {
	for _, size := range [][2]int{{48, 16}, {60, 17}, {40, 18}, {30, 12}, {20, 10}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, session := newInlineRemoteModel(t, 120, 45)
			m.cfgAppearance.WorkbenchLayout = "modular"
			m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
			m.tab().workspace.mode = workspaceCast
			m.View()
			update(t, m, key("e"))
			update(t, m, key("right"))
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			content := stripANSI(m.View().Content)
			lines := strings.Split(content, "\n")
			if len(lines) > size[1] {
				t.Fatalf("small editor emitted %d rows for %dx%d", len(lines), size[0], size[1])
			}
			visibleExit := false
			for row, line := range lines {
				if lipgloss.Width(line) > size[0] {
					t.Fatalf("small editor row %d is %d cells for %dx%d: %q", row, lipgloss.Width(line), size[0], size[1], line)
				}
				if strings.Contains(strings.ToLower(line), "esc") && strings.Contains(strings.ToLower(line), "cancel") {
					visibleExit = true
				}
			}
			if !visibleExit {
				t.Fatalf("small editor has no visible cancel instruction: %q", content)
			}
			before := m.layoutEditDraft
			update(t, m, key("right")) // controls hidden at this size must not mutate draft state
			if m.layoutEditDraft != before {
				t.Fatalf("tiny editor accepted invisible edit: before=%+v after=%+v", before, m.layoutEditDraft)
			}
			if got := update(t, m, key("esc")); got != nil || m.layoutEditOpen {
				t.Fatalf("visible Esc did not cancel tiny editor: cmd=%t open=%t", got != nil, m.layoutEditOpen)
			}
			if len(session.calls) != 0 {
				t.Fatalf("small editor resize/input sent remote calls: %v", session.calls)
			}
		})
	}
}

func TestWorkbenchLayoutEditorDragReturningToOriginRestoresDraft(t *testing.T) {
	for _, tc := range []struct {
		label  string
		dx, dy int
	}{
		{"Mando:", -5, 0},
		{"Ancho del mando:", 4, 0},
		{"Alto del mando:", 0, 4},
		{"Alto de archivos:", 0, 4},
	} {
		t.Run(tc.label, func(t *testing.T) {
			m, session := newInlineRemoteModel(t, 120, 45)
			m.cfgAppearance.WorkbenchLayout = "modular"
			m.layoutEditOpen = true
			start := config.DefaultWorkbenchPanels()
			m.layoutEditDraft = start
			x, y := workbenchEditorPoint(t, m, tc.label)
			update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMousePress, Button: tuiMouseLeft})
			update(t, m, tuiMouseMsg{X: x + tc.dx, Y: y + tc.dy, Action: tuiMouseMotion, Button: tuiMouseLeft})
			if m.layoutEditDraft == start {
				t.Fatal("fixture motion did not change draft")
			}
			update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMouseMotion, Button: tuiMouseLeft})
			if m.layoutEditDraft != start {
				t.Fatalf("returning to pointer-down position did not restore snapshot: got=%+v want=%+v", m.layoutEditDraft, start)
			}
			if m.layoutEditDrag == nil || !m.layoutEditDrag.Moved {
				t.Fatal("returning to origin incorrectly converted drag into a click")
			}
			update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMouseRelease, Button: tuiMouseLeft})
			if m.layoutEditDraft != start || m.cfgAppearance.WorkbenchPanels != (config.WorkbenchPanels{}) {
				t.Fatalf("origin release changed or persisted layout: draft=%+v saved=%+v", m.layoutEditDraft, m.cfgAppearance.WorkbenchPanels)
			}
			if len(session.calls) != 0 {
				t.Fatalf("layout drag sent remote commands: %v", session.calls)
			}
		})
	}
}

func TestWorkbenchLayoutEditorCrossingMoveNeutralReturnsToStart(t *testing.T) {
	m, _ := newInlineRemoteModel(t, 120, 45)
	m.layoutEditOpen = true
	start := config.DefaultWorkbenchPanels()
	x, y := workbenchEditorPoint(t, m, "Mando:")
	update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMousePress, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: x - 5, Y: y, Action: tuiMouseMotion, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: x + 1, Y: y, Action: tuiMouseMotion, Button: tuiMouseLeft})
	if m.layoutEditDraft.RemoteSide != start.RemoteSide {
		t.Fatalf("neutral zone did not restore original side: got=%q want=%q", m.layoutEditDraft.RemoteSide, start.RemoteSide)
	}
	update(t, m, tuiMouseMsg{X: x + 1, Y: y, Action: tuiMouseRelease, Button: tuiMouseLeft})
	if m.layoutEditDraft != start {
		t.Fatalf("release in neutral zone retained prior side: got=%+v want=%+v", m.layoutEditDraft, start)
	}
}

func TestWorkbenchLayoutEditorLostButtonCancelsDrag(t *testing.T) {
	m, session := newInlineRemoteModel(t, 120, 45)
	m.layoutEditOpen = true
	start := config.DefaultWorkbenchPanels()
	x, y := workbenchEditorPoint(t, m, "Ancho del mando:")
	update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMousePress, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: x + 6, Y: y, Action: tuiMouseMotion, Button: tuiMouseLeft})
	if m.layoutEditDraft == start {
		t.Fatal("fixture drag did not change draft")
	}
	update(t, m, tuiMouseMsg{X: x + 6, Y: y, Action: tuiMouseMotion, Button: tuiMouseButton(0)})
	if m.layoutEditDrag != nil || m.layoutEditDraft != start {
		t.Fatalf("lost button did not cancel capture and restore snapshot: drag=%+v draft=%+v", m.layoutEditDrag, m.layoutEditDraft)
	}
	update(t, m, tuiMouseMsg{X: x + 8, Y: y, Action: tuiMouseRelease, Button: tuiMouseLeft})
	if m.layoutEditDraft != start || len(session.calls) != 0 {
		t.Fatalf("late release mutated layout or reached device: draft=%+v remote=%v", m.layoutEditDraft, session.calls)
	}
}

func TestWorkbenchLayoutEditorPreviewMatchesSharedColumnPlan(t *testing.T) {
	for _, size := range [][2]int{{60, 24}, {100, 40}, {160, 50}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, _ := newInlineRemoteModel(t, size[0], size[1])
			m.tab().workspace.mode = workspaceCast
			m.cfgAppearance.WorkbenchLayout = "modular"
			m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
			m.View()
			m.layoutEditOpen = true
			m.layoutEditDraft = config.DefaultWorkbenchPanels()
			preview := stripANSI(m.workbenchLayoutEditorView())
			if size[0] < 100 || size[1] < 30 {
				schematic := strings.Join(m.workbenchLayoutEditorPreview(m.layoutEditDraft), "\n")
				if !strings.Contains(preview, "VISTA ACTUAL") || !strings.Contains(schematic, "REPRODUCTOR") || strings.Contains(schematic, "[W]") || strings.Contains(schematic, "[R]") || strings.Contains(schematic, "[F]") {
					t.Fatalf("compact preview claimed unavailable modular panels or handles: %q", preview)
				}
				return
			}
			if !strings.Contains(preview, "REPRODUCTOR") || !strings.Contains(preview, "MANDO") || !strings.Contains(preview, "ARCHIVOS") {
				t.Fatalf("schematic is missing an available panel: %q", preview)
			}
			actual := workbenchColumnPlan(size[0], m.layoutEditDraft)
			want := workbenchColumnPlan(size[0], m.layoutEditDraft)
			if actual != want || actual.RemoteX <= actual.PlayerX {
				t.Fatalf("shared plan has incorrect default geometry: %+v", actual)
			}
			lines := strings.Split(stripANSI(m.workbenchLayoutEditorView()), "\n")
			for _, control := range []string{"[r] Restablecer", "[c] Guardar", "[Esc] Cancelar"} {
				if !strings.Contains(strings.Join(lines, "\n"), control) {
					t.Fatalf("active editor clipped required control %q at %dx%d: %q", control, size[0], size[1], strings.Join(lines, "\n"))
				}
			}
			for row, line := range lines {
				if lipgloss.Width(line) > size[0] {
					t.Fatalf("preview row %d overflows %dx%d: width=%d %q", row, size[0], size[1], lipgloss.Width(line), line)
				}
			}
		})
	}
}

func TestWorkbenchEditorResizeShowsActualFallbackUntilWideAgain(t *testing.T) {
	for _, size := range [][2]int{{60, 24}, {80, 28}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, session := newInlineRemoteModel(t, 120, 45)
			m.tab().workspace.mode = workspaceCast
			m.cfgAppearance.WorkbenchLayout = "modular"
			m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
			m.View()
			if !m.modularWorkbenchEnabled() || m.workbench == nil || !m.workbench.Active {
				t.Fatal("wide fixture did not begin in the active modular layout")
			}
			m.layoutEditOpen = true
			m.layoutEditDraft = config.DefaultWorkbenchPanels()
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			content := stripANSI(m.View().Content)
			if !strings.Contains(content, "VISTA ACTUAL") || !strings.Contains(content, "modo clásico; modular al ampliar") {
				t.Fatalf("resized editor described a future layout as effective at %dx%d: %q", size[0], size[1], content)
			}
			schematic := strings.Join(m.workbenchLayoutEditorPreview(m.layoutEditDraft), "\n")
			if strings.Contains(schematic, "[W]") || strings.Contains(schematic, "[R]") || strings.Contains(schematic, "[F]") {
				t.Fatalf("fallback schematic exposed handles for hidden panels at %dx%d: %q", size[0], size[1], schematic)
			}
			m.layoutEditOpen = false
			m.cfgAppearance.WorkbenchPanels = config.NormalizeWorkbenchPanels(m.layoutEditDraft)
			content = stripANSI(m.View().Content)
			if m.workbench != nil || strings.Contains(content, "ARCHIVOS") {
				t.Fatalf("runtime did not use the same compact fallback at %dx%d: plan=%+v content=%q", size[0], size[1], m.workbench, content)
			}
			if len(session.calls) != 0 {
				t.Fatalf("resize/fallback sent remote actions: %v", session.calls)
			}
		})
	}
}

func previewHandlePoint(t *testing.T, m *Model, handle string) (int, int) {
	t.Helper()
	lines := strings.Split(stripANSI(m.workbenchLayoutEditorView()), "\n")
	preview := -1
	for i, line := range lines {
		if strings.Contains(line, "VISTA PREVIA · esquema modular") {
			preview = i + 1
			break
		}
	}
	for y := preview; y >= 0 && y < len(lines); y++ {
		if i := strings.Index(lines[y], handle); i >= 0 {
			return lipgloss.Width(lines[y][:i]), y
		}
	}
	t.Fatalf("preview handle %q is not visible: %q", handle, strings.Join(lines, "\n"))
	return 0, 0
}

func TestWorkbenchWidthHandleTracksSharedEdgeForBothRemoteSides(t *testing.T) {
	for _, side := range []string{"right", "left"} {
		t.Run(side, func(t *testing.T) {
			m, session := newInlineRemoteModel(t, 120, 45)
			m.tab().workspace.mode = workspaceCast
			m.cfgAppearance.WorkbenchLayout = "modular"
			m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
			m.View()
			m.layoutEditOpen = true
			start := config.DefaultWorkbenchPanels()
			start.RemoteSide = side
			m.layoutEditDraft = start
			x0, y := previewHandlePoint(t, m, "[W]")
			dx := -6
			if side == "left" {
				dx = 6
			}
			update(t, m, tuiMouseMsg{X: x0, Y: y, Action: tuiMousePress, Button: tuiMouseLeft})
			update(t, m, tuiMouseMsg{X: x0 + dx, Y: y, Action: tuiMouseMotion, Button: tuiMouseLeft})
			if m.layoutEditDraft.RemoteWidth <= start.RemoteWidth {
				t.Fatalf("drag toward the remote's outside edge did not grow it: side=%s start=%d got=%d", side, start.RemoteWidth, m.layoutEditDraft.RemoteWidth)
			}
			x1, _ := previewHandlePoint(t, m, "[W]")
			if side == "right" && x1 >= x0 || side == "left" && x1 <= x0 {
				t.Fatalf("shared edge did not follow pointer direction: side=%s handle=%d→%d pointer delta=%d", side, x0, x1, dx)
			}
			update(t, m, tuiMouseMsg{X: x0 + dx, Y: y, Action: tuiMouseRelease, Button: tuiMouseLeft})
			if m.cfgAppearance.WorkbenchPanels != config.DefaultWorkbenchPanels() || len(session.calls) != 0 {
				t.Fatalf("draft drag persisted or controlled receiver: saved=%+v commands=%v", m.cfgAppearance.WorkbenchPanels, session.calls)
			}
		})
	}
}

func TestWorkbenchRemoteHeightDragDoesNotResizePlayerPreview(t *testing.T) {
	m, session := newInlineRemoteModel(t, 120, 45)
	m.tab().workspace.mode = workspaceCast
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
	m.View()
	m.layoutEditOpen = true
	m.layoutEditDraft = config.DefaultWorkbenchPanels()
	_, playerY := previewHandlePoint(t, m, "REPRODUCTOR")
	x, y := previewHandlePoint(t, m, "[R]")
	update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMousePress, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: x, Y: y + 2, Action: tuiMouseMotion, Button: tuiMouseLeft})
	if m.layoutEditDraft.RemoteHeight <= config.DefaultWorkbenchPanels().RemoteHeight {
		t.Fatalf("remote bottom-edge drag did not grow remote height: %+v", m.layoutEditDraft)
	}
	_, playerYAfter := previewHandlePoint(t, m, "REPRODUCTOR")
	if playerYAfter != playerY {
		t.Fatalf("remote height drag moved player panel: y=%d→%d", playerY, playerYAfter)
	}
	update(t, m, tuiMouseMsg{X: x, Y: y + 2, Action: tuiMouseRelease, Button: tuiMouseLeft})
	if len(session.calls) != 0 {
		t.Fatalf("remote height preview sent commands: %v", session.calls)
	}
}

func TestWorkbenchAppsEditorPersistsPlacementAndWidth(t *testing.T) {
	m, session := newInlineRemoteModel(t, 120, 45)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.tab().workspace.mode = workspaceCast
	m.layoutEditOpen = true
	m.layoutEditDraft = config.DefaultWorkbenchPanels()
	for i := 0; i < 6; i++ {
		update(t, m, key("down"))
	}
	if m.layoutEditSelected != 6 {
		t.Fatalf("Apps row selected %d, want 6", m.layoutEditSelected)
	}
	update(t, m, key("enter"))
	update(t, m, key("ctrl+right"))
	if m.layoutEditDraft.AppsSide != "right" || m.layoutEditDraft.AppsWidth != config.DefaultWorkbenchPanels().AppsWidth+2 {
		t.Fatalf("Apps draft placement/width = %+v", m.layoutEditDraft)
	}
	if len(session.calls) != 0 {
		t.Fatalf("layout editor sent remote actions: %v", session.calls)
	}
	update(t, m, key("c"))
	if m.layoutEditOpen || m.cfgAppearance.WorkbenchPanels.AppsSide != "right" || m.cfgAppearance.WorkbenchPanels.AppsWidth != config.DefaultWorkbenchPanels().AppsWidth+2 {
		t.Fatalf("Apps layout did not persist on explicit confirm: open=%t panels=%+v", m.layoutEditOpen, m.cfgAppearance.WorkbenchPanels)
	}
	_ = m.View()
	if !m.workbenchAppsVisible() || m.workbench.Apps.W <= 0 {
		t.Fatalf("Apps panel is not in the effective frame: %+v", m.workbench)
	}
}

func TestWorkbenchAppsUseStableIdentityAndExplicitLaunch(t *testing.T) {
	m, session := newInlineRemoteModel(t, 120, 45)
	session.extra = append(session.extra, remote.CmdLaunchApp)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
	m.cfgAppearance.WorkbenchPanels.AppsSide = "right"
	m.tab().workspace.mode = workspaceCast
	m.remoteAppList = []remote.App{{ID: "a1", Name: "Canal"}, {ID: "b2", Name: "Canal"}, {ID: "c3", Name: "Música"}}
	m.remoteAppLoaded = true
	m.remoteAppDeviceID = m.remoteDeviceID
	m.remoteAppProtocol = m.remoteProvider()
	m.remoteAppTargetEndpoint = m.remoteAppEndpoint()
	m.workbenchAppsID = "a1"
	_ = m.View()
	if !m.workbenchAppsVisible() || len(m.workbench.AppHits) != len(m.remoteAppList) {
		t.Fatalf("visible app rows/hits mismatch: frame=%+v hits=%+v", m.workbench, m.workbench.AppHits)
	}
	m.setWorkbenchPanelFocus(workbenchFocusApps)
	if cmd := update(t, m, key("down")); cmd != nil || m.workbenchAppsID != "b2" || len(session.calls) != 0 {
		t.Fatalf("selection navigation launched or chose wrong duplicate-name app: id=%q cmd=%t calls=%v", m.workbenchAppsID, cmd != nil, session.calls)
	}
	cmd := update(t, m, key("enter"))
	if cmd == nil {
		t.Fatal("explicit Enter did not produce app launch")
	}
	update(t, m, cmd())
	if len(session.calls) != 1 || session.calls[0] != string(remote.CmdLaunchApp) || len(session.args) != 1 || session.args[0] != "b2" {
		t.Fatalf("duplicate-name app did not launch exact ID once: calls=%v args=%v", session.calls, session.args)
	}
}

func TestWorkbenchFocusTransferCannotLaunchOtherPanelApp(t *testing.T) {
	for _, transfer := range []string{"file-click", "ctrl-f"} {
		t.Run(transfer, func(t *testing.T) {
			m, session := newInlineRemoteModel(t, 120, 45)
			session.extra = append(session.extra, remote.CmdLaunchApp)
			m.cfgAppearance.WorkbenchLayout = "modular"
			m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
			m.cfgAppearance.WorkbenchPanels.AppsSide = "right"
			m.tab().workspace.mode = workspaceCast
			m.browserList = []browserEntry{{name: "Folder", path: t.TempDir(), kind: kindDir}}
			m.remoteAppList = []remote.App{{ID: "a1", Name: "Canal"}}
			m.remoteAppLoaded = true
			m.remoteAppDeviceID, m.remoteAppProtocol, m.remoteAppTargetEndpoint = m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint()
			m.workbenchAppsID = "a1"
			_ = m.View()
			if cmd := update(t, m, key("a")); cmd != nil {
				update(t, m, cmd())
			}
			if !m.workbenchAppsFocus {
				t.Fatal("Apps did not receive focus")
			}
			if transfer == "file-click" {
				_ = m.View()
				hit := m.workbench.FileHits[0]
				if cmd := update(t, m, tuiMouseMsg{X: hit.X0, Y: hit.Y, Action: tuiMousePress, Button: tuiMouseLeft}); cmd != nil {
					t.Fatal("clicking a file row issued a command")
				}
			} else if cmd := update(t, m, key("ctrl+f")); cmd != nil {
				t.Fatal("Ctrl+F focus transfer issued a command")
			}
			if !m.workbenchFilesFocus || m.workbenchAppsFocus {
				t.Fatalf("focus was not exclusive after transfer: files=%t apps=%t", m.workbenchFilesFocus, m.workbenchAppsFocus)
			}
			if cmd := update(t, m, key("enter")); cmd != nil {
				update(t, m, cmd())
			}
			if len(session.calls) != 0 {
				t.Fatalf("Enter on Files launched a stale focused app: calls=%v args=%v", session.calls, session.args)
			}
		})
	}
}

func TestWorkbenchTabEscapeAndSpaceKeepPanelFocusExclusive(t *testing.T) {
	m, session := newInlineRemoteModel(t, 120, 45)
	session.extra = append(session.extra, remote.CmdLaunchApp)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
	m.cfgAppearance.WorkbenchPanels.AppsSide = "right"
	m.tab().workspace.mode = workspaceCast
	m.browserList = []browserEntry{{name: "Clip.mp4", path: t.TempDir() + "/Clip.mp4", kind: kindVideo}}
	m.remoteAppList = []remote.App{{ID: "a1", Name: "Canal"}, {ID: "b2", Name: "Música"}}
	m.remoteAppLoaded = true
	m.remoteAppDeviceID, m.remoteAppProtocol, m.remoteAppTargetEndpoint = m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint()
	m.workbenchAppsID = "a1"
	_ = m.View()

	update(t, m, key("a"))
	if !m.workbenchAppsFocus || m.workbenchFilesFocus {
		t.Fatalf("Apps focus was not exclusive: files=%t apps=%t", m.workbenchFilesFocus, m.workbenchAppsFocus)
	}
	update(t, m, key("tab"))
	if !m.workbenchFilesFocus || m.workbenchAppsFocus {
		t.Fatalf("Tab did not transfer focus to Files: files=%t apps=%t", m.workbenchFilesFocus, m.workbenchAppsFocus)
	}
	update(t, m, key("shift+tab"))
	if m.workbenchFilesFocus || !m.workbenchAppsFocus {
		t.Fatalf("Shift+Tab did not transfer focus to Apps: files=%t apps=%t", m.workbenchFilesFocus, m.workbenchAppsFocus)
	}
	if cmd := update(t, m, key("space")); cmd != nil || len(session.calls) != 0 {
		t.Fatalf("Space leaked from Apps focus into remote playback: cmd=%t calls=%v", cmd != nil, session.calls)
	}
	update(t, m, key("esc"))
	if m.workbenchFilesFocus || m.workbenchAppsFocus {
		t.Fatalf("Escape left a panel focused: files=%t apps=%t", m.workbenchFilesFocus, m.workbenchAppsFocus)
	}
	if len(session.calls) != 0 {
		t.Fatalf("focus-only keys issued remote commands: %v", session.calls)
	}
}

func TestWorkbenchFocusClearsOnCompactResizeAndWorkspaceSwitch(t *testing.T) {
	for _, action := range []string{"resize", "workspace"} {
		t.Run(action, func(t *testing.T) {
			m, _ := newInlineRemoteModel(t, 120, 45)
			m.cfgAppearance.WorkbenchLayout = "modular"
			m.cfgAppearance.WorkbenchPanels.AppsSide = "right"
			m.tab().workspace.mode = workspaceCast
			m.remoteAppList = []remote.App{{ID: "a1", Name: "Canal"}}
			m.remoteAppLoaded = true
			m.remoteAppDeviceID, m.remoteAppProtocol, m.remoteAppTargetEndpoint = m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint()
			_ = m.View()
			update(t, m, key("a"))
			if action == "resize" {
				update(t, m, tea.WindowSizeMsg{Width: 80, Height: 28})
			} else {
				update(t, m, key("f2"))
			}
			if m.workbenchAppsFocus || m.workbenchFilesFocus {
				t.Fatalf("panel focus survived %s: files=%t apps=%t", action, m.workbenchFilesFocus, m.workbenchAppsFocus)
			}
		})
	}
}

func TestWorkbenchAppsShowFriendlyTargetAndReuseScopedIconCache(t *testing.T) {
	m, _ := newInlineRemoteModel(t, 120, 45)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.cfgAppearance.WorkbenchPanels.AppsSide = "right"
	m.cfgAppearance.ImageBackend = "unicode"
	m.graphicsCaps.Interactive = true
	m.graphicsCaps.Backend = termimage.BackendUnicode
	m.graphicsCaps.TrueColor = true
	m.remoteAppList = []remote.App{{ID: "fixture-1", Name: "Noticias"}, {ID: "fixture-2", Name: "Cine"}}
	m.remoteAppLoaded = true
	m.remoteAppDeviceID, m.remoteAppProtocol, m.remoteAppTargetEndpoint = m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint()
	m.workbenchAppsID = "fixture-2"
	name := m.workbenchAppsDestinationName()
	if name == "" || name == m.remoteDeviceID {
		t.Fatalf("Apps destination did not resolve a friendly TV name: name=%q id=%q", name, m.remoteDeviceID)
	}
	key := remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint(), "fixture-2", m.remoteGen)
	m.remoteAppIcons = map[string]remoteAppIconEntry{key: {data: galleryPNG(t, 64, 40), expires: time.Now().Add(time.Minute)}}
	withCache := m.modularAppsPanel(30, 16)
	if !strings.Contains(stripANSI(withCache), "TV: "+name) || strings.Contains(stripANSI(withCache), m.remoteDeviceID) {
		t.Fatalf("Apps panel showed a technical device ID instead of the friendly TV: %s", stripANSI(withCache))
	}
	delete(m.remoteAppIcons, key)
	withoutCache := m.modularAppsPanel(30, 16)
	if withCache == withoutCache {
		t.Fatal("Apps panel ignored the existing scoped icon cache")
	}
}

func TestWorkbenchAppsRangeMatchesThreeLineCardsAndSelectedScroll(t *testing.T) {
	m, _ := newInlineRemoteModel(t, 120, 45)
	m.cfgAppearance.RemoteAppsView = "grid"
	start, end := m.workbenchAppsRange(40, 16, 20, 8, 0)
	if start != 6 || end != 9 {
		t.Fatalf("selected app is not visible in the bounded card window: range=%d:%d", start, end)
	}
	if start, end = m.workbenchAppsRange(40, 5, 20, 8, 0); start != 0 || end != 0 {
		t.Fatalf("too-short Apps panel exposed invisible card rows: %d:%d", start, end)
	}
}

func TestWorkbenchAppsSchedulerUsesVisiblePanelWindow(t *testing.T) {
	m, _ := newInlineRemoteModel(t, 120, 45)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.cfgAppearance.WorkbenchPanels.AppsSide = "right"
	m.remoteAppMode = true
	m.remoteAppLoaded = true
	m.remoteAppList = make([]remote.App, 20)
	for i := range m.remoteAppList {
		m.remoteAppList[i] = remote.App{ID: fmt.Sprintf("id-%02d", i), Name: fmt.Sprintf("App %02d", i)}
	}
	m.remoteAppDeviceID, m.remoteAppProtocol, m.remoteAppTargetEndpoint = m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint()
	m.workbenchAppsID = m.remoteAppList[0].ID
	_ = m.View()
	indices := m.remoteVisibleAppIndices()
	if len(indices) != len(m.workbench.AppHits) || len(indices) >= len(m.remoteAppList) {
		t.Fatalf("workbench icon scheduler did not use visible card rows: indices=%v hits=%+v", indices, m.workbench.AppHits)
	}
	for i, hit := range m.workbench.AppHits {
		if indices[i] != hit.Index {
			t.Fatalf("scheduler/render visible windows diverged: indices=%v hits=%+v", indices, m.workbench.AppHits)
		}
	}
}

func TestWorkbenchAppsRejectStaleTargetAndOutsideClick(t *testing.T) {
	m, session := newInlineRemoteModel(t, 120, 45)
	session.extra = append(session.extra, remote.CmdLaunchApp)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.cfgAppearance.WorkbenchPanels.AppsSide = "right"
	m.tab().workspace.mode = workspaceCast
	m.remoteAppList = []remote.App{{ID: "target-app", Name: "Canal"}}
	m.remoteAppLoaded = true
	m.remoteAppDeviceID = m.remoteDeviceID
	m.remoteAppProtocol = m.remoteProvider()
	m.remoteAppTargetEndpoint = m.remoteAppEndpoint()
	_ = m.View()
	if len(m.workbench.AppHits) != 1 {
		t.Fatalf("fixture has no visible app hit: %+v", m.workbench.AppHits)
	}
	hit := m.workbench.AppHits[0]
	if cmd := update(t, m, tuiMouseMsg{X: hit.X0, Y: hit.Y0, Action: tuiMousePress, Button: tuiMouseRight}); cmd != nil || len(session.calls) != 0 {
		t.Fatalf("non-primary app click dispatched: cmd=%t calls=%v", cmd != nil, session.calls)
	}
	if cmd := update(t, m, tuiMouseMsg{X: m.workbench.Apps.X, Y: m.workbench.Apps.Y, Action: tuiMousePress, Button: tuiMouseLeft}); cmd != nil || len(session.calls) != 0 {
		t.Fatalf("panel chrome click dispatched: cmd=%t calls=%v", cmd != nil, session.calls)
	}
	m.remoteDeviceID = "physical:replacement"
	_ = m.View()
	if len(m.workbench.AppHits) != 0 {
		t.Fatalf("stale target retained app hits: %+v", m.workbench.AppHits)
	}
	m.setWorkbenchPanelFocus(workbenchFocusApps)
	if cmd := update(t, m, key("enter")); cmd != nil || len(session.calls) != 0 {
		t.Fatalf("stale identity launched an app: cmd=%t calls=%v", cmd != nil, session.calls)
	}
}

func TestWorkbenchAppsVisiblePrimaryClickSelectsThenEnterLaunchesExactIDOnce(t *testing.T) {
	m, session := newInlineRemoteModel(t, 120, 45)
	session.extra = append(session.extra, remote.CmdLaunchApp)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.cfgAppearance.WorkbenchPanels.AppsSide = "left"
	m.tab().workspace.mode = workspaceCast
	m.remoteAppList = []remote.App{{ID: "same-1", Name: "Canal"}, {ID: "same-2", Name: "Canal"}}
	m.remoteAppLoaded = true
	m.remoteAppDeviceID, m.remoteAppProtocol, m.remoteAppTargetEndpoint = m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint()
	m.workbenchAppsID = "same-2"
	view := stripANSI(m.View().Content)
	if !strings.Contains(view, "Canal") || len(m.workbench.AppHits) != 2 || m.workbench.AppHits[1].AppID != "same-2" {
		t.Fatalf("visible fixture app rows missing: hits=%+v view=%s", m.workbench.AppHits, view)
	}
	hit := m.workbench.AppHits[1]
	cmd := update(t, m, tuiMouseMsg{X: hit.X0, Y: hit.Y0, Action: tuiMousePress, Button: tuiMouseLeft})
	if cmd != nil || !m.workbenchAppsFocus || m.workbenchFilesFocus || m.workbenchAppsID != "same-2" || len(session.calls) != 0 {
		t.Fatalf("primary click should select and focus only: cmd=%t appFocus=%t filesFocus=%t selected=%q calls=%v", cmd != nil, m.workbenchAppsFocus, m.workbenchFilesFocus, m.workbenchAppsID, session.calls)
	}
	cmd = update(t, m, key("enter"))
	if cmd == nil {
		t.Fatal("explicit Enter on selected app did not launch")
	}
	update(t, m, cmd())
	if len(session.calls) != 1 || session.calls[0] != string(remote.CmdLaunchApp) || len(session.args) != 1 || session.args[0] != "same-2" {
		t.Fatalf("mouse launch did not use exact duplicate-name ID once: calls=%v args=%v", session.calls, session.args)
	}
}

func TestWorkbenchAppsRemainVisibleWhenFilesHiddenAndAfterResize(t *testing.T) {
	m, _ := newInlineRemoteModel(t, 120, 45)
	m.cfgAppearance.WorkbenchLayout = "modular"
	m.cfgAppearance.WorkbenchPanels.AppsSide = "left"
	m.cfgAppearance.WorkbenchPanels.HideFiles = true
	m.tab().workspace.mode = workspaceCast
	m.remoteAppList = []remote.App{{ID: "stable-1", Name: "Noticias"}, {ID: "stable-2", Name: "Cine"}}
	m.remoteAppLoaded = true
	m.remoteAppDeviceID, m.remoteAppProtocol, m.remoteAppTargetEndpoint = m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint()
	m.workbenchAppsID = "stable-2"
	_ = m.View()
	if !m.workbenchAppsVisible() || len(m.workbench.AppHits) != 2 || m.workbench.AppHits[1].AppID != "stable-2" || m.workbench.Files.W != 0 {
		t.Fatalf("hidden Files suppressed the visible Apps module: frame=%+v hits=%+v", m.workbench, m.workbench.AppHits)
	}
	if m.workbenchAppsID != "stable-2" {
		t.Fatalf("stable app selection changed on render: %q", m.workbenchAppsID)
	}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 28})
	_ = m.View()
	if m.workbenchAppsID != "stable-2" {
		t.Fatalf("stable app selection changed on resize: %q", m.workbenchAppsID)
	}
	if m.workbenchAppsVisible() {
		t.Fatal("compact fallback exposed a workbench Apps hit surface")
	}
}

func TestWorkbenchAppsLowerPanelOrderingAndWidthHandleReverses(t *testing.T) {
	panels := config.DefaultWorkbenchPanels()
	panels.AppsSide = "left"
	files, apps := workbenchLowerPlan(10, 90, panels)
	if apps.X != 10 || files.X <= apps.X || apps.W == 0 || files.W == 0 {
		t.Fatalf("left Apps geometry is not side-by-side with Files: files=%+v apps=%+v", files, apps)
	}
	panels.AppsSide = "right"
	files, apps = workbenchLowerPlan(10, 90, panels)
	if files.X != 10 || apps.X <= files.X || apps.X+apps.W != 100 {
		t.Fatalf("right Apps geometry is not side-by-side with Files: files=%+v apps=%+v", files, apps)
	}
	m, session := newInlineRemoteModel(t, 120, 45)
	m.cfgAppearance.WorkbenchLayout = "modular"
	_ = m.View()
	savedPanels := m.cfgAppearance.WorkbenchPanels
	m.layoutEditOpen = true
	m.layoutEditDraft = config.DefaultWorkbenchPanels()
	m.layoutEditDraft.AppsSide = "right"
	start := m.layoutEditDraft
	x, y := workbenchEditorPoint(t, m, "[A]")
	update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMousePress, Button: tuiMouseLeft})
	update(t, m, tuiMouseMsg{X: x + 4, Y: y, Action: tuiMouseMotion, Button: tuiMouseLeft})
	if m.layoutEditDraft.AppsWidth <= start.AppsWidth {
		t.Fatalf("Apps width handle did not grow panel outward: start=%+v draft=%+v", start, m.layoutEditDraft)
	}
	update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMouseMotion, Button: tuiMouseLeft})
	if m.layoutEditDraft != start {
		t.Fatalf("Apps width drag return did not restore pointer-down snapshot: start=%+v draft=%+v", start, m.layoutEditDraft)
	}
	update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMouseRelease, Button: tuiMouseLeft})
	if len(session.calls) != 0 || m.cfgAppearance.WorkbenchPanels != savedPanels {
		t.Fatalf("Apps preview changed persisted settings or remote state: calls=%v saved=%+v", session.calls, m.cfgAppearance.WorkbenchPanels)
	}
}

func TestWorkbenchLayoutEditorPreviewHandleDragsSharedGeometry(t *testing.T) {
	for _, tc := range []struct {
		handle           string
		selected, dx, dy int
	}{
		{"[M]", 0, -5, 0}, {"[W]", 1, 3, 0}, {"[R]", 2, 0, 3}, {"[F]", 3, 0, 2},
	} {
		t.Run(tc.handle, func(t *testing.T) {
			m, session := newInlineRemoteModel(t, 100, 40)
			m.tab().workspace.mode = workspaceCast
			m.cfgAppearance.WorkbenchLayout = "modular"
			m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
			m.View()
			m.layoutEditOpen = true
			start := config.DefaultWorkbenchPanels()
			m.layoutEditDraft = start
			x, y := workbenchEditorPoint(t, m, tc.handle)
			selected, ok := m.layoutEditorControlAt(x, y)
			if !ok || selected != tc.selected {
				t.Fatalf("preview handle does not own its visible hit: selected=%d want=%d ok=%t", selected, tc.selected, ok)
			}
			update(t, m, tuiMouseMsg{X: x, Y: y, Action: tuiMousePress, Button: tuiMouseLeft})
			update(t, m, tuiMouseMsg{X: x + tc.dx, Y: y + tc.dy, Action: tuiMouseMotion, Button: tuiMouseLeft})
			update(t, m, tuiMouseMsg{X: x + tc.dx, Y: y + tc.dy, Action: tuiMouseRelease, Button: tuiMouseLeft})
			want := start
			switch tc.selected {
			case 0:
				want.RemoteSide = "left"
			case 1:
				want.RemoteWidth -= scaleWorkbenchDragDelta(tc.dx, m.width, min(132, max(34, m.width-12)))
			case 2:
				want.RemoteHeight += scaleWorkbenchDragDelta(tc.dy, m.height, min(22, max(5, (m.height-12)/2)))
			case 3:
				want.FilesHeight += scaleWorkbenchDragDelta(tc.dy, m.height, min(22, max(5, (m.height-12)/2)))
			}
			if m.layoutEditDraft != config.NormalizeWorkbenchPanels(want) {
				t.Fatalf("preview handle did not change the matching draft value: got=%+v want=%+v", m.layoutEditDraft, want)
			}
			if m.cfgAppearance.WorkbenchPanels != start || len(session.calls) != 0 {
				t.Fatalf("preview drag persisted or sent device action: saved=%+v remote=%v", m.cfgAppearance.WorkbenchPanels, session.calls)
			}
		})
	}
}

func TestWorkbenchLayoutEditorSuspendedIgnoresCommitResetAndMouse(t *testing.T) {
	for _, size := range [][2]int{{40, 18}, {30, 12}, {20, 10}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, session := newInlineRemoteModel(t, 120, 45)
			m.cfgAppearance.WorkbenchLayout = "modular"
			m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
			m.tab().workspace.mode = workspaceCast
			m.View()
			update(t, m, key("e"))
			update(t, m, key("left")) // draft differs from saved configuration
			if got := m.layoutEditDraft.RemoteSide; got != "left" {
				t.Fatalf("fixture draft side = %q, want left", got)
			}
			beforeDraft := m.layoutEditDraft
			beforeSaved := m.cfgAppearance.WorkbenchPanels

			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			for _, keyName := range []string{"c", "r", "enter", "tab", "space", "right"} {
				if got := update(t, m, key(keyName)); got != nil {
					t.Fatalf("suspended key %q produced a command", keyName)
				}
				if !m.layoutEditOpen || m.layoutEditDraft != beforeDraft || m.cfgAppearance.WorkbenchPanels != beforeSaved {
					t.Fatalf("suspended key %q changed editor state: open=%t draft=%+v saved=%+v", keyName, m.layoutEditOpen, m.layoutEditDraft, m.cfgAppearance.WorkbenchPanels)
				}
			}
			for _, button := range []tuiMouseButton{tuiMouseLeft, tuiMouseRight} {
				_, cmd := m.Update(mouseToTea(tuiMouseMsg{X: 1, Y: 1, Action: tuiMousePress, Button: button}))
				if cmd != nil || !m.layoutEditOpen || m.layoutEditDraft != beforeDraft || m.cfgAppearance.WorkbenchPanels != beforeSaved {
					t.Fatalf("suspended mouse input changed editor state: button=%v cmd=%t open=%t draft=%+v saved=%+v", button, cmd != nil, m.layoutEditOpen, m.layoutEditDraft, m.cfgAppearance.WorkbenchPanels)
				}
			}

			m.Update(tea.WindowSizeMsg{Width: 120, Height: 45})
			if !m.layoutEditOpen || m.layoutEditDraft != beforeDraft {
				t.Fatalf("widening did not restore exact draft: open=%t got=%+v want=%+v", m.layoutEditOpen, m.layoutEditDraft, beforeDraft)
			}
			if got := update(t, m, key("esc")); got != nil || m.layoutEditOpen {
				t.Fatalf("Escape did not cancel resumed draft: cmd=%t open=%t", got != nil, m.layoutEditOpen)
			}
			if m.cfgAppearance.WorkbenchPanels != beforeSaved || len(session.calls) != 0 {
				t.Fatalf("suspended edit changed saved config or called remote: saved=%+v calls=%v", m.cfgAppearance.WorkbenchPanels, session.calls)
			}
		})
	}
}

func TestRemoteHeightAndDecorativeSectionRowsShareRenderedGeometry(t *testing.T) {
	m, session := newInlineRemoteModel(t, 100, 40)
	m.tab().workspace.mode = workspaceRemote
	m.cfgAppearance.WorkbenchLayout = "classic"
	m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
	m.cfgAppearance.RemoteSectionLabels = false
	content := stripANSI(m.remoteView())
	l := m.layout()
	if l == nil || l.bodyH != 32 || len(strings.Split(stripANSI(m.remoteBodyWith(l, m.tab())), "\n")) != 32 {
		t.Fatalf("dedicated F2 should use its capped 32-row controller layout: layout=%+v", l)
	}
	if strings.Contains(content, "REPRODUCCIÓN") || strings.Contains(content, "VOLUMEN") || strings.Contains(content, "PROGRESO") {
		t.Fatalf("decorative section rows should be absent by default: %q", content)
	}
	if l.yTransport <= l.yDpadDown || l.yStopVol <= l.yTransport || l.ySeek <= l.yLabels || l.yVolume <= l.ySeek {
		t.Fatalf("remote controls overlap or order changed: %+v", l)
	}
	var home remoteCell
	for _, row := range l.rows {
		if row.bodyY == l.yTop {
			for _, cell := range row.items {
				if cell.id == "home" {
					home = cell
				}
			}
		}
	}
	_, cmd := m.Update(mouseToTea(tuiMouseMsg{X: l.originX + 2 + home.x0, Y: l.originY + 1 + l.yTop, Action: tuiMousePress, Button: tuiMouseLeft}))
	runCmd(t, cmd)
	if len(session.calls) != 1 || session.calls[0] != "home" {
		t.Fatalf("Home hit did not use the dynamic rendered row: %v", session.calls)
	}

	m.cfgAppearance.RemoteSectionLabels = true
	withLabels := stripANSI(m.remoteBodyWith(m.beginRemoteLayoutForWidth(m.tab(), 32), m.tab()))
	for _, label := range []string{"REPRODUCCIÓN", "VOLUMEN", "PROGRESO"} {
		if !strings.Contains(withLabels, label) {
			t.Fatalf("opt-in decorative label %q missing", label)
		}
	}

	m.tab().workspace.mode = workspaceCast // inline/workbench respects the saved height
	for _, height := range []int{14, 22, 28} {
		m.cfgAppearance.WorkbenchPanels.RemoteHeight = height
		l := m.beginRemoteLayoutForWidth(m.tab(), 32)
		rows := strings.Split(stripANSI(m.remoteBodyWith(l, m.tab())), "\n")
		wantHeight := max(height, bodyYVolume+1) // opt-in section labels require their three extra rows
		if len(rows) != wantHeight || l.bodyH != wantHeight {
			t.Fatalf("configured remote height %d rendered as %d rows (body=%d)", height, len(rows), l.bodyH)
		}
		for _, id := range []string{"home", "up", "ok", "down", "playpause", "stop", "volminus", "mute", "volplus"} {
			found := false
			for _, row := range l.rows {
				for _, cell := range row.items {
					found = found || cell.id == id
				}
			}
			if !found {
				t.Fatalf("height %d removed hit geometry for %s", height, id)
			}
		}
	}
}

func TestFullRemoteUsesTallAvailableF2Height(t *testing.T) {
	m, _ := newInlineRemoteModel(t, 160, 50)
	m.tab().workspace.mode = workspaceRemote
	m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
	m.cfgAppearance.RemoteSectionLabels = false
	content := stripANSI(m.remoteView())
	l := m.layout()
	if l == nil || l.bodyH != 32 || len(strings.Split(content, "\n")) > 50 {
		t.Fatalf("tall F2 did not fill its safe viewport: body=%+v rows=%d", l, len(strings.Split(content, "\n")))
	}
	if l.yVolume < 28 || l.yTransport < 14 || l.yStopVol < 20 || l.yStopVol-l.yTransport > 8 || l.ySeek-l.yStopVol > 9 {
		t.Fatalf("tall F2 controls were too cramped or too widely spaced: %+v", l)
	}
}

func TestFullRemoteTextModalReservesVisibleRow(t *testing.T) {
	for _, size := range [][2]int{{100, 40}, {40, 18}} {
		m, _ := newInlineRemoteModel(t, size[0], size[1])
		m.tab().workspace.mode = workspaceRemote
		m.remoteOpen = true
		m.remoteTextOpen = true
		m.remoteTextInput = "Consulta: café 日本語"
		content := stripANSI(m.View().Content)
		wantText := "texto (edición local): Consulta: café 日本語"
		if size[0] < 80 {
			wantText = "texto (local)\nConsulta: café 日本語"
		}
		if !strings.Contains(content, wantText) {
			t.Fatalf("%dx%d F2 text entry was clipped from the actual viewport:\n%s", size[0], size[1], content)
		}
		if len(strings.Split(content, "\n")) > m.height {
			t.Fatalf("%dx%d F2 text modal overflowed %d rows into %d:\n%s", size[0], size[1], len(strings.Split(content, "\n")), m.height, content)
		}
	}
}

func TestFullRemoteFitsHeightWithTallDefaultAndNoDecorativeRows(t *testing.T) {
	m, _ := newInlineRemoteModel(t, 100, 24)
	m.tab().workspace.mode = workspaceRemote
	m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
	m.cfgAppearance.RemoteSectionLabels = false
	content := stripANSI(m.remoteView())
	lines := strings.Split(content, "\n")
	if len(lines) > m.height {
		t.Fatalf("F2 rendered %d rows into a %d-row viewport: layout=%+v\n%s", len(lines), m.height, m.layout(), content)
	}
	l := m.layout()
	if l == nil || l.bodyH != 18 {
		t.Fatalf("F2 did not shrink its preferred tall remote for the reserved footer/header: %+v", l)
	}
	for _, want := range []string{"( OK )", "PARAR", "VOL+", "Esc"} {
		if !strings.Contains(content, want) {
			t.Fatalf("height-adapted F2 lost %q: %q", want, content)
		}
	}
}

func TestFullRemoteSuppressesOptionalRowsWhenViewportCannotFitThem(t *testing.T) {
	m, _ := newInlineRemoteModel(t, 100, 21)
	m.tab().workspace.mode = workspaceRemote
	m.cfgAppearance.WorkbenchPanels = config.DefaultWorkbenchPanels()
	m.cfgAppearance.RemoteSectionLabels = true
	content := stripANSI(m.remoteView())
	lines := strings.Split(content, "\n")
	if len(lines) > m.height {
		t.Fatalf("optional labels overflowed F2: rows=%d height=%d\n%s", len(lines), m.height, content)
	}
	if strings.Contains(content, "REPRODUCCIÓN") || strings.Contains(content, "VOLUMEN") || strings.Contains(content, "PROGRESO") {
		t.Fatalf("optional labels should be suppressed below their minimum body height: %+v\n%s", m.layout(), content)
	}
	if m.layout() == nil || m.layout().bodyH != 15 {
		t.Fatalf("controller body did not use the available 15 rows: %+v", m.layout())
	}
}

func TestWorkbenchFilesPanelSelectsThenExplicitlyPlays(t *testing.T) {
	m, remoteSession := newInlineRemoteModel(t, 100, 40)
	m.cfgAppearance.WorkbenchLayout = "modular"
	tb := m.tab()
	pathA := t.TempDir() + "/Alpha.mp4"
	pathB := t.TempDir() + "/Beta.mp4"
	m.browserList = []browserEntry{
		{name: "Alpha.mp4", path: pathA, kind: kindVideo},
		{name: "Beta.mp4", path: pathB, kind: kindVideo},
	}
	m.browserIdx = 0
	m.View()
	if m.workbench == nil || len(m.workbench.FileHits) != 2 {
		t.Fatalf("visible files did not publish row geometry: %+v", m.workbench)
	}
	hit := m.workbench.FileHits[1]
	lines := strings.Split(stripANSI(m.View().Content), "\n")
	if hit.Y < 0 || hit.Y >= len(lines) || !strings.Contains(lines[hit.Y], "Beta.mp4") {
		t.Fatalf("file hit row is not the visible label row: hit=%+v lines=%q", hit, lines)
	}
	before := tb.state.Position
	_, cmd := m.Update(mouseToTea(tuiMouseMsg{X: hit.X0 + 1, Y: hit.Y, Action: tuiMousePress, Button: tuiMouseLeft}))
	if cmd != nil || !m.workbenchFilesFocus || m.browserIdx != 1 {
		t.Fatalf("click should select only the visible file row: cmd=%v focus=%t idx=%d", cmd != nil, m.workbenchFilesFocus, m.browserIdx)
	}
	if tb.state.Position != before || tb.q.Len() != 0 || len(remoteSession.calls) != 0 {
		t.Fatalf("hover/selection changed playback, queue or remote: pos=%s queue=%d remote=%v", tb.state.Position, tb.q.Len(), remoteSession.calls)
	}
	if got := update(t, m, key("ctrl+f")); got != nil || m.workbenchFilesFocus {
		t.Fatalf("Ctrl+F should leave the files focus without an operation: cmd=%v focused=%t", got != nil, m.workbenchFilesFocus)
	}
	if got := update(t, m, key("ctrl+f")); got != nil || !m.workbenchFilesFocus {
		t.Fatalf("Ctrl+F should return focus to files without an operation: cmd=%v focused=%t", got != nil, m.workbenchFilesFocus)
	}
	if got := update(t, m, key("up")); got != nil || m.browserIdx != 0 {
		t.Fatalf("focused files keyboard did not move selection: cmd=%v idx=%d", got != nil, m.browserIdx)
	}
	if got := update(t, m, key("down")); got != nil || m.browserIdx != 1 {
		t.Fatalf("focused files keyboard did not restore selection: cmd=%v idx=%d", got != nil, m.browserIdx)
	}
	cmd = update(t, m, key("enter"))
	current, ok := tb.q.Current()
	if cmd == nil || !ok || tb.q.Len() != 1 || current.Source.Path != pathB {
		t.Fatalf("explicit Enter did not produce exactly one selected-file load intent: cmd=%v queue=%+v", cmd != nil, tb.q.Items())
	}
	if len(remoteSession.calls) != 0 {
		t.Fatalf("file playback intent was routed to independent remote: %v", remoteSession.calls)
	}
}

func TestWorkbenchSeekGeometryTracksOptionalProgressRows(t *testing.T) {
	for _, mode := range []string{"unknown", "stale", "entry", "pending"} {
		t.Run(mode, func(t *testing.T) {
			m, _ := newInlineRemoteModel(t, 100, 40)
			m.cfgAppearance.WorkbenchLayout = "modular"
			tb := m.tab()
			tb.dev.Kind = device.KindCast
			tb.state.PlayerState = "PAUSED"
			tb.state.Duration = 100 * time.Second
			tb.state.Position = 23 * time.Second
			switch mode {
			case "unknown":
				tb.state.PositionUnknown = true
			case "stale":
				tb.state.Stale = true
			case "entry":
				tb.seekEntry = true
			case "pending":
				tb.seek = &seekPlan{target: 40 * time.Second}
			}
			content := stripANSI(m.View().Content)
			g := m.mainSeek
			lines := strings.Split(content, "\n")
			if g == nil || g.lineY >= len(lines) || !strings.Contains(lines[g.lineY], "█") {
				t.Fatalf("%s details moved the bar away from its published hit geometry: geom=%+v", mode, g)
			}
		})
	}
}

func TestWorkbenchResizeCancelsUncommittedMouseSeek(t *testing.T) {
	m, session := newInlineRemoteModel(t, 100, 40)
	m.cfgAppearance.WorkbenchLayout = "modular"
	tb := m.tab()
	tb.dev.Kind = device.KindCast
	tb.state.PlayerState = "PAUSED"
	tb.state.Duration = 100 * time.Second
	tb.state.Position = 23 * time.Second
	m.View()
	g := *m.mainSeek
	x := g.barX0 + (g.barX1-g.barX0)/2
	_, _ = m.Update(mouseToTea(tuiMouseMsg{X: x, Y: g.lineY, Action: tuiMousePress, Button: tuiMouseLeft}))
	if tb.seek == nil || tb.seek.drag == nil {
		t.Fatal("fixture press did not start a drag")
	}
	_, cmd := m.Update(tea.WindowSizeMsg{Width: 100, Height: 39})
	runCmd(t, cmd)
	if tb.seek != nil || tb.seekFlight != nil {
		t.Fatalf("resize retained pending drag intent: seek=%+v flight=%+v", tb.seek, tb.seekFlight)
	}
	_, cmd = m.Update(mouseToTea(tuiMouseMsg{X: x, Y: g.lineY, Action: tuiMouseRelease, Button: tuiMouseLeft}))
	runCmd(t, cmd)
	if len(session.calls) != 0 {
		t.Fatalf("release from old geometry sent a seek after resize: %v", session.calls)
	}
}

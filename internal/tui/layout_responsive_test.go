package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/leonisauro/castui/internal/cast"
)

func TestInlineRemoteSideBySideWide(t *testing.T) {
	SetASCIIOverride(false)
	t.Cleanup(func() { SetASCIIOverride(false) })
	m, _ := newTestModel(t)
	rs := &fakeRemoteSession{}
	attachRemoteSvc(t, m, rs, "TESTSERIAL0001")
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 0, Duration: 100 * time.Second}
	m.tab().mediaTitle = "movie.mp4"
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	runCmd(t, update(t, m, key("g")))
	if !m.showRemoteInline {
		t.Fatal("g did not open the inline remote")
	}
	raw := renderString(m)
	v := stripANSI(raw)
	l := m.layout()
	if l == nil || !l.hasOrigin {
		t.Fatal("inline remote layout missing")
	}
	if l.originX < 40 {
		t.Fatalf("remote should sit beside the player on a wide terminal: originX=%d", l.originX)
	}
	if m.mainSeek == nil {
		t.Fatal("main seek geometry missing")
	}
	if m.mainSeek.barX1 >= l.originX {
		t.Fatalf("player seek bar overlaps the remote: seek x1=%d remote x=%d", m.mainSeek.barX1, l.originX)
	}
	lines := strings.Split(v, "\n")
	if l.originY >= len(lines) {
		t.Fatalf("remote originY=%d outside frame (%d lines)", l.originY, len(lines))
	}
	if strings.Count(lines[l.originY], "╭") < 2 {
		t.Fatalf("player and remote should share the top row:\n%q", lines[l.originY])
	}
	for _, ln := range strings.Split(v, "\n") {
		if lipgloss.Width(ln) > 120+1 {
			t.Fatalf("line too wide (%d > 120): %q", lipgloss.Width(ln), ln)
		}
	}

	// Shared geometry: clicking the drawn play/pause button hits the remote.
	y, x, ok := cellOf(l, "playpause")
	if !ok {
		t.Fatal("no playpause cell in layout")
	}
	runCmd(t, update(t, m, clickAt(l, x, y)))
	if !rs.has("pause") {
		t.Fatalf("side-by-side remote click did not send pause: %v", rs.calls)
	}
}

func TestInlineRemoteStacksVerticallyOnNarrowerTerminal(t *testing.T) {
	SetASCIIOverride(false)
	t.Cleanup(func() { SetASCIIOverride(false) })
	m, _ := newTestModel(t)
	rs := &fakeRemoteSession{}
	attachRemoteSvc(t, m, rs, "TESTSERIAL0001")
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 0, Duration: 100 * time.Second}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	runCmd(t, update(t, m, key("g")))
	v := stripANSI(renderString(m))
	l := m.layout()
	if l == nil || !l.hasOrigin {
		t.Fatal("inline remote layout missing")
	}
	if l.originY <= 2 {
		t.Fatalf("stacked inline remote must be below the player: originY=%d", l.originY)
	}
	if l.originX <= 0 {
		t.Fatalf("inline remote should be centered when it fits: originX=%d", l.originX)
	}
	lines := strings.Split(v, "\n")
	panelTop := m.workspaceChromeLineCount(m.tab()) + 1 // browser/title strip follows workspace chrome
	if len(lines) <= panelTop+1 || !strings.Contains(lines[panelTop], "╭") || !strings.Contains(lines[panelTop+1], "REPRODUC") {
		t.Fatalf("player panel should follow %d workspace chrome lines:\n%q", panelTop, lines)
	}
	y, x, ok := cellOf(l, "playpause")
	if !ok {
		t.Fatal("no playpause cell")
	}
	runCmd(t, update(t, m, clickAt(l, x, y)))
	if !rs.has("pause") {
		t.Fatalf("stacked remote click did not send pause: %v", rs.calls)
	}
}

func TestStackedPlayerIsCentered(t *testing.T) {
	m, _ := newTestModel(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	lines := strings.Split(stripANSI(renderString(m)), "\n")
	found := false
	for _, ln := range lines {
		if !strings.Contains(ln, "REPRODUC") {
			continue
		}
		found = true
		lead := len(ln) - len(strings.TrimLeft(ln, " "))
		if lead <= 0 {
			t.Fatalf("stacked player card is not centered: %q", ln)
		}
		break
	}
	if !found {
		t.Fatal("player header not found")
	}
}

func TestShortTerminalDropsRailAndCompactsFooter(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING"}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 14})
	v := stripANSI(renderString(m))
	if strings.Contains(v, "SERVIDOR") || strings.Contains(v, "DISPOSITIVO") {
		t.Fatalf("short terminal must drop the device rail:\n%s", v)
	}
	if !strings.Contains(v, "REPRODUC") {
		t.Fatalf("player missing on a short terminal:\n%s", v)
	}
	if !strings.Contains(v, "? ayuda") {
		t.Fatalf("compact footer missing:\n%s", v)
	}
	if n := strings.Count(v, "\n") + 1; n > 14 {
		t.Fatalf("view has %d lines, taller than the 14-row terminal", n)
	}
}

func TestStackedShortTerminalDropsRail(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING"}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 16})
	v := stripANSI(renderString(m))
	if strings.Contains(v, "SERVIDOR") {
		t.Fatalf("short stacked terminal must drop the rail:\n%s", v)
	}
	if !strings.Contains(v, "REPRODUC") {
		t.Fatalf("player missing on a short terminal:\n%s", v)
	}
	if n := strings.Count(v, "\n") + 1; n > 16 {
		t.Fatalf("view has %d lines, taller than the 16-row terminal", n)
	}
}

func TestBrowserUnsupportedMouseClickExplains(t *testing.T) {
	m, _ := newTestModel(t)
	m.width, m.height = 80, 24
	m.browserOpen = true
	m.browserList = []browserEntry{{name: "notas.txt", path: "/tmp/notas.txt", kind: kindUnsupported}}
	m.browserIdx = 0
	m.browserOffset = 0
	_ = renderString(m) // establish the actual workspace chrome and frame alignment
	// A press on the already-selected row is the double-click open action.
	chromeLines := m.workspaceChromeLineCount(m.tab())
	runCmd(t, update(t, m, tuiMouseMsg{X: m.alignOffX + 1, Y: m.alignOffY + 5 + chromeLines, Action: tuiMousePress, Button: tuiMouseLeft}))
	if !strings.Contains(m.notice, "formato no soportado") {
		t.Fatalf("unsupported mouse click gave no feedback: notice=%q", m.notice)
	}
}

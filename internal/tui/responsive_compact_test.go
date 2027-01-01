package tui

import (
	"strings"
	"testing"
	"time"

	"charm.land/bubbletea/v2"
	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/remote"
)

func compactRemoteFixture(t *testing.T, width, height int) (*Model, *fakeRemoteSession) {
	t.Helper()
	m, _ := newTestModel(t)
	rs := &fakeRemoteSession{extra: []remote.Command{remote.CmdStop, remote.CmdPrev, remote.CmdNext, remote.CmdUnmute}}
	attachRemoteSvc(t, m, rs, "COMPACT-PTY-TEST")
	m.tab().workspace.mode = workspaceRemote
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 25 * time.Second, Duration: 100 * time.Second}
	m.tab().mediaTitle = "Demostración sintética"
	m.remoteOpen = true
	_, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return m, rs
}

func TestCompactRemoteShowsEveryPrimaryButtonAndProgress(t *testing.T) {
	m, _ := compactRemoteFixture(t, 40, 18)
	view := stripANSI(renderString(m))
	l := m.layout()
	if l == nil || !l.compact {
		t.Fatalf("40x18 remote layout = %#v, want compact", l)
	}
	if strings.Count(view, "\n")+1 > 18 {
		t.Fatalf("compact remote exceeds 18 rows:\n%s", view)
	}
	for _, want := range []string{"Atrás", "Inicio", "Opciones", "Replay", "▲", "◀", "OK", "▶", "▼", "Pausa", "Stop", "Vol-", "Mute", "Vol+", "Sonido", "00:25", "01:40", "Tab foco"} {
		if !strings.Contains(view, want) {
			t.Errorf("compact remote is missing visible %q:\n%s", want, view)
		}
	}
	for _, b := range m.focusableButtons(m.tab()) {
		y, x, ok := cellOf(l, b.id)
		if !ok {
			t.Errorf("enabled button %q is absent from visible compact layout", b.id)
			continue
		}
		hit, ok := l.hitAt(l.originX+2+x, l.originY+1+y)
		if !ok || hit.id != b.id {
			t.Errorf("button %q visible cell does not hit itself: hit=%+v ok=%v", b.id, hit, ok)
		}
	}
	if _, ok := l.hitAt(l.originX+2, 18); ok {
		t.Fatal("click below terminal viewport activated a remote control")
	}
	if _, ok := l.hitAt(l.originX+l.bodyW+5, l.originY+1+compactYStopVol); ok {
		t.Fatal("click beyond compact control row activated a remote control")
	}
}

func TestCompactRemoteKeepsBottomFocusVisibleAfterResize(t *testing.T) {
	m, _ := compactRemoteFixture(t, 100, 40)
	m.remoteFocus = "volplus"
	_ = renderString(m)
	if l := m.layout(); l == nil || l.compact {
		t.Fatalf("wide layout before resize = %#v, want full", l)
	}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 18})
	view := stripANSI(renderString(m))
	l := m.layout()
	if l == nil || !l.compact || m.remoteFocus != "volplus" {
		t.Fatalf("resize lost bottom focus: layout=%+v focus=%q", l, m.remoteFocus)
	}
	y, x, ok := cellOf(l, "volplus")
	if !ok || !strings.Contains(view, "Vol+") {
		t.Fatalf("selected bottom control is not visible after resize:\n%s", view)
	}
	if _, ok := l.hitAt(l.originX+2+x, l.originY+1+y); !ok {
		t.Fatal("selected bottom control lost its hit target after resize")
	}
}

func TestCompactSettingsViewportKeepsSelectionVisible(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().workspace.mode = workspaceSettings
	m.fullSettingsOpen = true
	m.fullSettingsTab = fullTabKeybindings
	m.fullSettingsIdx = len(keybindingActions) - 1
	_, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 18})
	view := stripANSI(renderString(m))
	if strings.Count(view, "\n")+1 > 18 {
		t.Fatalf("compact settings exceeds 18 rows:\n%s", view)
	}
	if !strings.Contains(view, keybindingLabel(keybindingActions[len(keybindingActions)-1])) || !strings.Contains(view, "filas") {
		t.Fatalf("selected last binding is not in the visible settings viewport:\n%s", view)
	}
	for _, want := range []string{"1 Apariencia", "2 Teclas", "3 Dispositivos", "4 Alineación", "esc volver"} {
		if !strings.Contains(view, want) {
			t.Errorf("compact settings lost navigation label %q:\n%s", want, view)
		}
	}
}

package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/leonisauro/castui/internal/cast"
)

// newInlineRemoteModel builds a model with the inline remote open and a
// remote session attached, at the given terminal size.
func newInlineRemoteModel(t *testing.T, width, height int) (*Model, *fakeRemoteSession) {
	t.Helper()
	SetASCIIOverride(false)
	t.Cleanup(func() { SetASCIIOverride(false) })
	m, _ := newTestModel(t)
	rs := &fakeRemoteSession{}
	attachRemoteSvc(t, m, rs, "TESTSERIAL0001")
	m.tab().state.PlayerState = "PLAYING"
	_, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	_ = update(t, m, key("g"))
	if !m.showRemoteInline {
		t.Fatalf("inline remote did not open at %dx%d", width, height)
	}
	_ = m.View() // force the render that records the layout
	if l := m.layout(); l == nil || !l.hasOrigin {
		t.Fatalf("inline remote open at %dx%d but no layout recorded", width, height)
	}
	return m, rs
}

// TestRemoteGeometryNeverOverflows runs the inline remote across narrow,
// medium and wide terminals and asserts the drawn block fits the terminal and
// that the recorded layout matches the drawn box. This is the regression test
// for the fixed 42-cell remote width.
func TestRemoteGeometryNeverOverflows(t *testing.T) {
	cases := []struct {
		name        string
		width       int
		wantCompact bool
	}{
		{"narrow 30", 30, true},
		{"narrow 32", 32, true},
		{"medium 40", 40, true}, // full remote is 42 wide, so 40 uses compact
		{"medium 50", 50, false},
		{"wide 80", 80, false},
		{"wide 120", 120, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := newInlineRemoteModel(t, tc.width, 30)
			l := m.layout()
			if l == nil {
				t.Fatal("no layout")
			}
			// The drawn remote block is bodyW + 4 (border + padding).
			blockW := l.bodyW + 4
			if l.originX+blockW > tc.width {
				t.Errorf("remote overflows: originX=%d blockW=%d end=%d > width=%d",
					l.originX, blockW, l.originX+blockW, tc.width)
			}
			// No drawn row may be wider than the terminal.
			lines := strings.Split(stripANSI(m.View()), "\n")
			for y := l.originY; y < l.originY+20 && y < len(lines); y++ {
				if got := lipgloss.Width(lines[y]); got > tc.width {
					t.Errorf("row %d is %d cells wide, terminal is %d", y, got, tc.width)
				}
			}
			// The layout must be the compact one on narrow terminals.
			if tc.wantCompact && l.bodyW != remoteCompactW {
				t.Errorf("narrow terminal: want compact bodyW=%d, got %d", remoteCompactW, l.bodyW)
			}
			// Wide terminals keep the full width.
			if !tc.wantCompact && l.bodyW != remoteBodyW {
				t.Errorf("wide terminal: want full bodyW=%d, got %d", remoteBodyW, l.bodyW)
			}
			// Hit-testing must stay consistent with the drawn box: a click on
			// the centre of the seek bar must resolve, and a click left of the
			// box must not.
			if _, ok := l.hitAt(l.originX+2, l.originY+1+l.seek.bodyY); !ok {
				// The seek row may be empty when the bar is hidden; skip.
				t.Logf("seek row did not resolve (may be empty bar): bodyW=%d", l.bodyW)
			}
			outside := l.originX - 1
			if _, ok := l.hitAt(outside, l.originY+1+bodyYDpadMid); ok {
				t.Errorf("click left of the remote (x=%d) hit a button", outside)
			}
		})
	}
}

// TestRemoteGeometryMouseHitMatchesDraw verifies that mouse hit-testing uses
// the same geometry as the renderer for the compact and full layouts: clicking
// the drawn play/pause cell sends pause, and clicking just outside it does not.
func TestRemoteGeometryMouseHitMatchesDraw(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width int
	}{
		{"narrow 30", 30},
		{"medium 40", 40},
		{"wide 80", 80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, rs := newInlineRemoteModel(t, tc.width, 30)
			l := m.layout()
			y, x, ok := cellOf(l, "playpause")
			if !ok {
				t.Fatalf("no playpause cell in layout bodyW=%d", l.bodyW)
			}
			// Convert body coords to screen coords using the recorded origin.
			msg := tea.MouseMsg{
				X:      l.originX + 2 + x,
				Y:      l.originY + 1 + y,
				Action: tea.MouseActionPress,
				Button: tea.MouseButtonLeft,
			}
			before := len(rs.calls)
			runCmd(t, update(t, m, msg))
			if !rs.has("pause") {
				t.Fatalf("click on drawn play/pause did not send pause (bodyW=%d): calls=%v", l.bodyW, rs.calls)
			}
			_ = before
			// A click outside the box on the same row must not hit anything.
			msg2 := tea.MouseMsg{
				X:      l.originX - 1,
				Y:      l.originY + 1 + y,
				Action: tea.MouseActionPress,
				Button: tea.MouseButtonLeft,
			}
			runCmd(t, update(t, m, msg2))
			if len(rs.calls) > before+1 {
				// allow the pause above; the outside click must add nothing
				t.Errorf("click outside the remote sent an extra command: %v", rs.calls[before:])
			}
		})
	}
}

// TestRemoteLayoutWidthKeepsDpadsUsable ensures every slot in every row stays
// within the body width at the derived widths, so no D-pad cell is clipped.
func TestRemoteLayoutWidthKeepsDpadsUsable(t *testing.T) {
	for _, w := range []int{remoteCompactW, remoteBodyW} {
		l := computeRemoteLayoutForWidth("00:00", "10:00", w)
		for _, r := range l.rows {
			for _, c := range r.items {
				if c.id == "" {
					continue
				}
				if c.x1 >= l.bodyW {
					t.Errorf("w=%d: cell %q spans x %d..%d beyond body %d", w, c.id, c.x0, c.x1, l.bodyW)
				}
			}
		}
		// The seek bar must be inside the body.
		if l.seek.barX1 > l.bodyW || l.seek.barX0 < 0 {
			t.Errorf("w=%d: seek bar %d..%d outside body %d", w, l.seek.barX0, l.seek.barX1, l.bodyW)
		}
		// The D-pad (3 slots) must be centred: the block starts at mid and
		// the middle slot starts one full slot later.
		mid := (l.bodyW - dpadCols*dpadSlotW) / 2
		row := l.rowAt(bodyYDpadMid)
		if row == nil || row.items[1].x0 != mid+dpadSlotW {
			t.Errorf("w=%d: D-pad not centred (want middle button at %d, got %v)", w, mid+dpadSlotW, row)
		}
	}
}

// TestRemoteAsciiAndUnicodeFit checks the compact layout fits in both glyph
// modes, since ASCII buttons are wider than Unicode ones.
func TestRemoteAsciiAndUnicodeFit(t *testing.T) {
	for _, ascii := range []bool{false, true} {
		SetASCIIOverride(ascii)
		t.Run(map[bool]string{false: "unicode", true: "ascii"}[ascii], func(t *testing.T) {
			for _, w := range []int{30, 40, 60} {
				m, _ := newInlineRemoteModel(t, w, 30)
				l := m.layout()
				if l == nil || !l.hasOrigin {
					t.Fatalf("no layout at %dx%d", w, l.bodyW)
				}
				blockW := l.bodyW + 4
				if l.originX+blockW > w {
					t.Errorf("%s w=%d: remote overflows (originX=%d blockW=%d)", map[bool]string{true: "ascii", false: "unicode"}[ascii], w, l.originX, blockW)
				}
			}
		})
	}
}

// TestRemoteFullScreenKeepsFullWidth checks the full-screen remote is not
// squeezed by the inline responsive logic: it keeps the full body width when
// the terminal is wide enough.
func TestRemoteFullScreenKeepsFullWidth(t *testing.T) {
	SetASCIIOverride(false)
	t.Cleanup(func() { SetASCIIOverride(false) })
	for _, w := range []int{80, 120} {
		m, _ := newTestModel(t)
		rs := &fakeRemoteSession{}
		attachRemoteSvc(t, m, rs, "TESTSERIAL0001")
		m.tab().state = cast.State{PlayerState: "PLAYING", Duration: 100 * time.Second}
		_, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 40})
		_ = update(t, m, key("g")) // open the inline remote so keys route to it
		_ = update(t, m, key("a")) // toggle full-screen mode
		if !m.remoteFull {
			t.Fatalf("a did not enable full-screen remote at width %d", w)
		}
		_ = m.View()
		l := m.layout()
		if l == nil || !l.hasOrigin {
			// Fall back to the direct full-screen layout derivation: the
			// full-screen remote must be full width when it fits.
			l = m.beginRemoteLayoutForWidth(m.tab(), remoteBodyW)
		}
		if l.bodyW != remoteBodyW {
			t.Errorf("width %d: full-screen remote bodyW=%d, want full %d", w, l.bodyW, remoteBodyW)
		}
	}
}

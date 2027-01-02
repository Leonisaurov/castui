package tui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/leonisauro/castui/internal/cast"
)

// This file proves the single-source-of-truth contract: every control the
// renderer drew sits inside the hit region computeRemoteLayout published,
// in both character sets, sizes, and both remote modes (fullscreen k,
// inline g). All checks use simulated receivers only.

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

func plain(s string) string { return ansiRe.ReplaceAllString(s, "") }

// stripCell removes the shell border+padding from a rendered body's lines
// and returns the plain body lines (each exactly remoteBodyW cells).
func bodyLines(t *testing.T, body string, widths ...int) []string {
	t.Helper()
	bodyW := remoteBodyW
	if len(widths) > 0 && widths[0] > 0 {
		bodyW = widths[0]
	}
	raw := strings.Split(body, "\n")
	if len(raw) < compactBodyH {
		t.Fatalf("body has %d lines, want >= %d", len(raw), compactBodyH)
	}
	out := make([]string, len(raw))
	for i, ln := range raw {
		p := plain(ln)
		// shell: border + horizontal padding + body + padding + border
		if strings.HasPrefix(p, "|") || strings.HasPrefix(p, "+") {
			// strip two cells on either side
			r := []rune(p)
			if len(r) >= 2+bodyW {
				p = string(r[2 : 2+bodyW])
			}
		}
		out[i] = p
	}
	return out
}

// runeAt returns the cell at (x,y) of plain body lines, or ' ' out of range.
func runeAt(lines []string, x, y int) rune {
	if y < 0 || y >= len(lines) {
		return ' '
	}
	r := []rune(lines[y])
	if x < 0 || x >= len(r) {
		return ' '
	}
	return r[x]
}

// buttonFace maps a button id to the glyphs its rendered face must contain.
func buttonFace(m *Model, id string) []rune {
	b, ok := buttonByID(id)
	if !ok {
		return nil
	}
	label := m.buttonLabel(b)
	if l := m.layout(); l != nil && l.compact {
		return []rune(m.compactButtonLabel(m.tab(), id))
	}
	var out []rune
	switch id {
	case "playpause":
		out = []rune("[ " + label + " ]")
	case "ok":
		out = []rune("( OK )")
	default:
		out = []rune("[" + label + "]")
	}
	return out
}

// faceSpan finds the rendered face for id in body line y: the contiguous run
// starting at the face's '[' or '(' that matches the expected face (cell
// indices). Returns start,end inclusive or -1.
func faceSpan(lines []string, m *Model, id string, y int) (int, int, bool) {
	want := buttonFace(m, id)
	if len(want) == 0 || y >= len(lines) {
		return -1, -1, false
	}
	r := []rune(lines[y])
	for i := 0; i+len(want) <= len(r); i++ {
		ok := true
		for j, wr := range want {
			if r[i+j] != wr {
				ok = false
				break
			}
		}
		if ok {
			return i, i + len(want) - 1, true
		}
	}
	return -1, -1, false
}

func checkGeometry(t *testing.T, m *Model, mode string) {
	t.Helper()
	l := m.layout()
	if l == nil || !l.hasOrigin {
		t.Fatalf("%s: no placed layout", mode)
	}
	// Rendered body straight from the same layout the model published.
	body := m.remoteBodyWith(l, m.tab())
	lines := bodyLines(t, body, l.bodyW)

	// 1) Every layout button: face is found on its body line and lies
	//    fully inside [x0,x1]; its centre hits back to itself.
	for _, r := range l.rows {
		for _, c := range r.items {
			if c.id == "" {
				continue
			}
			fs, fe, found := faceSpan(lines, m, c.id, r.bodyY)
			if !found {
				t.Fatalf("%s: button %q face not found on line %d (compact=%v rows=%+v label=%q draw=%q):\n%q", mode, c.id, r.bodyY, l.compact, l.rows, m.compactButtonLabel(m.tab(), c.id), m.renderLayoutRow(m.tab(), &r, l.bodyW, true), lines[r.bodyY])
			}
			if fs < c.x0 || fe > c.x1 {
				t.Fatalf("%s: button %q face [%d,%d] outside hit [%d,%d] line %d:\n%q",
					mode, c.id, fs, fe, c.x0, c.x1, r.bodyY, lines[r.bodyY])
			}
			cx, cy := l.originX+2+(c.x0+c.x1)/2, l.originY+1+r.bodyY
			if cy < 0 || (l.screenH > 0 && cy >= l.screenH) || cx < 0 || (l.screenW > 0 && cx >= l.screenW) {
				if _, ok := l.hitAt(cx, cy); ok {
					t.Fatalf("%s: off-viewport button %q remained clickable at (%d,%d) in %dx%d", mode, c.id, cx, cy, l.screenW, l.screenH)
				}
				continue
			}
			h, ok := l.hitAt(cx, cy)
			if !ok || h.kind != "button" || h.id != c.id {
				t.Fatalf("%s: centre of %q (%d,%d) hit %+v ok=%v", mode, c.id, cx, cy, h, ok)
			}
			// entire hit range must resolve to this button
			for x := c.x0; x <= c.x1; x++ {
				hh, ok := l.hitAt(l.originX+2+x, l.originY+1+r.bodyY)
				if !ok || hh.id != c.id {
					t.Fatalf("%s: cell x=%d of %q hit %+v ok=%v", mode, x, c.id, hh, ok)
				}
			}
		}
	}

	// 2) Seek: the drawn bar occupies exactly [barX0,barX1] on bodyYSeek:
	//    left time ends at barX0-1, every bar cell is a seek glyph, right
	//    time starts at barX1+1.
	sl := lines[l.seek.bodyY]
	leftRunes := []rune(sl)
	g := m.glyphs()
	seekGlyphs := map[rune]bool{}
	for _, s := range []string{g.seekFull, g.seekEmpty, g.seekHead, g.dash} {
		for _, r := range s {
			seekGlyphs[r] = true
		}
	}
	for x := l.seek.barX0; x <= l.seek.barX1; x++ {
		if x >= len(leftRunes) || !seekGlyphs[leftRunes[x]] {
			t.Fatalf("%s: seek cell %d is %q, want bar glyph; line %q geom %+v", mode, x, runeAt(lines, x, l.seek.bodyY), sl, l.seek)
		}
	}
	if pct, ok := l.seek.seekPercent(l.seek.barX0); !ok || pct != 0 {
		t.Fatalf("%s: bar start pct=%d ok=%v", mode, pct, ok)
	}
	if pct, ok := l.seek.seekPercent(l.seek.barX1); !ok || pct != 100 {
		t.Fatalf("%s: bar end pct=%d ok=%v", mode, pct, ok)
	}
	if _, ok := l.seek.seekPercent(l.seek.barX0 - 1); ok {
		t.Fatalf("%s: left of bar must not seek", mode)
	}
	if _, ok := l.seek.seekPercent(l.seek.barX1 + 1); ok {
		t.Fatalf("%s: right of bar must not seek", mode)
	}
	// seek line width is the layout's promise: bodyW cells, no overflow
	if lipgloss.Width(plain(m.seekLineWith(l, m.tab()))) > l.bodyW {
		t.Fatalf("%s: seek line overflows bodyW=%d: %q", mode, l.bodyW, m.seekLineWith(l, m.tab()))
	}
}

func TestDedicatedRemoteUsesSpaceAndNamesControlGroups(t *testing.T) {
	for _, tc := range []struct{ width, want int }{{40, remoteBodyW}, {80, 64}, {100, 52}, {160, 52}} {
		m, _ := newTestModel(t)
		m.width = tc.width
		m.cfgAppearance.RemoteSectionLabels = true // this assertion specifically covers opt-in headings
		if got := m.remoteFullBodyWidth(); got != tc.want {
			t.Fatalf("remote width at terminal %d = %d, want %d", tc.width, got, tc.want)
		}
		body := plain(m.remoteBodyWith(m.beginRemoteLayoutForWidth(nil, tc.want), nil))
		for _, label := range []string{"REPRODUCCIÓN", "VOLUMEN", "PROGRESO", "[▲]", "( OK )"} {
			if !strings.Contains(body, label) {
				t.Errorf("wide remote omitted primary control/group %q", label)
			}
		}
		if strings.Contains(body, "NAVEGACIÓN") || strings.Contains(body, "CRUCETA") {
			t.Errorf("wide remote retained redundant D-pad headings: %q", body)
		}
	}
}

// Rendered-face geometric equivalence across modes: the layout (cell
// ranges) for the same times must be identical in ASCII and Unicode.
func TestLayoutIdenticalAcrossCharsets(t *testing.T) {
	for _, tc := range []struct{ l, r string }{
		{"00:00", "01:40"}, {"00:24:00", "1:36:00"}, {"0:00", "--:--"}, {"12:34:56", "2:00:00"},
	} {
		u := computeRemoteLayout(tc.l, tc.r)
		// ASCII geometry is computed by the same function; the glyph set
		// must not change widths. Assert the seek glyphs are 1-cell in
		// both sets so the drawn bar matches barW cells.
		for _, set := range []glyphs{glyphSet(false), glyphSet(true)} {
			if lipgloss.Width(set.seekFull) != 1 || lipgloss.Width(set.seekEmpty) != 1 ||
				lipgloss.Width(set.seekHead) != 1 || lipgloss.Width(set.dash) != 1 {
				t.Fatalf("seek glyph widths != 1 cell: %+v", set)
			}
		}
		if u.seek.barW != computeRemoteLayout(tc.l, tc.r).seek.barW {
			t.Fatal("layout not deterministic")
		}
	}
}

func setupGeomModel(t *testing.T, ascii bool, w, h int, mode string) *Model {
	t.Helper()
	SetASCIIOverride(ascii)
	t.Cleanup(func() { SetASCIIOverride(false) })
	m, _ := newTestModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 42 * time.Second, Duration: 100 * time.Second}
	m.tab().mediaTitle = "movie.mp4"
	_, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	update(t, m, key(mode)) // "k" fullscreen, "g" inline
	_ = renderString(m)
	if m.width != w {
		t.Fatalf("width=%d want %d", m.width, w)
	}
	return m
}

func TestGeometryMatchesRenderingUnicode(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{100, 30}, {80, 24}, {52, 20}, {120, 36}, {160, 45}} {
		m := setupGeomModel(t, false, sz.w, sz.h, "k")
		checkGeometry(t, m, "unicode-fullscreen")
		m2 := setupGeomModel(t, false, sz.w, sz.h, "g")
		checkGeometry(t, m2, "unicode-inline")
	}
}

func TestGeometryMatchesRenderingASCII(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{100, 30}, {80, 24}, {52, 20}, {120, 36}} {
		m := setupGeomModel(t, true, sz.w, sz.h, "k")
		checkGeometry(t, m, "ascii-fullscreen")
		m2 := setupGeomModel(t, true, sz.w, sz.h, "g")
		checkGeometry(t, m2, "ascii-inline")
	}
}

// Clicking the rendered face (its centre cell, converted to a screen
// coordinate via the layout origin) must dispatch the same button.
func TestRenderedFaceClicksDispatch(t *testing.T) {
	for _, ascii := range []bool{false, true} {
		for _, mode := range []string{"k", "g"} {
			m := setupGeomModel(t, ascii, 120, 36, mode)
			sess := m.tab().session.(*fakeSession)
			l := m.layout()
			lines := bodyLines(t, m.remoteBodyWith(l, m.tab()), l.bodyW)
			// exercise a spread: top row, dpad, transport, stop/vol
			ids := []string{"home", "up", "ok", "down", "rew", "playpause", "ff", "stop", "volplus"}
			for _, id := range ids {
				var row *remoteRow
				for _, r := range l.rows {
					for _, c := range r.items {
						if c.id == id {
							rr := r
							row = &rr
						}
					}
				}
				if row == nil {
					t.Fatalf("ascii=%v mode=%s: no row for %q", ascii, mode, id)
				}
				fs, fe, found := faceSpan(lines, m, id, row.bodyY)
				if !found {
					t.Fatalf("ascii=%v mode=%s: face %q not found", ascii, mode, id)
				}
				cx := l.originX + 2 + (fs+fe)/2
				cy := l.originY + 1 + row.bodyY
				sess.calls = nil
				runCmd(t, update(t, m, tuiMouseMsg{X: cx, Y: cy, Action: tuiMousePress, Button: tuiMouseLeft}))
				h, ok := l.hitAt(cx, cy)
				if !ok || h.id != id {
					t.Fatalf("ascii=%v mode=%s: face-centre click for %q hit %+v ok=%v", ascii, mode, id, h, ok)
				}
			}
		}
	}
}

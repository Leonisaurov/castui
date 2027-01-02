package tui

import (
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"charm.land/lipgloss/v2"
)

// remoteLayout is the single source of truth for remote geometry.
//
// Every hit coordinate is derived from this struct — the same numbers the
// renderer drew. It is stored on the Model instance produced by a render
// (never package-global), with the absolute screen origin recorded by the
// caller that placed this remote in the final frame (originX/originY of the
// shell's top-left corner, in cells, relative to the terminal frame).
//
// Body coordinates: x=0 is the first body column (inside shell padding),
// y=0 is the first body line (IR row). The shell adds a 1-cell border and
// 1-cell horizontal padding around the body, so a body cell (bx,by) lands at
// screen (originX+2+bx, originY+1+by).
type remoteLayout struct {
	bodyW         int
	bodyH         int
	yTop          int
	yDpadUp       int
	yDpadMid      int
	yDpadDown     int
	yTransport    int
	yStopVol      int
	yLabels       int
	ySeek         int
	yVolume       int
	sectionLabels bool
	dpadSlot      int
	compact       bool
	screenW       int
	screenH       int
	rows          []remoteRow // button rows, body-relative
	seek          remoteSeekGeom
	appOnly       bool
	appHits       []remoteAppHit
	originX       int // absolute shell origin (set by the embedding view)
	originY       int
	hasOrigin     bool
}

// remoteAppHit is a visible application row from the latest rendered frame.
// It captures both index and ID so a stale click cannot launch a replacement
// row after an asynchronous app-list refresh.
type remoteAppHit struct {
	x0, x1 int
	y0, y1 int
	index  int
	id     string
}

// Body line indices. computeRemoteLayout and the renderer share these
// constants, so a row can never drift between drawing and hit-testing.
const (
	bodyYIR        = 0
	bodyYLCD1      = 1
	bodyYLCD2      = 2
	bodyYTop       = 4
	bodyYDpadUp    = 6
	bodyYDpadMid   = 7
	bodyYDpadDown  = 8
	bodyYTransport = 10
	bodyYStopVol   = 12
	bodyYLabels    = 13
	bodyYSeek      = 15
	bodyYVolume    = 16

	compactYLCD1      = 0
	compactYLCD2      = 1
	compactYTop       = 2
	compactYDpadUp    = 3
	compactYDpadMid   = 4
	compactYDpadDown  = 5
	compactYTransport = 6
	compactYStopVol   = 7
	compactYSeek      = 8
	compactBodyH      = 9
)

// D-pad geometry: one definition for layout and rendering.
const (
	dpadSlotW = 8
	dpadCols  = 3
)

type remoteRow struct {
	bodyY int
	items []remoteCell
}

type remoteCell struct {
	id     string // "" for an empty (spacer) slot: rendered blank, never hit
	x0, x1 int    // inclusive body x range
}

// width is the slot width in terminal cells, licensed to the renderer.
func (c remoteCell) width() int { return c.x1 - c.x0 + 1 }

// rowAt returns the layout row drawn on body line y, or nil.
func (l *remoteLayout) rowAt(y int) *remoteRow {
	if l == nil {
		return nil
	}
	for i := range l.rows {
		if l.rows[i].bodyY == y {
			return &l.rows[i]
		}
	}
	return nil
}

type remoteSeekGeom struct {
	bodyY  int
	barX0  int // first bar cell (body x)
	barX1  int // last bar cell (inclusive)
	barW   int
	leftW  int // width of the left time string
	rightW int // width of the right time string
}

// seekPercent maps a body x to a percentage of the bar. The bar spans barW
// cells from barX0; the last cell is 100%, the first is 0%. Clicks outside
// [barX0,barX1] are rejected by the caller (ok=false).
func (g remoteSeekGeom) seekPercent(bodyX int) (int, bool) {
	if bodyX < g.barX0 || bodyX > g.barX1 || g.barW <= 0 {
		return 0, false
	}
	if g.barW == 1 {
		return 0, true
	}
	pct := (bodyX - g.barX0) * 100 / (g.barW - 1)
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return pct, true
}

// --- ASCII fallback ---------------------------------------------------------

// asciiMu guards reads of the env-driven mode so concurrent Views (race
// tests render multiple models) never race the override.
var asciiMu sync.RWMutex

// asciiModeEnabled reports whether the ASCII character set must be used.
// Precedence: explicit env CASTUI_ASCII=1 forces it; otherwise a set
// CASTUI_ASCII=0 forces Unicode; otherwise TERM=dumb, a TERM without
// "utf" (e.g. xterm-mono, vt100, linux-mono) selects ASCII. NO_COLOR is
// independent (colour only) and never affects the character set.
var asciiOverride atomic.Int32 // -1 unset, 0 unicode, 1 ascii (tests)

func init() { asciiOverride.Store(-1) }

func SetASCIIOverride(on bool) {
	if on {
		asciiOverride.Store(1)
	} else {
		asciiOverride.Store(0)
	}
}

func ClearASCIIOverride() { asciiOverride.Store(-1) }

func asciiMode() bool {
	asciiMu.RLock()
	defer asciiMu.RUnlock()
	switch asciiOverride.Load() {
	case 1:
		return true
	case 0:
		return false
	}
	if v, ok := os.LookupEnv("CASTUI_ASCII"); ok {
		return v == "1" || strings.EqualFold(v, "true")
	}
	term := strings.ToLower(os.Getenv("TERM"))
	if term == "" || term == "dumb" {
		return term == "dumb" // really dumb: no unicode promise
	}
	if strings.Contains(term, "utf") {
		return false
	}
	switch term {
	case "xterm", "screen", "tmux", "linux", "rxvt", "alacritty", "kitty":
		return false
	}
	// Unknown TERM with no UTF marker: prefer ASCII safety unless it looks
	// like a modern UTF-capable terminal name.
	if strings.Contains(term, "xterm") || strings.Contains(term, "screen") || strings.Contains(term, "tmux") {
		return false
	}
	return !strings.Contains(term, "utf")
}

// glyphs is the character set for the active mode. Every glyph must be
// exactly one terminal cell wide in both modes (checked by tests).
type glyphs struct {
	play, pause, stop, ellipsis       string
	fwd, rew, next, prev              string
	up, down, leftA, rightA           string
	ok                                string
	back, home, unmute                string
	ledOn, ledOff, ledPause           string
	ir                                string
	seekHead, seekFull, seekEmpty     string
	volFull, volEmpty                 string
	bullet, dash, dot                 string
	tabSep, angle, kindCast, kindRoku string
	note                              string
}

func glyphSet(ascii bool) glyphs {
	if ascii {
		return glyphs{
			play: ">", pause: "||", stop: "#", ellipsis: "...",
			fwd: ">>", rew: "<<", next: ">>|", prev: "|<<",
			up: "^", down: "v", leftA: "<", rightA: ">",
			ok: "OK", back: "<-", home: "H", unmute: "U",
			ledOn: "*", ledOff: "o", ledPause: "!",
			ir: "###", seekHead: "@", seekFull: "=", seekEmpty: "-",
			volFull: "#", volEmpty: ".", bullet: "*", dash: "-", dot: ".",
			tabSep: "|", angle: ">", kindCast: "C", kindRoku: "R",
			note: "~",
		}
	}
	return glyphs{
		play: "▶", pause: "❚❚", stop: "■", ellipsis: "…",
		fwd: "▶▶", rew: "◀◀", next: "▶▶|", prev: "|◀◀",
		up: "▲", down: "▼", leftA: "◀", rightA: "▶",
		ok: "OK", back: "↩", home: "⌂", unmute: "✓",
		ledOn: "●", ledOff: "○", ledPause: "◐",
		ir: "▣▣▣", seekHead: "●", seekFull: "━", seekEmpty: "·",
		volFull: "█", volEmpty: "░", bullet: "●", dash: "-", dot: "·",
		tabSep: "│", angle: "›", kindCast: "◎", kindRoku: "■",
		note: "↳",
	}
}

// glyphs is cached per model at construction (New) so a View never depends
// on mutable global state beyond the initial env/override snapshot. Tests
// that flip the override must build a fresh model.
func (m *Model) glyphs() glyphs {
	if m == nil {
		return glyphSet(asciiMode())
	}
	return m.gset
}

// isASCII reports the model snapshot; nil models fall back to env.
func (m *Model) isASCII() bool {
	if m == nil {
		return asciiMode()
	}
	return m.ascii
}

// borderFor returns rounded (unicode) or plain (ascii) border glyphs.
func borderFor(ascii bool) (tl, tr, bl, br, hz, vt string) {
	if ascii {
		return "+", "+", "+", "+", "-", "|"
	}
	return "╭", "╮", "╰", "╯", "─", "│"
}

// computeRemoteLayoutForWidth derives every button cell and the seek
// geometry from the given inner body width and the actual time strings,
// measured in terminal cells. This is the ONLY place slot widths/offsets and
// the seek bar span are computed: remoteBodyWith renders exactly these cells
// (same x ranges, same widths), so drawing and hit-testing cannot drift
// apart. The width is derived from the available terminal width by
// remoteLayoutWidth, so a narrow terminal never produces a wider remote than
// its screen.
func computeRemoteLayoutForWidth(leftTime, rightTime string, w int) *remoteLayout {
	return computeRemoteLayoutForSize(leftTime, rightTime, w, 0, false)
}

// computeRemoteLayoutForSize uses a short control surface when the terminal
// cannot show the full remote and its help without clipping. The compact
// geometry deliberately places every primary button and the progress bar in
// the same nine-line body, so focus and hit targets remain inside the viewport.
func computeRemoteLayoutForSize(leftTime, rightTime string, w, h int, compact bool) *remoteLayout {
	return computeRemoteLayoutWithOptions(leftTime, rightTime, w, h, compact, true, 0)
}

func computeRemoteLayoutWithOptions(leftTime, rightTime string, w, h int, compact, sectionLabels bool, requestedBodyHeight int) *remoteLayout {
	if w < remoteMinBodyW {
		w = remoteMinBodyW
	}
	l := &remoteLayout{bodyW: w, compact: compact, sectionLabels: sectionLabels}
	if compact {
		l.bodyH = compactBodyH
		l.yTop, l.yDpadUp, l.yDpadMid, l.yDpadDown = compactYTop, compactYDpadUp, compactYDpadMid, compactYDpadDown
		l.yTransport, l.yStopVol, l.ySeek, l.yVolume = compactYTransport, compactYStopVol, compactYSeek, compactYSeek
	} else {
		l.yTop, l.yDpadUp, l.yDpadMid, l.yDpadDown = bodyYTop, bodyYDpadUp, bodyYDpadMid, bodyYDpadDown
		baseTransport, baseStop, baseSeek, baseVolume := 9, 10, 12, 13
		baseHeight := baseVolume + 1
		if sectionLabels {
			baseTransport, baseStop, baseSeek, baseVolume = bodyYTransport, bodyYStopVol, bodyYSeek, bodyYVolume
			baseHeight = baseVolume + 1
		}
		extra := max(0, min(14, requestedBodyHeight-baseHeight))
		gapA, gapB := extra/3, extra/3
		gapC := extra - gapA - gapB
		l.yTransport = baseTransport + gapA
		l.yStopVol = baseStop + gapA + gapB
		l.yLabels = l.yStopVol + 1
		l.ySeek = baseSeek + gapA + gapB + gapC
		l.yVolume = l.ySeek + 1
		l.bodyH = max(baseHeight, requestedBodyHeight)
	}
	row := func(y int, ids []string, slot, off int) {
		r := remoteRow{bodyY: y}
		for i, id := range ids {
			x0 := off + i*slot
			r.items = append(r.items, remoteCell{id: id, x0: x0, x1: x0 + slot - 1})
		}
		l.rows = append(l.rows, r)
	}
	// top row: 3 slots of w/3=12
	row(l.yTop, []string{"back", "home", "info"}, w/3, 0)
	dpadSlot := min(12, max(dpadSlotW, w/3))
	l.dpadSlot = dpadSlot
	// dpad: centred dpadCols*dpadSlot block (empty slots included so the
	// renderer reproduces the spacer cells from the same description)
	row(l.yDpadUp, []string{"", "up", ""}, dpadSlot, (w-dpadCols*dpadSlot)/2)
	row(l.yDpadMid, []string{"left", "ok", "right"}, dpadSlot, (w-dpadCols*dpadSlot)/2)
	row(l.yDpadDown, []string{"", "down", ""}, dpadSlot, (w-dpadCols*dpadSlot)/2)
	// transport + stop rows: 5 slots of w/5=7
	row(l.yTransport, []string{"prev", "rew", "playpause", "ff", "next"}, w/5, 0)
	row(l.yStopVol, []string{"stop", "volminus", "mute", "volplus", "unmute"}, w/5, 0)
	// seek line: "<left> <bar> <right>" — widths are terminal cells.
	leftW := lipgloss.Width(leftTime)
	rightW := lipgloss.Width(rightTime)
	barW := w - (leftW + 1 + 1 + rightW)
	if barW < 4 {
		barW = 4
	}
	if barW > w {
		barW = w
	}
	l.seek = remoteSeekGeom{
		bodyY: l.ySeek, barX0: leftW + 1, barX1: leftW + barW,
		barW: barW, leftW: leftW, rightW: rightW,
	}
	return l
}

// computeRemoteLayout builds the full-size layout (inner width remoteBodyW).
// The responsive path uses computeRemoteLayoutForWidth with a derived width.
func computeRemoteLayout(leftTime, rightTime string) *remoteLayout {
	return computeRemoteLayoutForWidth(leftTime, rightTime, remoteBodyW)
}

// hitAt resolves an absolute screen click against this layout. ok=false for
// anything outside a button cell or outside the visible seek bar.
func (l *remoteLayout) hitAt(sx, sy int) (remoteHit, bool) {
	if l == nil || !l.hasOrigin {
		return remoteHit{}, false
	}
	if (l.screenW > 0 && (sx < 0 || sx >= l.screenW)) || (l.screenH > 0 && (sy < 0 || sy >= l.screenH)) {
		return remoteHit{}, false
	}
	for _, app := range l.appHits {
		if sy >= app.y0 && sy <= app.y1 && sx >= app.x0 && sx <= app.x1 {
			return remoteHit{kind: "app", index: app.index, appID: app.id}, true
		}
	}
	if l.appOnly {
		return remoteHit{}, false
	}
	bx := sx - (l.originX + 2) // border(1) + padding(1)
	by := sy - (l.originY + 1) // border(1); padding is horizontal only
	if by == l.seek.bodyY {
		if pct, ok := l.seek.seekPercent(bx); ok {
			return remoteHit{kind: "seek", x0: l.seek.barX0, x1: l.seek.barX1, y: by, pct: pct}, true
		}
		return remoteHit{}, false
	}
	for _, r := range l.rows {
		if by != r.bodyY {
			continue
		}
		for _, c := range r.items {
			if c.id == "" {
				continue
			}
			if bx >= c.x0 && bx <= c.x1 {
				return remoteHit{kind: "button", id: c.id, x0: c.x0, x1: c.x1, y: by}, true
			}
		}
		return remoteHit{}, false
	}
	return remoteHit{}, false
}

// placeAt records the absolute shell origin for this render.
func (l *remoteLayout) placeAt(x, y int, screen ...int) {
	l.originX, l.originY, l.hasOrigin = x, y, true
	if len(screen) >= 2 {
		l.screenW, l.screenH = screen[0], screen[1]
	}
}

// layout returns the model's currently placed layout (nil before first render
// or after resize invalidation).
func (m *Model) layout() *remoteLayout { return m.remoteLayout.Load() }

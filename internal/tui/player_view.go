package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/compat"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
)

// ---------------------------------------------------------------------------
// Main-screen player panel.
//
// Rebuilt to read as a media player, not a dashboard:
//
//	┌─ REPRODUCIENDO ─────────────── ▶ PLAYING ─┐
//	│ ▓▓▓▓  movie.mkv                    1080p  │
//	│ ▓▓▓▓  /media/videos/movie.mkv    HEVC    │
//	│ ▓▓▓▓  24:10 ━━━●──────── 1:36:00 · -1:11:50│
//	│ ▓▓▓▓  [◀◀] [▶/❚❚] [▶▶]   vol ▂▄▆ 42%  🔇  │
//	│        siguiente: song.flac (2/5)         │
//	└──────────────────────────────────────────┘
//
// Honesty rules: artwork uses local explicit covers or a bounded local video
// frame (otherwise a generated text tile); metadata (codec/resolution) comes
// from ffprobe via probeInfo and is omitted when unknown; the remaining time
// is derived from receiver position + duration. When
// nothing is loaded, the panel offers the real next actions (l archivos,
// u URL, g remoto) instead of a bare "(sin medio cargado)".
// ---------------------------------------------------------------------------

// mainSeekGeom is the drawn main-screen seek bar of the latest render.
type mainSeekGeom struct {
	lineY      int // absolute frame line of the bar row
	barX0      int // frame x of first bar cell
	barX1      int // frame x of last bar cell (inclusive)
	borderOffX int // 0 in narrow (no panel), else panel border+padding offset
	lineOffset int // row in the rendered player content, before shell borders
}

func (g *mainSeekGeom) percentAt(x int) (int, bool) {
	if g == nil || x < g.barX0 || x > g.barX1 {
		return 0, false
	}
	w := g.barX1 - g.barX0 + 1
	if w <= 1 {
		return 0, true
	}
	pct := (x - g.barX0) * 100 / (w - 1)
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return pct, true
}

// handleMainSeekMouse previews while dragging and sends once on release.
func (m *Model) handleMainSeekMouse(msg tuiMouseMsg) (tea.Model, tea.Cmd) {
	tb := m.tab()
	if tb == nil || m.mainSeek == nil {
		return m, nil
	}
	if tb.seek != nil && tb.seek.drag != nil {
		g := *tb.seek.drag
		if msg.Action == tuiMouseMotion {
			m.dragSeek(tb, g, msg.X, false)
			return m, nil
		}
		if msg.Action == tuiMouseRelease {
			m.dragSeek(tb, g, msg.X, true)
			return m, nil
		}
	}
	if msg.Action != tuiMousePress || msg.Button != tuiMouseLeft {
		return m, nil
	}
	if !capabilitiesFor(tb).Seek {
		return m, nil
	}
	if msg.Y != m.mainSeek.lineY {
		return m, nil
	}
	g := *m.mainSeek
	// A press must begin on the painted bar itself. dragSeek intentionally
	// clamps later motion/release to either end, but applying that clamp to the
	// initial press turns nearby artwork or margins on the same row into seeks.
	if _, ok := g.percentAt(msg.X); !ok {
		return m, nil
	}
	m.dragSeek(tb, g, msg.X, false)
	return m, nil
}

// coverTile renders a size-matched fallback so the text column and mouse
// seek geometry stay aligned when artwork dimensions vary by viewport.
func (m *Model) coverTile(kind mediaKind, width, height int) string {
	g := m.glyphs()
	glyph := g.play
	bg := compat.AdaptiveColor{Light: lipgloss.Color("#9ca3af"), Dark: lipgloss.Color("#6b7280")}
	switch kind {
	case kindVideo:
		glyph = g.play
		bg = compat.AdaptiveColor{Light: lipgloss.Color("#0f766e"), Dark: lipgloss.Color("#2dd4bf")}
	case kindAudio:
		glyph = g.note
		bg = compat.AdaptiveColor{Light: lipgloss.Color("#b45309"), Dark: lipgloss.Color("#f59e0b")}
	case kindImage:
		glyph = "@"
		bg = compat.AdaptiveColor{Light: lipgloss.Color("#a21caf"), Dark: lipgloss.Color("#e879f9")}
	case kindPlaylist:
		glyph = "#"
		bg = collColor()
	}
	if m.isASCII() {
		switch kind {
		case kindVideo:
			glyph = ">"
		case kindAudio:
			glyph = "~"
		}
	}
	width = max(1, width)
	height = max(1, height)
	st := lipgloss.NewStyle().Width(width).Height(height).Background(bg).
		Foreground(lipgloss.Color("0")).Align(lipgloss.Center, lipgloss.Center).Bold(true)
	if kind == kindNone() {
		return st.Render(mutedStyle.Render("( )"))
	}
	return st.Render(glyph)
}

func kindNone() mediaKind { return mediaKind(-1) }

func collColor() compat.AdaptiveColor {
	return compat.AdaptiveColor{Light: lipgloss.Color("#155e75"), Dark: lipgloss.Color("#22d3ee")}
}

// kindOfTab classifies the currently loaded media (honest: from the file
// path/mime we actually loaded; external playback has none).
func kindOfTab(tb *tab) mediaKind {
	if tb == nil || tb.mediaURL == "" {
		return kindNone()
	}
	if tb.filePath != "" {
		return classifyPath(tb.filePath)
	}
	// URL-loaded media: we don't retain an extension reliably; probe
	// container hints at video. Default to video only if probe says so.
	if tb.probeInfo.VideoCodec != "" {
		return kindVideo
	}
	return kindNone()
}

// volumeBar renders a 10-cell volume meter (same glyphs as the remote).
func (m *Model) volumeBar(tb *tab) string {
	g := m.glyphs()
	switch {
	case tb.relVol != nil:
		if tb.muted {
			return mutedStyle.Render("vol sistema · mute")
		}
		return mutedStyle.Render("vol sistema " + g.up + g.down)
	case tb.volumeKnown:
		w := 10
		filled := clamp(tb.volume*w/100, 0, w)
		bar := lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Render(strings.Repeat(g.volFull, filled)) +
			mutedStyle.Render(strings.Repeat(g.volEmpty, w-filled))
		s := fmt.Sprintf("vol %d%%", tb.volume)
		if tb.muted {
			s = "mute"
		}
		return s + " " + bar
	default:
		if tb.volumeCtl == nil && tb.relVol == nil {
			return ""
		}
		return "vol ?"
	}
}

// nowPlayingNew is the rebuilt player panel (used by mainView2).
func (m *Model) nowPlayingNew(tb *tab, innerW int) string {
	g := m.glyphs()
	dur := m.duration(tb)
	pos := tb.state.Position
	title := tb.mediaTitle
	if title == "" {
		title = "(sin medio cargado)"
	}
	// Header line: label left, state badge right.
	head := labelStyle.Render(m.playbackHeader(tb))
	badge := m.badge(tb)
	headLine := head
	if gap := innerW - lipgloss.Width(headLine) - lipgloss.Width(badge); gap > 1 {
		headLine += strings.Repeat(" ", gap) + badge
	}

	kind := kindOfTab(tb)
	tileCells := 8
	if innerW >= 48 {
		tileCells = 12
	}
	if innerW >= 72 {
		tileCells = 16
	}
	if m.modularWorkbenchEnabled() && innerW >= 60 {
		// The wide workbench reserves a generous media area; retain the
		// artwork's aspect ratio while using that space more intentionally.
		tileCells = 24
	}
	tileW := tileCells + 2 // artwork plus a deliberate text gutter
	// Under 18 rows, the player shares the screen with four lines of
	// workspace chrome. Favor the title, confirmed time and controls over
	// artwork/help/queue detail so the entire frame stays in the viewport.
	if m.height > 0 && m.height < 18 {
		tileW = 0
	}
	if innerW < 30 {
		tileW = 0
	}
	var tile string
	if tileW > 0 {
		tileH := max(4, tileCells*9/16)
		tile = m.artworkTile(tb, kind, tileCells, tileH)
	} else {
		m.pendingGraphics += m.artworkDisplay.Hide()
		tile = ""
	}

	// Text column
	var tc []string
	tc = append(tc, titleStyle.Render(m.truncate(title, max(8, innerW-tileW))))
	// Subtitle: honest metadata only.
	sub := m.playerSubline(tb)
	if sub != "" {
		tc = append(tc, mutedStyle.Render(m.truncate(sub, max(8, innerW-tileW))))
	}
	// Times: elapsed / duration · remaining (derived, not fabricated)
	times := formatDuration(pos) + " / " + formatDurationOrDash(dur)
	if dur > 0 {
		rem := dur - pos
		if rem < 0 {
			rem = 0
		}
		times += "  ·  -" + formatDuration(rem)
	}
	tc = append(tc, mutedStyle.Render(times))
	if detail := m.progressLabel(tb); detail != "" {
		tc = append(tc, mutedStyle.Render(detail))
	}

	barW := innerW - tileW
	if barW < 8 {
		barW = 8
	}
	if barW > 48 {
		barW = 48
	}
	// At very narrow widths the text column itself is < innerW-tileW: shrink
	// the tile gap contribution by capping to what fits the panel.
	if barW < 6 {
		barW = 6
	}
	barPos := pos
	if tb.seek != nil {
		barPos = tb.seek.target
	}
	bar := m.progressBar(barPos, dur, barW)
	tc = append(tc, bar)
	barTextRow := len(tc) - 1
	if capabilitiesFor(tb).Seek && m.height >= 18 {
		fine := fmt.Sprintf("%s/%s ±1s", m.effectiveKey(config.KeySeekFineBack), m.effectiveKey(config.KeySeekFineAhead))
		if tb.dev.Kind == device.KindRoku {
			fine = fmt.Sprintf("%s/%s <10s no soportado", m.effectiveKey(config.KeySeekFineBack), m.effectiveKey(config.KeySeekFineAhead))
		}
		keys := fmt.Sprintf("%s/%s ±10s · %s · [/] ±60s · ctrl+g hora/%% · click/arrastra",
			m.effectiveKey(config.KeySeekBack), m.effectiveKey(config.KeySeekForward), fine)
		if tb.dev.Kind == device.KindRoku {
			keys += " · Roku aprox. 10s/tecla, busca por lotes acotados"
		}
		tc = append(tc, mutedStyle.Render(m.truncate(keys, max(8, innerW-tileW))))
	}

	// Transport line: glyph buttons with key hints + volume meter.
	// The volume joins the same line only when it fits whole; truncating
	// here would cut the meter mid-bar (seen in screenshots), so when it
	// does not fit it goes on its own line instead.
	vol := m.volumeBar(tb)
	trans := m.transportLine(tb, g, innerW-tileW)
	tline := trans
	if vol != "" {
		gap := (innerW - tileW) - lipgloss.Width(tline) - lipgloss.Width(vol)
		if gap >= 2 {
			tline += strings.Repeat(" ", gap) + vol
		} else {
			tc = append(tc, trans)
			tc = append(tc, vol)
			tline = ""
		}
	}
	if tline != "" {
		tc = append(tc, tline)
	}

	// The bar remains informative for every transport, but only seek-capable
	// sessions register mouse interaction geometry.
	m.pendingSeek = nil
	if capabilitiesFor(tb).Seek {
		// Geometry is relative to the text column start; the caller adds the
		// panel border/padding and tile offset (recorded in borderOffX).
		m.pendingSeek = &mainSeekGeom{barX0: 0, barX1: barW - 1, borderOffX: tileW}
		// The cover and text column share the body row. Optional subtitle,
		// receiver detail and seek hints change the bar's vertical position;
		// record the row actually assembled above instead of assuming a fixed
		// offset in the outer panel.
		m.pendingSeek.lineOffset = 1 + barTextRow
	}

	// Next-up / queue line
	if qline := m.nextUpLine(tb); qline != "" && m.height >= 18 {
		tc = append(tc, mutedStyle.Render(m.truncate(qline, max(8, innerW-tileW))))
	}

	var body string
	if tileW > 0 {
		body = lipgloss.JoinHorizontal(lipgloss.Top, tile, "  ", strings.Join(tc, "\n"))
	} else {
		body = strings.Join(tc, "\n")
	}
	lines := []string{headLine, body}
	if tb.state.ErrorMessage != "" {
		lines = append(lines, errorStyle.Render("! "+tb.state.ErrorMessage))
	}
	if warn := tb.probeInfo.Warning(); warn != "" {
		lines = append(lines, warnStyle.Render("! "+warn))
	}
	if tb.hintBanner != "" {
		lines = append(lines, warnStyle.Render("! Roku: "+tb.hintBanner))
	}
	return strings.Join(lines, "\n")
}

// playerSubline keeps source details short and local; a private filesystem
// path is not useful in the main playback hierarchy.
func (m *Model) playerSubline(tb *tab) string {
	if tb.filePath != "" && tb.mediaURL != "" {
		return "Archivo local"
	}
	if s := tb.probeInfo.Summary(); s != "" {
		return s
	}
	if s := tb.probeInfo.Resolution(); s != "" {
		return s
	}
	return ""
}

func (m *Model) transportLine(tb *tab, g glyphs, textW int) string {
	caps := capabilitiesFor(tb)
	var full, compact []string
	if caps.Seek {
		full = append(full, "["+g.rew+" -10s]")
		compact = append(compact, "["+g.rew+" 10]")
	}
	switch tb.state.PlayerState {
	case "PLAYING":
		if caps.Pause {
			full = append(full, "["+g.pause+" espacio]")
			compact = append(compact, "["+g.pause+"]")
		}
	case "PAUSED":
		if caps.Play {
			full = append(full, "["+g.play+" espacio]")
			compact = append(compact, "["+g.play+"]")
		}
	default:
		if caps.Play {
			full = append(full, "["+g.play+" espacio]")
			compact = append(compact, "["+g.play+"]")
		}
	}
	if caps.Seek {
		full = append(full, "["+g.fwd+" +10s]")
		compact = append(compact, "["+g.fwd+" 10]")
	}
	// Full labels when they fit whole; compact glyph-only form otherwise.
	// Wrapping/clipping a fixed button row mid-button reads as broken,
	// so the form is chosen by the available text width (keys remain in
	// the footer).
	if caps.Stop && tb.ownsActiveMedia() {
		full = append(full, "["+g.stop+" s]")
		compact = append(compact, "["+g.stop+"]")
	}
	if len(full) == 0 {
		return mutedStyle.Render("sin controles de reproducción disponibles")
	}
	if joined := strings.Join(full, " "); lipgloss.Width(joined) <= textW {
		return joined
	}
	return strings.Join(compact, " ")
}

func (m *Model) nextUpLine(tb *tab) string {
	n := tb.q.Len()
	if n == 0 {
		return "cola vacía · l archivos para añadir"
	}
	idx := tb.q.Index()
	s := fmt.Sprintf("cola %d/%d", idx+1, n)
	if it, ok := tb.q.At(idx + 1); ok {
		s += " · siguiente: " + it.Title
	} else if n > 1 {
		s += " · fin de la cola"
	}
	return s
}

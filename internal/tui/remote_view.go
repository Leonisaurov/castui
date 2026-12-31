package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/compat"

	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/remote"
)

// Physical remote rendering.
//
// Body (width 36 cells inside a rounded shell):
//
//   ╭────────────────────────────────╮
//   │  CASTUI · LIVINGROOMCAST   ●   │  IR window + status LED
//   │  ┌──────────────────┐          │
//   │  │   ▶ 01:23:45     │          │  LCD
//   │  │  12:34 / 1:36:00 │          │
//   │  └──────────────────┘          │
//   │      ↩       ⌂       i         │  top row (Roku)
//   │           ▲                    │
//   │        ◀  [OK]  ▶              │  D-pad
//   │           ▼                    │
//   │ |◀◀  ◀◀ │▶❚❚│ ▶▶  ▶▶|        │  transport (play raised)
//   │  ■     −    ✕     +     ✓      │  stop / volume / unmute
//   │  STOP VOL− MUTE VOL+ UNMUTE    │  labels under volume row
//   │  ━━━━━━━●━━━━━━━━━━━━━━━       │  seek track
//   │  ↑↓←→·enter·p·f/rfc...         │  hints
//   ╰────────────────────────────────╯
//
// Buttons are rendered as fixed-width cells so hit-testing with mouse
// coordinates is exact (no re-layout between View and click handling).

// remoteBodyW is the default inner width (excluding the 1-cell border and
// 1-cell horizontal padding on each side) of the remote shell. It is only
// the full-size value; the responsive geometry below derives the actual width
// from the available terminal width so a narrow terminal never overflows.
const remoteBodyW = 36

// remoteMinBodyW is the smallest inner width that still keeps every D-pad
// slot and the transport/stop rows meaningful. Below this the remote uses the
// compact layout (remoteCompactW) and drops the least essential rows.
const remoteMinBodyW = 24

// remoteCompactW is the inner width of the compact layout. The compact
// layout keeps the D-pad, transport and volume/stop rows in a single column
// of wide buttons so no cell is ever clipped.
const remoteCompactW = 24

var accentColor = compat.AdaptiveColor{Light: lipgloss.Color("#0f766e"), Dark: lipgloss.Color("#2dd4bf")}

var (
	remoteShell = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).
			BorderForeground(accentColor).
			Padding(0, 1).
			Width(remoteBodyW + 6)
	btnFace    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))
	btnFocus   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("6"))
	btnFlash   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("2"))
	btnDim     = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	btnPlay    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("2"))
	btnPlayFoc = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("6"))
	lcdStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Background(lipgloss.Color("0"))
	ledOn      = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	ledOff     = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	ledPause   = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
)

func (m *Model) remoteView() string {
	if m.remoteTargetOpen {
		return titleStyle.Render("mando") + m.remoteTargetView()
	}
	tb := m.tab()
	if (m.height > 0 && m.height <= 20 || m.currentRemoteLayout() == "compact") && !m.remotePairOpen && !m.remotePairStarting && !m.remoteTextOpen && !m.remoteAppMode && !m.remoteAppManual && !m.remoteTransportOpen && !m.remoteTargetOpen {
		return m.remoteCompactView(tb)
	}
	bodyW := m.remoteFullBodyWidth()
	l := m.beginRemoteLayoutForWidth(tb, bodyW)
	// Shell origin (0,3) in the un-aligned frame; placeInFrame shifts it
	// by the alignment offset afterwards so hit-testing matches the draw.
	if l != nil {
		defer func() {
			chromeLines := 0
			if tb != nil && tb.workspace.mode == workspaceRemote {
				chromeLines = m.workspaceChromeLineCount(tb)
			}
			l.placeAt(0, 3+chromeLines, m.width, m.height)
			m.remoteLayout.Store(l)
		}()
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render("mando") + mutedStyle.Render("  mando físico"))
	mode := "película"
	if m.remoteFull {
		mode = "completo"
	}
	modeSep := "  ·  "
	if m.isASCII() {
		modeSep = "  -  "
	}
	b.WriteString(mutedStyle.Render(modeSep + mode + " (a)"))
	b.WriteString("\n")
	if tb != nil {
		sep := "  ·  "
		if m.isASCII() {
			sep = "  -  "
		}
		target := tb.dev.String()
		if m.devicesSvc != nil && m.remoteDeviceID != "" {
			if physical, ok := m.devicesSvc.Device(m.remoteDeviceID); ok {
				target = physical.DisplayName
			}
		}
		b.WriteString(mutedStyle.Render(m.truncate(target+sep+providerLabel(m.remoteProvider()), m.width)))
	}
	b.WriteString("\n" + infoStyle.Render(m.truncate(m.remoteStatusLine(), m.width)) + "\n")
	b.WriteString(m.shellForModeWidth(bodyW).Render(m.remoteBodyWith(l, tb)))
	b.WriteString(m.remoteTransportView())
	b.WriteString(m.remotePairView())
	b.WriteString(m.remoteTextAppsView())
	// Shell origin (0,3) is applied by the deferred Store above (before
	// placeInFrame's alignment shift).
	if m.remoteLast != "" {
		b.WriteString("\n" + infoStyle.Render("último: "+m.remoteLast))
	}
	if m.remoteErr != "" {
		b.WriteString("\n" + errorStyle.Render("! "+m.remoteErr))
	}
	if !m.remoteFocusOK(tb) {
		if fb, ok := buttonByID(m.remoteFocus); ok {
			b.WriteString("\n" + mutedStyle.Render(fb.name+": no disponible — "+m.buttonDisabledReason(tb, fb)))
		}
	}
	if m.isASCII() {
		b.WriteString("\n" + footerStyle.Render("tab/shift+tab o ctrl+flechas: foco - enter/space: activar - flechas: D-pad"))
	} else {
		b.WriteString("\n" + footerStyle.Render("Tab/Mayús+Tab o Ctrl+flechas: foco · Enter/espacio: activar · ←↑↓→: D-pad"))
	}
	if modes := m.remoteModeShortcutsHint(); modes != "" {
		b.WriteString("\n" + footerStyle.Render(modes))
	}
	shortcuts := m.remoteActionShortcutsHint()
	closeHint := "esc cerrar · clic ratón"
	if m.isASCII() {
		closeHint = "esc cerrar - clic raton"
	}
	if shortcuts[1] != "" {
		sep := " · "
		if m.isASCII() {
			sep = " - "
		}
		closeHint = shortcuts[1] + sep + closeHint
	}
	sep := " · "
	if m.isASCII() {
		sep = " - "
	}
	b.WriteString("\n" + footerStyle.Render("a completo"+sep+shortcuts[0]))
	b.WriteString("\n" + footerStyle.Render(closeHint))
	return b.String()
}

// remoteFullBodyWidth uses available horizontal space in the dedicated F2
// view. The inline panel remains compact so it does not crowd playback. A
// ceiling keeps long labels and button groups readable on very wide terminals.
func (m *Model) remoteFullBodyWidth() int {
	if m.width <= 0 {
		return remoteBodyW
	}
	w := m.width - 8 // outer shell, page gutter and a small breathing margin
	if w < remoteBodyW {
		return remoteBodyW
	}
	if w > 64 {
		return 64
	}
	return w
}

// remoteCompactView is the short-terminal control surface. Its shell body is
// nine rows high and keeps the progress bar, D-pad, transport, stop and volume
// controls in the viewport at 40x18. When even that surface cannot fit, it
// draws no controls and therefore publishes no clickable geometry.
func (m *Model) remoteCompactView(tb *tab) string {
	chromeLines := 0
	if tb != nil && tb.workspace.mode == workspaceRemote {
		chromeLines = m.workspaceChromeLineCount(tb)
	}
	headerRows := 2
	bodyRows := compactBodyH + 2 // border lines
	footerRows := 1
	if m.height < chromeLines+headerRows+bodyRows+footerRows {
		m.remoteLayout.Store(nil)
		return titleStyle.Render("mando") + "\n" + warnStyle.Render("Terminal demasiado corto; amplía o redimensiona.")
	}
	w := m.width - 6 // shell border and horizontal padding
	if w > remoteBodyW {
		w = remoteBodyW
	}
	if w < remoteMinBodyW {
		w = remoteMinBodyW
	}
	l := m.beginRemoteLayoutForSize(tb, w, compactBodyH, true)
	defer func() {
		l.placeAt(0, headerRows+chromeLines, m.width, m.height)
		m.remoteLayout.Store(l)
	}()
	name := "sin destino"
	if tb != nil {
		name = tb.dev.Name
	}
	sep := " · "
	if m.isASCII() {
		sep = " | "
	}
	line1 := m.truncate(titleStyle.Render("Mando")+mutedStyle.Render(sep+name), m.width)
	line2 := m.truncate(infoStyle.Render(m.remoteStatusLine()+sep+providerLabel(m.remoteProvider())), m.width)
	help := "Tab/⇧Tab foco · Enter/espacio activa"
	if m.isASCII() {
		help = "Tab/Shift+Tab foco - Enter/Space activa"
	}
	return line1 + "\n" + line2 + "\n" + m.shellForModeWidth(w).Render(m.remoteBodyWith(l, tb)) + "\n" + footerStyle.Render(m.truncate(help, m.width))
}

// remoteTextAppsView renders the generic text-input / app-launch
// surfaces above the remote shell. It is presentation only: text mode
// shows the accumulated line, app mode lists enumerated apps with the
// selected row — enablement was already decided by caps at key time,
// and empty/error states explain themselves instead of looking broken.
func (m *Model) remoteTextAppsView() string {
	if m.remoteTextOpen {
		cursor := "_"
		if m.remoteTextInput == "" && !m.isASCII() {
			cursor = "▂"
		}
		sep := " · "
		if m.isASCII() {
			sep = " - "
		}
		return "\n" + infoStyle.Render("texto: ") + m.remoteTextInput + cursor +
			mutedStyle.Render("  enter enviar"+sep+"esc cerrar"+sep+"ctrl+u borrar")
	}
	if m.remoteAppManual {
		cursor := "_"
		if m.remoteAppInput == "" && !m.isASCII() {
			cursor = "▂"
		}
		sep := " · "
		if m.isASCII() {
			sep = " - "
		}
		return "\n" + infoStyle.Render("app (id o URL): ") + m.remoteAppInput + cursor +
			mutedStyle.Render("  enter lanzar"+sep+"esc cerrar"+sep+"ctrl+u borrar")
	}
	if !m.remoteAppMode {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n" + infoStyle.Render("apps"))
	if m.remoteAppErr != "" {
		b.WriteString(errorStyle.Render(" ! " + m.remoteAppErr))
	}
	b.WriteString("\n")
	switch {
	case m.remoteAppErr != "":
		msg := "sin lista (fallo de enumeración) — esc cerrar · l reintentar"
		if m.isASCII() {
			msg = "sin lista (fallo de enumeracion) - esc cerrar - l reintentar"
		}
		b.WriteString(mutedStyle.Render(msg))
	case !m.remoteAppLoaded:
		msg := "enumerando…"
		if m.isASCII() {
			msg = "enumerando..."
		}
		b.WriteString(mutedStyle.Render(msg))
	case len(m.remoteAppList) == 0:
		b.WriteString(mutedStyle.Render("sin apps reportadas por el dispositivo"))
	default:
		const maxRows = 8
		start := 0
		if m.remoteAppIdx >= maxRows {
			start = m.remoteAppIdx - maxRows + 1
		}
		end := start + maxRows
		if end > len(m.remoteAppList) {
			end = len(m.remoteAppList)
		}
		for i := start; i < end; i++ {
			app := m.remoteAppList[i]
			marker := "  "
			label := appLabel(app)
			if i == m.remoteAppIdx {
				marker = "> "
				if !m.isASCII() {
					marker = "▶ "
				}
				label = btnFocus.Render(label)
			}
			b.WriteString(marker + label + "\n")
		}
		if end < len(m.remoteAppList) {
			more := fmt.Sprintf("  ... %d mas", len(m.remoteAppList)-end)
			if !m.isASCII() {
				more = fmt.Sprintf("  … %d más", len(m.remoteAppList)-end)
			}
			b.WriteString(mutedStyle.Render(more) + "\n")
		}
	}
	hint := "↑↓ elegir · enter lanzar · esc cerrar · l recargar"
	if m.isASCII() {
		hint = "arriba/abajo elegir - enter lanzar - esc cerrar - l recargar"
	}
	b.WriteString(mutedStyle.Render(hint))
	return b.String()
}

func (m *Model) remoteFocusOK(tb *tab) bool {
	if m.remoteFocus == "" {
		return true
	}
	b, ok := buttonByID(m.remoteFocus)
	if !ok {
		return true
	}
	return m.buttonEnabled(tb, b)
}

func providerLabel(p string) string {
	switch p {
	case "roku-ecp", "roku":
		return "Roku · ECP"
	case "cast":
		return "Cast"
	case "":
		// No remote session/protocol is known for this target. Say so
		// instead of guessing a manufacturer (previous code claimed
		// "Cast", which is a streaming protocol, not a remote one).
		return "sin mando"
	default:
		return p
	}
}

// remoteWidthFor derives the inner body width for the current terminal.
// The full-screen remote gets the full available width (bounded by
// remoteBodyW); the inline remote gets whatever the shell can afford so it
// never overflows. Returns the inner body width and whether the compact
// layout applies.
//
// The shell adds 4 cells (1-cell border + 1-cell padding per side), so the
// inner width is at most avail-4. Below that the compact width (24) is used
// for the inline remote when it still fits; when even that does not fit the
// caller must fall back to a non-remote layout, which mainView2 does.
// remoteInlineWidth derives the inner body width for the inline remote so it
// never overflows the terminal. The rendered shell is wider than bodyW by the
// border and padding lipgloss adds, so it measures the real block instead of
// guessing. It returns the widest width that fits (full remoteBodyW, or the
// compact remoteCompactW) and whether the compact layout was needed.
func (m *Model) remoteInlineWidth(tb *tab) (bodyW int, compact bool) {
	avail := m.width
	if avail <= 0 {
		avail = 80
	}
	for _, w := range []int{remoteBodyW, remoteCompactW} {
		if w <= avail && m.remoteBlockWidth(tb, w) <= avail {
			return w, false
		}
	}
	// Neither full nor compact fits. The caller falls back to compact; if even
	// that overflows, the frame must not draw the remote (see mainView2).
	return remoteCompactW, true
}

// remoteBlockWidth returns the rendered width of the remote shell for an
// inner body width. It measures the real lipgloss output so the width
// derivation accounts for the border, padding and any line that is not exactly
// bodyW cells wide.
func (m *Model) remoteBlockWidth(tb *tab, bodyW int) int {
	l := m.beginRemoteLayoutForWidth(tb, bodyW)
	return lipgloss.Width(m.shellForModeWidth(bodyW).Render(m.remoteBodyWith(l, tb)))
}

// beginRemoteLayout builds a fresh layout for this render from the same
// inputs the renderer uses. It does NOT touch model state: the caller places
// it (placeAt) and publishes it with remoteLayout.Store once the full frame
// geometry is known. This keeps View safe under concurrent renders.
// (positions/durations come from local snapshot reads only.)
func (m *Model) beginRemoteLayout(tb *tab) *remoteLayout {
	pos, dur := time.Duration(0), time.Duration(0)
	if tb != nil {
		pos = tb.state.Position
		dur = m.duration(tb)
	}
	l := computeRemoteLayout(formatDuration(pos), formatDurationOrDash(dur))
	m.configureReplaySlot(l)
	return l
}

func (m *Model) configureReplaySlot(l *remoteLayout) {
	caps := m.liveRemoteCaps()
	if l == nil || caps == nil || !caps.Supported(remote.CmdReplay) {
		return
	}
	for _, y := range []int{bodyYTransport, compactYTransport} {
		if row := l.rowAt(y); row != nil {
			for i := range row.items {
				if row.items[i].id == "prev" {
					row.items[i].id = "replay"
					return
				}
			}
		}
	}
}

// shellForModeWidth returns the shell style for an inner body width.
// Width is set from the same value the layout uses, so the drawn box and the
// hit-tested geometry always agree.
func (m *Model) shellForModeWidth(bodyW int) lipgloss.Style {
	s := lipgloss.NewStyle().
		BorderForeground(accentColor).
		Padding(0, 1).
		Width(bodyW + 6)
	if !m.isASCII() {
		s = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(accentColor).
			Padding(0, 1).
			Width(bodyW + 6)
		return s
	}
	return lipgloss.NewStyle().
		Border(lipgloss.Border{Top: "-", Bottom: "-", Left: "|", Right: "|", TopLeft: "+", TopRight: "+", BottomLeft: "+", BottomRight: "+"}).
		BorderForeground(accentColor).
		Padding(0, 1).
		Width(bodyW + 6)
}

// shellForMode returns the rounded (unicode) or plain (ascii) shell style for
// the full-size remote. Kept for the full-screen remote, which always uses
// remoteBodyW.
func (m *Model) shellForMode() lipgloss.Style {
	return m.shellForModeWidth(remoteBodyW)
}

// remoteBody draws the shell with the current terminal width. Cell widths
// are derived, not fixed: inner width = remoteBodyW when it fits, otherwise
// the compact width.
func (m *Model) remoteBody(tb *tab) string {
	l := m.beginRemoteLayout(tb)
	return m.remoteBodyWith(l, tb)
}

// beginRemoteLayoutForWidth builds the layout for a given inner body width,
// so the renderer and the hit-testing share one width derivation.
func (m *Model) beginRemoteLayoutForWidth(tb *tab, bodyW int) *remoteLayout {
	pos, dur := time.Duration(0), time.Duration(0)
	if tb != nil {
		pos = tb.state.Position
		dur = m.duration(tb)
	}
	l := computeRemoteLayoutForWidth(formatDuration(pos), formatDurationOrDash(dur), bodyW)
	m.configureReplaySlot(l)
	return l
}

func (m *Model) beginRemoteLayoutForSize(tb *tab, bodyW, bodyH int, compact bool) *remoteLayout {
	pos, dur := time.Duration(0), time.Duration(0)
	if tb != nil {
		pos = tb.state.Position
		dur = m.duration(tb)
	}
	l := computeRemoteLayoutForSize(formatDuration(pos), formatDurationOrDash(dur), bodyW, bodyH, compact)
	m.configureReplaySlot(l)
	return l
}

// remoteBodyWith renders the remote body FROM the layout: every button row
// is drawn inside the exact cells computeRemoteLayout produced (same slot
// widths, same offsets, spacers included), and the seek bar spans exactly
// l.seek. There are no second formulas here — if the layout changes, the
// drawing and the hit-testing change together. Lines are addressed by the
// shared bodyY* constants, so line order cannot drift either.
func (m *Model) remoteBodyWith(l *remoteLayout, tb *tab) string {
	if l == nil {
		l = m.beginRemoteLayout(tb)
	}
	w := l.bodyW
	if w <= 0 {
		w = remoteBodyW
	}
	if l.compact {
		lines := make([]string, compactBodyH)
		lines[compactYLCD1] = m.lcdLine1(tb, w)
		lines[compactYLCD2] = m.lcdLine2(tb, w)
		for _, y := range []int{compactYTop, compactYDpadUp, compactYDpadMid, compactYDpadDown, compactYTransport, compactYStopVol} {
			lines[y] = m.renderLayoutRow(tb, l.rowAt(y), w, true)
		}
		lines[compactYSeek] = m.seekLineWith(l, tb)
		for i := range lines {
			lines[i] = m.padWidth(lines[i], w)
		}
		return strings.Join(lines, "\n")
	}
	lines := make([]string, bodyYVolume+1)
	// IR window + LED row
	g := m.glyphs()
	led := g.ledOff
	if tb != nil && tb.connected {
		if tb.state.PlayerState == "PAUSED" {
			led = g.ledPause
		} else {
			led = g.ledOn
		}
	}
	name := "CASTUI"
	if tb != nil {
		name = strings.ToUpper(m.truncate(tb.dev.Name, 16))
	}
	lines[bodyYIR] = row3(g.ir, name, ledStyle(tb).Render(led), w)
	// LCD
	lines[bodyYLCD1] = m.lcdLine1(tb, w)
	lines[bodyYLCD2] = m.lcdLine2(tb, w)
	// Buttons: drawn at the layout's cells (top, D-pad, transport, stop/vol)
	lines[3] = m.remoteGroupLabel("NAVEGACIÓN", w)
	lines[bodyYTop] = m.renderLayoutRow(tb, l.rowAt(bodyYTop), w)
	lines[5] = m.remoteGroupLabel("CRUCETA", w)
	lines[bodyYDpadUp] = m.renderLayoutRow(tb, l.rowAt(bodyYDpadUp), w)
	lines[bodyYDpadMid] = m.renderLayoutRow(tb, l.rowAt(bodyYDpadMid), w)
	lines[bodyYDpadDown] = m.renderLayoutRow(tb, l.rowAt(bodyYDpadDown), w)
	lines[9] = m.remoteGroupLabel("REPRODUCCIÓN", w)
	lines[bodyYTransport] = m.renderLayoutRow(tb, l.rowAt(bodyYTransport), w)
	lines[11] = m.remoteGroupLabel("VOLUMEN", w)
	lines[bodyYStopVol] = m.renderLayoutRow(tb, l.rowAt(bodyYStopVol), w)
	// Text labels under the stop/vol row, centred in that row's cells.
	volMinus := "VOL\u2212"
	if m.isASCII() {
		volMinus = "VOL-"
	}
	lines[bodyYLabels] = m.renderLayoutLabels(l.rowAt(bodyYStopVol), []string{"DETENER", volMinus, "MUTE", "VOL+", "SONIDO"}, w)
	// seek bar + volume meter
	lines[14] = m.remoteGroupLabel("PROGRESO", w)
	lines[bodyYSeek] = m.seekLineWith(l, tb)
	lines[bodyYVolume] = m.volumeLine(tb, w)
	for i := range lines {
		lines[i] = m.padWidth(lines[i], w)
	}
	return strings.Join(lines, "\n")
}

func (m *Model) remoteGroupLabel(label string, width int) string {
	if width <= 0 {
		return ""
	}
	line := "── " + label + " "
	fill := "─"
	if m.isASCII() {
		line = "-- " + label + " "
		fill = "-"
	}
	return mutedStyle.Render(line + strings.Repeat(fill, max(0, width-len(label)-5)))
}

// renderLayoutRow draws one layout row: each cell is rendered in exactly
// cell.width() cells starting at cell.x0 (spacer cells with id=="" render
// blank). Gaps before/between cells are spaces, so a button face always
// sits inside its hit region — at most centred within it, never outside.
func (m *Model) renderLayoutRow(tb *tab, r *remoteRow, w int, compact ...bool) string {
	if r == nil {
		return strings.Repeat(" ", w)
	}
	var b strings.Builder
	cur := 0
	for _, c := range r.items {
		if c.x0 > cur {
			b.WriteString(strings.Repeat(" ", c.x0-cur))
			cur = c.x0
		}
		b.WriteString(m.buttonCell(tb, c.id, c.width(), compact...))
		cur = c.x1 + 1
	}
	return b.String()
}

// renderLayoutLabels centres labels in the cells of an existing row (the
// stop/vol row), reusing that row's geometry for the label line below it.
func (m *Model) renderLayoutLabels(r *remoteRow, labels []string, w int) string {
	if r == nil {
		return strings.Repeat(" ", w)
	}
	var b strings.Builder
	cur := 0
	for i, c := range r.items {
		if c.x0 > cur {
			b.WriteString(strings.Repeat(" ", c.x0-cur))
			cur = c.x0
		}
		label := ""
		if i < len(labels) {
			label = labels[i]
		}
		b.WriteString(centre(label, c.width()))
		cur = c.x1 + 1
	}
	return b.String()
}

func ledStyle(tb *tab) lipgloss.Style {
	if tb == nil || !tb.connected {
		return ledOff
	}
	if tb.state.PlayerState == "PAUSED" {
		return ledPause
	}
	return ledOn
}

func row3(left, mid, right string, w int) string {
	rw := lipgloss.Width(right)
	lw := lipgloss.Width(left)
	mw := lipgloss.Width(mid)
	gap := w - lw - mw - rw - 1 // 1 for the space before right
	if gap < 2 {
		gap = 2
	}
	return left + strings.Repeat(" ", gap) + mid + " " + right
}

// truncate uses the model's character set for the ellipsis.
func (m *Model) truncate(s string, width int) string {
	if m.isASCII() {
		return truncateWidthASCII(s, width)
	}
	return truncateWidth(s, width)
}

func (m *Model) lcdLine1(tb *tab, w int) string {
	g := m.glyphs()
	icon := g.stop
	title := "(sin medio)"
	pos := "00:00"
	if tb != nil {
		switch tb.state.PlayerState {
		case "PLAYING":
			icon = g.play
		case "PAUSED":
			icon = g.pause
		case "BUFFERING", "LOADING":
			icon = g.ellipsis
		}
		if tb.mediaTitle != "" {
			title = tb.mediaTitle
		}
		pos = formatDuration(tb.state.Position)
	}
	s := fmt.Sprintf(" %s %s  %s ", icon, pos, m.truncate(title, 14))
	return lcdStyle.Render(m.padWidth(s, w-2))
}

func (m *Model) lcdLine2(tb *tab, w int) string {
	left := " --:-- / --:-- "
	state := "IDLE"
	if tb != nil {
		dur := m.duration(tb)
		left = fmt.Sprintf(" %s / %s ", formatDuration(tb.state.Position), formatDurationOrDash(dur))
		state = tb.state.PlayerState
		if state == "" {
			state = "IDLE"
		}
	}
	s := left + strings.Repeat(" ", max(0, w-2-lipgloss.Width(left)-len(state)-1)) + state + " "
	return lcdStyle.Render(m.padWidth(s, w-2))
}

func padWidth(s string, w int) string {
	d := w - lipgloss.Width(s)
	if d <= 0 {
		return truncateWidth(s, w)
	}
	return s + strings.Repeat(" ", d)
}

func (m *Model) padWidth(s string, w int) string {
	d := w - lipgloss.Width(s)
	if d <= 0 {
		if m.isASCII() {
			return truncateWidthASCII(s, w)
		}
		return truncateWidth(s, w)
	}
	return s + strings.Repeat(" ", d)
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// buttonLabel returns a configured label when present, otherwise the
// glyph-aware built-in face label.
func (m *Model) buttonLabel(b remoteButton) string {
	if label := m.configuredRemoteButtonLabel(b.id); label != "" {
		return label
	}
	if !m.isASCII() {
		return b.label
	}
	g := m.glyphs()
	switch b.id {
	case "back":
		return g.back
	case "home":
		return g.home
	case "up":
		return g.up
	case "down":
		return g.down
	case "left":
		return g.leftA
	case "right":
		return g.rightA
	case "prev":
		return g.prev
	case "replay":
		return "R"
	case "rew":
		return g.rew
	case "playpause":
		return g.play + g.pause
	case "ff":
		return g.fwd
	case "next":
		return g.next
	case "stop":
		return g.stop
	case "volminus":
		return "-"
	case "mute":
		return "x"
	case "volplus":
		return "+"
	case "unmute":
		return g.unmute
	}
	return b.label
}

func (m *Model) remoteActionShortcutsHint() [2]string {
	type shortcut struct {
		action string
		button string
		label  string
	}
	shortcuts := []shortcut{
		{config.KeyRemotePlay, "playpause", "play/pausa"},
		{config.KeyRemoteFF, "ff", "avance"},
		{config.KeyRemoteRewind, "rew", "rebobinar"},
		{config.KeyRemoteVolUp, "volplus", "vol+"},
		{config.KeyRemoteVolDown, "volminus", "vol-"},
		{config.KeyRemoteMute, "mute", "mute"},
		{config.KeyRemoteInfo, "info", "options"},
		{config.KeyRemoteHome, "home", "inicio"},
		{config.KeyRemoteNext, "next", "siguiente"},
		{config.KeyRemoteStop, "stop", "stop"},
		{config.KeyRemoteReplay, "replay", "repetir"},
	}
	sep := " · "
	if m.isASCII() {
		sep = " - "
	}
	tb := m.tab()
	labels := make([]string, 0, len(shortcuts))
	for _, candidate := range shortcuts {
		button, ok := buttonByID(candidate.button)
		if !ok || !m.buttonEnabled(tb, button) {
			continue
		}
		key := m.effectiveKey(candidate.action)
		if candidate.action == config.KeyRemoteVolUp && key == "+" {
			key = "+/="
		}
		labels = append(labels, key+" "+candidate.label)
	}
	if len(labels) == 0 {
		return [2]string{"sin atajos de acción compatibles", ""}
	}
	first := labels
	second := []string(nil)
	if len(labels) > 5 {
		first = labels[:5]
		second = labels[5:]
	}
	return [2]string{strings.Join(first, sep), strings.Join(second, sep)}
}

func (m *Model) remoteModeShortcutsHint() string {
	hints := make([]string, 0, 5)
	if caps := m.liveRemoteCaps(); caps != nil {
		if caps.Supported(remote.CmdText) {
			hints = append(hints, "t texto")
		}
		if caps.Supported(remote.CmdLaunchApp) {
			hints = append(hints, "l apps")
		}
		if caps.Supported(remote.CmdDigit) {
			hints = append(hints, "0-9 dígito")
		}
	}
	if m.devicesSvc != nil && m.remoteDeviceID != "" {
		hints = append(hints, "v transportes", "d destinos")
	}
	sep := " · "
	if m.isASCII() {
		sep = " - "
		for i, hint := range hints {
			hints[i] = strings.ReplaceAll(hint, "í", "i")
		}
	}
	return strings.Join(hints, sep)
}

// buttonCell renders one button face in a fixed 6-cell slot (transport) or
// 8-cell slot (top row). Focus/flash/disabled are distinct treatments.
func (m *Model) buttonCell(tb *tab, id string, slot int, compact ...bool) string {
	b, ok := buttonByID(id)
	if !ok || id == "" {
		return strings.Repeat(" ", slot)
	}
	label := m.buttonLabel(b)
	enabled := m.buttonEnabled(tb, b)
	focused := m.remoteFocus == id
	flash := m.remoteFlash == id && time.Now().Before(m.remoteFlashUntil)
	var st lipgloss.Style
	switch {
	case flash:
		st = btnFlash
	case id == "playpause" && enabled:
		if focused {
			st = btnPlayFoc
		} else {
			st = btnPlay
		}
	case focused && enabled:
		st = btnFocus
	case !enabled:
		st = btnDim
	default:
		st = btnFace
	}
	isCompact := len(compact) > 0 && compact[0]
	face := "[" + label + "]"
	if isCompact {
		face = m.compactButtonLabel(tb, id)
	} else {
		if id == "playpause" {
			face = "[ " + label + " ]"
		}
		if id == "ok" {
			face = "( OK )"
		}
	}
	// centre in slot
	fw := lipgloss.Width(face)
	if fw > slot {
		face = truncateWidth(face, slot)
		fw = lipgloss.Width(face)
	}
	left := (slot - fw) / 2
	right := slot - fw - left
	return strings.Repeat(" ", left) + st.Render(face) + strings.Repeat(" ", right)
}

func (m *Model) compactButtonLabel(tb *tab, id string) string {
	switch id {
	case "back":
		return "Atrás"
	case "home":
		return "Inicio"
	case "info":
		return "Options"
	case "prev":
		return "|◀"
	case "replay":
		return "Replay"
	case "rew":
		return "◀◀"
	case "playpause":
		if tb != nil && tb.state.PlayerState == "PLAYING" {
			return "Pausa"
		}
		return "Play"
	case "ff":
		return "▶▶"
	case "next":
		return "▶|"
	case "stop":
		return "Stop"
	case "volminus":
		return "Vol-"
	case "mute":
		return "Mute"
	case "volplus":
		return "Vol+"
	case "unmute":
		return "Sonido"
	default:
		if b, ok := buttonByID(id); ok {
			return m.buttonLabel(b)
		}
		return ""
	}
}

func centre(s string, slot int) string {
	fw := lipgloss.Width(s)
	if fw >= slot {
		return truncateWidth(s, slot)
	}
	left := (slot - fw) / 2
	return strings.Repeat(" ", left) + mutedStyle.Render(s) + strings.Repeat(" ", slot-fw-left)
}

// seekLine is kept for tests/compat: it builds a layout and renders from it.
func (m *Model) seekLine(tb *tab, w int) string {
	return m.seekLineWith(m.beginRemoteLayoutForWidth(tb, w), tb)
}

// seekLineWith renders the seek line at the layout's exact span: the left
// time text, padding up to seek.barX0, a bar of seek.barW cells, then the
// right time. barW/offsets come from the layout — no local recomputation.
func (m *Model) seekLineWith(l *remoteLayout, tb *tab) string {
	pos, dur := time.Duration(0), time.Duration(0)
	if tb != nil {
		pos = tb.state.Position
		dur = m.duration(tb)
	}
	left := formatDuration(pos)
	right := formatDurationOrDash(dur)
	bar := seekBarGlyphs(pos, dur, l.seek.barW, tb != nil && tb.connected, m.remoteFocus == "seek", m.glyphs())
	pad := l.seek.barX0 - lipgloss.Width(left)
	if pad < 0 {
		pad = 0
	}
	return left + strings.Repeat(" ", pad) + bar + " " + right
}

func seekBar(pos, dur time.Duration, width int, active, focused bool) string {
	return seekBarGlyphs(pos, dur, width, active, focused, glyphSet(false))
}

func seekBarGlyphs(pos, dur time.Duration, width int, active, focused bool, g glyphs) string {
	ratio := 0.0
	if dur > 0 {
		ratio = float64(pos) / float64(dur)
	}
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(ratio*float64(width) + 0.5)
	if filled > width {
		filled = width
	}
	filledCh := g.seekFull
	emptyCh := g.seekEmpty
	if !active {
		filledCh = g.dash
	}
	head := g.seekHead
	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Render(strings.Repeat(filledCh, max(0, filled))))
	if filled < width {
		b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Render(head))
		b.WriteString(mutedStyle.Render(strings.Repeat(emptyCh, width-filled-1)))
	}
	return b.String()
}

func (m *Model) volumeLine(tb *tab, w int) string {
	vol := "vol ?"
	pct := -1
	if tb != nil {
		switch {
		case tb.relVol != nil:
			if m.isASCII() {
				vol = "vol sistema ^/v"
			} else {
				vol = "vol sistema ↑↓"
			}
			if tb.muted {
				vol += " · mute"
			}
		case tb.volumeKnown:
			pct = tb.volume
			vol = fmt.Sprintf("vol %d%%", pct)
			if tb.muted {
				vol += " · mute"
			}
		}
	}
	bar := ""
	if pct >= 0 {
		barW := 12
		filled := pct * barW / 100
		g := m.glyphs()
		bar = " " + lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Render(strings.Repeat(g.volFull, filled)) +
			mutedStyle.Render(strings.Repeat(g.volEmpty, barW-filled))
	}
	note := "♪ "
	if m.isASCII() {
		note = "* "
	}
	return mutedStyle.Render(note) + vol + bar
}

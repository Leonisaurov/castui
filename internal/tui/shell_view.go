package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/leonisauro/castui/internal/device"
)

// Redesigned main screen. Layout (wide terminals ≥100 cols):
//
//	┌ tabs ───────────────────────────────────────────────┐
//	│ castui · LivingRoomCast          ● CONNECTED 12:03 │
//	├──────────────────────────────┬──────────────────────┤
//	│ NOW PLAYING                  │ DEVICE               │
//	│ Movie title (runtime badge)  │ Cast · 192..:8009    │
//	│ ▶ 00:24:10 / 01:36:00        │ Server http://...    │
//	│ ━━━━━━━●━━━━━━━━━━━━━━━━━━ │ GET 3 · 2.0 MB/s     │
//	│ ─ transport hints ─          │ Queue 2/5 · next …   │
//	│ ─ notice / error ─           │ [g] remote snapshot  │
//	├──────────────────────────────┴──────────────────────┤
//	│ footer: keys                                        │
//	└─────────────────────────────────────────────────────┘
//
// Narrow terminals (<100) stack panels vertically; very narrow (<52)
// drops the device rail into a single line. The embedded remote (g) is a
// compact snapshot of the same physical buttons (no second implementation).

type focusArea int

const (
	focusTransport focusArea = iota
	focusRemote
	focusQueue
)

var (
	panelStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.AdaptiveColor{Light: "#cbd5e1", Dark: "#475569"}).
			Padding(0, 1)
	panelActiveStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).
				BorderForeground(accentColor).Bold(true).
				Padding(0, 1)
	ledPlaying = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("2"))
	ledPaused  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("3"))
	ledIdle    = mutedStyle
)

func (m *Model) layoutMode() string {
	w := m.width
	if w <= 0 {
		w = 80
	}
	switch {
	case w >= 100:
		return "wide"
	case w >= 52:
		return "stacked"
	default:
		return "narrow"
	}
}

// panelStyle returns the rounded (unicode) or plain (ascii) panel border.
func (m *Model) panelStyle(active bool) lipgloss.Style {
	if !m.isASCII() {
		st := panelStyle
		if active {
			st = panelActiveStyle
		}
		return st
	}
	st := lipgloss.NewStyle().Border(
		lipgloss.Border{Top: "-", Bottom: "-", Left: "|", Right: "|", TopLeft: "+", TopRight: "+", BottomLeft: "+", BottomRight: "+"}).
		BorderForeground(lipgloss.AdaptiveColor{Light: "#cbd5e1", Dark: "#475569"}).
		Padding(0, 1)
	if active {
		st = st.Bold(true).
			BorderForeground(accentColor)
	}
	return st
}

// inlineRemoteBlock renders the inline remote shell and its layout without// writing it into the frame, deriving the width from the available terminal// width. This is the responsive fix: the remote is never wider than the// terminal allows, and the layout returned is the same geometry that was// drawn.
func (m *Model) inlineRemoteBlock(tb *tab) (string, *remoteLayout) {
	bodyW, compact := m.remoteInlineWidth(tb)
	l := m.beginRemoteLayoutForWidth(tb, bodyW)
	block := m.shellForModeWidth(bodyW).Render(m.remoteBodyWith(l, tb))
	if lipgloss.Width(block) > m.width && m.width > 0 {
		// The shell (border+padding) is wider than the terminal. Fall back
		// to the smallest geometry that still fits, so no line overflows.
		minW := remoteCompactW
		if lipgloss.Width(m.shellForModeWidth(minW).Render(m.remoteBodyWith(m.beginRemoteLayoutForWidth(tb, minW), tb))) <= m.width {
			l = m.beginRemoteLayoutForWidth(tb, minW)
			block = m.shellForModeWidth(minW).Render(m.remoteBodyWith(l, tb))
		}
	}
	_ = compact
	return block, l
}

// indentBlock prefixes every non-empty line with pad spaces.
func indentBlock(block string, pad int) string {
	if pad <= 0 {
		return block
	}
	p := strings.Repeat(" ", pad)
	lines := strings.Split(block, "\n")
	for i := range lines {
		if lines[i] != "" {
			lines[i] = p + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

// writeInlineRemote renders the embedded remote below the current frame,
// centered when the terminal is wider than the shell, and records its absolute
// origin for hit-testing.
func (m *Model) writeInlineRemote(b *strings.Builder, tb *tab) {
	block, l := m.inlineRemoteBlock(tb)
	w := m.width
	if w <= 0 {
		w = 80
	}
	x0 := 0
	if bw := lipgloss.Width(block); bw < w {
		x0 = (w - bw) / 2
	}
	off := strings.Count(b.String(), "\n")
	b.WriteString(indentBlock(block, x0) + "\n")
	if l != nil {
		l.placeAt(x0, off)
		m.remoteLayout.Store(l)
	}
}

// recordFrameSeek converts the pendingSeek recorded by nowPlayingNew into
// absolute frame coordinates for the panel that starts on the next frame line
// after b, with horizontal origin padX. bordered selects panel accounting
// (border+padding+tile); otherwise the borderless narrow accounting applies.
func (m *Model) recordFrameSeek(b *strings.Builder, tb *tab, padX int, bordered bool) {
	if m.pendingSeek == nil {
		return
	}
	off := strings.Count(b.String(), "\n")
	g := *m.pendingSeek
	var barRowInPanel int
	if bordered {
		barRowInPanel = 5
		if m.playerSubline(tb) == "" {
			barRowInPanel = 4
		}
		g.barX0 += padX + 2 + g.borderOffX
		g.barX1 += padX + 2 + g.borderOffX
	} else {
		barRowInPanel = 4
		if m.playerSubline(tb) == "" {
			barRowInPanel = 3
		}
		g.barX0 += padX + g.borderOffX
		g.barX1 += padX + g.borderOffX
	}
	g.lineY = off + barRowInPanel
	m.mainSeek = &g
	m.pendingSeek = nil
}

// renderWidePanels draws the wide (>=100) player + device rail row. On short
// terminals the rail is dropped so it cannot clip the player.
func (m *Model) renderWidePanels(b *strings.Builder, tb *tab, w int) {
	short := m.height > 0 && m.height < 18
	if short {
		panelParam := w - 4
		if panelParam < 24 {
			panelParam = 24
		}
		inner := panelParam - 4
		if inner < 16 {
			inner = 16
		}
		panel := m.nowPlayingNew(tb, inner)
		m.recordFrameSeek(b, tb, 0, true)
		b.WriteString(m.panelStyle(false).Width(panelParam).Render(panel) + "\n")
		return
	}
	leftW := w*3/5 - 2
	if leftW < 34 {
		leftW = 34
	}
	rightW := w - w*3/5 - 2
	if rightW < 24 {
		rightW = 24
	}
	inner := leftW - 4 // panel border+padding
	panel := m.nowPlayingNew(tb, inner)
	m.recordFrameSeek(b, tb, 0, true)
	left := m.panelStyle(false).Width(leftW).Render(panel)
	right := m.panelStyle(false).Width(rightW).Render(m.deviceRail(tb))
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right) + "\n")
}

// renderStacked draws the stacked (52..99) layout: centered player card and,
// when there is height and no inline remote, the device rail below. When the
// inline remote is open it replaces the rail (compact vertical arrangement).
func (m *Model) renderStacked(b *strings.Builder, tb *tab, w int, inline bool) {
	cardW := m.cardWidth()
	inner := cardW - 4
	if inner < 16 {
		inner = 16
	}
	panel := m.nowPlayingNew(tb, inner)
	outerW := cardW + 2 // panel border adds 2 cells
	padX := (w - outerW) / 2
	if padX < 0 {
		padX = 0
	}
	m.recordFrameSeek(b, tb, padX, true)
	b.WriteString(indentBlock(m.panelStyle(false).Width(cardW).Render(panel), padX) + "\n")
	if inline {
		m.writeInlineRemote(b, tb)
		b.WriteString(m.remotePairView() + m.remoteTextAppsView() + "\n")
		return
	}
	if m.height > 0 && m.height < 18 {
		return // short terminal: drop the rail, keep the player visible
	}
	rail := m.panelStyle(false).Width(cardW).Render(m.deviceRail(tb))
	b.WriteString(indentBlock(rail, padX) + "\n")
}

func (m *Model) mainView2(tb *tab) string {
	mode := m.layoutMode()
	var b strings.Builder
	if bar := m.tabBarView(); bar != "" {
		b.WriteString(bar + "\n")
	}
	b.WriteString(m.statusLine(tb) + "\n")

	// Render the player panel first (it records pendingSeek relative to
	// its text column), then convert to absolute frame coordinates once
	// we know where the panel lands.
	w := m.width
	if w <= 0 {
		w = 80
	}
	inline := m.showRemoteInline
	// Side-by-side player + remote when the terminal is wide enough for both
	// panels. On narrow/stacked terminals the remote stacks vertically
	// (compact arrangement). Height compacts optional pieces (rail/footer)
	// so the player is never clipped.
	switch mode {
	case "wide":
		if inline {
			right, l := m.inlineRemoteBlock(tb)
			rightW := lipgloss.Width(right)
			leftOuter := w - rightW - 1
			if leftOuter >= 40 {
				panelParam := leftOuter - 2 // panel border adds 2 cells
				inner := panelParam - 4
				if inner < 16 {
					inner = 16
				}
				panel := m.nowPlayingNew(tb, inner)
				m.recordFrameSeek(&b, tb, 0, true)
				left := m.panelStyle(false).Width(panelParam).Render(panel)
				off := strings.Count(b.String(), "\n")
				joined := lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
				if l != nil {
					l.placeAt(lipgloss.Width(left)+1, off)
					m.remoteLayout.Store(l)
				}
				b.WriteString(joined + "\n")
				b.WriteString(m.remotePairView() + m.remoteTextAppsView() + "\n")
				break
			}
			// Not enough room beside the remote: stack it below.
			m.renderWidePanels(&b, tb, w)
			m.writeInlineRemote(&b, tb)
			b.WriteString(m.remotePairView() + m.remoteTextAppsView() + "\n")
			break
		}
		m.renderWidePanels(&b, tb, w)
	case "stacked":
		m.renderStacked(&b, tb, w, inline)
	default:
		inner := w - 2
		if inner < 8 {
			inner = 8
		}
		panel := m.nowPlayingNew(tb, inner)
		m.recordFrameSeek(&b, tb, 0, false)
		b.WriteString(panel + "\n")
		if inline {
			m.writeInlineRemote(&b, tb)
			b.WriteString(m.remotePairView() + m.remoteTextAppsView() + "\n")
		}
	}
	b.WriteString(m.noticeView())
	if m.errLine != "" {
		b.WriteString(errorStyle.Render("! "+m.errLine) + "\n")
	}
	if tb.hintBanner != "" {
		b.WriteString(warnStyle.Render("! Roku: "+tb.hintBanner) + "\n")
	}
	b.WriteString(m.footerLinesCapped())
	return b.String()
}

// footerLinesCapped truncates footer lines to the terminal width (the
// wide footer historically overflowed at exactly 100 cols).
func (m *Model) footerLinesCapped() string {
	out := m.footerLines()
	if m.width <= 0 {
		return out
	}
	lines := strings.Split(out, "\n")
	for i, ln := range lines {
		if lipgloss.Width(ln) > m.width {
			lines[i] = m.truncate(ln, m.width)
		}
	}
	return strings.Join(lines, "\n")
}

// footerLines renders the two-line footer, ASCII-mode aware.
func (m *Model) footerLines() string {
	if m.height > 0 && m.height < 20 {
		// Short terminal: one compact line so the player is not pushed out.
		if m.isASCII() {
			return footerStyle.Render("espacio pausa - ? ayuda - q salir")
		}
		return footerStyle.Render("espacio pausa · ? ayuda · q salir")
	}
	if m.width > 0 && m.width < 60 {
		if m.isASCII() {
			return footerStyle.Render("espacio pausa - s stop - <-/-> seek") + "\n" +
				footerStyle.Render("n/p cola - k mando - l archivos") + "\n" +
				footerStyle.Render("? ayuda - q salir")
		}
		return footerStyle.Render("espacio pausa · s stop · ←/→ seek") + "\n" +
			footerStyle.Render("n/p cola · k mando · l archivos") + "\n" +
			footerStyle.Render("? ayuda · q salir")
	}
	if m.isASCII() {
		if m.width >= 100 {
			return footerStyle.Render("espacio play/pausa - s stop - <-/-> seek - ^/v vol - m mute - n/p cola - k mando - g remoto - ? ayuda - q salir") + "\n" +
				footerStyle.Render("Tab pestanas - 1..9 - t anadir - ctrl+w cerrar - l archivos - u URL - c cola")
		}
		return footerStyle.Render("espacio play/pausa - s stop - <-/-> seek - ^/v vol - m mute") + "\n" +
			footerStyle.Render("n/p cola - k mando - g remoto - Tab pestanas - 1..9 - t anadir") + "\n" +
			footerStyle.Render("ctrl+w - l archivos - u URL - c cola - ? ayuda - q salir")
	}
	if m.width >= 100 {
		return footerStyle.Render("espacio play/pausa · s stop · ←/→ seek · ↑/↓ vol · m mute · n/p cola · k mando · g remoto · ? ayuda · q salir") + "\n" +
			footerStyle.Render("Tab pestañas · 1..9 · t añadir · ctrl+w cerrar · l archivos · u URL · c cola")
	}
	return footerStyle.Render("espacio play/pausa · s stop · ←/→ seek · ↑/↓ vol · m mute") + "\n" +
		footerStyle.Render("n/p cola · k mando · g remoto · Tab pestañas · 1..9 · t añadir") + "\n" +
		footerStyle.Render("ctrl+w · l archivos · u URL · c cola · ? ayuda · q salir")
}

func (m *Model) statusLine(tb *tab) string {
	g := m.glyphs()
	conn := g.ledOff + " desconectado"
	switch {
	case tb.connecting:
		conn = g.ledPause + " conectando" + g.ellipsis
	case tb.connected:
		conn = g.ledOn + " conectado"
	case tb.connErr != nil:
		conn = "! error"
	}
	prov := "Cast"
	// Display only: the streaming endpoint's protocol label.
	if l := remoteProviderForTab(tb); l == "roku-ecp" {
		prov = "Roku"
	} else if l != "cast" {
		prov = l
	}
	left := titleStyle.Render("castui") + mutedStyle.Render("  "+prov+" · "+tb.dev.Name)
	right := conn
	if tb.connected {
		right = ledPlaying.Render(g.ledOn) + " " + strings.TrimPrefix(conn, g.ledOn+" ")
		if tb.state.PlayerState == "PAUSED" {
			right = ledPaused.Render(g.ledOn) + " " + strings.TrimPrefix(conn, g.ledOn+" ")
		}
	}
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right) - 2
	if gap < 2 {
		gap = 2
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m *Model) deviceRail(tb *tab) string {
	prov := "Cast · " + tb.dev.Addr()
	if l := remoteProviderForTab(tb); l == "roku-ecp" {
		prov = "Roku · " + tb.dev.Addr()
	} else if l != "cast" {
		prov = l + " · " + tb.dev.Addr()
	}
	srv := "no iniciado"
	if tb.serverURL != "" {
		srv = tb.serverURL
		st := tb.stats
		srv += fmt.Sprintf("\nGET %d · %s", st.Requests, humanBytes(st.BytesSent))
		if st.Active > 0 {
			srv += fmt.Sprintf(" · %d activas", st.Active)
		}
		if st.SpeedBytesPerSec > 1 {
			srv += fmt.Sprintf(" · %s/s", humanBytes(int64(st.SpeedBytesPerSec)))
		}
	}
	lines := []string{
		labelStyle.Render("DISPOSITIVO"),
		tb.dev.String(),
		mutedStyle.Render(prov),
		"",
		labelStyle.Render("SERVIDOR"),
		srv,
		"",
		labelStyle.Render("COLA"),
		m.queueLine(tb),
		"",
		labelStyle.Render("VOLUMEN"),
		m.volumeSummary(tb),
	}
	if sum := tb.probeInfo.Summary(); sum != "" {
		lines = append(lines, "", labelStyle.Render("MEDIA"), mutedStyle.Render(sum))
	}
	return strings.Join(lines, "\n")
}

func (m *Model) volumeSummary(tb *tab) string {
	switch {
	case tb.relVol != nil:
		s := "vol sistema"
		if !m.isASCII() {
			s += " (↑/↓)"
		}
		if tb.muted {
			s += " · mute"
		}
		return s
	case tb.volumeKnown:
		s := fmt.Sprintf("vol %d%%", tb.volume)
		if tb.muted {
			s += " · mute"
		}
		return s
	default:
		return "?"
	}
}

func (m *Model) nowPlaying(tb *tab) string {
	title := tb.mediaTitle
	if title == "" {
		title = "(sin medio cargado)"
	}
	dur := m.duration(tb)
	ts := formatDuration(tb.state.Position) + " / " + formatDurationOrDash(dur)
	lines := []string{
		labelStyle.Render("REPRODUCIENDO"),
		titleStyle.Render(title),
		m.badge(tb) + "  " + ts + "  " + m.glyphs().dot + "  " + m.queueLine(tb),
		m.progressBar(tb.state.Position, dur, m.barWidth()),
		m.transportHint(tb),
	}
	if warn := tb.probeInfo.Warning(); warn != "" {
		lines = append(lines, warnStyle.Render("! "+warn))
	}
	return strings.Join(lines, "\n")
}

func (m *Model) transportHint(tb *tab) string {
	g := m.glyphs()
	ar := g.rightA
	al := g.leftA
	if m.isASCII() {
		ar, al = "->", "<-"
	}
	switch tb.state.PlayerState {
	case "PLAYING":
		return mutedStyle.Render(g.pause + " pausa: espacio " + g.dot + " " + g.fwd + " +10s: " + ar + " " + g.dot + " " + g.rew + " -10s: " + al + " " + g.dot + " " + g.stop + " stop: s")
	case "PAUSED":
		return mutedStyle.Render(g.play + " play: espacio " + g.dot + " " + g.fwd + " +10s: " + ar + " " + g.dot + " " + g.rew + " -10s: " + al + " " + g.dot + " " + g.stop + " stop: s")
	default:
		return mutedStyle.Render(g.play + " play: espacio " + g.dot + " " + g.fwd + " +10s: " + ar + " " + g.dot + " " + g.rew + " -10s: " + al + " " + g.dot + " " + g.stop + " stop: s")
	}
}

// --- picker (redesigned) ----------------------------------------------------

// deviceKindLabel is the protocol label shown in picker rows/meta,
// derived from the exposed capability (see Device.ProtocolLabel).
func deviceKindLabel(d device.Device) string {
	return d.ProtocolLabel()
}

// deviceDisplayName is the one-line name for picker rows (model goes to the
// detail pane, not duplicated on every row).
func deviceDisplayName(d device.Device) string {
	if d.Name != "" {
		return d.Name
	}
	if d.Host != "" {
		return d.Host
	}
	return d.Addr()
}

// pickerCardWidth caps the picker panel so it reads as a card on wide
// terminals instead of a full-width list, while filling narrow ones.
func (m *Model) pickerCardWidth() int {
	w := m.width
	if w <= 0 {
		w = 80
	}
	card := w - 2
	if card > 72 {
		card = 72
	}
	if card < 24 {
		card = 24
	}
	return card
}

// devicePickerRows renders device rows in the browser's visual language:
// kind icon, name, and right-aligned "addr · [kind]" meta. openTabs marks
// devices that already have a tab ("[abierta]") for the add-tab modal.
// inner is the usable text width inside the panel (border+padding removed);
// rows are built to exactly inner cells so nothing overflows the border.
func (m *Model) devicePickerRows(devs []device.Device, idx int, inner int, openTabs bool) []string {
	if inner < 20 {
		inner = 20
	}
	var lines []string
	for i, d := range devs {
		meta := d.Addr() + " · [" + deviceKindLabel(d) + "]"
		if openTabs && m.tabForDevice(d) != nil {
			meta += " · [abierta]"
		}
		// layout: ["> "|2sp][icon][sp][name padded][sp][meta]
		name := deviceDisplayName(d)
		const overhead = 2 + 1 + 1 + 1 // marker + icon + space + space before meta
		nameW := inner - overhead - lipgloss.Width(meta)
		if nameW < 6 || lipgloss.Width(meta) > inner-overhead-6 {
			meta = ""
			nameW = inner - overhead
		}
		name = m.truncate(name, nameW)
		row := m.kindIcon(d) + " " + name + strings.Repeat(" ", max(0, nameW-lipgloss.Width(name)))
		if meta != "" {
			row += " " + mutedStyle.Render(meta)
		}
		if i == idx {
			lines = append(lines, selectedStyle.Render(padTo("> "+row, inner)))
		} else {
			lines = append(lines, "  "+row)
		}
	}
	return lines
}

// devicePickerDetail renders the selected-device pane (same role as the
// browser detail): name, model, kind/address and the Roku hint if any.
func (m *Model) devicePickerDetail(d device.Device, w int) string {
	if w < 10 {
		w = 10
	}
	lines := []string{labelStyle.Render("SELECCIONADO"), "", titleStyle.Render(m.truncate(deviceDisplayName(d), w-2))}
	kind := "Cast"
	if l := d.ProtocolLabel(); l == "roku-ecp" {
		kind = "Roku"
	} else if l != "cast" {
		kind = l
	}
	meta := kind + " · " + d.Addr()
	if d.Model != "" {
		meta += " · " + d.Model
	}
	lines = append(lines, mutedStyle.Render(m.truncate(meta, w)))
	if d.Hint != "" {
		lines = append(lines, "", mutedStyle.Render(m.truncate(m.glyphs().note+" "+d.Hint, w)))
	}
	return strings.Join(lines, "\n")
}

func (m *Model) pickerView2() string {
	cardW := m.pickerCardWidth()
	inner := cardW - 4 // panel border+padding
	var b strings.Builder
	b.WriteString(titleStyle.Render("castui") + mutedStyle.Render("  elegir dispositivo") + "\n")
	if m.lastDevice != "" {
		b.WriteString(labelStyle.Render("último usado ") + mutedStyle.Render(m.truncate(m.lastDevice, inner-13)) + "\n")
	} else {
		b.WriteString("\n")
	}
	// Status line: count while scanning / after discovery.
	if m.scanning {
		b.WriteString(mutedStyle.Render("buscando dispositivos…") + "\n")
	} else if len(m.devices) > 0 {
		b.WriteString(mutedStyle.Render(fmt.Sprintf("%d en esta red", len(m.devices))) + "\n")
	} else {
		b.WriteString(mutedStyle.Render("sin dispositivos de momento") + "\n")
	}

	if m.deviceActionOpen {
		b.WriteString(m.panelStyle(false).Width(cardW).Render(m.deviceActionText(inner)) + "\n")
		if m.errLine != "" {
			b.WriteString(errorStyle.Render("! "+m.errLine) + "\n")
		}
		b.WriteString(footerStyle.Render(m.truncate(m.deviceActionHint(inner), cardW)))
		return b.String()
	}

	var rows []string
	if m.scanning && len(m.devices) == 0 {
		rows = append(rows, mutedStyle.Render("buscando en la red local…"))
	}
	rows = append(rows, m.devicePickerRows(m.devices, m.pickerIdx, inner, false)...)
	if len(m.devices) == 0 && !m.scanning {
		rows = append(rows, mutedStyle.Render("no se encontraron dispositivos Cast ni Roku"))
	}
	b.WriteString(m.panelStyle(false).Width(cardW).Render(strings.Join(rows, "\n")) + "\n")

	if m.pickerIdx >= 0 && m.pickerIdx < len(m.devices) {
		b.WriteString(m.devicePickerDetail(m.devices[m.pickerIdx], inner) + "\n")
	}
	if m.errLine != "" {
		b.WriteString(errorStyle.Render("! "+m.errLine) + "\n")
	}
	sep := " · "
	if m.isASCII() {
		sep = " - "
	}
	hint := "↑/↓ elegir" + sep + "enter acciones" + sep + "r reescanear" + sep + "q salir"
	if m.isASCII() {
		hint = "up/down elegir - enter acciones - r reescanear - q salir"
	}
	b.WriteString(footerStyle.Render(m.truncate(hint, cardW)))
	return b.String()
}

func (m *Model) kindIcon(d device.Device) string {
	g := m.glyphs()
	if d.ProtocolLabel() == "roku-ecp" {
		return g.kindRoku
	}
	return g.kindCast
}

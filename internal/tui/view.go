package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

var (
	titleStyle = lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.AdaptiveColor{Light: "#111827", Dark: "#f9fafb"})
	labelStyle = lipgloss.NewStyle().
			Foreground(lipgloss.AdaptiveColor{Light: "#6b7280", Dark: "#9ca3af"})
	mutedStyle = lipgloss.NewStyle().
			Foreground(lipgloss.AdaptiveColor{Light: "#9ca3af", Dark: "#6b7280"})
	errorStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("1"))
	warnStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("3"))
	infoStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	footerStyle = lipgloss.NewStyle().
			Foreground(lipgloss.AdaptiveColor{Light: "#6b7280", Dark: "#9ca3af"})
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	inputStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))

	activeTabStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("6"))
	tabStyle       = lipgloss.NewStyle().
			Foreground(lipgloss.AdaptiveColor{Light: "#374151", Dark: "#d1d5db"})

	cardStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.AdaptiveColor{Light: "#d1d5db", Dark: "#4b5563"}).
			Padding(0, 1)

	helpBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.AdaptiveColor{Light: "#d1d5db", Dark: "#4b5563"}).
			Padding(1, 2)

	badgeBase   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0"))
	badgeGreen  = badgeBase.Background(lipgloss.Color("2"))
	badgeYellow = badgeBase.Background(lipgloss.Color("3"))
	badgeCyan   = badgeBase.Background(lipgloss.Color("6"))
	badgeGray   = badgeBase.Background(lipgloss.Color("8"))
	badgeRed    = badgeBase.Background(lipgloss.Color("1"))

	barFilledStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	barEmptyStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
)

// View renders the active screen, then applies the configured alignment:
// the whole frame is offset inside the terminal (top-left by default, so
// existing layout/mouse geometry is unchanged). Mouse-sensitive screens
// (main/player, browser, queue, remote) record their geometry during
// render; placeInFrame shifts the drawn pixels and we translate the
// recorded origins by the same offset so clicks keep landing on the
// drawn widgets. Remote placement is handled inside remoteView itself
// (its layout stores absolute origins), so it is excluded here.
func (m *Model) View() string {
	frame, screen := m.frameAndScreen()
	return m.placeInFrame(screen, frame)
}

func (m *Model) frameAndScreen() (string, string) {
	switch {
	case m.fullSettingsOpen:
		return m.fullSettingsView(), screenSettings
	case m.settingsOpen:
		return m.settingsView(), screenSettings
	case m.showHelp:
		return m.helpView(), screenHelp
	case m.browserOpen:
		return m.browserView(), screenBrowser
	case m.urlOpen:
		return m.urlView(), screenURL
	case m.deviceOpen:
		return m.deviceView(), screenDevice
	case m.queueOpen:
		return m.queueView(), screenQueue
	case m.remoteOpen:
		return m.remoteView(), screenRemote
	case m.picker || len(m.tabs) == 0:
		return m.pickerView2(), screenPicker
	default:
		tb := m.tab()
		if tb == nil {
			return m.pickerView2(), screenPicker
		}
		return m.mainView2(tb), screenMain
	}
}

// tabPart is one piece of the tab bar; separators are added by the renderer.
type tabPartKind int

const (
	tabPartTab tabPartKind = iota
	tabPartEllipsis
	tabPartPlus
)

type tabPart struct {
	text  string
	kind  tabPartKind
	index int
}

func tabPartsWidth(parts []tabPart) int {
	w := 0
	for _, p := range parts {
		w += lipgloss.Width(p.text)
	}
	if len(parts) > 1 {
		w += 3 * (len(parts) - 1) // " │ "
	}
	return w
}

func (m *Model) tabSeg(i, nameMax int) string {
	tb := m.tabs[i]
	name := shortName(tb.dev.Name, nameMax)
	if name == "" {
		name = tb.dev.Host
	}
	return fmt.Sprintf("%d %s %s", i+1, name, tabIndicator(tb))
}

// windowParts renders a contiguous run of tabs with … on hidden sides.
func (m *Model) windowParts(start, end, nameMax int, plus bool) []tabPart {
	var parts []tabPart
	if start > 0 {
		parts = append(parts, tabPart{text: ellipsisFor(m), kind: tabPartEllipsis})
	}
	for i := start; i <= end; i++ {
		parts = append(parts, tabPart{text: m.tabSeg(i, nameMax), kind: tabPartTab, index: i})
	}
	if end < len(m.tabs)-1 {
		parts = append(parts, tabPart{text: ellipsisFor(m), kind: tabPartEllipsis})
	}
	if plus {
		parts = append(parts, tabPart{text: "+", kind: tabPartPlus})
	}
	return parts
}

func (m *Model) renderTabParts(parts []tabPart) string {
	rendered := make([]string, 0, len(parts))
	for _, p := range parts {
		switch p.kind {
		case tabPartTab:
			if p.index == m.active {
				rendered = append(rendered, activeTabStyle.Render(p.text))
			} else {
				rendered = append(rendered, tabStyle.Render(p.text))
			}
		default:
			rendered = append(rendered, mutedStyle.Render(p.text))
		}
	}
	sep := " │ "
	if m.isASCII() {
		sep = " | "
	}
	return strings.Join(rendered, mutedStyle.Render(sep))
}

// tabBarView keeps the active tab visible and never exceeds the terminal
// width. Strategy: show the full bar if it fits; otherwise show a contiguous
// window around the active tab with … on hidden sides and + when there is room.
// Only when even the active segment cannot fit is its text truncated (the tab
// number is kept first).
func (m *Model) tabBarView() string {
	n := len(m.tabs)
	if n == 0 {
		return ""
	}
	width := m.width
	if width <= 0 {
		width = 80
	}

	// Very narrow: a minimal active marker that always fits.
	if width < 6 {
		text := fmt.Sprintf("%d", m.active+1)
		if ind := tabIndicator(m.tabs[m.active]); lipgloss.Width(text+" "+ind) <= width {
			text += " " + ind
		}
		return activeTabStyle.Render(truncateWidth(text, width))
	}

	// Full bar first.
	full := make([]tabPart, 0, n+1)
	for i := range m.tabs {
		full = append(full, tabPart{text: m.tabSeg(i, 18), kind: tabPartTab, index: i})
	}
	full = append(full, tabPart{text: "+", kind: tabPartPlus})
	if tabPartsWidth(full) <= width {
		return m.renderTabParts(full)
	}

	// Window around the active tab, preferring more tabs and then keeping +.
	var best []tabPart
	bestTabs, bestPlus := 0, false
	for start := m.active; start >= 0; start-- {
		for end := m.active; end < n; end++ {
			for _, plus := range []bool{true, false} {
				parts := m.windowParts(start, end, 18, plus)
				if tabPartsWidth(parts) > width {
					continue
				}
				tabs := end - start + 1
				// Prefer keeping the + affordance when it fits at all; then
				// show as many tabs as possible.
				if (plus && !bestPlus) || (plus == bestPlus && tabs > bestTabs) {
					best, bestTabs, bestPlus = parts, tabs, plus
				}
			}
		}
	}
	if best != nil {
		return m.renderTabParts(best)
	}

	// Even the bare active segment is too wide: truncate it by display width.
	return activeTabStyle.Render(truncateWidth(m.tabSeg(m.active, 18), width))
}

// truncateWidth cuts s to at most width terminal cells, ending in … when it
// had to cut (CJK and accents counted by lipgloss.Width). In ASCII mode the
// ellipsis is "..." truncated to fit.
func truncateWidth(s string, width int) string { return truncateWidthMode(s, width, true) }

// truncateWidthASCII is truncateWidth for the ASCII character set.
func truncateWidthASCII(s string, width int) string { return truncateWidthMode(s, width, false) }

func truncateWidthMode(s string, width int, unicode bool) string {
	ellipsis := "…"
	if !unicode {
		ellipsis = "..." // may be shortened below when width < 3
	}
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	if unicode {
		if width == 1 {
			return "…"
		}
	} else {
		if width <= 3 {
			// "..." trimmed to width, but keep a visible marker
			if width == 1 {
				return "."
			}
			return ellipsis[:width]
		}
		ellipsis = "..."
	}
	ew := lipgloss.Width(ellipsis)
	var b strings.Builder
	for _, r := range s {
		cand := b.String() + string(r)
		if lipgloss.Width(cand)+ew > width {
			break
		}
		b.WriteRune(r)
	}
	return b.String() + ellipsis
}

func tabIndicator(tb *tab) string {
	switch {
	case tb.connecting:
		return "…"
	case tb.connErr != nil:
		return "!"
	case !tb.connected:
		return "·"
	}
	switch tb.state.PlayerState {
	case "PLAYING", "BUFFERING":
		return "▶"
	case "PAUSED":
		return "⏸"
	default:
		return "●"
	}
}

func shortName(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func (m *Model) queueLine(tb *tab) string {
	n := tb.q.Len()
	if n == 0 {
		return "cola 0/0"
	}
	s := fmt.Sprintf("cola %d/%d", tb.q.Index()+1, n)
	if next, ok := tb.q.At(tb.q.Index() + 1); ok {
		s += " · siguiente: " + next.Title
	}
	return s
}

func (m *Model) noticeView() string {
	if m.notice == "" {
		return ""
	}
	style := infoStyle
	switch m.noticeKind {
	case noticeWarn:
		style = warnStyle
	case noticeError:
		style = errorStyle
	}
	return style.Render(m.notice) + "\n"
}

func (m *Model) badge(tb *tab) string {
	label := tb.state.PlayerState
	if label == "" {
		label = "IDLE"
	}
	if tb.state.IdleReason != "" && label == "IDLE" {
		label += "/" + tb.state.IdleReason
	}
	style := badgeGray
	switch tb.state.PlayerState {
	case "PLAYING":
		style = badgeGreen
	case "PAUSED":
		style = badgeYellow
	case "BUFFERING", "LOADING":
		style = badgeCyan
	case "IDLE":
		style = badgeGray
	}
	if tb.state.ErrorCode != 0 || tb.state.IdleReason == "ERROR" {
		style = badgeRed
	}
	return style.Render(" " + label + " ")
}

func (m *Model) browserView() string { return m.browserViewNew() }

func (m *Model) queueView() string {
	tb := m.tab()
	var b strings.Builder
	b.WriteString(titleStyle.Render("castui") + mutedStyle.Render("  "+m.t("cola de reproducción", "playback queue")) + "\n")
	if tb == nil {
		b.WriteString(mutedStyle.Render("(sin pestaña activa)") + "\n")
		return b.String()
	}
	// Header: count + now-playing + next
	if tb.q.Len() == 0 {
		b.WriteString(mutedStyle.Render("(cola vacía — añade desde archivos con l)") + "\n")
	} else {
		b.WriteString(mutedStyle.Render(fmt.Sprintf("%d elementos · actual %d/%d", tb.q.Len(), tb.q.Index()+1, tb.q.Len())) + "\n")
	}
	win := m.browserWindow()
	start := 0
	if m.queueIdx >= win {
		start = m.queueIdx - win + 1
	}
	for i := start; i < tb.q.Len() && i < start+win; i++ {
		it, _ := tb.q.At(i)
		marker := "  "
		if i == m.queueIdx {
			marker = "▸ "
		}
		if m.isASCII() && i == m.queueIdx {
			marker = "> "
		}
		kind := "archivo"
		icon := "·"
		if !m.isASCII() {
			icon = "▶"
		}
		_ = icon
		if it.Source.IsURL() {
			kind = "URL"
		}
		line := fmt.Sprintf("%s%2d. %s  [%s]", marker, i+1, it.Title, kind)
		if i == tb.q.Index() {
			line += "  " + m.glyphs().play + " actual"
		}
		if i == m.queueIdx {
			b.WriteString(selectedStyle.Render(line))
		} else if i == tb.q.Index() {
			b.WriteString(infoStyle.Render(line))
		} else {
			b.WriteString(line)
		}
		b.WriteString("\n")
	}
	if n := m.noticeView(); n != "" {
		b.WriteString("\n" + n)
	}
	b.WriteString("\n" + footerStyle.Render("↑/↓ mover · enter reproducir · x eliminar · esc cerrar · clic 2x reproducir"))
	return b.String()
}

func (m *Model) urlView() string {
	var lines []string
	lines = append(lines, titleStyle.Render("URL"), "")
	lines = append(lines, inputStyle.Render("> "+m.urlInput+"█"))
	if m.urlBusy {
		lines = append(lines, "", mutedStyle.Render("resolviendo…"))
	}
	if m.urlErr != "" {
		lines = append(lines, "", errorStyle.Render("! "+m.urlErr))
	}
	lines = append(lines, "", footerStyle.Render("enter resolver · esc cancelar"))
	width := m.width - 8
	if width < 30 {
		width = 30
	}
	if width > 90 {
		width = 90
	}
	return helpBoxStyle.Width(width).Render(strings.Join(lines, "\n"))
}

func (m *Model) deviceViewNew() string {
	cardW := m.pickerCardWidth()
	inner := cardW - 4 // panel border+padding
	var b strings.Builder
	b.WriteString(titleStyle.Render("castui") + mutedStyle.Render("  "+m.t("añadir pestaña", "add tab")) + "\n")
	if m.deviceScanning {
		b.WriteString(mutedStyle.Render("buscando dispositivos…") + "\n")
	} else if len(m.deviceList) > 0 {
		b.WriteString(mutedStyle.Render(fmt.Sprintf("%d en esta red", len(m.deviceList))) + "\n")
	} else {
		b.WriteString(mutedStyle.Render("sin dispositivos de momento") + "\n")
	}

	if m.deviceActionOpen {
		b.WriteString(m.panelStyle(false).Width(cardW).Render(m.deviceActionText(inner)) + "\n")
		if m.deviceErr != "" {
			b.WriteString(errorStyle.Render("! "+m.deviceErr) + "\n")
		}
		b.WriteString(footerStyle.Render(m.truncate(m.deviceActionHint(inner), cardW)))
		return b.String()
	}

	var rows []string
	if m.deviceScanning && len(m.deviceList) == 0 {
		rows = append(rows, mutedStyle.Render("buscando en la red local…"))
	}
	rows = append(rows, m.devicePickerRows(m.deviceList, m.deviceIdx, inner, true)...)
	if len(m.deviceList) == 0 && !m.deviceScanning {
		rows = append(rows, mutedStyle.Render("no se encontraron dispositivos Cast ni Roku"))
	}
	b.WriteString(m.panelStyle(false).Width(cardW).Render(strings.Join(rows, "\n")) + "\n")

	if m.deviceIdx >= 0 && m.deviceIdx < len(m.deviceList) {
		b.WriteString(m.devicePickerDetail(m.deviceList[m.deviceIdx], inner) + "\n")
	}
	if m.deviceErr != "" {
		b.WriteString(errorStyle.Render("! "+m.deviceErr) + "\n")
	}
	sep := " · "
	hint := "↑/↓ elegir" + sep + "enter acciones" + sep + "r reescanear" + sep + "esc cancelar"
	if m.isASCII() {
		hint = "up/down elegir - enter acciones - r reescanear - esc cancelar"
	}
	b.WriteString(footerStyle.Render(m.truncate(hint, cardW)))
	return b.String()
}

func (m *Model) deviceView() string { return m.deviceViewNew() }

func (m *Model) helpView() string {
	type section struct {
		title string
		rows  [][2]string
	}
	sections := []section{
		{"Reproducción", [][2]string{
			{"espacio", "play / pausa"},
			{"s", "stop (solo medio cargado por castui)"},
			{"← / →", "seek -10 / +10 s"},
			{"[ / ]", "seek -60 / +60 s"},
			{"h", "seek -60 s"},
			{"↑ / ↓", "volumen ±5 (Cast) / paso (Roku)"},
			{"m", "mute (Roku: mute del sistema)"},
			{"r", "refrescar estado y volumen"},
		}},
		{"Cola", [][2]string{
			{"c", "abrir / cerrar cola"},
			{"n / p", "siguiente / anterior"},
			{"enter", "reproducir el seleccionado (en cola)"},
			{"x / d", "eliminar el seleccionado (en cola)"},
		}},
		{"Archivos", [][2]string{
			{"l / o", "navegador de archivos (con buscador)"},
			{"escribir", "buscar en la carpeta al momento"},
			{"ctrl+s", "añadir a la cola sin reproducir"},
			{"ctrl+o", "orden: nombre / tamaño / fecha"},
			{"ctrl+r", "recargar la carpeta actual"},
			{"ctrl+t", "mostrar / ocultar archivos no soportados"},
			{"ctrl+l", "ir a la carpeta home"},
			{"tab / shift+tab", "filtro: todo / vídeo / audio / imagen"},
			{"enter", "abrir carpeta / reproducir archivo"},
			{"← / backspace", "subir de carpeta (o borrar búsqueda)"},
			{"esc", "borra la búsqueda o cierra"},
		}},
		{"URL", [][2]string{
			{"u", "input de URL (directa o yt-dlp)"},
		}},
		{"Dispositivo y pestañas", [][2]string{
			{"tab / shift+tab", "siguiente / anterior pestaña"},
			{"1..9", "saltar a pestaña"},
			{"t / + / d", "añadir / abrir pestaña (selector)"},
			{"ctrl+w", "cerrar pestaña activa"},
			{"k", "mando físico (Cast y Roku)"},
			{"g", "remoto incrustado en la pantalla principal (abre sesión)"},
			{"m (selector)", "abrir mando del dispositivo sin conectar streaming"},
			{"a (en mando)", "control completo (sin remapeo de comandos)"},
			{"tab (en mando)", "mover el foco entre botones"},
			{"o", "ajuste rápido: alineación en la terminal (por pantalla, JSON)"},
			{"C", "ajustes completos: apariencia, teclas, dispositivos y alineación"},
			{"enter (en selector)", "acción explícita: mando, reproducir, info o capacidades"},
		}},
		{"Salir", [][2]string{
			{"q", "salir de todo"},
			{"? / esc", "cerrar ayuda o modal"},
		}},
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render("ayuda") + "\n")
	for _, sec := range sections {
		b.WriteString("\n" + selectedStyle.Render(sec.title) + "\n")
		for _, row := range sec.rows {
			b.WriteString(labelStyle.Render(pad(row[0], 16)) + row[1] + "\n")
		}
	}
	b.WriteString("\n" + selectedStyle.Render("Errores") + "\n")
	b.WriteString(mutedStyle.Render("101 red/CORS · 102/110 decode · 104 formato no soportado · 905 carga") + "\n")
	b.WriteString(mutedStyle.Render("idleReason: FINISHED fin · ERROR fallo · CANCELLED cancelado · INTERRUPTED interrumpido") + "\n")
	b.WriteString("\n" + footerStyle.Render("? o esc para cerrar · q salir"))
	return helpBoxStyle.Render(b.String())
}

func (m *Model) barWidth() int {
	w := m.width - 14
	if m.layoutMode() == "wide" {
		w = m.width*3/5 - 8
	}
	if w < 16 {
		w = 16
	}
	if w > 72 {
		w = 72
	}
	return w
}

func (m *Model) cardWidth() int {
	w := m.width - 8
	if w < 24 {
		w = 24
	}
	if w > 72 {
		w = 72
	}
	return w
}

func progressBar(pos, dur time.Duration, width int) string {
	return progressBarGlyphs(pos, dur, width, glyphSet(false))
}

func (m *Model) progressBar(pos, dur time.Duration, width int) string {
	return progressBarGlyphs(pos, dur, width, m.glyphs())
}

func progressBarGlyphs(pos, dur time.Duration, width int, g glyphs) string {
	if width < 10 {
		width = 10
	}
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
	return barFilledStyle.Render(strings.Repeat(g.volFull, filled)) +
		barEmptyStyle.Render(strings.Repeat(g.volEmpty, width-filled))
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d.Round(time.Second) / time.Second)
	h := total / 3600
	min := (total % 3600) / 60
	sec := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, min, sec)
	}
	return fmt.Sprintf("%02d:%02d", min, sec)
}

func formatDurationOrDash(d time.Duration) string {
	if d <= 0 {
		return "--:--"
	}
	return formatDuration(d)
}

func humanBytes(n int64) string {
	const unit = 1024.0
	f := float64(n)
	switch {
	case f >= unit*unit*unit:
		return fmt.Sprintf("%.1f GB", f/(unit*unit*unit))
	case f >= unit*unit:
		return fmt.Sprintf("%.1f MB", f/(unit*unit))
	case f >= unit:
		return fmt.Sprintf("%.1f KB", f/unit)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// pad right-pads a short label to width (rune-aware for accented labels).
func pad(s string, width int) string {
	n := len([]rune(s))
	if n >= width {
		return s
	}
	return s + strings.Repeat(" ", width-n)
}

func ellipsisFor(m *Model) string {
	if m.isASCII() {
		return "..."
	}
	return "…"
}

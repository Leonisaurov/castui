package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/compat"
)

var (
	titleStyle = lipgloss.NewStyle().Bold(true).
			Foreground(compat.AdaptiveColor{Light: lipgloss.Color("#111827"), Dark: lipgloss.Color("#f9fafb")})
	labelStyle = lipgloss.NewStyle().
			Foreground(compat.AdaptiveColor{Light: lipgloss.Color("#6b7280"), Dark: lipgloss.Color("#9ca3af")})
	mutedStyle = lipgloss.NewStyle().
			Foreground(compat.AdaptiveColor{Light: lipgloss.Color("#9ca3af"), Dark: lipgloss.Color("#6b7280")})
	errorStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("1"))
	warnStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("3"))
	infoStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	footerStyle = lipgloss.NewStyle().
			Foreground(compat.AdaptiveColor{Light: lipgloss.Color("#6b7280"), Dark: lipgloss.Color("#9ca3af")})
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	inputStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))

	activeTabStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("6"))
	tabStyle       = lipgloss.NewStyle().
			Foreground(compat.AdaptiveColor{Light: lipgloss.Color("#374151"), Dark: lipgloss.Color("#d1d5db")})

	cardStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(compat.AdaptiveColor{Light: lipgloss.Color("#d1d5db"), Dark: lipgloss.Color("#4b5563")}).
			Padding(0, 1)

	helpBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(compat.AdaptiveColor{Light: lipgloss.Color("#d1d5db"), Dark: lipgloss.Color("#4b5563")}).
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
func (m *Model) View() tea.View {
	m.viewMu.Lock()
	defer m.viewMu.Unlock()

	frame, screen := m.frameAndScreen()
	if screen != screenMain || m.quitting {
		m.pendingGraphics += m.artworkDisplay.Hide()
	}
	if screen != screenBrowser || m.quitting {
		m.pendingGraphics += m.browserPreviewDisplay.Hide()
	}
	if m.pendingGraphics != "" {
		frame = m.pendingGraphics + frame
		m.pendingGraphics = ""
	}
	view := tea.NewView(m.placeInFrame(screen, frame))
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	return view
}

func (m *Model) frameAndScreen() (string, string) {
	switch {
	case m.layoutEditOpen:
		return m.workbenchLayoutEditorView(), screenSettings
	case m.fullSettingsOpen:
		return m.fullSettingsView(), screenSettings
	case m.settingsOpen:
		return m.settingsView(), screenSettings
	case m.showHelp:
		return m.helpView(), screenHelp
	case m.urlOpen:
		return m.urlView(), screenURL
	case m.deviceOpen:
		return m.deviceView(), screenDevice
	case m.remoteOpen && (m.tab() == nil || m.tab().workspace.mode != workspaceRemote):
		return m.remoteView(), screenRemote
	case m.picker || len(m.tabs) == 0:
		return m.pickerView2(), screenPicker
	default:
		tb := m.tab()
		if tb == nil {
			return m.pickerView2(), screenPicker
		}
		chrome := m.workspaceChrome(tb)
		switch tb.workspace.mode {
		case workspaceRemote:
			return chrome + m.remoteView(), screenRemote
		case workspaceSettings:
			return chrome + m.fullSettingsView(), screenSettings
		default:
			if m.browserOpen {
				return chrome + m.browserView(), screenBrowser
			}
			if m.queueOpen {
				return chrome + m.queueView(), screenQueue
			}
			return m.mainView2(tb), screenMain
		}
	}
}

func (m *Model) workspaceChrome(tb *tab) string {
	var b strings.Builder
	if bar := m.tabBarView(); bar != "" {
		b.WriteString(bar + "\n")
	}
	b.WriteString(m.workspaceModeBar(tb) + "\n")
	if tb != nil && tb.workspace.mode == workspaceCast {
		b.WriteString(m.castBrowseModeBar() + "\n")
	}
	return b.String()
}

func (m *Model) workspaceChromeLineCount(tb *tab) int {
	lines := m.workspaceModeBarLineCount()
	if tb != nil {
		lines++ // device tabs
		if tb.workspace.mode == workspaceCast {
			lines++ // Files / Library selector
		}
	}
	return lines
}

func (m *Model) workspaceModeBarLineCount() int {
	if m.width > 0 && m.width < 38 {
		return 3
	}
	if m.width > 0 && m.width < 64 {
		return 2
	}
	return 1
}

func (m *Model) workspaceModeBar(tb *tab) string {
	mode := workspaceCast
	if tb != nil && tb.workspace.mode.valid() {
		mode = tb.workspace.mode
	}
	labels := []string{"Cast", "Remote Control", "Settings"}
	render := func(index int, showKey bool) string {
		label := labels[index]
		if showKey {
			label = fmt.Sprintf("%s  F%d", label, index+1)
		}
		if workspaceMode(index) == mode {
			return activeTabStyle.Render("[" + label + "]")
		}
		return tabStyle.Render(" " + label + " ")
	}
	sep := mutedStyle.Render("  ·  ")
	if m.isASCII() {
		sep = mutedStyle.Render("  |  ")
	}
	var line string
	switch m.workspaceModeBarLineCount() {
	case 3:
		line = strings.Join([]string{render(0, true), render(1, true), render(2, true)}, "\n")
	case 2:
		line = strings.Join([]string{render(0, true) + sep + render(1, true), render(2, true)}, "\n")
	default:
		line = strings.Join([]string{render(0, true), render(1, true), render(2, true)}, sep)
	}
	if m.width > 0 && lipgloss.Width(line) > m.width {
		lines := strings.Split(line, "\n")
		for i := range lines {
			lines[i] = m.truncate(lines[i], m.width)
		}
		line = strings.Join(lines, "\n")
	}
	return line
}

func (m *Model) castBrowseModeBar() string {
	files := tabStyle.Render(" Files ")
	library := tabStyle.Render(" Library ")
	if m.browserMode == browseFiles {
		files = activeTabStyle.Render("[Files]")
	} else {
		library = activeTabStyle.Render("[Library]")
	}
	sep := mutedStyle.Render("  ·  ")
	if m.isASCII() {
		sep = mutedStyle.Render("  |  ")
	}
	line := files + sep + library
	if m.width <= 0 || m.width >= 32 {
		line += mutedStyle.Render("  ctrl+b")
	}
	if m.width > 0 && lipgloss.Width(line) > m.width {
		line = m.truncate(line, m.width)
	}
	return line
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
	return fmt.Sprintf("%d %s %s", i+1, name, m.tabIndicator(tb))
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
		if ind := m.tabIndicator(m.tabs[m.active]); lipgloss.Width(text+" "+ind) <= width {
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

	if m.active > 0 || m.active < n-1 {
		ellipsis := ellipsisFor(m)
		sep := " │ "
		if m.isASCII() {
			sep = " | "
		}
		segmentWidth := width - lipgloss.Width(ellipsis) - lipgloss.Width(sep)
		if segmentWidth > 0 {
			segment := truncateWidthMode(m.tabSeg(m.active, 18), segmentWidth, !m.isASCII())
			if m.active > 0 {
				return mutedStyle.Render(ellipsis+sep) + activeTabStyle.Render(segment)
			}
			return activeTabStyle.Render(segment) + mutedStyle.Render(sep+ellipsis)
		}
	}

	// Even the bare active segment is too wide: truncate it by display width.
	return activeTabStyle.Render(truncateWidthMode(m.tabSeg(m.active, 18), width, !m.isASCII()))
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
	return tabIndicatorGlyphs(tb, glyphSet(false))
}

func (m *Model) tabIndicator(tb *tab) string {
	return tabIndicatorGlyphs(tb, m.glyphs())
}

func tabIndicatorGlyphs(tb *tab, g glyphs) string {
	switch {
	case tb.connecting:
		return g.ellipsis
	case tb.connErr != nil:
		return "!"
	case !tb.connected:
		return g.dot
	}
	switch tb.state.PlayerState {
	case "PLAYING", "BUFFERING":
		return g.play
	case "PAUSED":
		if g.pause == "||" {
			return g.pause
		}
		return "⏸"
	default:
		return g.ledOn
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
	if m.historyPanel != nil {
		return m.historyView()
	}
	if m.playlist != nil {
		return m.playlistView()
	}
	tb := m.tab()
	if tb != nil && (m.width > 0 && m.width < 56 || m.height > 0 && m.height <= 20) {
		return m.queueCompactView(tb)
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render("castui") + mutedStyle.Render("  "+m.t("cola de reproducción", "playback queue")) + "\n")
	if tb == nil {
		b.WriteString(mutedStyle.Render("(sin pestaña activa)") + "\n")
		return b.String()
	}
	// Header: count + now-playing + next
	if tb.q.Len() == 0 {
		b.WriteString(mutedStyle.Render("(cola vacía — añade desde archivos con l) · repetir: "+tb.repeat.String()) + "\n")
	} else {
		b.WriteString(mutedStyle.Render(fmt.Sprintf("%d elementos · actual %d/%d · repetir: %s", tb.q.Len(), tb.q.Index()+1, tb.q.Len(), tb.repeat.String())) + "\n")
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
		line = m.truncate(line, m.width)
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
	help := []string{
		"p listas · h historial · ↑/↓ elegir · [/] mover · n siguiente",
		"r repetir · s mezclar · enter reproducir · x quitar",
		"ctrl+x limpiar pendientes · esc cerrar",
	}
	if m.isASCII() {
		help = []string{
			"p listas - h historial - up/down elegir - [/] mover",
			"n siguiente - r repetir - s mezclar - enter reproducir",
			"x quitar - ctrl+x limpiar pendientes - esc cerrar",
		}
	}
	for _, line := range help {
		b.WriteString("\n" + footerStyle.Render(m.truncate(line, m.width)))
	}
	return b.String()
}

func (m *Model) queueCompactView(tb *tab) string {
	w := m.width
	if w <= 0 {
		w = 40
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render("Cola") + "\n")
	summary := "cola vacía · añade medios desde Archivos"
	if tb.q.Len() > 0 {
		summary = fmt.Sprintf("%d elementos · actual %d/%d · repetir %s", tb.q.Len(), tb.q.Index()+1, tb.q.Len(), tb.repeat.String())
	}
	b.WriteString(mutedStyle.Render(m.truncate(summary, w)) + "\n")
	chrome := 0
	if tb.workspace.mode == workspaceCast {
		chrome = m.workspaceChromeLineCount(tb) // includes the Files/Library selector
	} else {
		chrome = m.workspaceChromeLineCount(tb)
	}
	maxItems := max(1, (m.height-chrome-6)/2)
	start := 0
	if m.queueIdx >= maxItems {
		start = m.queueIdx - maxItems + 1
	}
	end := min(tb.q.Len(), start+maxItems)
	for i := start; i < end; i++ {
		it, _ := tb.q.At(i)
		marker := "  "
		if i == m.queueIdx {
			marker = "› "
			if m.isASCII() {
				marker = "> "
			}
		}
		title := m.truncate(it.Title, max(1, w-6))
		line := fmt.Sprintf("%s%02d %s", marker, i+1, title)
		if i == m.queueIdx {
			b.WriteString(selectedStyle.Render(line) + "\n")
		} else {
			b.WriteString(line + "\n")
		}
		kind := "archivo"
		if it.Source.IsURL() {
			kind = "URL"
		}
		meta := "   " + kind
		if i == tb.q.Index() {
			meta += " · reproduciendo"
		}
		b.WriteString(mutedStyle.Render(m.truncate(meta, w)) + "\n")
	}
	if start > 0 || end < tb.q.Len() {
		b.WriteString(mutedStyle.Render(fmt.Sprintf("elementos %d–%d de %d", start+1, end, tb.q.Len())) + "\n")
	}
	if n := m.noticeView(); n != "" {
		b.WriteString(m.truncate(strings.TrimSpace(n), w) + "\n")
	}
	help1 := "↑/↓ elegir · Enter reproducir"
	help2 := "N siguiente · [/] mover · R repetir"
	help3 := "X quitar · Esc volver"
	if m.isASCII() {
		help1, help2, help3 = "up/down elegir - enter reproducir", "n siguiente - [/] mover - r repetir", "x quitar - esc volver"
	}
	b.WriteString(footerStyle.Render(m.truncate(help1, w)) + "\n")
	b.WriteString(footerStyle.Render(m.truncate(help2, w)) + "\n")
	b.WriteString(footerStyle.Render(m.truncate(help3, w)))
	return strings.TrimRight(b.String(), "\n")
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
	if m.deviceInputOpen {
		label := "IP o nombre del dispositivo"
		if m.deviceInputBusy {
			label = "buscando el dispositivo en esa dirección…"
		}
		body := label + "\n\n" + titleStyle.Render(m.deviceInputValue+"▏")
		b.WriteString(m.panelStyle(false).Width(cardW).Render(body) + "\n")
		b.WriteString(footerStyle.Render("escribe una IP/nombre · enter buscar · esc cancelar"))
		return b.String()
	}

	var rows []string
	if m.deviceScanning && len(m.deviceList) == 0 {
		rows = append(rows, mutedStyle.Render("buscando en la red local…"))
	}
	rows = append(rows, m.devicePickerRows(m.deviceList, m.deviceIdx, inner, true)...)
	if len(m.deviceList) == 0 && !m.deviceScanning {
		rows = append(rows, mutedStyle.Render("no se encontraron dispositivos Cast, Roku ni DLNA"))
	}
	b.WriteString(m.panelStyle(false).Width(cardW).Render(strings.Join(rows, "\n")) + "\n")

	if m.deviceIdx >= 0 && m.deviceIdx < len(m.deviceList) {
		b.WriteString(m.devicePickerDetail(m.deviceList[m.deviceIdx], inner) + "\n")
	}
	if m.deviceErr != "" {
		b.WriteString(errorStyle.Render("! "+m.deviceErr) + "\n")
	}
	sep := " · "
	hint := "↑/↓ elegir" + sep + "enter acciones" + sep + "i añadir por IP" + sep + "r reescanear" + sep + "esc cancelar"
	if m.isASCII() {
		hint = "up/down elegir - enter acciones - i IP - r reescanear - esc cancelar"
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
			{"alt+left/right", "siguiente / anterior dispositivo desde cualquier modo"},
			{"1..9", "saltar a pestaña"},
			{"t / + / d", "añadir / abrir pestaña (selector)"},
			{"F1 / F2 / F3", "Cast / Remote Control / Settings"},
			{"ctrl+b", "cambiar Files / Library dentro de Cast"},
			{"ctrl+w", "cerrar pestaña activa"},
			{"k", "abrir Remote Control para el dispositivo activo"},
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

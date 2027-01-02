package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/compat"
	"github.com/rivo/uniseg"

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
	btnNav     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("14"))
	btnDpad    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).Background(lipgloss.Color("24"))
	btnOK      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("6"))
	btnLevel   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("11"))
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
	if m.remoteAppMode {
		return m.remoteAppsPage(tb, m.width < 92 || m.height > 0 && m.height <= 20)
	}
	if m.height > 0 && m.height <= 20 && m.remoteTextOpen {
		// Short terminals get a focused text surface instead of a cramped
		// controller plus an offscreen editor. Input remains local by default.
		m.remoteLayout.Store(nil)
		mode := "local"
		if m.remoteTextDirect {
			mode = "directo"
		}
		enterHelp := "Enter enviar · Esc cerrar"
		clearHelp := "Ctrl+U limpiar"
		if m.remoteTextDirect {
			enterHelp = "Enter confirmar · Esc cerrar"
			clearHelp = "Backspace TV"
		}
		if m.remoteTextDirectSupported() && !m.remoteTextDirect {
			clearHelp += " · Ctrl+D directo"
		}
		lines := []string{
			m.remoteHeader(tb),
			infoStyle.Render("texto (" + mode + ")"),
			m.remoteTextEntryWindow(m.remoteTextInput, m.width, m.isASCII()),
			mutedStyle.Render(enterHelp),
			mutedStyle.Render(clearHelp),
		}
		if caveat := m.remoteTextCaveat(); caveat != "" {
			lines = append(lines, mutedStyle.Render(caveat))
		}
		for i := range lines {
			lines[i] = m.truncate(lines[i], m.width)
		}
		return strings.Join(lines, "\n")
	}
	if (m.height > 0 && m.height <= 20 || m.currentRemoteLayout() == "compact") && !m.remotePairOpen && !m.remotePairStarting && !m.remoteTextOpen && !m.remoteAppManual && !m.remoteTransportOpen && !m.remoteTargetOpen {
		return m.remoteCompactView(tb)
	}
	bodyW := m.remoteFullBodyWidth()
	l := m.beginRemoteLayoutForWidth(tb, bodyW)
	controller := m.shellForModeWidth(bodyW).Render(m.remoteBodyWith(l, tb))
	showSidePanel := m.width >= 92 && m.height >= 24
	frame := controller
	var appRows []remoteAppPanelRow
	if showSidePanel {
		panel, rows := m.remoteAppsPanel(32, l.bodyH)
		frame = lipgloss.JoinHorizontal(lipgloss.Top, controller, "  ", panel)
		appRows = rows
	}
	frameWidth := lipgloss.Width(frame)
	originX := 0
	if m.width > frameWidth {
		originX = (m.width - frameWidth) / 2
	}
	chromeLines := 0
	if tb != nil && tb.workspace.mode == workspaceRemote {
		chromeLines = m.workspaceChromeLineCount(tb)
	}
	originY := 2 + chromeLines
	l.placeAt(originX, originY, m.width, m.height)
	l.appOnly = m.remoteAppMode
	if showSidePanel && len(appRows) > 0 {
		panelX := originX + lipgloss.Width(controller) + 2
		for _, row := range appRows {
			l.appHits = append(l.appHits, remoteAppHit{
				x0: panelX + 2 + row.x0, x1: panelX + 2 + row.x1,
				y0: originY + 1 + row.line, y1: originY + 1 + row.end, index: row.index, id: row.id,
			})
		}
	}
	m.remoteLayout.Store(l)
	header := m.remoteHeader(tb)
	footer := "Tab foco · Enter activar · Flechas navegar · Esc cerrar"
	if caps := m.liveRemoteCaps(); caps != nil && caps.Supported(remote.CmdLaunchApp) {
		footer = "Tab foco · Enter activar · Flechas navegar · l apps · Esc cerrar"
	}
	if m.isASCII() {
		footer = "Tab foco - Enter activar - flechas navegar - Esc cerrar"
		if caps := m.liveRemoteCaps(); caps != nil && caps.Supported(remote.CmdLaunchApp) {
			footer = "Tab foco - Enter activar - flechas navegar - l apps - Esc cerrar"
		}
	}
	var b strings.Builder
	b.WriteString(header + "\n" + frame)
	if m.remoteErr != "" {
		b.WriteString("\n" + errorStyle.Render(m.remoteErr))
	} else if !m.remoteFocusOK(tb) {
		if fb, ok := buttonByID(m.remoteFocus); ok {
			b.WriteString("\n" + warnStyle.Render(fb.name+" no está disponible en este mando"))
		}
	}
	if m.remoteTextOpen || m.remoteAppManual {
		b.WriteString(m.remoteTextAppsView(bodyW))
	}
	b.WriteString("\n" + footerStyle.Render(m.truncate(footer, m.width)))
	if m.remoteTransportOpen {
		b.WriteString(m.remoteTransportView())
	}
	if m.remotePairOpen || m.remotePairStarting {
		b.WriteString(m.remotePairView())
	}
	return b.String()
}

func (m *Model) remoteHeader(tb *tab) string {
	name := "sin destino"
	if tb != nil {
		name = tb.dev.Name
		if m.devicesSvc != nil && m.remoteDeviceID != "" {
			if physical, ok := m.devicesSvc.Device(m.remoteDeviceID); ok && physical.DisplayName != "" {
				name = physical.DisplayName
			}
		}
	}
	sep := "  ·  "
	if m.isASCII() {
		sep = "  |  "
	}
	return titleStyle.Render("Mando") + mutedStyle.Render(sep+m.truncate(name, max(12, m.width-28))) +
		"\n" + infoStyle.Render(m.remoteStatusLine()+sep+providerLabel(m.remoteProvider()))
}

// remoteFullBodyWidth uses available horizontal space in the dedicated F2
// view. The inline panel remains compact so it does not crowd playback. A
// ceiling keeps long labels and button groups readable on very wide terminals.
func (m *Model) remoteFullBodyWidth() int {
	if m.width <= 0 {
		return remoteBodyW
	}
	if m.width >= 92 {
		return 52 // broad controller surface with a readable apps column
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
		if m.devicesSvc != nil && m.remoteDeviceID != "" {
			if physical, ok := m.devicesSvc.Device(m.remoteDeviceID); ok && physical.DisplayName != "" {
				name = physical.DisplayName
			}
		}
	}
	sep := " · "
	if m.isASCII() {
		sep = " | "
	}
	line1 := m.truncate(titleStyle.Render("MANDO")+mutedStyle.Render(sep+name), m.width)
	line2 := m.truncate(infoStyle.Render(m.remoteStatusLine()+sep+providerLabel(m.remoteProvider())), m.width)
	help := "Tab foco · Enter · flechas"
	if caps := m.liveRemoteCaps(); caps != nil && caps.Supported(remote.CmdLaunchApp) {
		help += " · l apps"
	}
	if m.isASCII() {
		help = "Tab foco - Enter - flechas"
		if caps := m.liveRemoteCaps(); caps != nil && caps.Supported(remote.CmdLaunchApp) {
			help += " - l apps"
		}
	}
	return line1 + "\n" + line2 + "\n" + m.shellForModeWidth(w).Render(m.remoteBodyWith(l, tb)) + "\n" + footerStyle.Render(m.truncate(help, m.width))
}

type remoteAppPanelRow struct {
	index int
	id    string
	line  int // content-relative top row inside the bordered panel
	end   int // content-relative bottom row
	x0    int // content-relative tile bounds
	x1    int
}

type remoteAppsGridPlan struct {
	grid        bool
	columns     int
	cellWidth   int
	iconWidth   int
	iconHeight  int
	rowsPerPage int
	startIndex  int
	endIndex    int
}

// remoteAppsGridGeometry is shared by rendering, input navigation, hit boxes,
// scroll-window selection and visible icon scheduling.
func (m *Model) remoteAppsGridGeometry(innerWidth, contentHeight, total int) remoteAppsGridPlan {
	plan := remoteAppsGridPlan{columns: 1, rowsPerPage: max(1, contentHeight)}
	if total <= 0 || contentHeight <= 0 {
		return plan
	}
	plan.grid = m.remoteAppsGridActive(contentHeight)
	if plan.grid {
		plan.columns = remoteAppsGridColumns(innerWidth)
		const gap = 3
		plan.cellWidth = (innerWidth - gap*(plan.columns-1)) / plan.columns
		plan.iconWidth = max(1, plan.cellWidth-2)
		plan.iconHeight = min(12, max(4, contentHeight/2-1))
		plan.rowsPerPage = max(1, contentHeight/(plan.iconHeight+2))
	} else {
		plan.cellWidth = innerWidth
		plan.iconWidth = 2
		plan.iconHeight = 1
	}
	if plan.grid {
		selectedRow := m.remoteAppIdx / plan.columns
		startRow := max(0, selectedRow-plan.rowsPerPage+1)
		plan.startIndex = startRow * plan.columns
		plan.endIndex = min(total, plan.startIndex+plan.rowsPerPage*plan.columns)
	} else {
		if m.remoteAppIdx >= plan.rowsPerPage {
			plan.startIndex = m.remoteAppIdx - plan.rowsPerPage + 1
		}
		plan.endIndex = min(total, plan.startIndex+plan.rowsPerPage)
	}
	return plan
}

func (m *Model) remoteAppsPanel(innerWidth, contentHeight int) (string, []remoteAppPanelRow) {
	if innerWidth < 20 {
		innerWidth = 20
	}
	lines := make([]string, 0, contentHeight)
	if !m.remoteAppMode {
		lines = append(lines, infoStyle.Render("APLICACIONES"))
	}
	var rows []remoteAppPanelRow
	if !m.remoteAppMode {
		caps := m.liveRemoteCaps()
		if caps != nil && caps.Supported(remote.CmdLaunchApp) {
			lines = append(lines, mutedStyle.Render("Pulsa l para ver apps"), "", "La cruceta queda activa.")
		} else {
			lines = append(lines, mutedStyle.Render("Este mando no ofrece apps."), "", "Los demás controles siguen disponibles.")
		}
		lines = append(lines, "", mutedStyle.Render("Teclas editables en Ajustes"))
	} else if m.remoteAppErr != "" {
		lines = append(lines, errorStyle.Render("No se pudo cargar la lista"), "", mutedStyle.Render("l para reintentar"))
	} else if !m.remoteAppLoaded {
		lines = append(lines, mutedStyle.Render("Buscando apps del TV…"), "", mutedStyle.Render("Esc vuelve al mando"))
	} else if len(m.remoteAppList) == 0 {
		lines = append(lines, mutedStyle.Render("El TV no informó apps."), "", mutedStyle.Render("Esc vuelve al mando"))
	} else {
		plan := m.remoteAppsGridGeometry(innerWidth, contentHeight, len(m.remoteAppList))
		if plan.grid {
			const gap = 3
			divider := "   "
			if m.cfgAppearance.RemoteGalleryDividers {
				divider = " │ "
			}
			for rowStart := plan.startIndex; rowStart < plan.endIndex; rowStart += plan.columns {
				y0 := len(lines)
				icons := make([][]string, 0, plan.columns)
				labels := make([]string, 0, plan.columns)
				for col := 0; col < plan.columns && rowStart+col < plan.endIndex; col++ {
					i := rowStart + col
					app := m.remoteAppList[i]
					icons = append(icons, strings.Split(m.remoteAppGridIconCellSize(app.ID, plan.iconWidth, plan.iconHeight), "\n"))
					label := "  " + appLabel(app)
					if i == m.remoteAppIdx {
						marker := "▶ "
						if m.isASCII() {
							marker = "> "
						}
						label = marker + appLabel(app)
						label = btnFocus.Render(m.truncate(label, plan.cellWidth))
					} else {
						label = m.truncate(label, plan.cellWidth)
					}
					labels = append(labels, padTo(label, plan.cellWidth))
					x0 := col * (plan.cellWidth + gap)
					x1 := min(innerWidth-1, x0+plan.cellWidth-1)
					// The hit covers the actual icon rows and the label row. The
					// following blank line is only spacing between grid rows and
					// must never activate the preceding app.
					rows = append(rows, remoteAppPanelRow{index: i, id: app.ID, line: y0, end: y0 + plan.iconHeight, x0: x0, x1: x1})
				}
				for line := 0; line < plan.iconHeight; line++ {
					cells := make([]string, 0, len(icons))
					for col, icon := range icons {
						part := ""
						if line < len(icon) {
							part = icon[line]
						}
						if rowStart+col == m.remoteAppIdx {
							frame := "│"
							if m.isASCII() {
								frame = "|"
							}
							cells = append(cells, infoStyle.Render(frame)+padTo(part, max(1, plan.cellWidth-2))+infoStyle.Render(frame))
						} else {
							cells = append(cells, padTo(part, plan.cellWidth))
						}
					}
					lines = append(lines, strings.Join(cells, divider))
				}
				for col := range labels {
					if rowStart+col == m.remoteAppIdx {
						label := m.truncate("▶ "+appLabel(m.remoteAppList[rowStart+col]), max(1, plan.cellWidth-2))
						if m.isASCII() {
							label = m.truncate("> "+appLabel(m.remoteAppList[rowStart+col]), max(1, plan.cellWidth-2))
						}
						labels[col] = infoStyle.Render("│") + btnFocus.Render(padTo(label, max(1, plan.cellWidth-2))) + infoStyle.Render("│")
					}
				}
				lines = append(lines, strings.Join(labels, divider), "")
			}
		} else {
			for i := plan.startIndex; i < plan.endIndex; i++ {
				app := m.remoteAppList[i]
				icon := m.remoteAppIconCell(app.ID)
				label := m.truncate(appLabel(app), innerWidth-9)
				prefix := "  "
				if i == m.remoteAppIdx {
					prefix = "▶ "
					if m.isASCII() {
						prefix = "> "
					}
					label = btnFocus.Render(label)
				}
				line := len(lines)
				rendered := prefix + icon + " " + label
				rows = append(rows, remoteAppPanelRow{
					index: i, id: app.ID, line: line, end: line,
					x0: lipgloss.Width(prefix), x1: lipgloss.Width(rendered) - 1,
				})
				lines = append(lines, rendered)
			}
		}
	}
	for len(lines) < contentHeight {
		lines = append(lines, "")
	}
	if len(lines) > contentHeight {
		lines = lines[:contentHeight]
	}
	border := lipgloss.RoundedBorder()
	if m.isASCII() {
		border = lipgloss.Border{Top: "-", Bottom: "-", Left: "|", Right: "|", TopLeft: "+", TopRight: "+", BottomLeft: "+", BottomRight: "+"}
	}
	// Lip Gloss Width includes the border and padding. The row planner receives
	// innerWidth as the drawable content width, so reserve the four horizontal
	// cells here or wide image rows wrap underneath the panel and explode height.
	style := lipgloss.NewStyle().Width(innerWidth+4).Height(contentHeight).Border(border).BorderForeground(accentColor).Padding(0, 1)
	return style.Render(strings.Join(lines, "\n")), rows
}

func remoteAppsGridColumns(width int) int {
	if width < 36 {
		return 1
	}
	if width < 60 {
		return 2
	}
	return min(5, max(3, width/20))
}

func (m *Model) remoteAppsGridActive(contentHeight int) bool {
	if contentHeight < 12 {
		return false
	}
	switch m.currentRemoteAppsView() {
	case "grid":
		return true
	case "list":
		return false
	default:
		return m.width >= 60 && m.height >= 24
	}
}

// remoteAppIconCell renders a cached icon as a tiny terminal image, or a
// readable initial when the protocol/terminal has no usable artwork.
func (m *Model) remoteAppIconCell(appID string) string {
	return m.remoteAppIconCellSize(appID, 2, 1)
}

func (m *Model) remoteAppIconCellSize(appID string, width, height int) string {
	if m.remoteAppIcons != nil {
		key := remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint(), appID, m.remoteGen)
		if entry, ok := m.remoteAppIcons[key]; ok && time.Now().Before(entry.expires) {
			backend := m.remoteAppBackend()
			if rendered := m.artworkCache.RenderWithCellPixels(backend, entry.data, max(1, width), max(1, height),
				m.graphicsCaps.TrueColor, m.cellPixels.Width, m.cellPixels.Height); rendered != "" {
				return rendered
			}
		}
	}
	for _, app := range m.remoteAppList {
		if app.ID != appID {
			continue
		}
		for _, r := range appLabel(app) {
			if r >= ' ' {
				return mutedStyle.Render(strings.ToUpper(string(r)))
			}
		}
	}
	if m.isASCII() {
		return "*"
	}
	return "·"
}

// remoteAppGridIconCellSize keeps a fallback app identity centered in the same
// tile footprint as cached artwork. The compact one-character list icon stays
// deliberately small; the grid tile is a visual card with its name below it.
func (m *Model) remoteAppGridIconCellSize(appID string, width, height int) string {
	if m.remoteAppIcons != nil {
		key := remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint(), appID, m.remoteGen)
		if entry, ok := m.remoteAppIcons[key]; ok && time.Now().Before(entry.expires) {
			if rendered := m.artworkCache.RenderWithCellPixels(m.remoteAppBackend(), entry.data, max(1, width), max(1, height),
				m.graphicsCaps.TrueColor, m.cellPixels.Width, m.cellPixels.Height); rendered != "" {
				return rendered
			}
		}
	}
	if width < 5 || height < 3 {
		return m.remoteAppIconCellSize(appID, width, height)
	}
	initial := "?"
	for _, app := range m.remoteAppList {
		if app.ID != appID {
			continue
		}
		for _, r := range appLabel(app) {
			if r >= ' ' {
				initial = strings.ToUpper(string(r))
				break
			}
		}
		break
	}

	boxWidth := min(width, 11)
	left := (width - boxWidth) / 2
	top := (height - 3) / 2
	spaceLeft, spaceRight := strings.Repeat(" ", left), strings.Repeat(" ", width-left-boxWidth)
	topLeft, topRight, boxMiddle, bottomLeft, bottomRight := "+", "+", "|", "+", "+"
	horizontal := "-"
	if !m.isASCII() {
		topLeft, topRight, boxMiddle, bottomLeft, bottomRight, horizontal = "┌", "┐", "│", "└", "┘", "─"
	}
	var rows []string
	for y := 0; y < height; y++ {
		row := strings.Repeat(" ", width)
		if y >= top && y < top+3 {
			inner := boxWidth - 2
			switch y - top {
			case 0:
				row = spaceLeft + topLeft + strings.Repeat(horizontal, inner) + topRight + spaceRight
			case 1:
				middle := strings.Repeat(" ", inner)
				start := max(0, (inner-lipgloss.Width(initial))/2)
				mid := []rune(middle)
				if start < len(mid) {
					copy(mid[start:], []rune(initial))
				}
				row = spaceLeft + boxMiddle + string(mid) + boxMiddle + spaceRight
			case 2:
				row = spaceLeft + bottomLeft + strings.Repeat(horizontal, inner) + bottomRight + spaceRight
			}
		}
		rows = append(rows, row)
	}
	return strings.Join(rows, "\n")
}

func (m *Model) remoteCompactAppsView(tb *tab) string {
	return m.remoteAppsPage(tb, true)
}

func (m *Model) remoteAppsPage(tb *tab, compact bool) string {
	chromeLines := 0
	if tb != nil && tb.workspace.mode == workspaceRemote {
		chromeLines = m.workspaceChromeLineCount(tb)
	}
	if (m.height > 0 && m.height <= 20) || m.width < 92 {
		compact = true
	}
	header := m.remoteAppHeaderLines(m.width)
	contentHeight := remoteAppsPageContentHeight(m.width, m.height, chromeLines, compact, len(header))
	if contentHeight == 0 {
		m.remoteLayout.Store(nil)
		return titleStyle.Render("Aplicaciones") + "\n" + warnStyle.Render("Terminal demasiado corto; amplía o redimensiona.")
	}
	innerWidth := max(20, m.width-6)
	if compact && innerWidth > remoteBodyW {
		innerWidth = remoteBodyW
	}
	plan := m.remoteAppsGridGeometry(innerWidth, contentHeight, len(m.remoteAppList))
	panel, rows := m.remoteAppsPanel(innerWidth, contentHeight)
	outerWidth := lipgloss.Width(panel)
	originX := max(0, (m.width-outerWidth)/2)
	originY := chromeLines + len(header) + 1
	l := m.beginRemoteLayoutForSize(tb, max(remoteMinBodyW, innerWidth), compactBodyH, true)
	l.appOnly = true
	l.placeAt(originX, originY, m.width, m.height)
	for _, row := range rows {
		l.appHits = append(l.appHits, remoteAppHit{x0: originX + 2 + row.x0, x1: originX + 2 + row.x1, y0: originY + 1 + row.line, y1: originY + 1 + row.end, index: row.index, id: row.id})
	}
	m.remoteLayout.Store(l)
	help := "↑/↓ mover · Enter abrir · Esc mando"
	if plan.grid {
		help = "Flechas mover · Enter abrir · Esc mando"
	}
	if m.isASCII() {
		help = "arriba/abajo - Enter abrir - Esc"
		if plan.grid {
			help = "flechas - Enter abrir - Esc"
		}
	}
	count := fmt.Sprintf("%d apps", len(m.remoteAppList))
	if plan.endIndex > plan.startIndex {
		count = fmt.Sprintf("%d apps · %d–%d de %d", len(m.remoteAppList), plan.startIndex+1, plan.endIndex, len(m.remoteAppList))
	}
	if m.remoteAppUsesTextFallback() {
		count += " · iconos texto"
	}
	if m.remoteAppErr != "" {
		count = "No se pudo cargar la lista"
	} else if !m.remoteAppLoaded {
		count = "Cargando apps del TV…"
	}
	for i := range header {
		if i == 0 {
			header[i] = titleStyle.Render(header[i])
		} else {
			header[i] = mutedStyle.Render(header[i])
		}
	}
	return strings.Join(header, "\n") + "\n" +
		m.truncate(infoStyle.Render(count), m.width) + "\n" +
		indentBlock(panel, originX) + "\n" + footerStyle.Render(m.truncate(help, m.width))
}

// remoteAppHeaderLines names the actual autonomous remote target. The
// streaming tab can refer to a different device, so it must never label the
// app list. Long target names wrap across visible rows instead of vanishing
// behind an ellipsis.
func (m *Model) remoteAppHeaderLines(width int) []string {
	if width < 1 {
		width = 80
	}
	name := "TV"
	if id, dev := m.remoteTarget(); dev != nil {
		name = dev.Name
		if name == "" {
			name = dev.Physical().PreferredName()
		}
		if name == "" {
			name = id
		}
	}
	return append([]string{"APLICACIONES"}, wrapRemoteTargetName("Destino: "+name, width)...)
}

func wrapRemoteTargetName(text string, width int) []string {
	if width < 8 {
		width = 8
	}
	words := strings.Fields(text)
	var lines []string
	line := ""
	for _, word := range words {
		if lipgloss.Width(word) > width {
			if line != "" {
				lines = append(lines, line)
				line = ""
			}
			part := ""
			for _, r := range word {
				next := part + string(r)
				if part != "" && lipgloss.Width(next) > width {
					lines = append(lines, part)
					part = string(r)
				} else {
					part = next
				}
			}
			if part != "" {
				lines = append(lines, part)
			}
			continue
		}
		candidate := word
		if line != "" {
			candidate = line + " " + word
		}
		if lipgloss.Width(candidate) <= width {
			line = candidate
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
		line = word
	}
	if line != "" {
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return []string{"Destino: TV"}
	}
	return lines
}

// remoteTextAppsView renders the generic text-input / app-launch
// surfaces above the remote shell. It is presentation only: text mode
// shows the accumulated line, app mode lists enumerated apps with the
// selected row — enablement was already decided by caps at key time,
// and empty/error states explain themselves instead of looking broken.
func (m *Model) remoteTextAppsView(width int) string {
	if m.remoteTextOpen {
		sep := " · "
		if m.isASCII() {
			sep = " - "
		}
		mode := "edición local"
		help := "enter enviar" + sep + "backspace borrar" + sep + "esc cerrar" + sep + "ctrl+u limpiar"
		if m.remoteTextDirectSupported() {
			help += sep + "ctrl+d directo"
		}
		if m.remoteTextDirect {
			mode = "directo"
			help = "enter confirmar" + sep + "backspace TV" + sep + "esc cerrar"
			if m.remoteTextBusy || len(m.remoteTextQueue) > 0 {
				help = "enviando en orden…" + sep + "esc cancelar"
			}
		}
		label := infoStyle.Render("texto (" + mode + "): ")
		entryWidth := max(1, width-lipgloss.Width(label))
		view := "\n" + label + m.remoteTextEntryWindow(m.remoteTextInput, entryWidth, m.isASCII()) +
			"\n" + mutedStyle.Render(m.truncate(help, width))
		if caveat := m.remoteTextCaveat(); caveat != "" {
			view += "\n" + mutedStyle.Render(m.truncate(caveat, width))
		}
		return view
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

// remoteTextEntryWindow keeps the cursor at the end of the local text while
// showing only the trailing graphemes that fit in the actual input row. The
// buffer itself remains untouched and is sent in full on explicit submit.
func (m *Model) remoteTextEntryWindow(value string, width int, ascii bool) string {
	if width <= 0 {
		return ""
	}
	cursor := "_"
	if value == "" && !ascii {
		cursor = "▂"
	}
	cursorWidth := lipgloss.Width(cursor)
	budget := width - cursorWidth
	if budget <= 0 {
		return m.truncate(cursor, width)
	}
	if lipgloss.Width(value) <= budget {
		return value + cursor
	}
	marker := "…"
	if ascii {
		marker = "..."
	}
	marker = m.truncate(marker, budget)
	room := max(0, budget-lipgloss.Width(marker))
	graphemes := uniseg.NewGraphemes(value)
	clusters := make([]string, 0, len(value))
	for graphemes.Next() {
		clusters = append(clusters, graphemes.Str())
	}
	var tail []string
	used := 0
	for i := len(clusters) - 1; i >= 0; i-- {
		clusterWidth := lipgloss.Width(clusters[i])
		if used+clusterWidth > room {
			break
		}
		tail = append(tail, clusters[i])
		used += clusterWidth
	}
	for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
		tail[i], tail[j] = tail[j], tail[i]
	}
	return marker + strings.Join(tail, "") + cursor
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
	if row := l.rowAt(l.yTransport); row != nil {
		for i := range row.items {
			if row.items[i].id == "prev" {
				row.items[i].id = "replay"
				return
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
	l := m.computeConfiguredRemoteLayout(formatDuration(pos), formatDurationOrDash(dur), bodyW, false)
	m.configureReplaySlot(l)
	return l
}

func (m *Model) beginRemoteLayoutForSize(tb *tab, bodyW, bodyH int, compact bool) *remoteLayout {
	pos, dur := time.Duration(0), time.Duration(0)
	if tb != nil {
		pos = tb.state.Position
		dur = m.duration(tb)
	}
	l := m.computeConfiguredRemoteLayout(formatDuration(pos), formatDurationOrDash(dur), bodyW, compact)
	m.configureReplaySlot(l)
	return l
}

func (m *Model) remoteBodyHeight() int {
	return m.remoteBodyHeightFor(config.NormalizeWorkbenchPanels(m.cfgAppearance.WorkbenchPanels))
}

func (m *Model) remoteBodyHeightFor(panels config.WorkbenchPanels) int {
	height := config.NormalizeWorkbenchPanels(panels).RemoteHeight
	// Dedicated F2 owns the full terminal column. Use the available vertical
	// space there so the physical controller is actually spacious on tall
	// terminals; the modular workbench still follows its persisted panel height.
	if m.height > 0 {
		maxBody := max(14, m.height-6)
		if tb := m.tab(); tb != nil && tb.workspace.mode == workspaceRemote {
			// Dedicated F2 gets more breathing room than the default workbench,
			// but cap the expansion so the button groups do not turn into a tall
			// field of empty rows on very high terminals.
			maxBody = min(maxBody, 32)
			// Text entry is a one-row modal appended beneath the controller;
			// also reserve the outer chrome/footer rows so the entire modal fits.
			if m.remoteTextOpen || m.remoteAppManual {
				maxBody = max(14, maxBody-5)
			}
			return maxBody
		}
		height = min(height, maxBody)
	}
	return height
}

func (m *Model) computeConfiguredRemoteLayout(leftTime, rightTime string, bodyW int, compact bool) *remoteLayout {
	if compact {
		return computeRemoteLayoutWithOptions(leftTime, rightTime, bodyW, compactBodyH, true, false, compactBodyH)
	}
	height := m.remoteBodyHeight()
	sectionLabels := m.cfgAppearance.RemoteSectionLabels
	// Decorative headings need three additional rows. If F2 is close to the
	// viewport floor, omit them instead of letting the shell/footer overflow.
	if sectionLabels && m.height > 0 && m.height-6 < bodyYVolume+1 {
		sectionLabels = false
	}
	return computeRemoteLayoutWithOptions(leftTime, rightTime, bodyW, height, false, sectionLabels, height)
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
		lines := make([]string, l.bodyH)
		lines[compactYLCD1] = m.lcdLine1(tb, w)
		lines[compactYLCD2] = m.lcdLine2(tb, w)
		for _, y := range []int{l.yTop, l.yDpadUp, l.yDpadMid, l.yDpadDown, l.yTransport, l.yStopVol} {
			lines[y] = m.renderLayoutRow(tb, l.rowAt(y), w, true)
		}
		lines[l.ySeek] = m.seekLineWith(l, tb)
		for i := range lines {
			lines[i] = m.padWidth(lines[i], w)
		}
		return strings.Join(lines, "\n")
	}
	lines := make([]string, l.bodyH)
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
	// The D-pad cluster is recognizable by shape; repeating a "navigation"
	// heading above it adds visual noise without improving the control map.
	lines[3] = ""
	lines[l.yTop] = m.renderLayoutRow(tb, l.rowAt(l.yTop), w)
	lines[5] = ""
	lines[l.yDpadUp] = m.renderLayoutRow(tb, l.rowAt(l.yDpadUp), w)
	lines[l.yDpadMid] = m.renderLayoutRow(tb, l.rowAt(l.yDpadMid), w)
	lines[l.yDpadDown] = m.renderLayoutRow(tb, l.rowAt(l.yDpadDown), w)
	if l.sectionLabels {
		lines[l.yTransport-1] = m.remoteGroupLabel("REPRODUCCIÓN", w)
		lines[l.yStopVol-1] = m.remoteGroupLabel("VOLUMEN", w)
		lines[l.ySeek-1] = m.remoteGroupLabel("PROGRESO", w)
	}
	lines[l.yTransport] = m.renderLayoutRow(tb, l.rowAt(l.yTransport), w)
	lines[l.yStopVol] = m.renderLayoutRow(tb, l.rowAt(l.yStopVol), w)
	// Text labels under the stop/vol row, centred in that row's cells.
	volMinus := "VOL\u2212"
	if m.isASCII() {
		volMinus = "VOL-"
	}
	labels := []string{"PARAR", volMinus, "MUDO", "VOL+", "AUDIO"}
	if !m.isASCII() {
		labels[1] = "VOL−"
	}
	lines[l.yLabels] = m.renderLayoutLabels(l.rowAt(l.yStopVol), labels, w)
	// seek bar + volume meter
	lines[l.ySeek] = m.seekLineWith(l, tb)
	lines[l.yVolume] = m.volumeLine(tb, w)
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
	state := "Detenido"
	if tb != nil {
		dur := m.duration(tb)
		left = fmt.Sprintf(" %s / %s ", formatDuration(tb.state.Position), formatDurationOrDash(dur))
		state = playbackLabel(tb.state.PlayerState)
	}
	s := left + strings.Repeat(" ", max(0, w-2-lipgloss.Width(left)-len(state)-1)) + state + " "
	return lcdStyle.Render(m.padWidth(s, w-2))
}

func playbackLabel(state string) string {
	switch state {
	case "PLAYING":
		return "Reproduciendo"
	case "PAUSED":
		return "En pausa"
	case "BUFFERING", "LOADING":
		return "Cargando"
	case "IDLE", "":
		return "Detenido"
	default:
		return "Estado no disponible"
	}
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
		switch id {
		case "back", "home", "info":
			st = btnNav
		case "up", "down", "left", "right":
			st = btnDpad
		case "ok":
			st = btnOK
		case "volminus", "volplus", "mute", "unmute":
			st = btnLevel
		default:
			st = btnFace
		}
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
		return "Opciones"
	case "prev":
		return "|◀"
	case "replay":
		return "Rep."
	case "rew":
		return "◀◀"
	case "playpause":
		if tb != nil && tb.state.PlayerState == "PLAYING" {
			return "Pausa"
		}
		return "Iniciar"
	case "ff":
		return "▶▶"
	case "next":
		return "▶|"
	case "stop":
		return "Parar"
	case "volminus":
		return "Vol-"
	case "mute":
		return "Mudo"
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

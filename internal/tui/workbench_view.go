package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leonisauro/castui/internal/config"
)

// modularWorkbenchLayout is the common frame plan for the optional wide
// player/controller/files arrangement. Panel rendering and child hit geometry
// use these same cell rectangles; the plan owns no playback or session state.
type modularWorkbenchLayout struct {
	Player   workbenchRect
	Remote   workbenchRect
	Files    workbenchRect
	FileHits []workbenchFileHit
	Active   bool
}

type workbenchFileHit struct {
	Index     int
	X0, X1, Y int
}

type workbenchRect struct {
	X, Y, W, H int
}

type workbenchColumns struct {
	PlayerX, PlayerW int
	RemoteX, RemoteW int
}

// workbenchColumnPlan is shared by the live frame and layout preview.
func workbenchColumnPlan(width int, panels config.WorkbenchPanels) workbenchColumns {
	width = max(1, width)
	panels = config.NormalizeWorkbenchPanels(panels)
	plan := workbenchColumns{PlayerX: 0, PlayerW: width}
	if panels.HideRemote {
		return plan
	}
	plan.RemoteW = panels.RemoteWidth + 6 // shell border and padding
	plan.PlayerW = max(1, width-plan.RemoteW-1)
	if panels.RemoteSide == "left" {
		plan.RemoteX, plan.PlayerX = 0, plan.RemoteW+1
	} else {
		plan.PlayerX, plan.RemoteX = 0, plan.PlayerW+1
	}
	return plan
}

type layoutEditPointerDrag struct {
	Selected int
	StartX   int
	StartY   int
	Start    config.WorkbenchPanels
	Moved    bool
}

func (m *Model) modularWorkbenchEnabled() bool {
	return m.currentWorkbenchLayout() == "modular" && m.width >= 100 && m.height >= 30
}

// workbenchFilesVisible is based on the last published frame, not the preset
// preference. A hidden/too-short file panel cannot own keyboard or mouse input.
func (m *Model) workbenchFilesVisible() bool {
	if !m.modularWorkbenchEnabled() || m.workbench == nil || !m.workbench.Active {
		return false
	}
	r := m.workbench.Files
	return r.X >= 0 && r.Y >= 0 && r.W > 0 && r.H >= 4 &&
		(m.height <= 0 || r.Y+r.H <= m.height)
}

func (m *Model) workbenchRemoteVisible() bool {
	if !m.modularWorkbenchEnabled() {
		return m.showRemoteInline
	}
	return m.workbench != nil && m.workbench.Active && m.workbench.Remote.W > 0 && m.workbench.Remote.H > 0
}

func (m *Model) currentMainInputActive() bool {
	tb := m.tab()
	return tb != nil && tb.workspace.mode == workspaceCast && !m.remoteOpen
}

func (m *Model) effectiveWorkbenchPanels() config.WorkbenchPanels {
	p := config.NormalizeWorkbenchPanels(m.cfgAppearance.WorkbenchPanels)
	if m.layoutEditOpen {
		p = config.NormalizeWorkbenchPanels(m.layoutEditDraft)
	}
	return p
}

func (m *Model) workbenchLayoutEditorView() string {
	// A layout editor is entered from a wide preset, but a live terminal can
	// shrink underneath it. Keep the exit action visible at every usable size;
	// suspend edits until there is room to show the controls and preview.
	if m.layoutEditorCompact() {
		lines := []string{"EDITAR DISTRIBUCIÓN", "Vista suspendida", "Esc cancela · agranda para editar"}
		if m.isASCII() {
			lines = []string{"EDIT LAYOUT", "Preview paused", "Esc cancel - enlarge to edit"}
		}
		if m.width <= 0 || m.height <= 0 {
			return ""
		}
		if len(lines) > m.height {
			lines = lines[:m.height]
		}
		for i := range lines {
			lines[i] = m.truncate(lines[i], m.width)
		}
		return strings.Join(lines, "\n")
	}
	p := config.NormalizeWorkbenchPanels(m.layoutEditDraft)
	move, resizeH, resizeV := "↔", "↔", "↕"
	if m.isASCII() {
		move, resizeH, resizeV = "[mover]", "[ancho]", "[alto]"
	}
	values := []string{
		move + " Mando: " + map[bool]string{true: "izquierda", false: "derecha"}[p.RemoteSide == "left"],
		resizeH + fmt.Sprintf(" Ancho del mando: %d celdas", p.RemoteWidth),
		resizeV + fmt.Sprintf(" Alto del mando: %d filas", p.RemoteHeight),
		resizeV + fmt.Sprintf(" Alto de archivos: %d filas", p.FilesHeight),
		"[ ] Panel de archivos: " + map[bool]string{true: "oculto", false: "visible"}[p.HideFiles],
		"[ ] Mando: " + map[bool]string{true: "oculto", false: "visible"}[p.HideRemote],
	}
	lines := []string{"EDITAR DISTRIBUCIÓN · vista previa local", ""}
	for i, value := range values {
		prefix := "  "
		if i == m.layoutEditSelected {
			prefix = "› "
			if m.isASCII() {
				prefix = "> "
			}
			value = selectedStyle.Render(value)
		}
		lines = append(lines, prefix+value)
	}
	preview := m.workbenchLayoutEditorPreview(p)
	lines = append(lines, "", "VISTA PREVIA · distribución efectiva")
	lines = append(lines, preview...)
	lines = append(lines, "")
	if m.isASCII() {
		lines = append(lines, "up/down select - left/right adjust - Enter toggle - r reset")
		lines = append(lines, "Drag preview [M] move [W] width [R] remote height [F] files height")
		lines = append(lines, "[r] Restablecer · [c] Guardar · [Esc] Cancelar")
	} else {
		lines = append(lines, "↑/↓ elegir · ←/→ cambiar · Enter alternar · r restablecer")
		lines = append(lines, "Arrastra [M] mover · [W] ancho · [R] alto mando · [F] alto archivos")
		lines = append(lines, "[r] Restablecer · [c] Guardar · [Esc] Cancelar")
	}
	lines = append(lines, "Vista local; no envía órdenes a dispositivos")
	if m.layoutEditErr != "" {
		lines = append(lines, "", m.layoutEditErr)
	}
	width := min(140, max(40, m.width-4))
	contentWidth := max(1, width-4) // panel border and horizontal padding
	for i := range lines {
		lines[i] = m.truncate(lines[i], contentWidth)
	}
	panel := m.panelStyle(true).Width(width).Render(strings.Join(lines, "\n"))
	// The editor replaces a larger live workbench frame. Publish a complete
	// terminal rectangle so previous artwork/status rows are erased by the
	// renderer instead of remaining visible beneath the modal.
	termW, termH := max(1, m.width), max(1, m.height)
	frame := strings.Split(panel, "\n")
	for i := range frame {
		if w := lipgloss.Width(frame[i]); w < termW {
			frame[i] += strings.Repeat(" ", termW-w)
		}
	}
	for len(frame) < termH {
		frame = append(frame, strings.Repeat(" ", termW))
	}
	if len(frame) > termH {
		frame = frame[:termH]
	}
	return strings.Join(frame, "\n")
}

func (m *Model) layoutEditorCompact() bool {
	// The schematic preview needs a real viewport. Below this point every
	// editor action is suspended except Escape, which remains visible.
	return m.width < 60 || m.height < 24
}

func (m *Model) workbenchLayoutEditorPreview(p config.WorkbenchPanels) []string {
	w := min(132, max(34, m.width-12))
	h := min(16, max(5, (m.height-12)/2))
	actual := workbenchColumnPlan(max(1, m.width), p)
	scale := func(v int) int { return v * w / max(1, m.width) }
	columns := workbenchColumns{
		PlayerX: scale(actual.PlayerX), PlayerW: scale(actual.PlayerW),
		RemoteX: scale(actual.RemoteX), RemoteW: scale(actual.RemoteW),
	}
	canvas := make([][]rune, h)
	for y := range canvas {
		canvas[y] = []rune(strings.Repeat(" ", w))
	}
	put := func(x, y int, s string) {
		if y < 0 || y >= h {
			return
		}
		for _, r := range s {
			if x >= 0 && x < w {
				canvas[y][x] = r
			}
			x++
		}
	}
	box := func(x, y, bw, bh int, label, handle string) {
		if bw < 4 || bh < 3 || x < 0 || x+bw > w || y < 0 || y+bh > h {
			return
		}
		put(x, y, "+"+strings.Repeat("-", bw-2)+"+")
		for yy := y + 1; yy < y+bh-1; yy++ {
			put(x, yy, "|")
			put(x+bw-1, yy, "|")
		}
		put(x, y+bh-1, "+"+strings.Repeat("-", bw-2)+"+")
		put(x+1, y+1, label)
		if handle != "" {
			// Keep the drag affordance on the top border. Small player tiles
			// have only one interior row, so an interior handle would collide
			// with the panel name and make the schematic hard to read.
			put(max(x+1, x+bw-len(handle)-2), y, handle)
		}
	}
	remoteH := min(h-2, max(3, p.RemoteHeight/3+3))
	playerH := max(3, h-remoteH-1)
	if p.HideRemote {
		box(0, 0, w, playerH, "REPRODUCTOR", "[W]")
	} else {
		box(columns.PlayerX, 0, columns.PlayerW, playerH, "REPRODUCTOR", "[W]")
		box(columns.RemoteX, 0, columns.RemoteW, remoteH, "MANDO", "[M]")
		put(columns.RemoteX+columns.RemoteW-6, max(1, remoteH-2), "[R]")
	}
	if !p.HideFiles && playerH+1 < h {
		filesH := min(h-playerH, max(3, p.FilesHeight/3+2))
		box(columns.PlayerX, playerH, columns.PlayerW, filesH, "ARCHIVOS", "[F]")
	}
	rows := make([]string, 0, h+1)
	for _, row := range canvas {
		rows = append(rows, strings.TrimRight(string(row), " "))
	}
	if p.HideFiles {
		rows = append(rows, "Archivos ocultos")
	} else {
		rows = append(rows, fmt.Sprintf("Archivos bajo el reproductor · %d filas", p.FilesHeight))
	}
	return rows
}

func (m *Model) workbenchLayoutEditorKey(key string) (tea.Model, tea.Cmd) {
	// Keyboard input interrupts pointer capture; no later mouse release can
	// carry an edit across an explicit key action.
	m.layoutEditDrag = nil
	if key == "esc" {
		m.layoutEditOpen = false
		m.layoutEditErr = ""
		return m, nil
	}
	// Once the live terminal is below the editor's usable viewport, Escape
	// is the only actionable control. In particular, hidden commit/reset
	// shortcuts must neither persist nor replace the draft. The draft resumes
	// unchanged if the terminal grows again.
	if m.layoutEditorCompact() {
		return m, nil
	}
	if key == "r" {
		m.layoutEditDrag = nil
		m.layoutEditDraft = config.DefaultWorkbenchPanels()
		m.layoutEditErr = ""
		return m, nil
	}
	if key == "c" {
		return m.confirmWorkbenchLayout()
	}
	if key == "up" || key == "shift+tab" {
		m.layoutEditSelected = (m.layoutEditSelected + 5) % 6
		return m, nil
	}
	if key == "down" || key == "tab" {
		m.layoutEditSelected = (m.layoutEditSelected + 1) % 6
		return m, nil
	}
	delta := 0
	if key == "left" || key == "h" {
		delta = -1
	} else if key == "right" || key == "l" {
		delta = 1
	}
	if key == "enter" || key == "space" {
		delta = 1
	}
	if delta == 0 {
		return m, nil
	}
	p := config.NormalizeWorkbenchPanels(m.layoutEditDraft)
	switch m.layoutEditSelected {
	case 0:
		if p.RemoteSide == "right" {
			p.RemoteSide = "left"
		} else {
			p.RemoteSide = "right"
		}
	case 1:
		p.RemoteWidth += 2 * delta
	case 2:
		p.RemoteHeight += delta
	case 3:
		p.FilesHeight += delta
	case 4:
		p.HideFiles = !p.HideFiles
	case 5:
		p.HideRemote = !p.HideRemote
	}
	m.layoutEditDraft = config.NormalizeWorkbenchPanels(p)
	m.layoutEditErr = ""
	return m, nil
}

// workbenchLayoutEditorMouse captures only the visible draft controls. Rendered
// label rows are the hit geometry, so border/padding and compact clipping cannot
// activate an invisible setting or fall through to playback/remote input.
func (m *Model) workbenchLayoutEditorMouse(msg tuiMouseMsg) (tea.Model, tea.Cmd) {
	if m.layoutEditorCompact() {
		m.layoutEditDrag = nil
		return m, nil
	}
	switch msg.Action {
	case tuiMousePress:
		if msg.Button != tuiMouseLeft {
			return m, nil
		}
		selected, ok := m.layoutEditorControlAt(msg.X, msg.Y)
		if !ok {
			m.layoutEditDrag = nil
			return m, nil
		}
		m.layoutEditSelected = selected
		m.layoutEditDrag = &layoutEditPointerDrag{
			Selected: selected,
			StartX:   msg.X,
			StartY:   msg.Y,
			Start:    config.NormalizeWorkbenchPanels(m.layoutEditDraft),
		}
	case tuiMouseMotion:
		if m.layoutEditDrag == nil {
			return m, nil
		}
		if msg.Button != tuiMouseLeft {
			m.layoutEditDraft = m.layoutEditDrag.Start
			m.layoutEditDrag = nil
			return m, nil
		}
		m.applyWorkbenchLayoutDrag(msg.X, msg.Y)
	case tuiMouseRelease:
		drag := m.layoutEditDrag
		if drag == nil {
			m.layoutEditDrag = nil
			return m, nil
		}
		if msg.Button != tuiMouseLeft {
			m.layoutEditDraft = drag.Start
			m.layoutEditDrag = nil
			return m, nil
		}
		m.applyWorkbenchLayoutDrag(msg.X, msg.Y)
		if !drag.Moved && drag.Selected >= 6 {
			switch drag.Selected {
			case 6:
				m.layoutEditDraft = config.DefaultWorkbenchPanels()
				m.layoutEditErr = ""
			case 7:
				return m.confirmWorkbenchLayout()
			case 8:
				m.layoutEditOpen = false
				m.layoutEditErr = ""
			}
		}
		if !drag.Moved && (drag.Selected == 4 || drag.Selected == 5) {
			p := config.NormalizeWorkbenchPanels(m.layoutEditDraft)
			if drag.Selected == 4 {
				p.HideFiles = !p.HideFiles
			} else {
				p.HideRemote = !p.HideRemote
			}
			m.layoutEditDraft = config.NormalizeWorkbenchPanels(p)
		}
		m.layoutEditDrag = nil
	}
	return m, nil
}

func (m *Model) layoutEditorControlAt(x, y int) (int, bool) {
	frame := strings.Split(ansi.Strip(m.workbenchLayoutEditorView()), "\n")
	moveLabel := "↔ Mando:"
	if m.isASCII() {
		moveLabel = "[mover] Mando:"
	}
	labels := []string{moveLabel, "Ancho del mando:", "Alto del mando:", "Alto de archivos:", "Panel de archivos:", "[ ] Mando:", "[r] Restablecer", "[c] Guardar", "[Esc] Cancelar"}
	for i, label := range labels {
		for row, line := range frame {
			if !strings.Contains(line, label) {
				continue
			}
			trimmed := strings.TrimRight(line, " ")
			x0 := lipgloss.Width(line[:strings.Index(line, label)])
			x1 := lipgloss.Width(trimmed) - 1
			if i >= 6 {
				// Button-like footer controls have independent visible hit cells;
				// the spaces between Reset/Save/Cancel are inert.
				x1 = x0 + lipgloss.Width(label) - 1
			}
			if y == row && x >= x0 && x <= x1 {
				return i, true
			}
		}
	}
	previewStart := -1
	for row, line := range frame {
		if strings.Contains(line, "VISTA PREVIA") {
			previewStart = row + 1
			break
		}
	}
	for row := previewStart; row >= 0 && row < len(frame); row++ {
		line := frame[row]
		if strings.TrimSpace(line) == "" {
			break
		}
		for _, handle := range []struct {
			text     string
			selected int
		}{{"[M]", 0}, {"[W]", 1}, {"[R]", 2}, {"[F]", 3}} {
			at := strings.Index(line, handle.text)
			if at < 0 {
				continue
			}
			x0 := lipgloss.Width(line[:at])
			x1 := x0 + lipgloss.Width(handle.text) - 1
			if y == row && x >= x0 && x <= x1 {
				return handle.selected, true
			}
		}
	}
	return 0, false
}

func (m *Model) confirmWorkbenchLayout() (tea.Model, tea.Cmd) {
	m.layoutEditDrag = nil
	previous := m.cfgAppearance.WorkbenchPanels
	m.cfgAppearance.WorkbenchPanels = config.NormalizeWorkbenchPanels(m.layoutEditDraft)
	if !m.saveConfig() {
		m.cfgAppearance.WorkbenchPanels = previous
		m.layoutEditErr = "No se guardó; la distribución anterior sigue activa."
		return m, nil
	}
	m.layoutEditOpen = false
	m.layoutEditErr = ""
	m.workbench = nil
	return m, nil
}

func (m *Model) applyWorkbenchLayoutDrag(x, y int) {
	drag := m.layoutEditDrag
	if drag == nil {
		return
	}
	dx, dy := x-drag.StartX, y-drag.StartY
	if dx != 0 || dy != 0 {
		drag.Moved = true
	}
	p := drag.Start
	switch drag.Selected {
	case 0:
		if dx <= -2 {
			p.RemoteSide = "left"
		} else if dx >= 2 {
			p.RemoteSide = "right"
		} else {
			p.RemoteSide = drag.Start.RemoteSide
		}
	case 1:
		p.RemoteWidth += 2 * dx
	case 2:
		p.RemoteHeight += dy
	case 3:
		p.FilesHeight += dy
	default:
		return
	}
	m.layoutEditDraft = config.NormalizeWorkbenchPanels(p)
	if dx != 0 || dy != 0 {
		m.layoutEditErr = ""
	}
}

func (m *Model) renderModularWorkbench(b *strings.Builder, tb *tab) {
	w := m.width
	if w <= 0 {
		w = 100
	}
	panels := m.effectiveWorkbenchPanels()
	columns := workbenchColumnPlan(w, panels)
	remoteBodyW := panels.RemoteWidth
	remoteW := columns.RemoteW
	playerX, remoteX, playerW := columns.PlayerX, columns.RemoteX, columns.PlayerW
	if playerW < 40 || m.height < 30 {
		m.workbench = nil
		m.renderWidePanels(b, tb, w)
		return
	}
	topY := strings.Count(b.String(), "\n")
	playerInner := max(16, playerW-4)
	playerContent := m.nowPlayingNew(tb, playerInner)
	m.recordFrameSeek(b, tb, playerX, true)
	player := m.panelStyle(false).Width(playerW).Render(playerContent)
	playerH := lipgloss.Height(player)
	filesY := topY + playerH
	tailH := lipgloss.Height(m.footerLinesCapped())
	if notice := m.noticeView(); notice != "" {
		tailH += lipgloss.Height(notice)
	}
	if m.errLine != "" {
		tailH++
	}
	if tb != nil && tb.hintBanner != "" {
		tailH++
	}
	filesH := 0
	if !panels.HideFiles {
		filesH = min(panels.FilesHeight, m.height-filesY-tailH-1)
	}
	files := workbenchRect{X: playerX, Y: filesY, W: playerW, H: filesH}
	m.workbench = &modularWorkbenchLayout{
		Player: workbenchRect{X: playerX, Y: topY, W: playerW, H: playerH},
		Remote: workbenchRect{X: remoteX, Y: topY, W: 0, H: 0},
		Files:  files,
		Active: true,
	}
	filesPanel := ""
	if filesH >= 4 {
		filesPanel = m.modularFilesPanel(playerW, filesH)
		files.H = lipgloss.Height(filesPanel)
		m.workbench.Files = files
	} else {
		m.workbench.Files = workbenchRect{}
		m.workbench.FileHits = nil
		m.workbenchFilesFocus = false
	}
	left := player
	if filesPanel != "" {
		left = lipgloss.JoinVertical(lipgloss.Left, player, filesPanel)
	}

	var remotePanel string
	var remoteLayout *remoteLayout
	if !panels.HideRemote && m.showRemoteInline {
		remoteLayout = m.beginRemoteLayoutForSize(tb, remoteBodyW, m.remoteBodyHeight(), false)
		remotePanel = m.shellForModeWidth(remoteBodyW).Render(m.remoteBodyWith(remoteLayout, tb))
	} else if !panels.HideRemote {
		m.remoteLayout.Store(nil)
		placeholder := []string{"MANDO", "", "Pulsa g para activar", "los controles remotos.", "", "La vista no abre", "ni controla sesiones."}
		for len(placeholder) < m.remoteBodyHeight() {
			placeholder = append(placeholder, "")
		}
		remotePanel = m.shellForModeWidth(remoteBodyW).Render(strings.Join(placeholder, "\n"))
	}
	remoteH := lipgloss.Height(remotePanel)
	if !panels.HideRemote {
		m.workbench.Remote = workbenchRect{X: remoteX, Y: topY, W: remoteW, H: remoteH}
	} else {
		m.remoteLayout.Store(nil)
	}
	joined := left
	if !panels.HideRemote {
		if panels.RemoteSide == "left" {
			joined = lipgloss.JoinHorizontal(lipgloss.Top, remotePanel, " ", left)
		} else {
			joined = lipgloss.JoinHorizontal(lipgloss.Top, left, " ", remotePanel)
		}
	}
	b.WriteString(joined + "\n")
	if remoteLayout != nil {
		remoteLayout.placeAt(remoteX, topY, w, m.height)
		m.remoteLayout.Store(remoteLayout)
	}
}

// modularFilesPanel renders the existing browser cache and records row hit
// geometry from the exact lines that are visible. Filesystem reads only
// happen through the existing explicit browser-open/reload actions.
func (m *Model) modularFilesPanel(width, height int) string {
	inner := max(1, width-4)
	rows := max(1, height-2)
	help := "l cargar · Ctrl+F foco · ↑/↓ mover · Enter abrir · e paneles"
	if m.isASCII() {
		help = "l cargar - Ctrl+F foco - up/down - Enter abrir - e paneles"
	}
	help = m.truncate(help, inner)
	focusMark := ""
	if m.workbenchFilesFocus {
		focusMark = "  ◀ foco"
		if m.isASCII() {
			focusMark = "  [FOCO]"
		}
	}
	count := len(m.browserList)
	lines := []string{
		titleStyle.Render("ARCHIVOS") + mutedStyle.Render(fmt.Sprintf(" · %d", count)) + focusMark,
		mutedStyle.Render(help),
	}
	if m.workbench != nil {
		m.workbench.FileHits = nil
	}
	limit := rows - 2
	if len(m.browserList) == 0 {
		lines = append(lines, mutedStyle.Render("Pulsa l para cargar archivos"))
	} else {
		start := min(m.browserOffset, max(0, len(m.browserList)-1))
		if m.browserIdx >= 0 && (m.browserIdx < start || m.browserIdx >= start+limit) {
			start = min(m.browserIdx, max(0, len(m.browserList)-limit))
		}
		end := min(len(m.browserList), start+limit)
		for i := start; i < end; i++ {
			entry := m.browserList[i]
			marker := "  "
			if i == m.browserIdx {
				marker = "› "
				if m.isASCII() {
					marker = "> "
				}
			}
			name := entry.name
			if entry.up {
				name = ".."
			}
			row := marker + m.browserIconFor(entry) + " " + m.truncate(name, max(4, inner-5))
			if i == m.browserIdx && m.workbenchFilesFocus {
				row = selectedStyle.Render(row)
			} else if i == m.browserIdx {
				row = infoStyle.Render(row)
			}
			lines = append(lines, row)
			if m.workbench != nil {
				m.workbench.FileHits = append(m.workbench.FileHits, workbenchFileHit{
					Index: i, X0: m.workbench.Files.X + 2, X1: m.workbench.Files.X + max(2, width-3), Y: m.workbench.Files.Y + len(lines),
				})
			}
		}
		if len(m.browserList) > end {
			lines = append(lines, mutedStyle.Render(fmt.Sprintf("… %d más", len(m.browserList)-end)))
		}
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	if len(lines) > rows {
		lines = lines[:rows]
	}
	return m.panelStyle(m.workbenchFilesFocus).Width(width).Render(strings.Join(lines, "\n"))
}

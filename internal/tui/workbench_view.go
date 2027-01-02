package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/remote"
)

// modularWorkbenchLayout is the common frame plan for the optional wide
// player/controller/files arrangement. Panel rendering and child hit geometry
// use these same cell rectangles; the plan owns no playback or session state.
type modularWorkbenchLayout struct {
	Player    workbenchRect
	Remote    workbenchRect
	Files     workbenchRect
	Apps      workbenchRect
	FileHits  []workbenchFileHit
	AppHits   []workbenchAppHit
	Active    bool
	TerminalW int
	TerminalH int
	TopY      int
	TailH     int
}

type workbenchFileHit struct {
	Index     int
	X0, X1, Y int
}

type workbenchAppHit struct {
	Index          int
	AppID          string
	X0, X1, Y0, Y1 int
}

type workbenchRect struct {
	X, Y, W, H int
}

type workbenchColumns struct {
	PlayerX, PlayerW int
	RemoteX, RemoteW int
}

func workbenchLowerPlan(playerX, playerW int, panels config.WorkbenchPanels) (files, apps workbenchRect) {
	if panels.AppsSide == "hidden" {
		if !panels.HideFiles {
			files = workbenchRect{X: playerX, W: playerW}
		}
		return files, apps
	}
	appsW := min(playerW, panels.AppsWidth+6)
	filesW := max(0, playerW-appsW-1)
	if panels.HideFiles || filesW < 25 {
		return workbenchRect{}, workbenchRect{X: playerX, W: playerW}
	}
	if panels.AppsSide == "left" {
		apps = workbenchRect{X: playerX, W: appsW}
		files = workbenchRect{X: playerX + appsW + 1, W: filesW}
	} else {
		files = workbenchRect{X: playerX, W: filesW}
		apps = workbenchRect{X: playerX + filesW + 1, W: appsW}
	}
	return files, apps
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
	return m.currentWorkbenchLayout() == "modular" && modularWorkbenchEligible(m.width, m.height, m.cfgAppearance.WorkbenchPanels)
}

func modularWorkbenchEligible(width, height int, panels config.WorkbenchPanels) bool {
	if width < 100 || height < 30 {
		return false
	}
	panels = config.NormalizeWorkbenchPanels(panels)
	playerW := workbenchColumnPlan(width, panels).PlayerW
	if playerW < 40 {
		return false
	}
	return panels.AppsSide == "hidden" || panels.HideFiles || playerW >= panels.AppsWidth+6+25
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

func (m *Model) workbenchAppsVisible() bool {
	if !m.modularWorkbenchEnabled() || m.workbench == nil || !m.workbench.Active || m.workbench.Apps.W <= 0 || m.workbench.Apps.H < 4 {
		return false
	}
	return m.workbench.Apps.Y+m.workbench.Apps.H <= m.height
}

func (m *Model) workbenchRemoteVisible() bool {
	if !m.modularWorkbenchEnabled() {
		return m.showRemoteInline
	}
	return m.workbench != nil && m.workbench.Active && m.workbench.Remote.W > 0 && m.workbench.Remote.H > 0
}

func (m *Model) workbenchAppsTargetCurrent() bool {
	return m.remoteAppLoaded && m.remoteAppTargetEndpoint != "" && m.remoteAppDeviceID != "" &&
		m.remoteAppDeviceID == m.remoteDeviceID && m.remoteAppProtocol == m.remoteProvider() &&
		m.remoteAppTargetEndpoint == m.remoteAppEndpoint()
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

func (m *Model) workbenchEditorPreviewAvailable(p config.WorkbenchPanels) bool {
	return modularWorkbenchEligible(m.width, m.height, p) && m.workbench != nil && m.workbench.Active &&
		m.workbench.TerminalW == m.width && m.workbench.TerminalH == m.height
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
		fmt.Sprintf("Apps: %s · ancho %d", map[string]string{"hidden": "oculto", "left": "izquierda", "right": "derecha"}[p.AppsSide], p.AppsWidth),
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
	previewLabel := "VISTA PREVIA · esquema modular"
	if !modularWorkbenchEligible(m.width, m.height, p) {
		previewLabel = "VISTA ACTUAL · modo clásico; modular al ampliar"
	} else if !m.workbenchEditorPreviewAvailable(p) {
		previewLabel = "VISTA PREVIA NO DISPONIBLE · abre el layout a 100×30 o más"
	}
	lines = append(lines, "", previewLabel)
	lines = append(lines, preview...)
	lines = append(lines, "")
	if m.isASCII() {
		lines = append(lines, "Arriba/abajo foco · izquierda/derecha ajustar · Enter alternar")
		if m.workbenchEditorPreviewAvailable(p) {
			lines = append(lines, "Arrastra [M] mover · [W] ancho · [R] alto · [F] archivos · [A] Apps")
		}
		lines = append(lines, "Apps: Enter ubica · Ctrl+←/→ ancho · a cargar lista")
		lines = append(lines, "[r] Restablecer · [c] Guardar · [Esc] Cancelar")
	} else {
		lines = append(lines, "↑/↓ mover foco · ←/→ ajustar · Enter alternar")
		if m.workbenchEditorPreviewAvailable(p) {
			lines = append(lines, "Arrastra [M] mover · [W] ancho · [R] alto · [F] archivos · [A] Apps")
		}
		lines = append(lines, "Apps: Enter ubica · Ctrl+←/→ ancho · a cargar lista")
		lines = append(lines, "[r] Restablecer · [c] Guardar · [Esc] Cancelar")
	}
	if !modularWorkbenchEligible(m.width, m.height, p) {
		lines = append(lines, "Se activa al usar un terminal de 100×30 o mayor.")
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
	h := min(22, max(5, (m.height-12)/2))
	if !m.workbenchEditorPreviewAvailable(p) {
		return m.workbenchFallbackPreview(w, h, p)
	}
	actual := workbenchColumnPlan(max(1, m.width), p)
	scale := func(v int) int { return v * w / max(1, m.width) }
	scaleY := func(v int) int {
		if v <= 0 {
			return 0
		}
		return max(1, (v*h+max(1, m.height)-1)/max(1, m.height))
	}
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
	playerH := scaleY(m.workbench.Player.H)
	if playerH < 3 {
		playerH = min(h, 3)
	}
	remoteH := 0
	if !p.HideRemote {
		remoteH = min(h, scaleY(m.remoteBodyHeightFor(p)+2))
	}
	lowerActualH := m.workbenchLowerHeight(m.workbench.Player.H, m.workbench.TopY, m.workbench.TailH, p)
	lowerH := min(max(0, h-playerH), scaleY(lowerActualH))
	filesH := lowerH
	if p.HideFiles {
		filesH = 0
	}
	if p.HideRemote {
		box(0, 0, w, playerH, "REPRODUCTOR", "")
	} else {
		resizeX := columns.PlayerX + columns.PlayerW - len("[W]")
		if p.RemoteSide == "left" {
			resizeX = columns.RemoteX + columns.RemoteW - len("[W]")
		}
		box(columns.PlayerX, 0, columns.PlayerW, playerH, "REPRODUCTOR", "")
		box(columns.RemoteX, 0, columns.RemoteW, remoteH, "MANDO", "")
		put(columns.RemoteX+1, 0, "[M]")
		// [W] sits on the actual shared edge; the arrow direction follows the
		// controller's side so increasing its width moves this edge outward.
		put(resizeX, 0, "[W]")
		if remoteH >= 3 {
			put(columns.RemoteX+columns.RemoteW-len("[R]"), remoteH-1, "[R]")
		}
	}
	filesRect, appsRect := workbenchLowerPlan(columns.PlayerX, columns.PlayerW, p)
	if filesRect.W > 0 && filesH >= 3 && playerH < h {
		box(filesRect.X, playerH, filesRect.W, filesH, "ARCHIVOS", "")
		put(filesRect.X+filesRect.W-len("[F]"), playerH+filesH-1, "[F]")
	}
	if appsRect.W > 0 && lowerH >= 3 && playerH < h {
		box(appsRect.X, playerH, appsRect.W, lowerH, "APPS", "")
		put(appsRect.X+appsRect.W-len("[A]"), playerH+lowerH-1, "[A]")
	}
	rows := make([]string, 0, h+1)
	for _, row := range canvas {
		rows = append(rows, strings.TrimRight(string(row), " "))
	}
	rows = append(rows, "Esquema proporcional · altura según contenido y espacio disponible")
	return rows
}

func (m *Model) workbenchFallbackPreview(w, h int, p config.WorkbenchPanels) []string {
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
	box := func(x, y, bw, bh int, label string) {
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
	}
	playerH := max(3, h*2/3)
	if m.layoutMode() == "wide" {
		playerW := max(1, w*3/5-2)
		box(0, 0, playerW, h, "REPRODUCTOR")
		box(playerW+1, 0, w-playerW-1, h, "DISPOSITIVOS")
	} else {
		box(0, 0, w, playerH, "REPRODUCTOR")
		if h-playerH >= 3 && m.layoutMode() == "stacked" {
			box(0, playerH, w, h-playerH, "DISPOSITIVOS")
		}
	}
	rows := make([]string, 0, h)
	for _, row := range canvas {
		rows = append(rows, strings.TrimRight(string(row), " "))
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
		m.layoutEditSelected = (m.layoutEditSelected + 6) % 7
		return m, nil
	}
	if key == "down" || key == "tab" {
		m.layoutEditSelected = (m.layoutEditSelected + 1) % 7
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
	p := config.NormalizeWorkbenchPanels(m.layoutEditDraft)
	if m.layoutEditSelected == 6 && (key == "ctrl+left" || key == "ctrl+right") {
		if key == "ctrl+left" {
			p.AppsWidth -= 2
		} else {
			p.AppsWidth += 2
		}
		m.layoutEditDraft = config.NormalizeWorkbenchPanels(p)
		m.layoutEditErr = ""
		return m, nil
	}
	if delta == 0 {
		return m, nil
	}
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
	case 6:
		if key == "enter" || key == "space" {
			switch p.AppsSide {
			case "hidden":
				p.AppsSide = "right"
			case "right":
				p.AppsSide = "left"
			default:
				p.AppsSide = "hidden"
			}
		} else if key == "left" || key == "h" {
			p.AppsSide = "left"
		} else if key == "right" || key == "l" {
			p.AppsSide = "right"
		}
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
		if !drag.Moved && drag.Selected >= 7 {
			switch drag.Selected {
			case 7:
				m.layoutEditDraft = config.DefaultWorkbenchPanels()
				m.layoutEditErr = ""
			case 8:
				return m.confirmWorkbenchLayout()
			case 9:
				m.layoutEditOpen = false
				m.layoutEditErr = ""
			}
		}
		if !drag.Moved && (drag.Selected == 4 || drag.Selected == 5 || drag.Selected == 6) {
			p := config.NormalizeWorkbenchPanels(m.layoutEditDraft)
			switch drag.Selected {
			case 4:
				p.HideFiles = !p.HideFiles
			case 5:
				p.HideRemote = !p.HideRemote
			case 6:
				switch p.AppsSide {
				case "hidden":
					p.AppsSide = "right"
				case "right":
					p.AppsSide = "left"
				default:
					p.AppsSide = "hidden"
				}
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
	labels := []string{moveLabel, "Ancho del mando:", "Alto del mando:", "Alto de archivos:", "Panel de archivos:", "[ ] Mando:", "Apps:", "[r] Restablecer", "[c] Guardar", "[Esc] Cancelar"}
	for i, label := range labels {
		for row, line := range frame {
			if !strings.Contains(line, label) {
				continue
			}
			trimmed := strings.TrimRight(line, " ")
			x0 := lipgloss.Width(line[:strings.Index(line, label)])
			x1 := lipgloss.Width(trimmed) - 1
			if i >= 7 {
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
		}{{"[M]", 0}, {"[W]", 1}, {"[R]", 2}, {"[F]", 3}, {"[A]", 6}} {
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

func (m *Model) workbenchTailHeight(tb *tab) int {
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
	return tailH
}

func (m *Model) workbenchFilesHeight(playerH, topY, tailH int, panels config.WorkbenchPanels) int {
	if panels.HideFiles {
		return 0
	}
	return m.workbenchLowerHeight(playerH, topY, tailH, panels)
}

func (m *Model) workbenchLowerHeight(playerH, topY, tailH int, panels config.WorkbenchPanels) int {
	available := m.height - (topY + playerH) - tailH - 1
	return min(panels.FilesHeight, max(0, available))
}

func scaleWorkbenchDragDelta(delta, terminalSize, previewSize int) int {
	numerator := delta * max(1, terminalSize)
	denominator := max(1, previewSize)
	actual := numerator / denominator
	if remainder := numerator % denominator; remainder*2 >= denominator || remainder*2 <= -denominator {
		if numerator < 0 {
			actual--
		} else if numerator > 0 {
			actual++
		}
	}
	return actual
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
		// The preview is scaled to a fraction of the terminal. Convert pointer
		// motion back to terminal cells, then reverse it for a right-side remote:
		// its shared left edge moves left as the remote grows.
		previewW := max(1, min(132, max(34, m.width-12)))
		actualDX := scaleWorkbenchDragDelta(dx, m.width, previewW)
		if p.RemoteSide == "right" {
			actualDX = -actualDX
		}
		p.RemoteWidth += actualDX
	case 2, 3:
		previewH := min(22, max(5, (m.height-12)/2))
		actualDY := scaleWorkbenchDragDelta(dy, m.height, previewH)
		if drag.Selected == 2 {
			p.RemoteHeight += actualDY
		} else {
			p.FilesHeight += actualDY
		}
	case 6:
		previewW := max(1, min(132, max(34, m.width-12)))
		p.AppsWidth += scaleWorkbenchDragDelta(dx, m.width, previewW)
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
	if !modularWorkbenchEligible(w, m.height, panels) {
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
	tailH := m.workbenchTailHeight(tb)
	lowerH := m.workbenchLowerHeight(playerH, topY, tailH, panels)
	filesH := m.workbenchFilesHeight(playerH, topY, tailH, panels)
	files, apps := workbenchLowerPlan(playerX, playerW, panels)
	files.Y, files.H = filesY, filesH
	apps.Y, apps.H = filesY, filesH
	m.workbench = &modularWorkbenchLayout{
		Player:    workbenchRect{X: playerX, Y: topY, W: playerW, H: playerH},
		Remote:    workbenchRect{X: remoteX, Y: topY, W: 0, H: 0},
		Files:     files,
		Apps:      apps,
		Active:    true,
		TerminalW: w,
		TerminalH: m.height,
		TopY:      topY,
		TailH:     tailH,
	}
	filesPanel, appsPanel := "", ""
	if files.W > 0 && filesH >= 4 {
		filesPanel = m.modularFilesPanel(files.W, filesH)
		files.H = lipgloss.Height(filesPanel)
		m.workbench.Files = files
	} else {
		m.workbench.Files = workbenchRect{}
		m.workbench.FileHits = nil
		if m.workbenchFilesFocus {
			m.setWorkbenchPanelFocus(workbenchFocusNone)
		}
	}
	if apps.W > 0 && lowerH >= 4 {
		appsPanel = m.modularAppsPanel(apps.W, lowerH)
		apps.H = lipgloss.Height(appsPanel)
		m.workbench.Apps = apps
	} else {
		m.workbench.Apps = workbenchRect{}
		m.workbench.AppHits = nil
		if m.workbenchAppsFocus {
			m.setWorkbenchPanelFocus(workbenchFocusNone)
		}
	}
	left := player
	if filesPanel != "" || appsPanel != "" {
		lower := filesPanel
		if appsPanel != "" {
			if panels.AppsSide == "left" || filesPanel == "" {
				lower = appsPanel
				if filesPanel != "" {
					lower = lipgloss.JoinHorizontal(lipgloss.Top, appsPanel, " ", filesPanel)
				}
			} else {
				lower = lipgloss.JoinHorizontal(lipgloss.Top, filesPanel, " ", appsPanel)
			}
		}
		left = lipgloss.JoinVertical(lipgloss.Left, player, lower)
	}

	var remotePanel string
	var remoteLayout *remoteLayout
	if !panels.HideRemote && m.showRemoteInline {
		remoteLayout = m.beginRemoteLayoutForSize(tb, remoteBodyW, m.remoteBodyHeightFor(panels), false)
		remotePanel = m.shellForModeWidth(remoteBodyW).Render(m.remoteBodyWith(remoteLayout, tb))
	} else if !panels.HideRemote {
		m.remoteLayout.Store(nil)
		placeholder := []string{"MANDO", "", "Pulsa g para activar", "los controles remotos.", "", "La vista no abre", "ni controla sesiones."}
		for len(placeholder) < m.remoteBodyHeightFor(panels) {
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

func (m *Model) workbenchAppsGrid(width, height int) bool {
	if width < 36 || height < 14 {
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

// workbenchAppsRange is shared by the Apps renderer and icon scheduler so
// only cards visible in the current lower-panel dimensions are loaded/rendered.
func (m *Model) workbenchAppsRange(width, height, total, selected, offset int) (start, end int) {
	rows := max(0, height-2)
	grid := m.workbenchAppsGrid(width, height)
	cardHeight, columns := 1, 1
	if grid {
		cardHeight = 3
		columns = min(3, max(1, max(1, width-4)/20))
	}
	capacity := max(0, (rows-3)/cardHeight) * columns // title, destination and footer
	if total <= 0 || capacity == 0 {
		return 0, 0
	}
	start = max(0, min(offset, max(0, total-capacity)))
	if selected >= 0 && selected < total {
		if selected < start {
			start = selected
		} else if selected >= start+capacity {
			start = selected - capacity + 1
		}
	}
	if grid {
		start = (start / columns) * columns
	}
	return start, min(total, start+capacity)
}

func (m *Model) workbenchAppsDestinationName() string {
	if m.devicesSvc != nil && m.remoteDeviceID != "" {
		if d, ok := m.devicesSvc.Device(m.remoteDeviceID); ok {
			name := strings.TrimSpace(d.DisplayName)
			if name != "" {
				return name
			}
		}
	}
	return "TV remoto"
}

// modularAppsPanel reuses the existing device/app/endpoint-scoped F2 icon
// cache. It never performs I/O while rendering; absent/expired icons use the
// same bounded initial tile. Each card hit covers exactly its visible rows.
func (m *Model) modularAppsPanel(width, height int) string {
	inner, rows := max(1, width-4), max(1, height-2)
	label := "APPS"
	if m.workbenchAppsFocus {
		label += " · foco"
	}
	lines := []string{titleStyle.Render(label)}
	if !m.workbenchAppsTargetCurrent() {
		lines = append(lines, mutedStyle.Render("a cargar lista"))
	} else if m.remoteAppErr != "" {
		lines = append(lines, mutedStyle.Render("Lista no disponible"))
	} else if len(m.remoteAppList) == 0 {
		lines = append(lines, mutedStyle.Render("Sin apps"))
	} else {
		lines = append(lines, mutedStyle.Render("TV: "+m.truncate(m.workbenchAppsDestinationName(), max(4, inner-4))))
		idx := remoteAppIndexByID(m.remoteAppList, m.workbenchAppsID)
		start, end := m.workbenchAppsRange(width, height, len(m.remoteAppList), idx, m.workbenchAppsOffset)
		if m.workbenchAppsGrid(width, height) {
			columns := min(3, max(1, inner/20))
			cellWidth := max(1, (inner-columns+1)/columns)
			iconWidth := min(8, max(5, cellWidth-12))
			labelWidth := max(1, cellWidth-iconWidth-3)
			for rowStart := start; rowStart < end; rowStart += columns {
				cardY := len(lines)
				var hits []workbenchAppHit
				for line := 0; line < 3; line++ {
					cells := make([]string, 0, columns)
					for col := 0; col < columns; col++ {
						i := rowStart + col
						if i >= end {
							cells = append(cells, strings.Repeat(" ", cellWidth))
							continue
						}
						app := m.remoteAppList[i]
						selected := app.ID == m.workbenchAppsID
						icon := strings.Split(m.remoteAppGridIconCellSize(app.ID, iconWidth, 3), "\n")
						art := ""
						if line < len(icon) {
							art = icon[line]
						}
						left, right := " ", " "
						if selected {
							left, right = "[", "]"
						}
						label := strings.Repeat(" ", labelWidth)
						if line == 1 {
							name := truncateWidthMode(safeWorkbenchAppName(app.Name), labelWidth, !m.isASCII())
							if selected && m.workbenchAppsFocus {
								name = btnFocus.Render(name)
							} else if selected {
								name = selectedStyle.Render(name)
							}
							label = padTo(name, labelWidth)
						}
						cells = append(cells, left+padTo(art, iconWidth)+" "+label+right)
						if line == 0 && m.workbench != nil {
							x0 := m.workbench.Apps.X + 2 + col*(cellWidth+1)
							hits = append(hits, workbenchAppHit{Index: i, AppID: app.ID, X0: x0, X1: min(m.workbench.Apps.X+width-3, x0+cellWidth-1), Y0: m.workbench.Apps.Y + 1 + cardY, Y1: m.workbench.Apps.Y + 4 + cardY})
						}
					}
					lines = append(lines, strings.Join(cells, " "))
				}
				if m.workbench != nil {
					m.workbench.AppHits = append(m.workbench.AppHits, hits...)
				}
			}
		} else {
			iconWidth := min(5, max(3, inner-8))
			labelWidth := max(1, inner-iconWidth-4)
			for i := start; i < end; i++ {
				app := m.remoteAppList[i]
				selected := app.ID == m.workbenchAppsID
				mark := "  "
				if selected {
					mark = "› "
					if m.isASCII() {
						mark = "> "
					}
				}
				name := truncateWidthMode(safeWorkbenchAppName(app.Name), labelWidth, !m.isASCII())
				if selected && m.workbenchAppsFocus {
					name = btnFocus.Render(name)
				} else if selected {
					name = selectedStyle.Render(name)
				}
				line := len(lines)
				icon := padTo(m.remoteAppIconCellSize(app.ID, iconWidth, 1), iconWidth)
				lines = append(lines, mark+icon+" "+name)
				if m.workbench != nil {
					m.workbench.AppHits = append(m.workbench.AppHits, workbenchAppHit{Index: i, AppID: app.ID, X0: m.workbench.Apps.X + 2, X1: m.workbench.Apps.X + width - 3, Y0: m.workbench.Apps.Y + 1 + line, Y1: m.workbench.Apps.Y + 2 + line})
				}
			}
		}
		if len(lines) < rows {
			lines = append(lines, mutedStyle.Render("↑/↓ mover · Enter abrir"))
		}
	}
	for i := range lines {
		lines[i] = m.truncate(lines[i], inner)
	}
	if len(lines) > rows {
		lines = lines[:rows]
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	return m.panelStyle(false).Width(width).Render(strings.Join(lines, "\n"))
}

func safeWorkbenchAppName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 0x20 && r != 0x7f {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func remoteAppIndexByID(apps []remote.App, id string) int {
	for i := range apps {
		if apps[i].ID == id {
			return i
		}
	}
	return -1
}

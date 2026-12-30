package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Redesigned media browser.
//
// Layout (wide, detail pane):
//
//	┌ Files / Library ────────────────────────────────────┐
//	│ 🔍 peli  [todo|video|audio|imagen]  orden:nombre    │  <- live search
//	├──────────────────────────────┬──────────────────────┤
//	│ ▸ ⤒ ..                       │  DETALLE             │
//	│ ▸ Series/                    │  movie.mp4           │
//	│ ▶ movie.mp4    2.0 KB · MP4  │  video · 2.0 KB      │
//	│ ♪ song.flac    8.1 MB · FLAC │ /media/videos/movie.mp4 │
//	│   14 de 32                   │  modificado 2024-…   │
//	└──────────────────────────────┴──────────────────────┘
//
// The search field is always on screen and filters as you type from the
// cached listing. Narrow terminals drop the detail pane; very narrow
// shows one column. Every row carries an icon (dir/video/audio/image/
// playlist/unsupported), name, and right-aligned size·format metadata;
// directories are visually distinct and the detail pane shows count.
func (m *Model) browserViewNew() string {
	w := m.width
	if w <= 0 {
		w = 80
	}
	contentW := w - 2
	if contentW < 24 {
		contentW = 24
	}
	// Reserve: workspace chrome, title, breadcrumb, search, filter, status,
	// hint and panel borders. Height-aware padding below caps the list.
	var b strings.Builder
	header := titleStyle.Render("castui")
	if tb := m.tab(); tb != nil && tb.mediaTitle != "" && isActiveState(tb.state.PlayerState) {
		header += mutedStyle.Render(" · ▶ " + tb.mediaTitle)
	}
	b.WriteString(m.truncate(header, contentW) + "\n")

	// Breadcrumb: every segment clickable in spirit (keyboard: <- up, ~ home)
	b.WriteString(labelStyle.Render("ruta ") + m.mutedTrunc(m.browserBreadcrumb(), contentW-5) + "\n")

	// Live search field
	if m.libraryRename {
		b.WriteString(labelStyle.Render("nombre de carpeta: ") + m.truncate(m.libraryRenameInput, contentW-22) + "█\n")
	} else {
		b.WriteString(m.browserSearchLine(contentW) + "\n")
	}

	// Filter chips + sort + counts
	if m.browserMode == browseLibrary && m.browserDir == "" {
		b.WriteString(mutedStyle.Render(fmt.Sprintf("%d carpetas registradas", len(m.browserList))) + "\n")
	} else {
		b.WriteString(m.browserFilterLine(contentW) + "\n")
	}

	// List (+ detail pane on wide)
	win := m.browserListWindow()
	list := m.browserListLines(contentW)
	if w >= 100 && m.height >= 20 {
		detailW := 34
		listW := contentW - detailW - 3
		if listW < 30 {
			listW = 30
		}
		left := strings.Join(list, "\n")
		// panelStyle adds a 1-cell border and 1-cell padding per side, so
		// the usable text width inside a Width(w) panel is w-4.
		right := m.browserDetail(m.browserSelectedOrZero(), detailW-4)
		// Pad the detail to the list height ourselves: lipgloss Height()
		// truncates overflowing content instead of growing the panel.
		if rl := strings.Split(right, "\n"); len(rl) < len(list) {
			rl = append(rl, make([]string, len(list)-len(rl))...)
			right = strings.Join(rl, "\n")
		}
		b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top,
			m.panelStyle(false).Width(listW).Render(left), " ",
			m.panelStyle(false).Width(detailW).Render(right)) + "\n")
	} else {
		b.WriteString(m.panelStyle(false).Width(contentW).Render(strings.Join(list, "\n")) + "\n")
		_ = win
	}

	if m.browserErr != "" {
		b.WriteString(errorStyle.Render("! "+m.browserErr) + "\n")
	}
	if n := m.noticeView(); n != "" {
		b.WriteString(n)
	}
	b.WriteString(footerStyle.Render(m.truncate(m.browserHint(), contentW)))
	return b.String()
}

func (m *Model) browserSelectedOrZero() browserEntry {
	if e, ok := m.browserSelected(); ok {
		return e
	}
	return browserEntry{}
}

// browserBreadcrumb renders the path as segments: / home user Vídeos
func (m *Model) browserBreadcrumb() string {
	dir := m.browserDir
	if m.browserMode == browseLibrary {
		if dir == "" {
			return "Library folders"
		}
		if m.libraryRootPath != "" {
			if rel, err := filepath.Rel(m.libraryRootPath, dir); err == nil {
				name := filepath.Base(m.libraryRootPath)
				if name == "." || name == string(filepath.Separator) {
					name = m.libraryRootPath
				}
				if rel == "." {
					return "Library / " + name
				}
				return "Library / " + name + " / " + filepath.ToSlash(rel)
			}
		}
	}
	if dir == "" {
		return "Files /"
	}
	parts := strings.Split(filepath.Clean(dir), string(filepath.Separator))
	var segs []string
	for _, p := range parts {
		if p == "" {
			continue
		}
		segs = append(segs, p)
	}
	if len(segs) == 0 {
		return "/"
	}
	return "Files / " + strings.Join(segs, " / ")
}

func (m *Model) mutedTrunc(s string, w int) string {
	if w <= 0 {
		return s
	}
	return mutedStyle.Render(m.truncate(s, w))
}

func (m *Model) t(esOrAscii, en string) string {
	// Spanish UI text is the product language; ASCII mode just avoids the
	// accented glyphs in chrome strings that go through this helper.
	if m.isASCII() {
		switch esOrAscii {
		case "archivos":
			return "archivos"
		case "ruta ":
			return "ruta "
		}
	}
	return esOrAscii
}

// browserSearchLine: ">" field with cursor block. Always visible so users
// discover search immediately.
func (m *Model) browserSearchLine(w int) string {
	cursor := "█"
	if m.isASCII() {
		cursor = "|"
	}
	q := m.browserQuery
	left := " " + m.glyphs().angle + " "
	// Cap the typed query so a long paste/typing run cannot push the
	// search line past the terminal width; the count text is dropped
	// first, then the query itself is truncated (… marks the cut).
	right := ""
	if m.browserQuery != "" || m.browserFilter != filterAll {
		right = fmt.Sprintf("%d/%d", len(m.browserList), len(m.browserEntries))
	}
	fieldTxt := q
	if len([]rune(q)) == 0 {
		fieldTxt = m.t("buscar en esta carpeta…", "search this folder...")
	}
	avail := w - lipgloss.Width(left) - 1 - lipgloss.Width(right)
	if avail < 1 {
		right = ""
		avail = w - lipgloss.Width(left) - 1
	}
	if avail < 0 {
		avail = 0
	}
	field := ""
	if len([]rune(q)) == 0 {
		ph := fieldTxt
		if lipgloss.Width(ph)+1 > avail {
			ph = m.truncate(ph, max(0, avail-1))
		}
		field = mutedStyle.Render(ph) + cursor
	} else {
		s := q
		if lipgloss.Width(s)+1 > avail {
			s = m.truncate(s, max(0, avail-1))
		}
		field = inputStyle.Render(s) + cursor
	}
	line := left + field
	gap := w - lipgloss.Width(left) - lipgloss.Width(field) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
		right = ""
	}
	return line + strings.Repeat(" ", gap) + mutedStyle.Render(right)
}

func (m *Model) browserFilterLine(w int) string {
	filters := []mediaKindFilter{filterAll, filterVideo, filterAudio, filterImage}
	var parts []string
	for _, f := range filters {
		label := f.label(m.isASCII())
		if f == m.browserFilter {
			parts = append(parts, selectedStyle.Render("["+label+"]"))
		} else {
			parts = append(parts, mutedStyle.Render(label))
		}
	}
	unsup := "no soportados: no"
	if m.browserShowUnsup {
		unsup = "no soportados: sí"
	}
	right := fmt.Sprintf("orden: %s · ctrl+t · %s", m.browserSort.label(), unsup)
	line := strings.Join(parts, "  ")
	gap := w - lipgloss.Width(line) - lipgloss.Width(right)
	if gap < 2 {
		gap = 2
		right = ""
	}
	return line + strings.Repeat(" ", gap) + mutedStyle.Render(right)
}

// browserListWindow caps rows so the whole screen fits the terminal height.
func (m *Model) browserListWindow() int {
	h := m.height - 10
	if h < 5 {
		h = 5
	}
	if h > 22 {
		h = 22
	}
	return h
}

func (m *Model) browserListLines(contentW int) []string {
	// Inner width of the list panel.
	inner := contentW - 4
	if m.width >= 100 && m.height >= 20 {
		inner = contentW - 34 - 3 - 4
		if inner < 24 {
			inner = 24
		}
	}
	win := m.browserListWindow()
	end := m.browserOffset + win
	if end > len(m.browserList) {
		end = len(m.browserList)
	}
	if m.browserOffset > end {
		m.browserOffset = end
	}
	end2 := m.browserOffset + win
	if end2 > len(m.browserList) {
		end2 = len(m.browserList)
	}

	var lines []string
	for i := m.browserOffset; i < end2; i++ {
		e := m.browserList[i]
		icon := m.browserIconFor(e)
		name := e.name
		if e.up {
			name = ".."
		}
		meta := m.browserMeta(e)
		// name width available: inner - icon(2) - marker(2) - meta - gap
		nameW := inner - 2 - 2 - lipgloss.Width(meta) - 1
		if nameW < 6 {
			nameW = 6
			meta = ""
			nameW = inner - 2 - 2 - 1
		}
		name = m.truncate(name, nameW)
		// pad name to fill (name cells counted in runes for ASCII safety;
		// lipgloss.Width handles accents/CJK correctly)
		padN := nameW - lipgloss.Width(name)
		row := icon + " " + name + strings.Repeat(" ", max(0, padN))
		if meta != "" {
			row += " " + mutedStyle.Render(meta)
		}
		if i == m.browserIdx {
			// selection bar: fill the panel width with the selection style
			sel := "> " + row
			// selectedStyle over the whole line gives a clear focus state
			lines = append(lines, selectedStyle.Render(padTo(sel, inner)))
		} else {
			lines = append(lines, "  "+row)
		}
	}
	if len(m.browserList) == 1 && m.browserList[0].up && m.browserQuery == "" && m.browserErr == "" && len(m.browserEntries) <= 1 {
		lines = append(lines, mutedStyle.Render("(carpeta vacía)"))
	} else if len(m.browserList) == 0 || (len(m.browserList) == 1 && m.browserList[0].up) {
		if m.browserErr != "" {
			lines = append(lines, mutedStyle.Render("(sin acceso a esta carpeta)"))
		} else if m.browserMode == browseLibrary && m.browserDir == "" {
			lines = append(lines, mutedStyle.Render("(Library vacía: cambia a Files y añade una carpeta)"))
		} else if m.browserQuery != "" {
			lines = append(lines, mutedStyle.Render(m.t("sin resultados para «"+m.browserQuery+"» — esc para borrar", "no results — esc to clear")))
		} else if len(m.browserEntries) <= 1 {
			lines = append(lines, mutedStyle.Render("(carpeta vacía)"))
		} else {
			lines = append(lines, mutedStyle.Render("(sin elementos con este filtro)"))
		}
	}
	// scrollbar-ish position
	if len(m.browserList) > win {
		lines = append(lines, mutedStyle.Render(fmt.Sprintf("%d-%d de %d", m.browserOffset+1, end2, len(m.browserList))))
	}
	return lines
}

func padTo(s string, w int) string {
	d := w - lipgloss.Width(s)
	if d <= 0 {
		return truncateWidth(s, w)
	}
	return s + strings.Repeat(" ", d)
}

// browserDetail renders the selected-entry pane. w is the usable text
// width inside the panel (already minus border and padding).
func (m *Model) browserDetail(e browserEntry, w int) string {
	if w < 10 {
		w = 10
	}
	var lines []string
	lines = append(lines, labelStyle.Render("DETALLE"), "")
	if e.path == "" {
		lines = append(lines, mutedStyle.Render("(nada seleccionado)"))
		return m.browserPreviewDisplay.Hide() + strings.Join(lines, "\n")
	}
	name := e.name
	if e.up {
		name = ".."
	}
	lines = append(lines, titleStyle.Render(m.truncate(name, w-2)))
	kindLabel := e.kind.String()
	switch {
	case e.up:
		kindLabel = "subir"
	case e.dir:
		kindLabel = "carpeta"
	case e.kind == kindVideo:
		kindLabel = "vídeo"
	case e.kind == kindAudio:
		kindLabel = "audio"
	case e.kind == kindImage:
		kindLabel = "imagen"
	case e.kind == kindPlaylist:
		kindLabel = "playlist HLS"
	case e.kind == kindUnsupported:
		kindLabel = "no soportado"
	}
	lines = append(lines, mutedStyle.Render(kindLabel+" · "+extOf(name)))
	if e.libraryUnavailable {
		lines = append(lines, errorStyle.Render("carpeta no disponible"))
	}
	if e.dir && !e.up {
		if n := m.dirItemCountCached(e.path); n >= 0 {
			lines = append(lines, mutedStyle.Render(fmt.Sprintf("%d elementos", n)))
		}
	} else if !e.dir {
		lines = append(lines, mutedStyle.Render(humanBytes(e.size)))
		lines = append(lines, mutedStyle.Render("modificado "+formatModTime(e.mtime)))
	}
	if e.kind == kindImage || e.kind == kindVideo {
		previewHeight := 6
		if m.height > 0 && m.height < 24 {
			previewHeight = 3
		} else if m.height >= 32 {
			previewHeight = 8
		}
		preview, pending, unavailable := m.browserPreviewFrame(e, min(26, w), previewHeight)
		lines = append(lines, "", labelStyle.Render("VISTA PREVIA"))
		if preview != "" {
			lines = append(lines, preview)
		} else if pending {
			lines = append(lines, mutedStyle.Render("generando vista previa…"))
		} else if unavailable {
			lines = append(lines, mutedStyle.Render("vista previa no disponible"))
		} else {
			lines = append(lines, mutedStyle.Render("vista previa no disponible"))
		}
	}
	lines = append(lines, "")
	// Wrapped path (full, no fabrication): break at "/" so a long path
	// wraps on segment boundaries instead of mid-word.
	for _, seg := range wrapPath(e.path, w) {
		lines = append(lines, mutedStyle.Render(seg))
	}
	return strings.Join(lines, "\n")
}

// wrapPath breaks a filesystem path into lines of at most w cells,
// preferring "/" boundaries; a segment longer than w is hard-cut.
func wrapPath(p string, w int) []string {
	if w < 8 {
		w = 8
	}
	var lines []string
	cur := ""
	flush := func() {
		if cur != "" {
			lines = append(lines, cur)
			cur = ""
		}
	}
	for len(p) > 0 {
		if lipgloss.Width(p) <= w && cur == "" {
			lines = append(lines, p)
			break
		}
		seg := p
		rest := ""
		if i := strings.IndexByte(p, '/'); i >= 0 {
			seg, rest = p[:i+1], p[i+1:]
		}
		if lipgloss.Width(cur+seg) > w {
			flush()
			// Segment alone wider than the pane: hard-cut by cells.
			for lipgloss.Width(seg) > w {
				cut := seg[:w]
				lines = append(lines, cut)
				seg = seg[w:]
			}
			cur = seg
		} else {
			cur += seg
		}
		p = rest
	}
	flush()
	if len(lines) == 0 {
		return []string{p}
	}
	return lines
}

func (m *Model) browserHint() string {
	if m.width > 0 && m.width < 60 {
		if m.browserMode == browseLibrary {
			if m.browserDir == "" {
				return "Library: enter · ctrl+e rename · ctrl+x remove · [/] move · ctrl+b Files"
			}
			return "Library · enter · ctrl+b Files · esc"
		}
		return "Files · enter · ctrl+a Library · ctrl+b switch · esc"
	}
	if m.browserMode == browseLibrary && m.browserDir == "" {
		return "buscar · enter abrir · ctrl+e renombrar · ctrl+x quitar · [/] reordenar · ctrl+b Files · esc"
	}
	if m.browserMode == browseLibrary {
		return "buscar · enter abrir/reproducir · ← subir · ctrl+b Files · esc"
	}
	if m.width > 0 && m.width < 90 {
		return "buscar · enter reproducir ahora/abrir · ctrl+s añadir a cola · ctrl+a Library · ctrl+b modo · esc"
	}
	if m.width > 0 && m.width < 140 {
		return "buscar · enter reproducir ahora/abrir carpeta · ctrl+s añadir a cola · ctrl+a añadir carpeta a Library · ctrl+b modo · esc cerrar"
	}
	return "buscar · enter reproducir ahora/abrir carpeta · ctrl+s añadir a cola · ctrl+a añadir carpeta a Library · tab filtrar · ctrl+o ordenar · ← subir · ctrl+r recargar · ctrl+b modo · esc cerrar"
}

// --- mouse -----------------------------------------------------------------

// handleBrowserMouse: click a row to select, double-click (two presses on
// the same row) to open/play. The workspace chrome precedes the browser's
// title, breadcrumb, search and filter lines.
func (m *Model) handleBrowserMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	win := m.browserListWindow()
	// Frame lines: workspace chrome, title, breadcrumb, search, filter,
	// panel border, then the first list row.
	row := msg.Y - (5 + m.workspaceChromeLineCount(m.tab()))
	if row < 0 || row >= win {
		// clicks on search/filter line clear query? Keep simple: ignore.
		return m, nil
	}
	idx := m.browserOffset + row
	if idx < 0 || idx >= len(m.browserList) {
		return m, nil
	}
	if idx == m.browserIdx {
		// second click on the selected row: open/play
		e := m.browserList[idx]
		if e.dir {
			m.browserQuery = ""
			if m.browserMode == browseLibrary && m.browserDir == "" {
				m.libraryRootPath = e.path
				if e.libraryUnavailable {
					m.setNotice("carpeta no disponible: "+e.path, noticeWarn)
				}
			}
			m.loadDir(e.path)
			return m, m.requestBrowserPreview()
		}
		if e.kind == kindUnsupported {
			// Same explicit feedback as the keyboard path: never fail
			// silently on double-click.
			m.setNotice("formato no soportado: "+e.name, noticeWarn)
			return m, nil
		}
		tb := m.tab()
		if tb == nil {
			m.setNotice("sin pestaña activa: abre un dispositivo primero", noticeWarn)
			return m, nil
		}
		it := m.localItem(e.path)
		tb.q.Replace(it)
		m.browserOpen = false
		tb.advanceBlocked = false
		tb.advancing = true
		return m, m.playItemCmd(tb, it)
	}
	m.browserIdx = idx
	m.ensureBrowserVisible()
	return m, m.requestBrowserPreview()
}

func (m *Model) handleQueueMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	// queueView: workspace chrome, title, blank line, then queue rows.
	tb := m.tab()
	if tb == nil {
		return m, nil
	}
	row := msg.Y - (2 + m.workspaceChromeLineCount(tb))
	win := m.browserWindow()
	start := 0
	if m.queueIdx >= win {
		start = m.queueIdx - win + 1
	}
	idx := start + row
	if idx < 0 || idx >= tb.q.Len() {
		return m, nil
	}
	if idx == m.queueIdx {
		it, ok := tb.q.At(idx)
		if !ok {
			return m, nil
		}
		tb.q.SetIndex(idx)
		m.queueOpen = false
		tb.advanceBlocked = false
		tb.advancing = true
		return m, m.playItemCmd(tb, it)
	}
	m.queueIdx = idx
	return m, nil
}

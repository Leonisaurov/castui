package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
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

func (m *Model) modularWorkbenchEnabled() bool {
	return m.currentWorkbenchLayout() == "modular" && m.width >= 100 && m.height >= 30
}

func (m *Model) renderModularWorkbench(b *strings.Builder, tb *tab) {
	w := m.width
	if w <= 0 {
		w = 100
	}
	// Give the narrow controller just enough extra width to keep the D-pad,
	// labels and volume group legible beside the player.
	remoteBodyW := remoteCompactW + 8
	remoteW := remoteBodyW + 6 // shell border and padding
	gap := 1
	playerW := w - remoteW - gap
	if playerW < 40 || m.height < 30 {
		m.workbench = nil
		m.renderWidePanels(b, tb, w)
		return
	}
	topY := strings.Count(b.String(), "\n")
	playerInner := max(16, playerW-4)
	playerContent := m.nowPlayingNew(tb, playerInner)
	m.recordFrameSeek(b, tb, 0, true)
	player := m.panelStyle(false).Width(playerW).Render(playerContent)

	remoteLayout := m.beginRemoteLayoutForSize(tb, remoteBodyW, bodyYVolume+1, false)
	var remotePanel string
	if m.showRemoteInline {
		remotePanel = m.shellForModeWidth(remoteBodyW).Render(m.remoteBodyWith(remoteLayout, tb))
	} else {
		m.remoteLayout.Store(nil)
		placeholder := []string{"MANDO", "", "Pulsa g para activar", "los controles remotos.", "", "La vista no abre", "ni controla sesiones."}
		for len(placeholder) < bodyYVolume+1 {
			placeholder = append(placeholder, "")
		}
		remotePanel = m.shellForModeWidth(remoteBodyW).Render(strings.Join(placeholder, "\n"))
	}
	remoteH := lipgloss.Height(remotePanel)
	topH := max(lipgloss.Height(player), remoteH)
	joined := lipgloss.JoinHorizontal(lipgloss.Top, player, " ", remotePanel)
	b.WriteString(joined + "\n")
	if m.showRemoteInline {
		remoteLayout.placeAt(playerW+gap, topY, w, m.height)
		m.remoteLayout.Store(remoteLayout)
	}

	filesY := topY + topH + 1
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
	filesH := min(12, m.height-filesY-tailH-1)
	files := workbenchRect{X: 0, Y: filesY, W: playerW, H: filesH}
	m.workbench = &modularWorkbenchLayout{
		Player: workbenchRect{X: 0, Y: topY, W: playerW, H: lipgloss.Height(player)},
		Remote: workbenchRect{X: playerW + gap, Y: topY, W: remoteW, H: remoteH},
		Files:  files,
		Active: true,
	}
	if filesH >= 4 {
		panel := m.modularFilesPanel(playerW, filesH)
		files.H = lipgloss.Height(panel)
		m.workbench.Files = files
		b.WriteString(panel + "\n")
	} else {
		m.workbench.Files = workbenchRect{}
	}
}

// modularFilesPanel renders the existing browser cache and records row hit
// geometry from the exact lines that are visible. Filesystem reads only
// happen through the existing explicit browser-open/reload actions.
func (m *Model) modularFilesPanel(width, height int) string {
	inner := max(1, width-4)
	rows := max(1, height-2)
	help := "l cargar · Ctrl+F foco · ↑/↓ mover · Enter abrir"
	if m.isASCII() {
		help = "l cargar - Ctrl+F foco - up/down - Enter abrir"
	}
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
					Index: i, X0: 2, X1: max(2, width-3), Y: m.workbench.Files.Y + len(lines) - 1,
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

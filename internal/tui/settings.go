package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/leonisauro/castui/internal/config"
)

// Settings overlay: choose how every screen's content block is aligned in
// the terminal. The first row sets the global alignment; the rows below
// override it per screen. Changes apply immediately and persist to
// state.json (config.State.Alignment / PerScreenAlignment).
//
// Keys: ↑/↓ mover · ←/→ cambiar · enter/tab ciclar · ⌫ quitar override
// (o restablecer a arriba-izquierda en la fila global) · esc/o cerrar · q salir

func (m *Model) alignLabel(a config.Alignment) string {
	switch config.NormalizeAlignment(a) {
	case config.AlignTopLeft:
		if m.isASCII() {
			return "arriba izquierda"
		}
		return "arriba izquierda"
	case config.AlignTopCenter:
		return "arriba centro"
	case config.AlignTopRight:
		return "arriba derecha"
	case config.AlignMiddleLeft:
		return "centro izquierda"
	case config.AlignMiddleCenter:
		return "centro"
	case config.AlignMiddleRight:
		return "centro derecha"
	case config.AlignBottomLeft:
		return "abajo izquierda"
	case config.AlignBottomCenter:
		return "abajo centro"
	case config.AlignBottomRight:
		return "abajo derecha"
	}
	return "arriba izquierda"
}

// settingsRowCount is 1 global row + one row per screen.
func settingsRowCount() int { return 2 + len(alignmentScreens) }

// settingsRowScreen maps a row index to "" (global) or a screen id.
func settingsRowScreen(row int) string {
	if row <= 1 {
		return ""
	}
	if row-2 < len(alignmentScreens) {
		return alignmentScreens[row-2]
	}
	return ""
}

func (m *Model) settingsSetAutoAdvance(enabled bool) {
	old := m.autoAdvance
	m.autoAdvance = enabled
	if !m.saveConfig() {
		m.autoAdvance = old
	}
}

func (m *Model) openSettings() {
	m.settingsOpen = true
	m.settingsErr = ""
	if m.settingsIdx < 0 || m.settingsIdx >= settingsRowCount() {
		m.settingsIdx = 0
	}
}

// settingsCurrent returns the alignment value shown/edited on a row
// (per-screen rows show the override or, failing that, the global value).
func (m *Model) settingsCurrent(row int) config.Alignment {
	screen := settingsRowScreen(row)
	if screen == "" {
		return config.NormalizeAlignment(m.alignment)
	}
	if a, ok := m.perScreenAlign[screen]; ok {
		return config.NormalizeAlignment(a)
	}
	return config.NormalizeAlignment(m.alignment)
}

func (m *Model) settingsHasOverride(row int) bool {
	screen := settingsRowScreen(row)
	if screen == "" {
		return false
	}
	_, ok := m.perScreenAlign[screen]
	return ok
}

// cycleAlignment moves by delta (+1/-1) through the 9 positions.
func cycleAlignment(a config.Alignment, delta int) config.Alignment {
	all := config.AllAlignments()
	a = config.NormalizeAlignment(a)
	idx := 0
	for i, v := range all {
		if v == a {
			idx = i
			break
		}
	}
	idx = ((idx+delta)%len(all) + len(all)) % len(all)
	return all[idx]
}

// settingsSet applies a value to a row and persists it. saveConfig
// surfaces persistence failures (notice + settingsErr); never claim a
// save succeeded when it did not.
func (m *Model) settingsSet(row int, a config.Alignment) {
	screen := settingsRowScreen(row)
	if screen == "" {
		m.alignment = config.NormalizeAlignment(a)
	} else {
		if m.perScreenAlign == nil {
			m.perScreenAlign = map[string]config.Alignment{}
		}
		m.perScreenAlign[screen] = config.NormalizeAlignment(a)
	}
	m.saveConfig()
}

func (m *Model) settingsResetRow(row int) {
	screen := settingsRowScreen(row)
	if screen == "" {
		m.alignment = config.AlignTopLeft
	} else {
		delete(m.perScreenAlign, screen)
	}
	m.saveConfig()
}

func (m *Model) settingsKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc", "o", "?":
		m.settingsOpen = false
	case "q":
		return m.quit()
	case "up", "k":
		if m.settingsIdx > 0 {
			m.settingsIdx--
		}
	case "down", "j":
		if m.settingsIdx < settingsRowCount()-1 {
			m.settingsIdx++
		}
	case "left", "h":
		if m.settingsIdx == 0 {
			m.settingsSetAutoAdvance(false)
		} else {
			m.settingsSet(m.settingsIdx, cycleAlignment(m.settingsCurrent(m.settingsIdx), -1))
		}
	case "right", "l", "tab", " ", "enter":
		if m.settingsIdx == 0 {
			m.settingsSetAutoAdvance(!m.autoAdvance)
		} else {
			m.settingsSet(m.settingsIdx, cycleAlignment(m.settingsCurrent(m.settingsIdx), +1))
		}
	case "backspace", "delete":
		if m.settingsIdx == 0 {
			m.settingsSetAutoAdvance(true)
		} else {
			m.settingsResetRow(m.settingsIdx)
		}
	case "shift+tab":
		m.settingsSet(m.settingsIdx, cycleAlignment(m.settingsCurrent(m.settingsIdx), -1))
	}
	return m, nil
}

// alignDiagram renders a 3x3 mini terminal with ● at the alignment cell.
func (m *Model) alignDiagram(a config.Alignment) []string {
	a = config.NormalizeAlignment(a)
	row, col := 0, 0
	switch a {
	case config.AlignTopCenter:
		col = 1
	case config.AlignTopRight:
		col = 2
	case config.AlignMiddleLeft:
		row = 1
	case config.AlignMiddleCenter:
		row, col = 1, 1
	case config.AlignMiddleRight:
		row, col = 1, 2
	case config.AlignBottomLeft:
		row = 2
	case config.AlignBottomCenter:
		row, col = 2, 1
	case config.AlignBottomRight:
		row, col = 2, 2
	}
	var lines []string
	for r := 0; r < 3; r++ {
		var cells [3]string
		for c := 0; c < 3; c++ {
			if r == row && c == col {
				cells[c] = selectedStyle.Render("●")
			} else {
				cells[c] = mutedStyle.Render("·")
			}
		}
		lines = append(lines, strings.Join(cells[:], " "))
	}
	return lines
}

func (m *Model) settingsView() string {
	cardW := m.pickerCardWidth()
	if cardW < 52 && m.width >= 52 {
		cardW = 52
	}
	inner := cardW - 4

	var b strings.Builder
	b.WriteString(titleStyle.Render("castui") + mutedStyle.Render("  ajustes") + "\n")
	b.WriteString(mutedStyle.Render("alineación del contenido en la terminal") + "\n\n")

	dataW := inner
	diag := []string{}
	if m.width >= 60 {
		// diagram on the right of the rows on wide enough terminals
		d := m.alignDiagram(m.settingsCurrent(m.settingsIdx))
		diag = d
		dataW = inner - 8
		if dataW < 30 {
			dataW = 30
		}
	}

	var rows []string
	for row := 0; row < settingsRowCount(); row++ {
		if row == 0 {
			val := "no"
			if m.autoAdvance {
				val = "sí"
			}
			line := "avance automático de cola" + strings.Repeat(" ", max(1, dataW-lipgloss.Width("avance automático de cola")-lipgloss.Width(val)-4)) + val
			if row == m.settingsIdx {
				rows = append(rows, selectedStyle.Render(padTo("> "+line, dataW)))
			} else {
				rows = append(rows, "  "+line)
			}
			continue
		}
		screen := settingsRowScreen(row)
		label := "todas las pantallas"
		if screen != "" {
			label = screenLabel(screen)
		}
		val := m.alignLabel(m.settingsCurrent(row))
		suffix := ""
		if screen != "" && !m.settingsHasOverride(row) {
			suffix = " (global)"
		}
		left := label
		right := val + suffix
		// "> " (selected) and "  " (unselected) markers take 2 cells.
		lineW := dataW - 2
		if lineW < 12 {
			lineW = 12
		}
		nameW := lineW - lipgloss.Width(right) - 2
		if nameW < 8 {
			nameW = 8
			right = m.truncate(right, max(8, lineW-nameW-2))
		}
		lbl := m.truncate(left, nameW)
		line := lbl + strings.Repeat(" ", max(0, nameW-lipgloss.Width(lbl))) + "  " + right
		if row == m.settingsIdx {
			rows = append(rows, selectedStyle.Render(padTo("> "+line, dataW)))
		} else {
			rows = append(rows, "  "+line)
		}
	}
	if m.settingsErr != "" {
		rows = append(rows, errorStyle.Render("! "+m.settingsErr))
	}

	left := strings.Join(rows, "\n")
	if len(diag) > 0 {
		// pad rows to diagram height then join side by side
		dlines := len(diag)
		if len(rows) < dlines {
			rows = append(rows, make([]string, dlines-len(rows))...)
			left = strings.Join(rows, "\n")
		}
		content := lipgloss.JoinHorizontal(lipgloss.Top, left, "  ", strings.Join(diag, "\n"))
		b.WriteString(m.panelStyle(false).Width(cardW).Render(content) + "\n")
	} else {
		b.WriteString(m.panelStyle(false).Width(cardW).Render(left) + "\n")
	}

	// file path hint (where the JSON lives)
	b.WriteString(mutedStyle.Render(fmt.Sprintf("%s · alignment · se guarda solo", config.Path())) + "\n")
	sep := " · "
	hint := "↑/↓ mover" + sep + "←/→/" + "enter cambiar" + sep + "⌫ global" + sep + "esc cerrar"
	if m.isASCII() {
		hint = "up/down mover - left/right/enter cambiar - backspace global - esc cerrar"
	}
	b.WriteString(footerStyle.Render(m.truncate(hint, cardW)))
	return b.String()
}

package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/leonisauro/castui/internal/config"
)

// Screen identifiers for per-screen alignment overrides (config keys and the
// settings menu). Keep in sync with config.State.PerScreenAlignment docs.
const (
	screenMain     = "main"
	screenPicker   = "picker"
	screenBrowser  = "browser"
	screenQueue    = "queue"
	screenDevice   = "device"
	screenURL      = "url"
	screenRemote   = "remote"
	screenHelp     = "help"
	screenSettings = "settings"
)

// alignmentScreens lists every screen in menu order.
var alignmentScreens = []string{
	screenMain, screenPicker, screenBrowser, screenQueue, screenDevice,
	screenURL, screenRemote, screenHelp, screenSettings,
}

// screenLabel is the Spanish menu label for a screen id.
func screenLabel(id string) string {
	switch id {
	case screenMain:
		return "principal"
	case screenPicker:
		return "elegir dispositivo"
	case screenBrowser:
		return "archivos"
	case screenQueue:
		return "cola"
	case screenDevice:
		return "añadir pestaña"
	case screenURL:
		return "URL"
	case screenRemote:
		return "mando"
	case screenHelp:
		return "ayuda"
	case screenSettings:
		return "ajustes"
	}
	return id
}

// alignOff returns the (dx, dy) cell offset that places a content block of
// blockW x blockH inside a termW x termH terminal for the given alignment.
// Negative remainders clamp to 0 (content never shifts left/up off-screen).
func alignOff(a config.Alignment, termW, termH, blockW, blockH int) (int, int) {
	a = config.NormalizeAlignment(a)
	var dx, dy int
	switch a {
	case config.AlignTopRight, config.AlignMiddleRight, config.AlignBottomRight:
		dx = termW - blockW
	case config.AlignTopCenter, config.AlignMiddleCenter, config.AlignBottomCenter:
		dx = (termW - blockW) / 2
	}
	switch a {
	case config.AlignMiddleLeft, config.AlignMiddleCenter, config.AlignMiddleRight:
		dy = (termH - blockH) / 2
	case config.AlignBottomLeft, config.AlignBottomCenter, config.AlignBottomRight:
		dy = termH - blockH
	}
	if dx < 0 {
		dx = 0
	}
	if dy < 0 {
		dy = 0
	}
	return dx, dy
}

// alignmentFor resolves the effective alignment for a screen: the
// per-screen override wins, then the global one, then top-left.
func (m *Model) alignmentFor(screen string) config.Alignment {
	if a, ok := m.perScreenAlign[screen]; ok && config.ValidAlignment(a) {
		return config.NormalizeAlignment(a)
	}
	return config.NormalizeAlignment(m.alignment)
}

// placeBlock shifts a rendered frame (no trailing newline) by (dx, dy):
// dy blank lines on top, dx spaces prepended to every line. Lines are
// padded with trailing spaces by the caller when needed (placeInFrame).
func placeBlock(frame string, dx, dy int) string {
	if dx <= 0 && dy <= 0 {
		return frame
	}
	var b strings.Builder
	if dy > 0 {
		b.WriteString(strings.Repeat("\n", dy))
	}
	pad := ""
	if dx > 0 {
		pad = strings.Repeat(" ", dx)
	}
	lines := strings.Split(frame, "\n")
	for i, ln := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(pad + ln)
	}
	return b.String()
}

// unalignMouse converts a terminal mouse position back into the
// un-aligned frame coordinates that row-only handlers (browser list,
// queue rows) expect. Only applies when the last rendered screen matches.
func (m *Model) unalignMouse(msg tea.MouseMsg, screen string) tea.MouseMsg {
	if m.alignOffScreen != screen || (m.alignOffX == 0 && m.alignOffY == 0) {
		return msg
	}
	msg.X -= m.alignOffX
	msg.Y -= m.alignOffY
	return msg
}

// frameBlockSize measures a rendered frame: width is the widest line,
// height the line count.
func frameBlockSize(frame string) (int, int) {
	lines := strings.Split(frame, "\n")
	w := 0
	for _, ln := range lines {
		if lw := lipgloss.Width(ln); lw > w {
			w = lw
		}
	}
	return w, len(lines)
}

// placeInFrame aligns a rendered single-screen frame inside the terminal:
// the block is offset per the alignment and short lines are padded with
// trailing spaces so the frame is a full rectangle (backgrounds/colors
// stay uniform). The top-left default returns the frame untouched.
func (m *Model) placeInFrame(screen, frame string) string {
	a := m.alignmentFor(screen)
	if a == config.AlignTopLeft {
		return frame
	}
	termW, termH := m.width, m.height
	if termW <= 0 || termH <= 0 {
		return frame
	}
	bw, bh := frameBlockSize(frame)
	dx, dy := alignOff(a, termW, termH, bw, bh)
	m.alignOffX, m.alignOffY, m.alignOffScreen = dx, dy, screen
	if dx == 0 && dy == 0 {
		return frame
	}
	// Shift the geometry recorded during this render by the same offset
	// so mouse hit-testing matches the drawn pixels.
	if m.mainSeek != nil {
		m.mainSeek.barX0 += dx
		m.mainSeek.barX1 += dx
		m.mainSeek.lineY += dy
	}
	if rl := m.remoteLayout.Load(); rl != nil && rl.hasOrigin {
		rl.originX += dx
		rl.originY += dy
	}
	lines := strings.Split(frame, "\n")
	padL := strings.Repeat(" ", dx)
	var b strings.Builder
	b.WriteString(strings.Repeat("\n", dy))
	for i, ln := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		lw := lipgloss.Width(ln)
		b.WriteString(padL + ln)
		if tw := bw - lw; tw > 0 {
			b.WriteString(strings.Repeat(" ", tw))
		}
	}
	return b.String()
}

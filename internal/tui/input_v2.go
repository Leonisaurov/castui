package tui

import tea "charm.land/bubbletea/v2"

// The TUI keeps the v1-shaped input values internally so its interaction
// rules stay stable while Bubble Tea supplies its typed v2 event messages.
type tuiKeyMsg struct {
	Type  rune
	Runes []rune
	Alt   bool
	base  tea.KeyPressMsg
}

const tuiKeyRunes rune = -1

const (
	tuiKeyCtrlA rune = 1 + iota
	tuiKeyCtrlB
	tuiKeyCtrlC
	tuiKeyCtrlD
	tuiKeyCtrlE
	uiKeyCtrlF
	tuiKeyCtrlG
	tuiKeyCtrlH
	tuiKeyCtrlI
	tuiKeyCtrlJ
	tuiKeyCtrlK
	tuiKeyCtrlL
	tuiKeyCtrlM
	tuiKeyCtrlN
	tuiKeyCtrlO
	tuiKeyCtrlP
	tuiKeyCtrlQ
	tuiKeyCtrlR
	tuiKeyCtrlS
	tuiKeyCtrlT
	tuiKeyCtrlU
	tuiKeyCtrlV
	tuiKeyCtrlW
	tuiKeyCtrlX
)

func keyFromTea(msg tea.KeyPressMsg) tuiKeyMsg {
	key := msg.Key()
	t := key.Code
	if key.Mod&tea.ModCtrl != 0 && key.Code >= 'a' && key.Code <= 'z' {
		t = key.Code - 'a' + 1
	}
	if key.Text != "" && t != tea.KeySpace {
		t = tuiKeyRunes
	}
	runes := []rune(key.Text)
	return tuiKeyMsg{Type: t, Runes: runes, Alt: key.Mod&tea.ModAlt != 0, base: msg}
}

func keyToTea(msg tuiKeyMsg) tea.KeyPressMsg {
	code := msg.Type
	mod := tea.KeyMod(0)
	isSpecial := code == tea.KeyEnter || code == tea.KeyTab || code == tea.KeyBackspace ||
		code == tea.KeyEsc || code == tea.KeySpace || code == tea.KeyUp || code == tea.KeyDown ||
		code == tea.KeyLeft || code == tea.KeyRight || code == tea.KeyF1 || code == tea.KeyF2 || code == tea.KeyF3
	if code >= 1 && code <= 26 && !isSpecial {
		code = 'a' + code - 1
		mod |= tea.ModCtrl
	}
	if code == tuiKeyRunes && len(msg.Runes) != 0 {
		code = msg.Runes[0]
	}
	key := tea.Key{Code: code, Text: string(msg.Runes)}
	if msg.Alt {
		mod |= tea.ModAlt
	}
	key.Mod |= mod
	return tea.KeyPressMsg(key)
}

func (k tuiKeyMsg) String() string {
	if k.base.Text != "" || k.base.Code != 0 {
		return k.base.String()
	}
	switch k.Type {
	case tea.KeyEnter, tea.KeySpace, tea.KeyEsc, tea.KeyBackspace,
		tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight,
		tea.KeyF1, tea.KeyF2, tea.KeyF3:
		key := tea.KeyPressMsg(tea.Key{Code: k.Type}).String()
		if k.Alt {
			return "alt+" + key
		}
		return key
	}
	if k.Type >= 1 && k.Type <= 26 {
		return "ctrl+" + string(rune('a'+k.Type-1))
	}
	code := k.Type
	if code == tuiKeyRunes {
		if len(k.Runes) != 1 {
			return string(k.Runes)
		}
		code = k.Runes[0]
	}
	var mod tea.KeyMod
	if k.Alt {
		mod |= tea.ModAlt
	}
	return tea.KeyPressMsg(tea.Key{Code: code, Text: string(k.Runes), Mod: mod}).String()
}

type tuiMouseAction uint8
type tuiMouseButton uint8

const (
	tuiMouseNone tuiMouseAction = iota
	tuiMousePress
	tuiMouseMotion
	tuiMouseRelease
	tuiMouseWheel
)

const (
	tuiMouseLeft tuiMouseButton = iota + 1
	tuiMouseMiddle
	tuiMouseRight
)

type tuiMouseMsg struct {
	X, Y   int
	Action tuiMouseAction
	Button tuiMouseButton
}

func mouseFromTea(msg tea.MouseMsg) tuiMouseMsg {
	m := msg.Mouse()
	out := tuiMouseMsg{X: m.X, Y: m.Y, Button: tuiMouseButton(m.Button)}
	switch msg.(type) {
	case tea.MouseClickMsg:
		out.Action = tuiMousePress
	case tea.MouseMotionMsg:
		out.Action = tuiMouseMotion
	case tea.MouseReleaseMsg:
		out.Action = tuiMouseRelease
	case tea.MouseWheelMsg:
		out.Action = tuiMouseWheel
	}
	return out
}

func mouseToTea(msg tuiMouseMsg) tea.MouseMsg {
	m := tea.Mouse{X: msg.X, Y: msg.Y, Button: tea.MouseButton(msg.Button)}
	switch msg.Action {
	case tuiMouseMotion:
		return tea.MouseMotionMsg(m)
	case tuiMouseRelease:
		return tea.MouseReleaseMsg(m)
	case tuiMouseWheel:
		return tea.MouseWheelMsg(m)
	default:
		return tea.MouseClickMsg(m)
	}
}

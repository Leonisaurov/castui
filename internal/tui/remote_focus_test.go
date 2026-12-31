package tui

import (
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestRemoteEnterAndSpaceActivateFocusedControl(t *testing.T) {
	for _, tc := range []struct {
		name, focus, key, want string
	}{
		{"home with enter", "home", "enter", "home"},
		{"dpad select with space", "ok", " ", "ok"},
		{"play pause with enter", "playpause", "enter", "pause"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, r := newRokuModel(t)
			m.width, m.height = 40, 18
			m.tab().state.PlayerState = "PLAYING"
			update(t, m, key("k"))
			m.remoteFocus = tc.focus
			renderString(m) // publish the same visible hit grid used by the PTY
			r.calls = nil
			runCmd(t, update(t, m, key(tc.key)))
			if len(r.calls) != 1 || r.calls[0] != tc.want {
				t.Fatalf("focus=%s key=%s commands=%v, want [%s]", tc.focus, tc.key, r.calls, tc.want)
			}
		})
	}
}

func TestRemoteBubbleTeaV2SpaceActivatesFocusedControl(t *testing.T) {
	m, r := newRokuModel(t)
	m.width, m.height = 40, 18
	update(t, m, key("k"))
	m.remoteFocus = "home"
	renderString(m)
	_, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeySpace, Text: " "}))
	r.calls = nil
	runCmd(t, cmd)
	if len(r.calls) != 1 || r.calls[0] != "home" {
		t.Fatalf("Bubble Tea v2 Space did not activate focused Home: %v", r.calls)
	}
}

func TestRemoteCtrlArrowsMoveFocusAndPlainArrowsStayDPad(t *testing.T) {
	m, r := newRokuModel(t)
	m.width, m.height = 40, 18
	update(t, m, key("k"))
	m.remoteFocus = "home"
	renderString(m)
	_, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown, Mod: tea.ModCtrl}))
	if m.remoteFocus != "up" {
		t.Fatalf("Ctrl+Down focus=%q, want up button", m.remoteFocus)
	}
	r.calls = nil
	runCmd(t, update(t, m, key("enter")))
	if len(r.calls) != 1 || r.calls[0] != "up" {
		t.Fatalf("Enter did not activate Ctrl+Down focused control: %v", r.calls)
	}
	before := m.remoteFocus
	r.calls = nil
	runCmd(t, update(t, m, key("right")))
	if len(r.calls) != 1 || r.calls[0] != "right" || m.remoteFocus != before {
		t.Fatalf("plain Right should send D-pad right without moving focus: focus=%s commands=%v", m.remoteFocus, r.calls)
	}
}

func TestRemoteVisibleClickAndKeyboardActivationMatchAtBothSizes(t *testing.T) {
	for _, size := range []struct{ w, h int }{{40, 18}, {100, 40}} {
		t.Run(strconv.Itoa(size.w)+"x"+strconv.Itoa(size.h), func(t *testing.T) {
			m, r := newRokuModel(t)
			m.width, m.height = size.w, size.h
			m.tab().workspace.mode = workspaceRemote
			m.remoteOpen = true
			m.remoteDeviceID = m.tab().dev.Physical().ID
			m.remoteTransportProto = m.remoteProvider()
			m.remoteFocus = "home"
			renderString(m)
			l := m.layout()
			if l == nil || !l.hasButton("home") || !l.hasOrigin {
				t.Fatalf("Home has no visible hit cell at %dx%d: layout=%+v", size.w, size.h, l)
			}
			cell := remoteCell{}
			rowY := -1
			for _, row := range l.rows {
				for _, item := range row.items {
					if item.id == "home" {
						cell = item
						rowY = row.bodyY
					}
				}
			}
			if rowY < 0 {
				t.Fatal("Home hit cell has no rendered row")
			}
			r.calls = nil
			runCmd(t, update(t, m, key("enter")))
			if len(r.calls) != 1 || r.calls[0] != "home" {
				t.Fatalf("Enter on Home at %dx%d: %v", size.w, size.h, r.calls)
			}
			r.calls = nil
			_, cmd := m.Update(mouseToTea(tuiMouseMsg{
				X:      l.originX + 2 + cell.x0 + (cell.x1-cell.x0)/2,
				Y:      l.originY + 1 + rowY,
				Action: tuiMousePress, Button: tuiMouseLeft,
			}))
			runCmd(t, cmd)
			if m.remoteFocus != "home" || len(r.calls) != 1 || r.calls[0] != "home" {
				t.Fatalf("click on Home at %dx%d: focus=%q commands=%v", size.w, size.h, m.remoteFocus, r.calls)
			}
			r.calls = nil
			_, cmd = m.Update(mouseToTea(tuiMouseMsg{X: size.w + 2, Y: 1, Action: tuiMousePress, Button: tuiMouseLeft}))
			runCmd(t, cmd)
			if len(r.calls) != 0 || m.remoteFocus != "home" {
				t.Fatalf("off-viewport click affected remote at %dx%d: focus=%q commands=%v", size.w, size.h, m.remoteFocus, r.calls)
			}
		})
	}
}

func TestRemoteFocusRevalidatesCapabilitiesAndViewport(t *testing.T) {
	m, r := newRokuModel(t)
	m.remoteOpen = true
	m.remoteFocus = "replay"
	r.omitReplay = true
	m.refreshRemoteCaps()
	if m.remoteFocus == "replay" || !m.buttonEnabled(m.tab(), mustRemoteButton(t, m.remoteFocus)) {
		t.Fatalf("focus did not leave unsupported Replay: %q", m.remoteFocus)
	}
	m.width, m.height = 40, 18
	m.remoteFocus = "home"
	_, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 18})
	if m.remoteFocus != "home" {
		t.Fatalf("compact resize lost visible focus: %q", m.remoteFocus)
	}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	if m.remoteFocus != "" {
		t.Fatalf("too-short viewport retained invisible focus %q", m.remoteFocus)
	}
	r.calls = nil
	runCmd(t, update(t, m, key("enter")))
	if len(r.calls) != 0 {
		t.Fatalf("Enter dispatched with no visible control: %v", r.calls)
	}
}

func TestRemoteFocusResetsWhenTargetDeviceChanges(t *testing.T) {
	m, _ := newTestModel(t)
	svc, conn := newRemoteTargetTestService(t)
	m.devicesSvc = svc
	m.width, m.height = 100, 40
	m.remoteOpen = true
	m.remoteFocus = "home"

	_, cmd := m.openRemoteForDevice("physical:target-alpha")
	if m.remoteFocus != "" {
		t.Fatalf("opening the first device retained stale focus %q", m.remoteFocus)
	}
	runCmdUpdate(t, m, cmd)
	m.remoteFocus = "home" // unsupported by the fixture, modeling prior-device focus

	_, cmd = m.openRemoteForDevice("physical:target-beta")
	if m.remoteFocus != "" {
		t.Fatalf("switching devices retained prior focus %q", m.remoteFocus)
	}
	runCmdUpdate(t, m, cmd)
	m.ensureRemoteFocus()
	if m.remoteFocus == "home" || m.remoteFocus == "" || !m.buttonEnabled(m.tab(), mustRemoteButton(t, m.remoteFocus)) {
		t.Fatalf("focus after target switch is stale or unavailable: %q", m.remoteFocus)
	}
	runCmd(t, update(t, m, key("enter")))
	if m.remoteDeviceID != "physical:target-beta" || conn.sessionCount() != 2 {
		t.Fatalf("target switch = %q sessions=%d; want Beta with both remote sessions retained", m.remoteDeviceID, conn.sessionCount())
	}
	if len(m.tabs) != 1 || m.tab().session == nil {
		t.Fatal("remote focus/device switch changed the streaming tab")
	}
}

func mustRemoteButton(t *testing.T, id string) remoteButton {
	t.Helper()
	b, ok := buttonByID(id)
	if !ok {
		t.Fatalf("unknown remote focus id %q", id)
	}
	return b
}

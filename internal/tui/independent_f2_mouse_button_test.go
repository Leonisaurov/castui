package tui

import "testing"

import tea "charm.land/bubbletea/v2"

func TestIndependentF2OnlyPrimaryMouseActivates(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{40, 18}, {100, 40}} {
		m, r := newRokuModel(t)
		m.width, m.height = sz.w, sz.h
		m.tab().workspace.mode = workspaceRemote
		m.remoteOpen = true
		m.remoteDeviceID = m.tab().dev.Physical().ID
		m.remoteTransportProto = m.remoteProvider()
		m.remoteFocus = "up"
		renderString(m)
		l := m.layout()
		if l == nil || !l.hasOrigin {
			t.Fatal("no rendered remote")
		}
		y, x, ok := cellOf(l, "home")
		if !ok {
			t.Fatal("no rendered Home cell")
		}
		for _, b := range []tuiMouseButton{tuiMouseRight, tuiMouseMiddle, tuiMouseLeft} {
			r.calls = nil
			_, cmd := m.Update(mouseToTea(tuiMouseMsg{X: l.originX + 2 + x, Y: l.originY + 1 + y, Action: tuiMousePress, Button: b}))
			runCmd(t, cmd)
			t.Logf("size=%dx%d button=%d remote_commands=%v", sz.w, sz.h, b, r.calls)
			if b != tuiMouseLeft && (len(r.calls) != 0 || m.remoteFocus != "up") {
				t.Errorf("non-primary mouse click changed remote state: focus=%q commands=%v", m.remoteFocus, r.calls)
			}
			if b == tuiMouseLeft && (len(r.calls) != 1 || r.calls[0] != "home") {
				t.Error("primary click failed")
			}
			if b == tuiMouseLeft && m.remoteFocus != "home" {
				t.Errorf("primary click did not focus Home: %q", m.remoteFocus)
			}
		}
		r.calls = nil
		_, cmd := m.Update(mouseToTea(tuiMouseMsg{X: l.originX + 2 + x, Y: l.originY + 1 + y, Action: tuiMouseRelease, Button: tuiMouseLeft}))
		runCmd(t, cmd)
		if len(r.calls) != 0 {
			t.Fatalf("mouse release dispatched remote command: %v", r.calls)
		}
		r.calls = nil
		_, cmd = m.Update(mouseToTea(tuiMouseMsg{X: l.originX + 2 + x, Y: l.originY + 1 + y, Action: tuiMouseWheel, Button: tuiMouseButton(tea.MouseWheelDown)}))
		runCmd(t, cmd)
		if len(r.calls) != 0 {
			t.Fatalf("mouse wheel dispatched remote command: %v", r.calls)
		}
	}
}

func TestRemoteMouseRejectsOldLayoutAfterResizeAndDeviceSwitch(t *testing.T) {
	m, playback := newTestModel(t)
	svc, conn := newRemoteTargetTestService(t)
	m.devicesSvc = svc
	m.width, m.height = 100, 40
	m.remoteOpen = true
	m.tab().workspace.mode = workspaceRemote

	_, cmd := m.openRemoteForDevice("physical:target-alpha")
	runCmdUpdate(t, m, cmd)
	renderString(m)
	old := m.layout()
	if old == nil {
		t.Fatal("Alpha remote did not publish geometry")
	}
	up, rowY, ok := remoteCellCenter(old, "up")
	if !ok {
		t.Fatal("Alpha Up button was not rendered")
	}
	oldX, oldY := old.originX+2+up, old.originY+1+rowY

	_, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 18})
	if m.layout() != nil {
		t.Fatal("resize retained old remote hit geometry before the next render")
	}
	_, staleCmd := m.handleRemoteMouse(tuiMouseMsg{X: oldX, Y: oldY, Action: tuiMousePress, Button: tuiMouseLeft})
	runCmd(t, staleCmd)
	if got := conn.sessions[0].sentList(); len(got) != 0 {
		t.Fatalf("old 100x40 hit after resize dispatched to Alpha: %v", got)
	}

	// Return to a wide viewport, render Alpha, then switch to Beta. The
	// old frame's hit coordinates are invalidated synchronously by the target
	// change, before Beta's async session open completes.
	_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	renderString(m)
	old = m.layout()
	_, rowY, ok = remoteCellCenter(old, "up")
	if !ok {
		t.Fatal("Alpha Up button disappeared after wide resize")
	}
	oldX, oldY = old.originX+2+up, old.originY+1+rowY
	_, cmd = m.openRemoteForDevice("physical:target-beta")
	if m.layout() != nil {
		t.Fatal("device switch retained Alpha's hit geometry")
	}
	_, staleCmd = m.handleRemoteMouse(tuiMouseMsg{X: oldX, Y: oldY, Action: tuiMousePress, Button: tuiMouseLeft})
	runCmd(t, staleCmd)
	if got := conn.sessions[0].sentList(); len(got) != 0 {
		t.Fatalf("old Alpha hit dispatched during Beta open: %v", got)
	}
	runCmdUpdate(t, m, cmd)
	if m.remoteDeviceID != "physical:target-beta" || m.tab().session != playback {
		t.Fatalf("target change affected playback: remote=%q session=%t", m.remoteDeviceID, m.tab().session == playback)
	}
	renderString(m)
	newLayout := m.layout()
	newUp, newRowY, ok := remoteCellCenter(newLayout, "up")
	if !ok {
		t.Fatal("Beta Up button was not rendered")
	}
	_, cmd = m.handleRemoteMouse(tuiMouseMsg{X: newLayout.originX + 2 + newUp, Y: newLayout.originY + 1 + newRowY, Action: tuiMousePress, Button: tuiMouseLeft})
	runCmd(t, cmd)
	if got := conn.sessions[1].sentList(); len(got) != 1 || got[0] != "up" {
		t.Fatalf("fresh Beta geometry dispatched %v, want [up]", got)
	}
}

func remoteCellCenter(l *remoteLayout, id string) (x, y int, ok bool) {
	if l == nil {
		return 0, 0, false
	}
	for _, row := range l.rows {
		for _, cell := range row.items {
			if cell.id == id {
				return cell.x0 + (cell.x1-cell.x0)/2, row.bodyY, true
			}
		}
	}
	return 0, 0, false
}

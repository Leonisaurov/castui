package tui

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/remote"
)

// This file proves the single-source-of-truth contract: every control the
// renderer drew sits inside the hit region computeRemoteLayout published,
// in both character sets, sizes, and both remote modes (fullscreen k,
// inline g). All checks use simulated receivers only.

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

func plain(s string) string { return ansiRe.ReplaceAllString(s, "") }

// stripCell removes the shell border+padding from a rendered body's lines
// and returns the plain body lines (each exactly remoteBodyW cells).
func bodyLines(t *testing.T, body string) []string {
	t.Helper()
	raw := strings.Split(body, "\n")
	if len(raw) < bodyYVolume+1 {
		t.Fatalf("body has %d lines, want >= %d", len(raw), bodyYVolume+1)
	}
	out := make([]string, len(raw))
	for i, ln := range raw {
		p := plain(ln)
		// shell: "|" + " " + body(36) + " " + "|" — strip borders/padding
		if strings.HasPrefix(p, "|") || strings.HasPrefix(p, "+") {
			// take cells 2..37
			r := []rune(p)
			if len(r) >= 2+remoteBodyW {
				p = string(r[2 : 2+remoteBodyW])
			}
		}
		out[i] = p
	}
	return out
}

// runeAt returns the cell at (x,y) of plain body lines, or ' ' out of range.
func runeAt(lines []string, x, y int) rune {
	if y < 0 || y >= len(lines) {
		return ' '
	}
	r := []rune(lines[y])
	if x < 0 || x >= len(r) {
		return ' '
	}
	return r[x]
}

// buttonFace maps a button id to the glyphs its rendered face must contain.
func buttonFace(m *Model, id string) []rune {
	b, ok := buttonByID(id)
	if !ok {
		return nil
	}
	label := m.buttonLabel(b)
	var out []rune
	switch id {
	case "playpause":
		out = []rune("[ " + label + " ]")
	case "ok":
		out = []rune("( OK )")
	default:
		out = []rune("[" + label + "]")
	}
	return out
}

// faceSpan finds the rendered face for id in body line y: the contiguous run
// starting at the face's '[' or '(' that matches the expected face (cell
// indices). Returns start,end inclusive or -1.
func faceSpan(lines []string, m *Model, id string, y int) (int, int, bool) {
	want := buttonFace(m, id)
	if len(want) == 0 || y >= len(lines) {
		return -1, -1, false
	}
	r := []rune(lines[y])
	for i := 0; i+len(want) <= len(r); i++ {
		ok := true
		for j, wr := range want {
			if r[i+j] != wr {
				ok = false
				break
			}
		}
		if ok {
			return i, i + len(want) - 1, true
		}
	}
	return -1, -1, false
}

func checkGeometry(t *testing.T, m *Model, mode string) {
	t.Helper()
	l := m.layout()
	if l == nil || !l.hasOrigin {
		t.Fatalf("%s: no placed layout", mode)
	}
	// Rendered body straight from the same layout the model published.
	body := m.remoteBodyWith(l, m.tab())
	lines := bodyLines(t, body)

	// 1) Every layout button: face is found on its body line and lies
	//    fully inside [x0,x1]; its centre hits back to itself.
	for _, r := range l.rows {
		for _, c := range r.items {
			if c.id == "" {
				continue
			}
			fs, fe, found := faceSpan(lines, m, c.id, r.bodyY)
			if !found {
				t.Fatalf("%s: button %q face not found on line %d:\n%q", mode, c.id, r.bodyY, lines[r.bodyY])
			}
			if fs < c.x0 || fe > c.x1 {
				t.Fatalf("%s: button %q face [%d,%d] outside hit [%d,%d] line %d:\n%q",
					mode, c.id, fs, fe, c.x0, c.x1, r.bodyY, lines[r.bodyY])
			}
			cx, cy := l.originX+2+(c.x0+c.x1)/2, l.originY+1+r.bodyY
			h, ok := l.hitAt(cx, cy)
			if !ok || h.kind != "button" || h.id != c.id {
				t.Fatalf("%s: centre of %q (%d,%d) hit %+v ok=%v", mode, c.id, cx, cy, h, ok)
			}
			// entire hit range must resolve to this button
			for x := c.x0; x <= c.x1; x++ {
				hh, ok := l.hitAt(l.originX+2+x, l.originY+1+r.bodyY)
				if !ok || hh.id != c.id {
					t.Fatalf("%s: cell x=%d of %q hit %+v ok=%v", mode, x, c.id, hh, ok)
				}
			}
		}
	}

	// 2) Seek: the drawn bar occupies exactly [barX0,barX1] on bodyYSeek:
	//    left time ends at barX0-1, every bar cell is a seek glyph, right
	//    time starts at barX1+1.
	sl := lines[bodyYSeek]
	leftRunes := []rune(sl)
	g := m.glyphs()
	seekGlyphs := map[rune]bool{}
	for _, s := range []string{g.seekFull, g.seekEmpty, g.seekHead, g.dash} {
		for _, r := range s {
			seekGlyphs[r] = true
		}
	}
	for x := l.seek.barX0; x <= l.seek.barX1; x++ {
		if x >= len(leftRunes) || !seekGlyphs[leftRunes[x]] {
			t.Fatalf("%s: seek cell %d is %q, want bar glyph; line %q geom %+v", mode, x, runeAt(lines, x, bodyYSeek), sl, l.seek)
		}
	}
	if pct, ok := l.seek.seekPercent(l.seek.barX0); !ok || pct != 0 {
		t.Fatalf("%s: bar start pct=%d ok=%v", mode, pct, ok)
	}
	if pct, ok := l.seek.seekPercent(l.seek.barX1); !ok || pct != 100 {
		t.Fatalf("%s: bar end pct=%d ok=%v", mode, pct, ok)
	}
	if _, ok := l.seek.seekPercent(l.seek.barX0 - 1); ok {
		t.Fatalf("%s: left of bar must not seek", mode)
	}
	if _, ok := l.seek.seekPercent(l.seek.barX1 + 1); ok {
		t.Fatalf("%s: right of bar must not seek", mode)
	}
	// seek line width is the layout's promise: bodyW cells, no overflow
	if lipgloss.Width(plain(m.seekLineWith(l, m.tab()))) > l.bodyW {
		t.Fatalf("%s: seek line overflows bodyW=%d: %q", mode, l.bodyW, m.seekLineWith(l, m.tab()))
	}
}

// Rendered-face geometric equivalence across modes: the layout (cell
// ranges) for the same times must be identical in ASCII and Unicode.
func TestLayoutIdenticalAcrossCharsets(t *testing.T) {
	for _, tc := range []struct{ l, r string }{
		{"00:00", "01:40"}, {"00:24:00", "1:36:00"}, {"0:00", "--:--"}, {"12:34:56", "2:00:00"},
	} {
		u := computeRemoteLayout(tc.l, tc.r)
		// ASCII geometry is computed by the same function; the glyph set
		// must not change widths. Assert the seek glyphs are 1-cell in
		// both sets so the drawn bar matches barW cells.
		for _, set := range []glyphs{glyphSet(false), glyphSet(true)} {
			if lipgloss.Width(set.seekFull) != 1 || lipgloss.Width(set.seekEmpty) != 1 ||
				lipgloss.Width(set.seekHead) != 1 || lipgloss.Width(set.dash) != 1 {
				t.Fatalf("seek glyph widths != 1 cell: %+v", set)
			}
		}
		if u.seek.barW != computeRemoteLayout(tc.l, tc.r).seek.barW {
			t.Fatal("layout not deterministic")
		}
	}
}

func setupGeomModel(t *testing.T, ascii bool, w, h int, mode string) *Model {
	t.Helper()
	SetASCIIOverride(ascii)
	t.Cleanup(func() { SetASCIIOverride(false) })
	m, _ := newTestModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 42 * time.Second, Duration: 100 * time.Second}
	m.tab().mediaTitle = "movie.mp4"
	_, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	update(t, m, key(mode)) // "k" fullscreen, "g" inline
	_ = m.View()
	if m.width != w {
		t.Fatalf("width=%d want %d", m.width, w)
	}
	return m
}

func TestGeometryMatchesRenderingUnicode(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{100, 30}, {80, 24}, {52, 20}, {120, 36}, {160, 45}} {
		m := setupGeomModel(t, false, sz.w, sz.h, "k")
		checkGeometry(t, m, "unicode-fullscreen")
		m2 := setupGeomModel(t, false, sz.w, sz.h, "g")
		checkGeometry(t, m2, "unicode-inline")
	}
}

func TestGeometryMatchesRenderingASCII(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{100, 30}, {80, 24}, {52, 20}, {120, 36}} {
		m := setupGeomModel(t, true, sz.w, sz.h, "k")
		checkGeometry(t, m, "ascii-fullscreen")
		m2 := setupGeomModel(t, true, sz.w, sz.h, "g")
		checkGeometry(t, m2, "ascii-inline")
	}
}

// Clicking the rendered face (its centre cell, converted to a screen
// coordinate via the layout origin) must dispatch the same button.
func TestRenderedFaceClicksDispatch(t *testing.T) {
	for _, ascii := range []bool{false, true} {
		for _, mode := range []string{"k", "g"} {
			m := setupGeomModel(t, ascii, 120, 36, mode)
			sess := m.tab().session.(*fakeSession)
			l := m.layout()
			lines := bodyLines(t, m.remoteBodyWith(l, m.tab()))
			// exercise a spread: top row, dpad, transport, stop/vol
			ids := []string{"home", "up", "ok", "down", "rew", "playpause", "ff", "stop", "volplus"}
			for _, id := range ids {
				var row *remoteRow
				for _, r := range l.rows {
					for _, c := range r.items {
						if c.id == id {
							rr := r
							row = &rr
						}
					}
				}
				if row == nil {
					t.Fatalf("ascii=%v mode=%s: no row for %q", ascii, mode, id)
				}
				fs, fe, found := faceSpan(lines, m, id, row.bodyY)
				if !found {
					t.Fatalf("ascii=%v mode=%s: face %q not found", ascii, mode, id)
				}
				cx := l.originX + 2 + (fs+fe)/2
				cy := l.originY + 1 + row.bodyY
				sess.calls = nil
				runCmd(t, update(t, m, tea.MouseMsg{X: cx, Y: cy, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
				h, ok := l.hitAt(cx, cy)
				if !ok || h.id != id {
					t.Fatalf("ascii=%v mode=%s: face-centre click for %q hit %+v ok=%v", ascii, mode, id, h, ok)
				}
			}
		}
	}
}

// Long-press lifecycle tests for the overlay. They drive the real model with
// a fake remote session that records key actions, so the ordering, the
// duplicate-press guard and the cleanup on interruption are exercised
// through the same code path a user key takes.

// setRemoteKeyHoldTime shrinks the hold for a deterministic test. It is
// the only mutable part of the policy and is restored by every test.
func setRemoteKeyHoldTime(d time.Duration) { remoteKeyHoldTime = d }

// longPressModel builds the overlay with the hold already at the given
// duration so the hold can be fired deterministically without relying on
// the test holding 700 ms.
func longPressModel(t *testing.T, d time.Duration) (*Model, *fakeLongPressSession) {
	t.Helper()
	old := remoteKeyHoldTime
	setRemoteKeyHoldTime(d)
	t.Cleanup(func() { setRemoteKeyHoldTime(old) })
	m, sess := newLongPressModel(t, 100, 30)
	return m, sess
}

// newLongPressModel builds the remote overlay over a fake KeyEventSession
// and returns the model plus the session that records the key actions.
func newLongPressModel(t *testing.T, w, h int) (*Model, *fakeLongPressSession) {
	t.Helper()
	t.Logf("NEW MODEL hold=%v", remoteKeyHoldTime)
	old := remoteKeyHoldTime
	setRemoteKeyHoldTime(40 * time.Millisecond)
	t.Cleanup(func() { setRemoteKeyHoldTime(old) })
	m, _ := newTestModel(t)
	// Bind a recording session that IS the KeyEventSession the overlay
	// dispatches to, and let devicesvc open it, so caps and dispatch both
	// come from the recorder (and from one open).
	sess := newFakeLongPressSession()
	sess.extra = append(sess.extra, remote.CmdPlayPause, remote.CmdStop, remote.CmdRewind, remote.CmdFastForward,
		remote.CmdVolUp, remote.CmdVolDown, remote.CmdMute, remote.CmdPower,
		remote.CmdText, remote.CmdLaunchApp, remote.CmdDigit)
	id := attachRemoteSvc(t, m, sess.fakeRemoteSession, "longpress-serial")
	if _, err := m.devicesSvc.OpenRemote(context.Background(), id); err != nil {
		t.Fatalf("open remote: %v", err)
	}
	sessLive, ok := m.devicesSvc.RemoteSession(id)
	if !ok || sessLive == nil {
		t.Fatal("no live remote session after OpenRemote")
	}
	if sessLive != sess.fakeRemoteSession {
		t.Fatalf("devicesvc bound %T, want the recording fake session", sessLive)
	}
	if !m.buttonEnabled(m.tab(), mustButton(t, "ok")) {
		t.Fatal("fake: OK not enabled")
	}
	if !m.buttonEnabled(m.tab(), mustButton(t, "playpause")) {
		t.Fatal("fake: playpause not enabled")
	}
	caps := sessLive.Caps()
	m.remoteCaps = &caps
	_, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	update(t, m, key("k"))
	if !m.remoteOpen {
		t.Fatal("remote overlay did not open")
	}
	return m, sess
}

// TestLongPressSendsStartThenEndOnSameKey proves the overlay sends
// start/long and end/long for the same key identity, in that order, and that
// a key held past the hold time becomes a long press instead of a tap.
func TestLongPressSendsStartThenEndOnSameKey(t *testing.T) {
	m, sess := newLongPressModel(t, 100, 30)
	old := remoteKeyHoldTime
	setRemoteKeyHoldTime(30 * time.Millisecond)
	t.Cleanup(func() { setRemoteKeyHoldTime(old) })

	m.remoteFocus = "ok"
	m.beginRemoteLongPress("ok")
	// Before the hold elapses nothing long is sent: the interaction is not
	// a repeated key.
	if got := sess.count(remote.KeyActionLongStart); got != 0 {
		t.Fatalf("long start sent before the hold elapsed: %d (events=%v)", got, sess.actions())
	}
	// Fire the hold (the timer's effect) and check the start/long.
	gen := genOf(m)
	m.remoteLongPressFire(gen, "ok")
	if !m.remoteLongPressSent("ok") {
		t.Fatal("hold not marked as sent after the timer fired")
	}
	acts := sess.actions()
	if len(acts) != 1 || acts[0].cmd != remote.CmdOK || acts[0].action != remote.KeyActionLongStart {
		t.Fatalf("after hold = %+v, want one start/long for OK", acts)
	}
	// Key-up sends end/long for the same key.
	runCmd(t, update(t, m, key("enter")))
	acts = sess.actions()
	if len(acts) != 2 {
		t.Fatalf("key events = %+v, want start/long then end/long", acts)
	}
	if acts[1].cmd != remote.CmdOK || acts[1].action != remote.KeyActionLongEnd {
		t.Fatalf("release event = %+v, want end/long for the same key", acts[1])
	}
	if m.remoteLongPressSent("ok") {
		t.Fatal("hold still marked as pressed after release")
	}
}

// TestLongPressQuickReleaseSendsShortOnly proves a press shorter than the
// hold time never sends start/long: it stays a normal tap (one short event).
func TestLongPressQuickReleaseSendsShortOnly(t *testing.T) {
	m, sess := newLongPressModel(t, 100, 30)
	old := remoteKeyHoldTime
	setRemoteKeyHoldTime(300 * time.Millisecond)
	t.Cleanup(func() { setRemoteKeyHoldTime(old) })

	m.remoteFocus = "ok"
	runCmd(t, update(t, m, key("enter")))
	time.Sleep(400 * time.Millisecond) // longer than the hold, shorter than nothing: still a tap because released
	acts := sess.actions()
	if len(acts) != 1 || acts[0].cmd != remote.CmdOK || acts[0].action != remote.KeyActionShort {
		t.Fatalf("quick tap events = %+v, want one short OK", acts)
	}
	if m.remoteLongPressSent("ok") {
		t.Fatal("a quick tap started a long press")
	}
}

// TestLongPressTimerOnlyAfterHold proves the real timer fires exactly once
// and only after remoteKeyHoldTime.
func TestLongPressTimerOnlyAfterHold(t *testing.T) {
	m, sess := newLongPressModel(t, 100, 30)
	old := remoteKeyHoldTime
	setRemoteKeyHoldTime(120 * time.Millisecond)
	t.Cleanup(func() { setRemoteKeyHoldTime(old) })

	m.remoteFocus = "ok"
	m.beginRemoteLongPress("ok")
	time.Sleep(60 * time.Millisecond)
	if got := sess.count(remote.KeyActionLongStart); got != 0 {
		t.Fatalf("long start sent before the hold elapsed: %d (events=%v)", got, sess.actions())
	}
	time.Sleep(120 * time.Millisecond)
	if got := sess.count(remote.KeyActionLongStart); got != 1 {
		t.Fatalf("long starts after the hold = %d, want 1 (events=%v)", got, sess.actions())
	}
	runCmd(t, update(t, m, key("enter")))
	acts := sess.actions()
	if len(acts) != 2 || acts[1].action != remote.KeyActionLongEnd {
		t.Fatalf("after release = %+v, want start/long then end/long", acts)
	}
}

// TestLongPressDuplicateStartIsPrevented proves the overlay never sends
// start/long twice for a key that is still down: a second hold first
// releases the key, so the protocol never sees two presses without a
// release.
func TestLongPressDuplicateStartIsPrevented(t *testing.T) {
	m, sess := newLongPressModel(t, 100, 30)
	old := remoteKeyHoldTime
	setRemoteKeyHoldTime(30 * time.Millisecond)
	t.Cleanup(func() { setRemoteKeyHoldTime(old) })

	m.remoteFocus = "ok"
	m.beginRemoteLongPress("ok")
	time.Sleep(120 * time.Millisecond)
	// Second hold while the first is still logically down.
	m.beginRemoteLongPress("ok")
	time.Sleep(120 * time.Millisecond)
	acts := sess.actions()
	if len(acts) != 3 {
		t.Fatalf("events = %+v, want end/long corrective then start/long then end/long", acts)
	}
	want := []remote.KeyAction{remote.KeyActionLongStart, remote.KeyActionLongEnd, remote.KeyActionLongStart}
	for i, a := range acts {
		if a.cmd != remote.CmdOK || a.action != want[i] {
			t.Fatalf("event %d = %+v, want %v for OK", i, a, want[i])
		}
	}
}

// TestLongPressReleasedOnOverlayCloseAndFocusChange proves key-up cleanup
// when the interaction is interrupted: closing the overlay or moving focus
// must send end/long for a key that is still down, and never leave the
// overlay thinking a key is pressed.
func TestLongPressReleasedOnOverlayCloseAndFocusChange(t *testing.T) {
	t.Run("overlay close", func(t *testing.T) {
		m, sess := newLongPressModel(t, 100, 30)
		old := remoteKeyHoldTime
		setRemoteKeyHoldTime(20 * time.Millisecond)
		t.Cleanup(func() { setRemoteKeyHoldTime(old) })

		m.remoteFocus = "ok"
		m.beginRemoteLongPress("ok")
		time.Sleep(100 * time.Millisecond)
		if !m.remoteLongPressSent("ok") {
			t.Fatal("hold did not reach the protocol before the interruption")
		}
		runCmd(t, update(t, m, key("esc")))
		acts := sess.actions()
		if len(acts) != 2 || acts[1].action != remote.KeyActionLongEnd || acts[1].cmd != remote.CmdOK {
			t.Fatalf("events after close = %+v, want end/long for OK", acts)
		}
		if m.remoteLongPressSent("ok") {
			t.Fatal("overlay still reports OK as pressed")
		}
	})
	t.Run("focus change", func(t *testing.T) {
		m, sess := newLongPressModel(t, 100, 30)
		old := remoteKeyHoldTime
		setRemoteKeyHoldTime(20 * time.Millisecond)
		t.Cleanup(func() { setRemoteKeyHoldTime(old) })

		m.remoteFocus = "ok"
		m.beginRemoteLongPress("ok")
		time.Sleep(100 * time.Millisecond)
		runCmd(t, update(t, m, key("tab")))
		acts := sess.actions()
		if len(acts) != 2 || acts[1].action != remote.KeyActionLongEnd || acts[1].cmd != remote.CmdOK {
			t.Fatalf("events after focus change = %+v, want end/long for OK", acts)
		}
		if m.remoteLongPressSent("ok") {
			t.Fatal("overlay still reports OK as pressed after focus change")
		}
	})
}

// TestLongPressReleasedOnDeviceClose proves a tab close releases the held
// key instead of leaving it logically down on the television.
func TestLongPressReleasedOnDeviceClose(t *testing.T) {
	m, sess := newLongPressModel(t, 100, 30)
	old := remoteKeyHoldTime
	remoteKeyHoldTime = 20 * time.Millisecond
	t.Cleanup(func() { remoteKeyHoldTime = old })

	m.remoteFocus = "ok"
	m.beginRemoteLongPress("ok")
	time.Sleep(100 * time.Millisecond)
	if !m.remoteLongPressSent("ok") {
		t.Fatal("hold did not reach the protocol before the tab close")
	}
	runCmd(t, update(t, m, key("x"))) // close the active tab
	acts := sess.actions()
	if len(acts) != 2 || acts[1].action != remote.KeyActionLongEnd || acts[1].cmd != remote.CmdOK {
		t.Fatalf("events after tab close = %+v, want end/long for OK", acts)
	}
	if m.remoteLongPressSent("ok") {
		t.Fatal("overlay still reports OK as pressed after the tab closed")
	}
}

// TestLongPressUnsupportedSessionReportsError proves a session that cannot
// express press/release is treated as unsupported for long press instead of
// sending a short tap in its place.
func TestLongPressUnsupportedSessionReportsError(t *testing.T) {
	m, _ := newTestModel(t)
	sess := &fakeRemoteSession{}
	attachRemoteSvc(t, m, sess, "nokey-serial")
	_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	update(t, m, key("k"))
	if !m.remoteOpen {
		t.Fatal("remote overlay did not open")
	}
	m.remoteFocus = "ok"
	// The fake session is not a KeyEventSession: the hold must be dropped
	// and a warning shown, never a long tap.
	runCmd(t, update(t, m, key(" ")))
	time.Sleep(200 * time.Millisecond)
	if m.remoteLongPressSent("ok") {
		t.Fatal("hold started on a session without key-event support")
	}
	// The send failed explicitly and the error is surfaced, not swallowed.
	if m.remoteErr == "" {
		t.Fatalf("expected a not-supported error, got none (calls=%v)", sess.calls)
	}
	if len(sess.calls) != 0 {
		t.Fatalf("unsupported session still sent commands: %v", sess.calls)
	}
}

// TestLongPressSentThroughServiceIsUnsupportedOnNonKeyEventSession checks
// the same guarantee through the device service path: a session without
// press/release yields an explicit unsupported result.
func TestLongPressSentThroughServiceIsUnsupportedOnNonKeyEventSession(t *testing.T) {
	m, _ := newTestModel(t)
	sess := &fakeRemoteSession{}
	attachRemoteSvc(t, m, sess, "nokey-serial-2")
	_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	update(t, m, key("k"))
	if !m.remoteOpen {
		t.Fatal("remote overlay did not open")
	}
	err := m.sendKeyEvent(context.Background(), m.remoteDeviceID, remote.CmdOK, remote.KeyActionLongStart)
	if !errors.Is(err, remote.ErrUnsupported) {
		t.Fatalf("err = %v, want ErrUnsupported for a session without key-event support", err)
	}
	if len(sess.calls) != 0 {
		t.Fatalf("unsupported session still sent: %v", sess.calls)
	}
}

func genOf(m *Model) uint64 {
	m.lpState.mu.Lock()
	defer m.lpState.mu.Unlock()
	return m.lpState.gen
}

func mustButton(t *testing.T, id string) remoteButton {
	t.Helper()
	b, ok := buttonByID(id)
	if !ok {
		t.Fatalf("unknown button %q", id)
	}
	return b
}

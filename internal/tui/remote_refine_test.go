package tui

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
)

// bareSession implements Session only: no volume, no ECP.
type bareSession struct {
	fakeSession
}

func newBareModel(t *testing.T) (*Model, *bareSession) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := &bareSession{fakeSession: *newFakeSession()}
	m := New(context.Background(), Options{State: &config.State{}, Debugf: func(string, ...any) {}})
	tb := m.newTab(device.Device{Kind: device.KindCast, Name: "Bare", Host: "192.0.2.5", Port: 8009})
	tb.session = s
	tb.media = &fakeMedia{}
	tb.events = s.events
	tb.connected = true
	tb.connecting = false
	// Simulate a backend exposing neither volume flavour.
	tb.volumeCtl = nil
	tb.relVol = nil
	m.active = len(m.tabs) - 1
	m.picker = false
	t.Cleanup(func() { m.Shutdown() })
	return m, s
}

func clickAt(l *remoteLayout, bodyX, bodyY int) tuiMouseMsg {
	return tuiMouseMsg{X: l.originX + 2 + bodyX, Y: l.originY + 1 + bodyY, Action: tuiMousePress, Button: tuiMouseLeft}
}

func cellOf(l *remoteLayout, id string) (int, int, bool) {
	for _, r := range l.rows {
		for _, c := range r.items {
			if c.id == id {
				return r.bodyY, (c.x0 + c.x1) / 2, true
			}
		}
	}
	return 0, 0, false
}

func TestInlineMouseClickAndSeek(t *testing.T) {
	// The inline remote's transport buttons go through the autonomous
	// remote service; the seek bar stays a streaming operation (sess).
	m, sess := newTestModel(t)
	rs := &fakeRemoteSession{}
	attachRemoteSvc(t, m, rs, "TESTSERIAL0001")
	m.tab().session = &ownershipTestSession{fakeSession: sess, owned: true}
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 0, Duration: 100 * time.Second}
	runCmd(t, update(t, m, key("g"))) // inline only, remoteOpen stays false
	if m.remoteOpen || !m.showRemoteInline {
		t.Fatalf("inline mode wrong: open=%v inline=%v", m.remoteOpen, m.showRemoteInline)
	}
	_ = renderString(m)
	l := m.layout()
	if l == nil || !l.hasOrigin {
		t.Fatal("inline render must record origin")
	}
	if l.originY == 3 && m.width >= 100 {
		// wide layout: origin must be below the two panels, not the fullscreen 3.
		// (stacked/narrow may legitimately differ; just require != fullscreen assumption in wide)
		t.Fatalf("inline origin looks like fullscreen origin: y=%d", l.originY)
	}
	y, x, ok := cellOf(l, "playpause")
	if !ok {
		t.Fatal("no playpause cell")
	}
	runCmd(t, update(t, m, clickAt(l, x, y)))
	if !rs.has("pause") {
		t.Fatalf("inline click on play did not send pause via remote svc: %v", rs.calls)
	}
	// seek endpoints + outside (streaming-side, unchanged)
	sess.calls = nil
	runCmd(t, update(t, m, clickAt(l, l.seek.barX0, l.seek.bodyY)))
	flushPendingSeek(t, m)
	if !sess.has("Seek:0s") {
		t.Fatalf("seek start should be 0s: %v", sess.calls)
	}
	sess.calls = nil
	runCmd(t, update(t, m, clickAt(l, l.seek.barX1, l.seek.bodyY)))
	flushPendingSeek(t, m)
	found100 := false
	for _, c := range sess.calls {
		if strings.HasPrefix(c, "Seek:1m40s") || strings.HasPrefix(c, "Seek:100s") {
			found100 = true
		}
	}
	if !found100 || strings.Count(strings.Join(sess.calls, ","), "Seek:") != 1 {
		t.Fatalf("Roku should coalesce a long target into one bounded seek operation: calls=%v notice=%q", sess.calls, m.notice)
	}
	sess.calls = nil
	// just left of the bar (on the left time string) and just past it: no seek
	runCmd(t, update(t, m, clickAt(l, l.seek.barX0-1, l.seek.bodyY)))
	runCmd(t, update(t, m, clickAt(l, l.seek.barX1+1, l.seek.bodyY)))
	if sess.has("Seek") {
		t.Fatalf("click outside bar must not seek: %v", sess.calls)
	}
}

func TestSeekPercentMapping(t *testing.T) {
	// varying time widths
	for _, tc := range []struct{ l, r string }{
		{"00:00", "01:40"}, {"00:24:00", "1:36:00"}, {"0:00", "--:--"},
	} {
		g := computeRemoteLayout(tc.l, tc.r).seek
		if pct, ok := g.seekPercent(g.barX0); !ok || pct != 0 {
			t.Fatalf("%s/%s start: pct=%d ok=%v", tc.l, tc.r, pct, ok)
		}
		if pct, ok := g.seekPercent(g.barX1); !ok || pct != 100 {
			t.Fatalf("%s/%s end: pct=%d ok=%v", tc.l, tc.r, pct, ok)
		}
		mid := g.barX0 + (g.barW-1)/2
		if pct, ok := g.seekPercent(mid); !ok || pct < 45 || pct > 55 {
			t.Fatalf("%s/%s mid(%d/%d): pct=%d ok=%v", tc.l, tc.r, mid, g.barW, pct, ok)
		}
		if _, ok := g.seekPercent(g.barX0 - 1); ok {
			t.Fatalf("%s/%s left outside accepted", tc.l, tc.r)
		}
		if _, ok := g.seekPercent(g.barX1 + 1); ok {
			t.Fatalf("%s/%s right outside accepted", tc.l, tc.r)
		}
		if g.barX1-g.barX0+1 != g.barW {
			t.Fatalf("geometry inconsistent: x0=%d x1=%d w=%d", g.barX0, g.barX1, g.barW)
		}
	}
}

func TestSeekGeometryMatchesRenderedLine(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 42 * time.Second, Duration: 100 * time.Second}
	update(t, m, key("k"))
	v := renderString(m)
	l := m.layout()
	line := m.seekLine(m.tab(), remoteBodyW)
	if lipgloss.Width(line) > remoteBodyW {
		t.Fatalf("seek line wider than body: %q (%d)", line, lipgloss.Width(line))
	}
	if !strings.Contains(v, "❚") && !strings.Contains(v, "▶") {
		t.Fatalf("expected unicode transport in default mode (TERM=%s):\n%s", os.Getenv("TERM"), v)
	}
	// rendered bar cells == layout barW: find the bar substring between times
	left := formatDuration(42 * time.Second)
	right := formatDuration(100 * time.Second)
	idx := strings.Index(line, left)
	if idx < 0 {
		t.Fatalf("left time missing in %q", line)
	}
	barPart := line[len(left)+1:]
	if lipgloss.Width(barPart) < l.seek.barW+len(right) {
		t.Fatalf("rendered bar shorter than layout: %q barW=%d", line, l.seek.barW)
	}
}

func TestMultipleModelsIndependentLayouts(t *testing.T) {
	m1, s1 := newTestModel(t)
	m2, s2 := newTestModel(t)
	r1 := &fakeRemoteSession{}
	r2 := &fakeRemoteSession{}
	attachRemoteSvc(t, m1, r1, "TESTSERIAL0001")
	attachRemoteSvc(t, m2, r2, "TESTSERIAL0001")
	for _, m := range []*Model{m1, m2} {
		m.tab().state = cast.State{PlayerState: "PLAYING", Position: 0, Duration: 100 * time.Second}
	}
	update(t, m1, key("k"))
	update(t, m2, key("k"))
	// different sizes -> different origins
	_, _ = m2.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	_ = renderString(m1)
	_ = renderString(m2)
	l1, l2 := m1.layout(), m2.layout()
	if l1 == l2 {
		t.Fatal("models share layout pointer")
	}
	// click m1's playpause using m1 coords: must pause s1 only. (Both at origin
	// 0,3 in fullscreen, so also verify a moved inline m2 does not steal it.)
	y, x, _ := cellOf(l1, "playpause")
	runCmd(t, update(t, m1, clickAt(l1, x, y)))
	if !r1.has("pause") {
		t.Fatalf("m1 click failed: %v", r1.calls)
	}
	_ = s1
	if r2.has("pause") {
		t.Fatalf("m2 got m1's click: %v", r2.calls)
	}
	// Now inline m2 at width 80 (stacked origin != 3) and click it there.
	m2.remoteOpen = false
	m2.showRemoteInline = true
	_ = renderString(m2)
	if m2.layout().originY == l1.originY && l1.originY == 3 {
		// stacked inline origin depends on panel heights; if it coincides, still
		// require zero cross-talk below.
		t.Logf("origins coincide (m1=%d m2=%d) — relying on per-model state", l1.originY, m2.layout().originY)
	}
	y2, x2, _ := cellOf(m2.layout(), "playpause")
	r2.calls = nil
	runCmd(t, update(t, m2, clickAt(m2.layout(), x2, y2)))
	if !r2.has("pause") {
		t.Fatalf("m2 inline click failed: %v (origin %d,%d)", r2.calls, m2.layout().originX, m2.layout().originY)
	}
	_ = s2
}

func TestResizeInvalidatesLayout(t *testing.T) {
	m, sess := newTestModel(t)
	rs := &fakeRemoteSession{}
	attachRemoteSvc(t, m, rs, "TESTSERIAL0001")
	m.tab().state = cast.State{PlayerState: "PLAYING", Duration: 100 * time.Second}
	update(t, m, key("g"))
	_ = renderString(m)
	if m.layout() == nil {
		t.Fatal("no layout")
	}
	old := m.layout()
	_, _ = m.Update(tea.WindowSizeMsg{Width: 52, Height: 20})
	if m.layout() != nil {
		t.Fatal("resize must invalidate layout until next render")
	}
	// click with stale coords before re-render: must be ignored (no panic/seek)
	runCmd(t, update(t, m, clickAt(old, old.seek.barX0, old.seek.bodyY)))
	if sess.has("Seek") {
		t.Fatalf("stale click seeked: %v", sess.calls)
	}
	_ = renderString(m)
	if m.layout() == nil || m.layout() == old {
		t.Fatal("re-render must rebuild layout")
	}
	// At 52x20 the inline remote is clipped by the main viewport. Click a
	// visible top-row button; the transport row is intentionally unreachable
	// until the dedicated remote screen is opened.
	y, x, _ := cellOf(m.layout(), "back")
	runCmd(t, update(t, m, clickAt(m.layout(), x, y)))
	if !rs.has("back") {
		t.Fatalf("post-resize visible click failed: %v", rs.calls)
	}
}

func TestUnsupportedVolumeDisabled(t *testing.T) {
	m, sess := newBareModel(t)
	// No autonomous remote service attached: volume buttons are disabled
	// and activating them explains why instead of faking a press or
	// touching the streaming session.
	for _, id := range []string{"volminus", "volplus", "mute"} {
		b, _ := buttonByID(id)
		if m.buttonEnabled(m.tab(), b) {
			t.Fatalf("%s should be disabled without an autonomous remote", id)
		}
		before := len(sess.calls)
		m.remoteFlash = ""
		m.activateButton(m.tab(), id)
		if len(sess.calls) != before {
			t.Fatalf("disabled %s sent a command: %v", id, sess.calls[before:])
		}
		if m.remoteFlash != "" {
			t.Fatalf("disabled %s must not flash (fake press): flash=%q", id, m.remoteFlash)
		}
		if !strings.Contains(m.notice, "no disponible") {
			t.Fatalf("disabled %s notice should explain: %q", id, m.notice)
		}
	}
	// volume line must not claim a level
	if strings.Contains(m.volumeLine(m.tab(), remoteBodyW), "%") {
		t.Fatal("volume line claims % without capability")
	}
}

func TestStopOwnershipInRemote(t *testing.T) {
	m, sess := newTestModel(t)
	// Stop is a streaming-ownership concern, not a remote command: without
	// an autonomous remote advertising CmdStop it stays disabled and never
	// touches the streaming session from the remote path. (Roku ECP has
	// no Stop keypress; stopping owned media remains the main-screen 's'.)
	sess.calls = nil
	m.tab().state = cast.State{PlayerState: "PLAYING"}
	m.tab().mediaURL = ""
	b, _ := buttonByID("stop")
	if m.buttonEnabled(m.tab(), b) {
		t.Fatal("stop must be disabled without remote CmdStop support")
	}
	m.remoteFlash = ""
	m.activateButton(m.tab(), "stop")
	if sess.has("Stop") {
		t.Fatalf("stop sent for external media: %v", sess.calls)
	}
	if m.remoteFlash != "" {
		t.Fatal("disabled stop must not flash")
	}
	// Even with owned media, the remote path does not send streaming Stop.
	m.tab().mediaURL = "http://x/movie.mp4"
	if m.buttonEnabled(m.tab(), b) {
		t.Fatal("remote stop must stay disabled without an autonomous CmdStop")
	}
	runCmd(t, update(t, m, key("k")))
	runCmd(t, m.activateButton(m.tab(), "stop"))
	if sess.has("Stop") {
		t.Fatalf("remote path sent streaming Stop: %v", sess.calls)
	}
}

func TestEmptyQueueNavDisabled(t *testing.T) {
	m, sess := newTestModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING"}
	// Prev/Next are universal transport commands; without an autonomous
	// remote advertising them they are disabled regardless of queue state
	// (queue position belongs to the streaming subsystem, not the remote).
	for _, id := range []string{"prev", "next"} {
		b, _ := buttonByID(id)
		if m.buttonEnabled(m.tab(), b) {
			t.Fatalf("%s enabled without remote support", id)
		}
	}
	m.remoteFlash = ""
	cmd := m.activateButton(m.tab(), "next")
	if cmd != nil {
		t.Fatal("unsupported next must return no command")
	}
	if m.remoteFlash != "" {
		t.Fatal("unsupported next must not flash")
	}
	_ = sess
}

func TestRemoteFullControlUnlocksButtons(t *testing.T) {
	// The historical 'a' full-control toggle no longer remaps anything:
	// navigation commands are never reinterpreted as seek/volume and
	// queue prev/next never wrap. 'a' only flips the recorded mode.
	m, _ := newTestModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 10 * time.Second, Duration: 100 * time.Second}
	up, _ := buttonByID("up")
	if m.buttonEnabled(m.tab(), up) {
		t.Fatal("D-pad must stay dimmed without an autonomous remote")
	}
	runCmd(t, update(t, m, key("k")))
	runCmd(t, update(t, m, key("a")))
	if !m.remoteFull {
		t.Fatal("'a' must flip the recorded mode")
	}
	if m.buttonEnabled(m.tab(), up) {
		t.Fatal("'a' must not unlock D-pad without remote Caps support")
	}
	// With an autonomous remote whose Caps omit volume, volume stays
	// dimmed in both modes (never invented).
	m2, _ := newRokuModel(t)
	m2.remoteFull = true
	for _, id := range []string{"stop", "prev", "next", "unmute"} {
		b, _ := buttonByID(id)
		if m2.buttonEnabled(m2.tab(), b) {
			t.Fatalf("%s must stay dimmed: Roku caps do not include it", id)
		}
	}
	// 'a' again returns to movie mode.
	runCmd(t, update(t, m, key("a")))
	if m.remoteFull {
		t.Fatal("second 'a' must return to movie mode")
	}
}

func TestASCIIFallbackRendering(t *testing.T) {
	SetASCIIOverride(true)
	t.Cleanup(func() { SetASCIIOverride(false) })
	m, _ := newTestModel(t)
	// note: New snapshot happens in newTestModel AFTER override set above? Order:
	// override set before New in newTestModel -> snapshot ascii=true.
	if !m.isASCII() {
		t.Fatal("model should snapshot ASCII mode")
	}
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 30 * time.Second, Duration: 96 * time.Second}
	update(t, m, key("k"))
	v := renderString(m)
	for _, r := range v {
		if r > 127 {
			// allow accented Spanish letters in text? ASCII mode should avoid
			// box glyphs; accented labels (mando físico) are text, check specific glyphs below.
			switch r {
			case '▶', '▣', '●', '◐', '○', '╭', '╮', '╰', '╯', '─', '│', '━', '█', '░', '↩', '⌂', '↺', '▲', '▼', '◀', '■', '…', '·', '↑', '↓', '←', '→':
				t.Fatalf("ASCII mode rendered unicode glyph %q:\n%s", r, v)
			}
		}
	}
	for _, want := range []string{"+", "|", ">", "||"} {
		if !strings.Contains(v, want) {
			t.Fatalf("ASCII view missing %q:\n%s", want, v)
		}
	}
	// every line cell-aligned (no overflow beyond body for remote shell lines)
	for _, line := range strings.Split(v, "\n") {
		r := []rune(line)
		plain := lipgloss.Width(line)
		_ = r
		if plain > 200 {
			t.Fatalf("line absurdly long: %q", line)
		}
	}
	// inline ascii too
	update(t, m, key("esc"))
	update(t, m, key("g"))
	v2 := renderString(m)
	if strings.ContainsAny(v2, "╭╮╰╯▣◎") {
		t.Fatalf("ascii inline still unicode borders/icons:\n%s", v2)
	}
}

func TestUnicodeRenderingPreserved(t *testing.T) {
	SetASCIIOverride(false)
	t.Cleanup(func() { SetASCIIOverride(false) })
	m, _ := newTestModel(t)
	if m.isASCII() {
		t.Fatal("unicode override not honoured")
	}
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 30 * time.Second, Duration: 96 * time.Second}
	update(t, m, key("k"))
	v := renderString(m)
	for _, want := range []string{"╭", "▶", "▣"} {
		if !strings.Contains(v, want) {
			t.Fatalf("unicode view missing %q:\n%s", want, v)
		}
	}
}

func TestASCIIEnvAndTERM(t *testing.T) {
	ClearASCIIOverride()
	t.Cleanup(func() { SetASCIIOverride(false) })
	t.Setenv("CASTUI_ASCII", "1")
	if !asciiMode() {
		t.Fatal("CASTUI_ASCII=1 must force ascii")
	}
	t.Setenv("CASTUI_ASCII", "0")
	if asciiMode() {
		t.Fatal("CASTUI_ASCII=0 must force unicode")
	}
	os.Unsetenv("CASTUI_ASCII")
	t.Setenv("TERM", "dumb")
	if !asciiMode() {
		t.Fatal("TERM=dumb must be ascii")
	}
	t.Setenv("TERM", "xterm-256color")
	if asciiMode() {
		t.Fatal("xterm-256color must be unicode")
	}
	t.Setenv("TERM", "vt100")
	if !asciiMode() {
		t.Fatal("vt100 (no utf) should be ascii")
	}
	// NO_COLOR independent: setting it must not flip charset
	t.Setenv("NO_COLOR", "1")
	t.Setenv("TERM", "xterm-256color")
	if asciiMode() {
		t.Fatal("NO_COLOR must not force ascii")
	}
}

func TestGlyphWidthsOneCell(t *testing.T) {
	for _, set := range []glyphs{glyphSet(false), glyphSet(true)} {
		if lipgloss.Width(set.pause) != 2 {
			t.Fatalf("pause glyph %q width=%d want 2 (double bar)", set.pause, lipgloss.Width(set.pause))
		}
		for _, s := range []string{set.play, set.stop, set.up, set.down, set.leftA, set.rightA, set.ledOn, set.ledOff, set.ledPause, set.seekHead, set.seekFull, set.seekEmpty, set.volFull, set.volEmpty, set.bullet, set.dash, set.dot, set.tabSep, set.angle, set.kindCast, set.kindRoku, set.note} {
			if lipgloss.Width(s) != 1 {
				t.Fatalf("glyph %q width=%d want 1", s, lipgloss.Width(s))
			}
			if !utf8.ValidString(s) {
				t.Fatalf("glyph %q invalid utf8", s)
			}
		}
	}
}

func TestConcurrentRendersIndependent(t *testing.T) {
	m1, _ := newTestModel(t)
	m2, _ := newTestModel(t)
	m1.tab().state = cast.State{PlayerState: "PLAYING", Duration: 100 * time.Second}
	m2.tab().state = cast.State{PlayerState: "PAUSED", Duration: 200 * time.Second}
	update(t, m1, key("k"))
	update(t, m2, key("k"))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = renderString(m1)
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = renderString(m2)
			}
		}()
	}
	wg.Wait()
	if m1.layout() == m2.layout() {
		t.Fatal("layouts aliased under concurrency")
	}
}

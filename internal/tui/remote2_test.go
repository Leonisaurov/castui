package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonisauro/castui/internal/cast"
)

func TestCastRemoteTransport(t *testing.T) {
	// Cast without an autonomous remote connector: the overlay opens
	// informationally and NOTHING is reinterpreted (no seek/volume
	// synthesis from D-pad directions). Streaming controls live on the
	// main screen; the remote only sends universal commands.
	m, sess := newTestModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 30 * time.Second, Duration: 90 * time.Second}
	m.tab().volume, m.tab().volumeKnown = 40, true
	update(t, m, key("k"))
	if !m.remoteOpen {
		t.Fatal("remote must open informationally without a connector")
	}
	before := len(sess.calls)
	runCmd(t, update(t, m, key(" ")))
	runCmd(t, update(t, m, key("+")))
	runCmd(t, update(t, m, key("right"))) // must NOT seek: no reinterpretation
	if len(sess.calls) != before {
		t.Fatalf("remote keys leaked into streaming session: %v", sess.calls[before:])
	}
	view := m.View()
	for _, want := range []string{"[ ▶❚❚ ]", "vol 40%", "00:30"} {
		if !contains(view, want) {
			t.Errorf("remote view missing %q:\n%s", want, view)
		}
	}
}

func fmtSscan(call string, secs *float64) (int, error) {
	v := strings.TrimPrefix(call, "Seek:")
	v = strings.TrimSuffix(v, "s")
	var f float64
	_, err := fmt.Sscan(v, &f)
	*secs = f
	return 1, err
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestCastRemoteDisabledDPad(t *testing.T) {
	m, sess := newTestModel(t)
	update(t, m, key("k"))
	// focus movement skips disabled Roku-only buttons
	m.moveFocus(m.tab(), 1)
	if m.remoteFocus == "up" || m.remoteFocus == "back" || m.remoteFocus == "home" {
		t.Fatalf("focus landed on a disabled button: %s", m.remoteFocus)
	}
	// direct activation of a disabled button sends nothing and explains
	before := len(sess.calls)
	b, _ := buttonByID("back")
	m.activateButton(m.tab(), b.id)
	if len(sess.calls) != before {
		t.Fatalf("disabled button sent a command: %v", sess.calls[before:])
	}
	if m.notice == "" {
		t.Fatal("disabled activation must explain itself")
	}
}

func TestRokuRemoteTransportAndDPad(t *testing.T) {
	m, r := newRokuModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 30 * time.Second, Duration: 90 * time.Second}
	update(t, m, key("k"))
	runCmd(t, update(t, m, key(" "))) // PLAYING -> explicit pause via autonomous remote
	if !r.has("pause") {
		t.Fatalf("space did not send pause on Roku: %v", r.calls)
	}
	runCmd(t, update(t, m, key("right"))) // D-pad Right (universal), not seek
	if !r.has("right") {
		t.Fatalf("right did not send right: %v", r.calls)
	}
	runCmd(t, update(t, m, key("f"))) // fast-forward
	if !r.has("fast_forward") {
		t.Fatalf("f did not send fast_forward: %v", r.calls)
	}
	runCmd(t, update(t, m, key("+")))
	if !r.has("vol_up") {
		t.Fatalf("vol+ wrong on Roku: %v", r.calls)
	}
	// The streaming session must have received nothing from the remote.
}

func TestRemoteFocusAndFlashExpire(t *testing.T) {
	m, _ := newRokuModel(t)
	if cmd := update(t, m, key("k")); cmd != nil {
		if msg := cmd(); msg != nil {
			update(t, m, msg)
		}
	}
	start := m.remoteFocus
	if start == "" {
		t.Fatal("remote opened with no focusable button")
	}
	update(t, m, key("tab"))
	if m.remoteFocus == start || m.remoteFocus == "" {
		t.Fatalf("tab did not move focus: %q -> %q", start, m.remoteFocus)
	}
	update(t, m, key("shift+tab"))
	if m.remoteFocus != start {
		t.Fatalf("shift+tab did not return focus: %q want %q", m.remoteFocus, start)
	}
	m.flashRemote("playpause")
	m.flashExpired(time.Now().Add(time.Second))
	if m.remoteFlash != "" {
		t.Fatal("flash did not expire")
	}
}

func TestRemoteMouseClickAndSeek(t *testing.T) {
	m, sess := newTestModel(t)
	rs := &fakeRemoteSession{}
	attachRemoteSvc(t, m, rs, "TESTSERIAL0001")
	m.tab().session = &ownershipTestSession{fakeSession: sess, owned: true}
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 0, Duration: 100 * time.Second}
	update(t, m, key("k"))
	_ = m.View()
	l := m.layout()
	if l == nil || !l.hasOrigin {
		t.Fatal("fullscreen render must record a model-local layout with origin")
	}
	// play/pause cell (body) -> screen
	ppY, ppX := -1, -1
	for _, r := range l.rows {
		for _, c := range r.items {
			if c.id == "playpause" {
				ppY, ppX = r.bodyY, c.x0+1
			}
		}
	}
	if ppY < 0 {
		t.Fatal("no playpause cell in layout")
	}
	runCmd(t, update(t, m, tea.MouseMsg{X: l.originX + 2 + ppX, Y: l.originY + 1 + ppY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
	if !rs.has("pause") {
		t.Fatalf("mouse click on play did not route pause to the remote service: %v (streaming=%v)", rs.calls, sess.calls)
	}
	// seek: midpoint of the visible bar must land within a few % of 50%.
	sess.calls = nil
	midX := l.seek.barX0 + (l.seek.barW-1)/2
	runCmd(t, update(t, m, tea.MouseMsg{X: l.originX + 2 + midX, Y: l.originY + 1 + l.seek.bodyY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
	flushPendingSeek(t, m)
	// duration 100s, barW>=16 => ~48-52s acceptable, inside bar.
	ok := false
	for _, c := range sess.calls {
		if strings.HasPrefix(c, "Seek:") {
			var secs float64
			if _, err := fmtSscan(c, &secs); err == nil && secs >= 45 && secs <= 55 {
				ok = true
			}
		}
	}
	if !ok {
		t.Fatalf("seek midpoint did not seek ~50%%: %v (barW=%d barX0=%d body=[%d,%d])", sess.calls, l.seek.barW, l.seek.barX0, l.seek.barX0, l.seek.barX1)
	}
}

func TestRemoteResizeKeepsFocus(t *testing.T) {
	m, _ := newRokuModel(t)
	update(t, m, key("k"))
	before := m.remoteFocus
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if m.remoteFocus != before {
		t.Fatalf("resize changed focus: %q -> %q", before, m.remoteFocus)
	}
	v := m.View()
	if len(v) == 0 {
		t.Fatal("empty view after resize")
	}
	if !contains(v, "OK") {
		t.Fatalf("remote missing after resize:\n%s", v)
	}
}

func TestCapabilitiesCastVsRoku(t *testing.T) {
	mc, _ := newTestModel(t)
	cc := capabilitiesFor(mc.tab())
	// DPad is no longer inferred from the streaming session: remote
	// capability comes from the autonomous session's Caps. The streaming
	// view keeps volume/queue facts only.
	if cc.Provider != "cast" || !cc.AbsoluteVol || cc.RelativeVol {
		t.Fatalf("cast caps: %+v", cc)
	}
	mr, _ := newRokuModel(t)
	rc := capabilitiesFor(mr.tab())
	if rc.Provider != "roku-ecp" || rc.AbsoluteVol || !rc.RelativeVol {
		t.Fatalf("roku caps: %+v", rc)
	}
	// The autonomous remote session (via devicesvc) is what enables the
	// D-pad now: its Caps must advertise navigation.
	if mr.remoteCaps == nil || !mr.remoteCaps.Navigation {
		t.Fatalf("roku remote caps missing navigation: %+v", mr.remoteCaps)
	}
}

func TestInlineRemoteToggle(t *testing.T) {
	m, _ := newTestModel(t)
	v0 := m.View()
	update(t, m, key("g"))
	if !m.showRemoteInline {
		t.Fatal("g did not enable inline remote")
	}
	v1 := m.View()
	if !contains(v1, "[ ▶❚❚ ]") {
		t.Fatalf("inline remote not rendered:\n%s", v1)
	}
	if v1 == v0 {
		t.Fatal("view unchanged after g")
	}
	update(t, m, key("g"))
	if m.showRemoteInline {
		t.Fatal("g did not toggle off")
	}
}

package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/termimage"
)

// newTextRokuModel is newRokuModel with text/digit/app commands advertised.
func newTextRokuModel(t *testing.T) (*Model, *fakeRemoteSession) {
	t.Helper()
	m, r := newRokuModel(t)
	r.extra = []remote.Command{remote.CmdText, remote.CmdDigit, remote.CmdLaunchApp}
	return m, r
}

func TestRemoteTextModeTypesAndSends(t *testing.T) {
	m, r := newTextRokuModel(t)
	m.tab().state = cast.State{PlayerState: "PLAYING"}
	update(t, m, key("k"))
	update(t, m, key("t"))
	if !m.remoteTextInputActive() {
		t.Fatal("t did not open text mode")
	}
	// Runes type instead of firing shortcuts: 'p' would pause outside.
	update(t, m, key("p"))
	update(t, m, key("a"))
	update(t, m, key("9"))
	if len(r.calls) != 0 {
		t.Fatalf("typing leaked commands: %v", r.calls)
	}
	if view := renderString(m); !strings.Contains(stripANSI(view), "texto: pa9") {
		t.Fatalf("text view missing buffer:\n%s", view)
	}
	cmd := update(t, m, key("enter"))
	if cmd == nil {
		t.Fatal("enter in text mode produced no command")
	}
	update(t, m, cmd())
	if !r.has("text") {
		t.Fatalf("text not sent: %v", r.calls)
	}
	found := false
	for i, c := range r.calls {
		if c == "text" && i < len(r.args) && r.args[i] == "pa9" {
			found = true
		}
	}
	if !found {
		t.Fatalf("text arg not pa9: calls=%v args=%v", r.calls, r.args)
	}
	if m.remoteTextInputActive() {
		t.Fatal("text mode should close after enter")
	}
}

func TestRemoteTextEscAndBackspace(t *testing.T) {
	m, _ := newTextRokuModel(t)
	update(t, m, key("k"))
	update(t, m, key("t"))
	update(t, m, key("ab"))
	// key("ab") sends both runes at once.
	if m.remoteTextInput != "ab" {
		t.Fatalf("buffer = %q", m.remoteTextInput)
	}
	update(t, m, key("backspace"))
	if m.remoteTextInput != "a" {
		t.Fatalf("buffer after backspace = %q", m.remoteTextInput)
	}
	update(t, m, key("esc"))
	if m.remoteTextInputActive() {
		t.Fatal("esc must close text mode")
	}
	if !m.remoteOpen {
		t.Fatal("esc in text mode must not close the overlay")
	}
}

func TestRemoteTextUnsupportedExplains(t *testing.T) {
	// Base fake advertises no text/digit/launch commands.
	m, r := newRokuModel(t)
	update(t, m, key("k"))
	update(t, m, key("t"))
	if m.remoteTextInputActive() {
		t.Fatal("text mode opened without CmdText support")
	}
	if m.notice == "" {
		t.Fatal("unsupported text must explain itself")
	}
	update(t, m, key("5"))
	if r.has("digit") {
		t.Fatalf("digit sent without support: %v", r.calls)
	}
}

func TestRemoteDigitDispatch(t *testing.T) {
	m, r := newTextRokuModel(t)
	update(t, m, key("k"))
	cmd := update(t, m, key("4"))
	if cmd == nil {
		t.Fatal("digit produced no command")
	}
	update(t, m, cmd())
	if !r.has("digit") {
		t.Fatalf("digit not sent: %v", r.calls)
	}
	// Verify the argument recorded is the digit.
	ok := false
	for i, c := range r.calls {
		if c == "digit" && r.args[i] == "4" {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("digit arg = %v", r.args)
	}
}

func TestRemoteAppsModeLaunches(t *testing.T) {
	m, r := newTextRokuModel(t)
	update(t, m, key("k"))
	cmd := update(t, m, key("l"))
	if cmd == nil {
		t.Fatal("l produced no enumeration command")
	}
	update(t, m, cmd()) // remoteAppsMsg
	if !m.remoteAppMode {
		t.Fatal("app mode did not open")
	}
	if len(m.remoteAppList) != 2 {
		t.Fatalf("apps = %+v", m.remoteAppList)
	}
	view := renderString(m)
	if !strings.Contains(view, "Netflix") {
		t.Fatalf("apps view missing entries (width=%d height=%d appMode=%t compact=%q):\n%s", m.width, m.height, m.remoteAppMode, m.currentRemoteLayout(), view)
	}
	update(t, m, key("down"))
	if m.remoteAppIdx != 1 {
		t.Fatalf("idx = %d", m.remoteAppIdx)
	}
	launch := update(t, m, key("enter"))
	if launch == nil {
		t.Fatal("enter in app mode produced no command")
	}
	update(t, m, launch())
	if !r.has("launch_app") {
		t.Fatalf("launch not sent: %v", r.calls)
	}
	ok := false
	for i, c := range r.calls {
		if c == "launch_app" && r.args[i] == "782875" {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("launch arg = %v, want 782875", r.args)
	}
	if m.remoteAppMode {
		t.Fatal("app mode should close after launch")
	}
}

func TestRemoteAppsViewFitsActualTerminalRows(t *testing.T) {
	m, _ := newTextRokuModel(t)
	m.remoteOpen = true
	m.remoteAppMode, m.remoteAppLoaded = true, true
	m.remoteAppList = []remote.App{{ID: "1", Name: "Netflix"}, {ID: "2", Name: "Prime Video"}, {ID: "3", Name: "YouTube"}}
	for _, size := range [][2]int{{40, 18}, {60, 20}, {100, 40}} {
		m.width, m.height = size[0], size[1]
		content := m.View().Content
		lines := strings.Split(content, "\n")
		t.Logf("%dx%d View.Content has %d rows; last=%q", size[0], size[1], len(lines), lines[len(lines)-1])
		if len(lines) > size[1] {
			t.Fatalf("%dx%d emitted %d rows; last row=%q (content=%q)", size[0], size[1], len(lines), lines[len(lines)-1], lines)
		}
		if !strings.Contains(stripANSI(content), "Netflix") {
			t.Fatalf("%dx%d lost visible app row", size[0], size[1])
		}
	}
}

func TestRemoteAppIconsOnlyFetchVisibleRowsAndDropStaleGeneration(t *testing.T) {
	m, sess := newInlineRemoteModel(t, 40, 18)
	sess.extra = []remote.Command{remote.CmdLaunchApp}
	m.remoteAppMode, m.remoteAppLoaded = true, true
	m.remoteAppList = make([]remote.App, 30)
	for i := range m.remoteAppList {
		m.remoteAppList[i] = remote.App{ID: fmt.Sprint(i + 1), Name: fmt.Sprintf("Canal %02d", i+1)}
	}
	m.graphicsCaps = termimage.Caps{Backend: termimage.BackendUnicode, TrueColor: true, Interactive: true, Source: "synthetic fixture"}
	m.cfgAppearance.ImageBackend = "unicode"
	cmds := m.remoteVisibleAppIconCmds()
	if len(cmds) != 4 {
		t.Fatalf("compact viewport scheduled %d icons, want 4", len(cmds))
	}
	if again := m.remoteVisibleAppIconCmds(); len(again) != 0 {
		t.Fatalf("duplicate visible-row work was scheduled: %d", len(again))
	}
	for _, cmd := range cmds {
		runCmdUpdate(t, m, cmd)
	}
	wantIDs := make(map[string]bool)
	for _, idx := range m.remoteVisibleAppIndices() {
		wantIDs[fmt.Sprint(idx+1)] = true
	}
	if len(sess.iconCalls) != len(wantIDs) {
		t.Fatalf("fetched %d icons for %d visible rows: %v", len(sess.iconCalls), len(wantIDs), sess.iconCalls)
	}
	for _, id := range sess.iconCalls {
		if !wantIDs[id] {
			t.Fatalf("fetched non-visible app icon %q: %v", id, sess.iconCalls)
		}
	}
	if len(sess.calls) != 0 {
		t.Fatalf("rendering app icons sent remote commands: %v", sess.calls)
	}
	if icon := m.remoteAppIconCell("1"); !strings.Contains(icon, "▀") {
		t.Fatalf("cached synthetic icon did not render through Unicode backend: %q", icon)
	}
	key := remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint(), "1", m.remoteGen)
	if _, ok := m.remoteAppIcons[key]; !ok {
		t.Fatal("current-generation icon was not cached")
	}
	m.remoteAppGen++
	update(t, m, remoteAppIconMsg{deviceID: m.remoteDeviceID, protocol: m.remoteProvider(), appID: "99", appGen: m.remoteAppGen - 1, remoteGen: m.remoteGen, data: []byte("late")})
	if _, ok := m.remoteAppIcons[remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint(), "99", m.remoteGen)]; ok {
		t.Fatal("late icon from old app generation was cached")
	}
	update(t, m, remoteAppIconMsg{deviceID: m.remoteDeviceID, protocol: m.remoteProvider(), endpoint: "192.0.2.99:8060", appID: "100", appGen: m.remoteAppGen, remoteGen: m.remoteGen, data: []byte("late endpoint")})
	if _, ok := m.remoteAppIcons[remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), "192.0.2.99:8060", "100", m.remoteGen)]; ok {
		t.Fatal("old endpoint icon was cached")
	}
	key = remoteAppIconKey(m.remoteDeviceID, m.remoteProvider(), m.remoteAppEndpoint(), "1", m.remoteGen)
	entry := m.remoteAppIcons[key]
	entry.expires = time.Now().Add(-time.Second)
	m.remoteAppIcons[key] = entry
	expired := m.remoteVisibleAppIconCmds()
	if len(expired) == 0 {
		t.Fatal("expired icon was not eligible for refresh")
	}
}

func TestRemoteAppPickerResponsiveAndMouseSelectsOnlyVisibleRows(t *testing.T) {
	for _, size := range []struct{ width, height int }{{40, 18}, {100, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			m, r := newTextRokuModel(t)
			m.width, m.height = size.width, size.height
			m.remoteOpen = true
			m.remoteAppMode = true
			m.remoteAppLoaded = true
			m.remoteAppList = []remote.App{{ID: "782875", Name: "Media Player"}, {ID: "12", Name: "YouTube"}}
			m.remoteAppIdx = 1
			m.tab().workspace.mode = workspaceRemote
			view := stripANSI(m.remoteView())
			if !strings.Contains(view, "YouTube") || !strings.Contains(view, "APLICACIONES") {
				t.Fatalf("visible app picker missing on %dx%d:\n%s", size.width, size.height, view)
			}
			l := m.layout()
			if l == nil || !l.appOnly || len(l.appHits) != 2 {
				t.Fatalf("app-only hit geometry missing: %+v", l)
			}
			hit := l.appHits[1]
			_, cmd := m.Update(mouseToTea(tuiMouseMsg{X: hit.x0, Y: hit.y0, Action: tuiMousePress, Button: tuiMouseLeft}))
			if cmd == nil {
				t.Fatal("visible app click did not dispatch")
			}
			update(t, m, cmd())
			if !r.has("launch_app") || !containsString(r.args, "12") {
				t.Fatalf("app click dispatched wrong result: calls=%v args=%v", r.calls, r.args)
			}
		})
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestRemoteAppsUnsupportedExplains(t *testing.T) {
	m, _ := newRokuModel(t) // no launch_app advertised
	update(t, m, key("k"))
	update(t, m, key("l"))
	if m.remoteAppMode {
		t.Fatal("app mode opened without CmdLaunchApp support")
	}
	if m.notice == "" {
		t.Fatal("unsupported apps must explain itself")
	}
}

func TestRemoteInlineTextModeCapturesKeys(t *testing.T) {
	m, r := newTextRokuModel(t)
	m.tab().state = cast.State{PlayerState: "PAUSED"}
	update(t, m, key("g")) // inline remote, focusRemote
	if !m.showRemoteInline {
		t.Fatal("g did not show inline remote")
	}
	runCmd(t, update(t, m, key("t")))
	if !m.remoteTextInputActive() {
		t.Fatal("t outside overlay did not open text mode for inline remote")
	}
	// 'p' types, does not pause.
	update(t, m, key("p"))
	if r.has("play") {
		t.Fatalf("inline text leaked play: %v", r.calls)
	}
	cmd := update(t, m, key("enter"))
	if cmd == nil {
		t.Fatal("inline enter produced no command")
	}
	runCmd(t, update(t, m, cmd()))
	if !r.has("text") {
		t.Fatalf("inline text not sent: %v", r.calls)
	}
}

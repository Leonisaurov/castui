package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/termimage"
)

func TestRemoteTextDirectPasteQueueCapacityIsAtomic(t *testing.T) {
	m, r := newTextRokuModel(t)
	update(t, m, key("k"))
	update(t, m, key("t"))
	update(t, m, key("ctrl+d"))

	// A 300-rune paste must be rejected before even the first ECP action is
	// queued or sent. This is a whole key event, not 256 accepted characters.
	if cmd := update(t, m, key(strings.Repeat("x", maxRemoteTextActions+44))); cmd != nil {
		t.Fatal("rejected paste unexpectedly started remote work")
	}
	if len(m.remoteTextQueue) != 0 || m.remoteTextBusy || len(r.calls) != 0 {
		t.Fatalf("oversized paste was partially accepted: queued=%d busy=%t calls=%v", len(m.remoteTextQueue), m.remoteTextBusy, r.calls)
	}
	if !strings.Contains(m.notice, "no se envió") {
		t.Fatalf("rejection did not say that nothing was sent: %q", m.notice)
	}

	// Exactly the remaining budget is accepted, even with Unicode graphemes.
	input := strings.Repeat("é", maxRemoteTextActions)
	first := update(t, m, key(input))
	if first == nil || len(m.remoteTextQueue) != maxRemoteTextActions {
		t.Fatalf("exact queue budget was not accepted: cmd=%t queue=%d", first != nil, len(m.remoteTextQueue))
	}
	if cmd := update(t, m, key("z")); cmd != nil || len(m.remoteTextQueue) != maxRemoteTextActions {
		t.Fatalf("input beyond remaining capacity was not rejected atomically: cmd=%t queue=%d", cmd != nil, len(m.remoteTextQueue))
	}
	if !strings.Contains(m.notice, "no se envió") {
		t.Fatalf("busy queue rejection did not explain that nothing was sent: %q", m.notice)
	}

	cmd := first
	for cmd != nil {
		cmd = update(t, m, cmd())
	}
	if len(r.calls) != maxRemoteTextActions {
		t.Fatalf("accepted grapheme batch was duplicated or truncated: calls=%d want=%d", len(r.calls), maxRemoteTextActions)
	}
	for i, got := range r.args {
		if got != "é" {
			t.Fatalf("action %d changed grapheme: %q", i, got)
		}
	}
}

func TestRemoteTextEntryViewportKeepsCursorAndGraphemesVisible(t *testing.T) {
	m, _ := newTextRokuModel(t)
	long := strings.Repeat("a", 240) + "TAIL"
	for _, width := range []int{20, 30, 40, 100, 160} {
		got := m.remoteTextEntryWindow(long, width, false)
		if w := lipgloss.Width(got); w > width {
			t.Fatalf("viewport is %d cells at width %d: %q", w, width, got)
		}
		if !strings.HasSuffix(got, "TAIL_") {
			t.Fatalf("cursor/end of local buffer is hidden at width %d: %q", width, got)
		}
	}
	value := strings.Repeat("a", 16) + "👩‍💻" + "e\u0301" + "日本"
	got := m.remoteTextEntryWindow(value, 10, false)
	if lipgloss.Width(got) > 10 || !strings.Contains(got, "👩‍💻") || !strings.Contains(got, "e\u0301") || !strings.HasSuffix(got, "_") {
		t.Fatalf("viewport split a grapheme or hid the cursor: width=%d text=%q", lipgloss.Width(got), got)
	}
}

func TestRemoteTextProductionViewNeverOverflowsAcrossResize(t *testing.T) {
	m, _ := newTextRokuModel(t)
	update(t, m, key("k"))
	update(t, m, key("t"))
	update(t, m, key(strings.Repeat("a", 240)+"TAIL"))
	for _, size := range [][2]int{{40, 18}, {100, 40}, {160, 50}, {30, 12}, {160, 50}} {
		m.width, m.height = size[0], size[1]
		m.workbench = nil
		m.remoteLayout.Store(nil)
		plain := stripANSI(renderString(m))
		for row, line := range strings.Split(plain, "\n") {
			if got := lipgloss.Width(line); got > size[0] {
				t.Fatalf("frame row %d is %d cells for %dx%d: %q", row+1, got, size[0], size[1], line)
			}
		}
		if !strings.Contains(plain, "TAIL_") {
			t.Fatalf("final buffer graphemes/cursor are hidden after resize to %dx%d", size[0], size[1])
		}
		if m.remoteTextInput != strings.Repeat("a", 240)+"TAIL" || m.remoteTextBusy {
			t.Fatalf("render/resize changed local text or sent work at %dx%d", size[0], size[1])
		}
	}
	if got := update(t, m, key("esc")); got != nil || m.remoteTextOpen {
		t.Fatal("compact text editor lost its Escape exit")
	}
	if got := update(t, m, tea.WindowSizeMsg{Width: 160, Height: 50}); got != nil {
		t.Fatal("resize generated a device command")
	}
}

// newTextRokuModel is newRokuModel with text/digit/app commands advertised.
func newTextRokuModel(t *testing.T) (*Model, *fakeRemoteSession) {
	t.Helper()
	m, r := newRokuModel(t)
	r.extra = []remote.Command{remote.CmdText, remote.CmdTextBackspace, remote.CmdTextSubmit, remote.CmdDigit, remote.CmdLaunchApp}
	return m, r
}

func TestRemoteTextLocalBackspaceRemovesWholeGrapheme(t *testing.T) {
	m, r := newTextRokuModel(t)
	update(t, m, key("k"))
	update(t, m, key("t"))
	for _, value := range []struct {
		input string
		want  string
	}{
		{input: "xe\u0301", want: "x"}, // decomposed e + combining acute
		{input: "x🇲🇽", want: "x"},      // regional-indicator flag pair
		{input: "x👩‍💻", want: "x"},     // joined emoji sequence
	} {
		m.remoteTextInput = value.input
		update(t, m, tuiKeyMsg{Type: tea.KeyBackspace})
		if m.remoteTextInput != value.want {
			t.Fatalf("Backspace split last grapheme %q: got %q want %q", value.input, m.remoteTextInput, value.want)
		}
	}
	if len(r.calls) != 0 {
		t.Fatalf("local grapheme deletion sent remote commands: %v", r.calls)
	}
}

func TestRemoteTextLocalPasteUnicodeLimitAndControlPolicy(t *testing.T) {
	m, r := newTextRokuModel(t)
	update(t, m, key("k"))
	update(t, m, key("t"))
	update(t, m, tuiKeyMsg{Type: tuiKeyRunes, Runes: []rune("café 日本語")})
	if m.remoteTextInput != "café 日本語" || len(r.calls) != 0 {
		t.Fatalf("Unicode was not kept local exactly: buffer=%q calls=%v", m.remoteTextInput, r.calls)
	}
	update(t, m, tuiKeyMsg{Type: tuiKeyRunes, Runes: []rune{'x', '\n', 'y'}})
	if m.remoteTextInput != "café 日本語" || len(r.calls) != 0 {
		t.Fatalf("multiline/control paste was not rejected atomically: buffer=%q calls=%v", m.remoteTextInput, r.calls)
	}
	m.remoteTextInput = strings.Repeat("a", maxRemoteTextBytes)
	update(t, m, key("z"))
	if len(m.remoteTextInput) != maxRemoteTextBytes {
		t.Fatalf("text limit exceeded: %d", len(m.remoteTextInput))
	}
}

func TestRemoteTextDirectUsesDistinctRokuKeysInOrder(t *testing.T) {
	m, r := newTextRokuModel(t)
	update(t, m, key("k"))
	update(t, m, key("t"))
	if cmd := update(t, m, key("ctrl+d")); cmd != nil || !m.remoteTextDirect {
		t.Fatalf("explicit direct mode did not activate: direct=%t cmd=%t", m.remoteTextDirect, cmd != nil)
	}
	first := update(t, m, key("é"))
	update(t, m, key("backspace"))
	update(t, m, key("enter"))
	if first == nil || len(r.calls) != 0 {
		t.Fatalf("direct actions were not queued in order: cmd=%t calls=%v", first != nil, r.calls)
	}
	cmd := first
	for cmd != nil {
		msg := cmd()
		cmd = update(t, m, msg)
	}
	want := []string{"text", "text_backspace", "text_submit"}
	if len(r.calls) != len(want) {
		t.Fatalf("direct calls=%v args=%v", r.calls, r.args)
	}
	for i := range want {
		if r.calls[i] != want[i] {
			t.Fatalf("direct calls=%v want=%v", r.calls, want)
		}
	}
	if r.args[0] != "é" || r.args[1] != "" || r.args[2] != "" {
		t.Fatalf("direct args=%q", r.args)
	}
}

func TestRemoteTextDirectUnavailableForIMEOnlyAndroid(t *testing.T) {
	m, r := newTextRokuModel(t)
	r.extra = []remote.Command{remote.CmdText}
	m.remoteCaps = &remote.Caps{Commands: []remote.Command{remote.CmdText}, TextInput: true}
	update(t, m, key("k"))
	update(t, m, key("t"))
	update(t, m, key("ctrl+d"))
	if m.remoteTextDirect {
		t.Fatal("IME batch-only device incorrectly entered direct mode")
	}
	if m.notice == "" {
		t.Fatal("missing explanation for unavailable direct mode")
	}
}

func TestRemoteTextDirectFailureDoesNotRetryOrFallThroughToMouse(t *testing.T) {
	m, r := newTextRokuModel(t)
	r.err = fmt.Errorf("synthetic ambiguous timeout; must not be shown")
	update(t, m, key("k"))
	update(t, m, key("t"))
	update(t, m, key("ctrl+d"))
	cmd := update(t, m, key("x"))
	if cmd == nil {
		t.Fatal("direct text did not start")
	}
	msg := cmd()
	update(t, m, msg)
	if len(r.calls) != 1 || r.calls[0] != "text" {
		t.Fatalf("ambiguous text action was retried or continued: %v", r.calls)
	}
	if strings.Contains(m.notice, "synthetic") {
		t.Fatalf("raw transport error leaked to notice: %q", m.notice)
	}
	before := len(r.calls)
	update(t, m, tuiMouseMsg{X: 5, Y: 5, Action: tuiMousePress, Button: tuiMouseLeft})
	if len(r.calls) != before {
		t.Fatalf("mouse fell through text mode: %v", r.calls)
	}
}

func TestRemoteTextDirectCancelDropsQueuedActionsAndInvalidatesLateReply(t *testing.T) {
	m, r := newTextRokuModel(t)
	update(t, m, key("k"))
	update(t, m, key("t"))
	update(t, m, key("ctrl+d"))
	cmd := update(t, m, key("x"))
	update(t, m, key("backspace"))
	if cmd == nil || len(m.remoteTextQueue) != 2 {
		t.Fatalf("direct actions were not staged serially: cmd=%t queue=%v", cmd != nil, m.remoteTextQueue)
	}
	update(t, m, key("esc"))
	if m.remoteTextOpen || m.remoteTextDirect || len(m.remoteTextQueue) != 0 {
		t.Fatalf("Escape did not discard direct mode queue: open=%t direct=%t queue=%v", m.remoteTextOpen, m.remoteTextDirect, m.remoteTextQueue)
	}
	update(t, m, cmd()) // stale/cancelled completion must not restart the queue
	if len(r.calls) != 0 || m.remoteTextBusy {
		t.Fatalf("cancelled/stale text completion reached device or revived queue: calls=%v busy=%t", r.calls, m.remoteTextBusy)
	}
}

func TestRemoteTextBatchFailureDoesNotLogPayloadOrRetry(t *testing.T) {
	m, r := newTextRokuModel(t)
	r.err = fmt.Errorf("synthetic failure echoed private-ñ-text")
	var logs []string
	m.debugf = func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	update(t, m, key("k"))
	update(t, m, key("t"))
	update(t, m, key("private-ñ-text"))
	cmd := update(t, m, key("enter"))
	if cmd == nil {
		t.Fatal("batch text did not dispatch")
	}
	update(t, m, cmd())
	if len(r.calls) != 1 || r.calls[0] != "text" {
		t.Fatalf("batch was retried: %v", r.calls)
	}
	if strings.Contains(strings.Join(logs, " "), "private-ñ-text") || strings.Contains(m.remoteErr, "private-ñ-text") || strings.Contains(m.notice, "private-ñ-text") {
		t.Fatalf("text payload leaked to UI/log: logs=%v err=%q notice=%q", logs, m.remoteErr, m.notice)
	}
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
	if view := renderString(m); !strings.Contains(stripANSI(view), "texto (edición local): pa9") {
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

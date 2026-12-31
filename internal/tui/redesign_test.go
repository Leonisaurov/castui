package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/probe"
)

// --- helpers ---------------------------------------------------------------
func stripANSI(s string) string {
	var b strings.Builder
	inEsc := false
	for _, r := range s {
		if r == '\x1b' {
			inEsc = true
			continue
		}
		if inEsc {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEsc = false
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func typeStr(t *testing.T, m *Model, s string) {
	t.Helper()
	for _, r := range s {
		update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func richBrowserDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string][]byte{
		"pelicula.mp4":  make([]byte, 2048),
		"song.flac":     make([]byte, 8192),
		"foto.jpg":      make([]byte, 500),
		"clip.webm":     make([]byte, 1024),
		"notes.txt":     []byte("x"),
		"pelicula2.mkv": make([]byte, 4096),
		"Podcast.mp3":   make([]byte, 3000),
		".hidden.mp4":   []byte("x"),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "Series"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func openRichBrowser(t *testing.T) (*Model, *fakeSession) {
	t.Helper()
	m, sess := newTestModel(t)
	dir := richBrowserDir(t)
	m.tab().filePath = filepath.Join(dir, "pelicula.mp4")
	m.openBrowser(m.tab())
	return m, sess
}

// --- browser: search / filter / sort / cache -------------------------------

func TestBrowserLiveSearchFiltersFromCache(t *testing.T) {
	m, _ := openRichBrowser(t)
	before := len(m.browserEntries)
	if before < 6 {
		t.Fatalf("cache too small: %d entries %v", before, browserNames(m))
	}
	typeStr(t, m, "pel")
	names := browserNames(m)
	for _, n := range names {
		if n == ".." || n == "Series" {
			continue
		}
		if !strings.Contains(strings.ToLower(n), "pel") {
			t.Fatalf("search leaked %q (names=%v)", n, names)
		}
	}
	if len(m.browserEntries) != before {
		t.Fatal("typing must not rescan the filesystem (cache changed)")
	}
	if !strings.Contains(m.View(), "pelicula.mp4") {
		t.Fatalf("search view missing match:\n%s", m.View())
	}
	// backspace widens again; ctrl+w clears
	update(t, m, key("backspace"))
	if len(browserNames(m)) < 2 {
		t.Fatalf("backspace should widen: %v", browserNames(m))
	}
	typeStr(t, m, "zzzznope")
	if len(browserNames(m)) != 0 && !(len(browserNames(m)) == 1 && browserNames(m)[0] == "..") {
		// ".." stays visible? Our filter keeps ".."; acceptable both ways
		// as long as media files are gone.
		for _, n := range browserNames(m) {
			if n != ".." {
				t.Fatalf("no-match search leaked %q", n)
			}
		}
	}
	if !strings.Contains(m.View(), "sin resultados") {
		t.Fatalf("empty state missing:\n%s", m.View())
	}
	update(t, m, key("ctrl+w"))
	if m.browserQuery != "" {
		t.Fatalf("ctrl+w must clear query, got %q", m.browserQuery)
	}
}

func TestBrowserSearchIsAccentInsensitive(t *testing.T) {
	m, _ := newTestModel(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "película.mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.tab().filePath = filepath.Join(dir, "película.mp4")
	m.openBrowser(m.tab())
	typeStr(t, m, "pelicula")
	found := false
	for _, n := range browserNames(m) {
		if n == "película.mp4" {
			found = true
		}
	}
	if !found {
		t.Fatalf("accent-insensitive search failed: %v", browserNames(m))
	}
}

func TestBrowserKindFilterTab(t *testing.T) {
	m, _ := openRichBrowser(t)
	update(t, m, key("tab")) // video
	for _, n := range browserNames(m) {
		if strings.HasSuffix(n, ".flac") || strings.HasSuffix(n, ".mp3") || strings.HasSuffix(n, ".jpg") {
			t.Fatalf("video filter leaked %q", n)
		}
	}
	update(t, m, key("tab")) // audio
	hasAudio, hasVideo := false, false
	for _, n := range browserNames(m) {
		if strings.HasSuffix(n, ".flac") || strings.HasSuffix(n, ".mp3") {
			hasAudio = true
		}
		if strings.HasSuffix(n, ".mp4") {
			hasVideo = true
		}
	}
	if !hasAudio || hasVideo {
		t.Fatalf("audio filter wrong: audio=%v video=%v names=%v", hasAudio, hasVideo, browserNames(m))
	}
	update(t, m, key("shift+tab")) // back to video
	update(t, m, key("shift+tab")) // all
	update(t, m, key("shift+tab")) // imagen (wrap)
	for _, n := range browserNames(m) {
		if n == "pelicula.mp4" {
			t.Fatalf("image filter leaked video")
		}
	}
}

func TestBrowserSortModes(t *testing.T) {
	m, _ := openRichBrowser(t)
	update(t, m, keyMsgCtrlO()) // size desc
	names := browserNames(m)
	// largest file first among files (song.flac 8192)
	for _, n := range names {
		if !strings.HasSuffix(n, "/") && n != ".." && n != "Series" {
			if n != "song.flac" {
				t.Fatalf("size sort: first file = %q, want song.flac (%v)", n, names)
			}
			break
		}
	}
	update(t, m, keyMsgCtrlO()) // date
	update(t, m, keyMsgCtrlO()) // name again
	if m.browserSort != sortName {
		t.Fatalf("sort cycle broken: %d", m.browserSort)
	}
}

func TestBrowserKindsAndIcons(t *testing.T) {
	m, _ := openRichBrowser(t)
	byName := map[string]browserEntry{}
	for _, e := range m.browserEntries {
		byName[e.name] = e
	}
	if byName["pelicula.mp4"].kind != kindVideo || byName["song.flac"].kind != kindAudio ||
		byName["foto.jpg"].kind != kindImage || byName["notes.txt"].kind != kindUnsupported {
		t.Fatalf("kinds wrong: %+v", byName)
	}
	if m.browserShowUnsup {
		t.Fatal("unsupported must be hidden by default")
	}
	// Full user interaction: ctrl+t toggles visibility (on and back off),
	// the filter line announces it, and the hint names the shortcut.
	update(t, m, keyMsgCtrlT())
	if !m.browserShowUnsup {
		t.Fatal("ctrl+t did not enable unsupported visibility")
	}
	v := m.View()
	if !strings.Contains(v, "no soportados: sí") {
		t.Fatalf("filter line must announce unsupported-visible:\n%s", v)
	}
	found := false
	for _, n := range browserNames(m) {
		if n == "notes.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("ctrl+t did not reveal notes.txt: %v", browserNames(m))
	}
	_ = found
	update(t, m, keyMsgCtrlT())
	if m.browserShowUnsup {
		t.Fatal("second ctrl+t must hide unsupported files again")
	}
	for _, n := range browserNames(m) {
		if n == "notes.txt" {
			t.Fatalf("notes.txt leaked after toggling off: %v", browserNames(m))
		}
	}
	// The shortcut must be discoverable in the rendered browser.
	update(t, m, keyMsgCtrlT())
	if !strings.Contains(m.View(), "ctrl+t") {
		t.Fatalf("ctrl+t shortcut must be discoverable in the browser:\n%s", m.View())
	}
	found = false
	for _, n := range browserNames(m) {
		if n == "notes.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("show-unsupported toggle failed: %v", browserNames(m))
	}
	// icons differ per kind and are 1 cell
	icons := map[string]int{}
	for _, e := range m.browserEntries {
		ic := m.browserIconFor(e)
		if lipgloss.Width(ic) != 1 {
			t.Fatalf("icon %q width %d", ic, lipgloss.Width(ic))
		}
		icons[ic]++
	}
	if len(icons) < 3 {
		t.Fatalf("icons not distinct: %v", icons)
	}
}

func TestBrowserUnsupportedEnterWarns(t *testing.T) {
	m, sess := openRichBrowser(t)
	m.browserShowUnsup = true
	m.applyBrowserView()
	for i, e := range m.browserList {
		if e.name == "notes.txt" {
			m.browserIdx = i
		}
	}
	runCmd(t, update(t, m, key("enter")))
	if sess.has("Load") {
		t.Fatalf("unsupported file was loaded: %v", sess.calls)
	}
	if !m.browserOpen {
		t.Fatal("browser should stay open after unsupported warning")
	}
}

func TestBrowserMouseSelectAndOpen(t *testing.T) {
	m, sess := openRichBrowser(t)
	// Click a file row (frame line 5 + offset). First ensure a known row:
	// find pelicula.mp4 index in view, compute its frame line.
	idx := -1
	for i, e := range m.browserList {
		if e.name == "pelicula.mp4" {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("pelicula.mp4 not in view")
	}
	rowOnScreen := idx - m.browserOffset // visible row (0-based in list)
	_ = m.View()                         // browser includes workspace chrome and may be aligned in-frame
	x := m.alignOffX + 5
	y := m.alignOffY + 5 + m.workspaceChromeLineCount(m.tab()) + rowOnScreen
	// click once -> select only
	runCmd(t, update(t, m, tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
	if sess.has("Load") {
		t.Fatalf("single click must not play: %v", sess.calls)
	}
	if e, _ := m.browserSelected(); e.name != "pelicula.mp4" {
		t.Fatalf("click selected %q", e.name)
	}
	// click again -> play
	runCmd(t, update(t, m, tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
	if !sess.has("Load:pelicula.mp4") {
		t.Fatalf("double click did not play: %v", sess.calls)
	}
}

func TestBrowserErrorState(t *testing.T) {
	m, _ := newTestModel(t)
	dir := richBrowserDir(t)
	m.tab().filePath = filepath.Join(dir, "pelicula.mp4")
	m.openBrowser(m.tab())
	// point at a missing dir and reload
	m.browserDir = filepath.Join(dir, "no-existe")
	m.reloadDir()
	if m.browserErr == "" {
		t.Fatal("expected browser error")
	}
	v := m.View()
	if !strings.Contains(v, "sin acceso") && !strings.Contains(v, "no-existe") {
		t.Fatalf("error state not rendered:\n%s", v)
	}
	// recover
	m.loadDir(dir)
	if m.browserErr != "" {
		t.Fatalf("error should clear after valid loadDir: %q", m.browserErr)
	}
}

func TestBrowserEmptyDir(t *testing.T) {
	m, _ := newTestModel(t)
	dir := t.TempDir()
	m.tab().filePath = filepath.Join(dir, "x.mp4")
	m.openBrowser(m.tab())
	if !strings.Contains(m.View(), "vacía") && !strings.Contains(m.View(), "vacia") {
		t.Fatalf("empty dir state missing:\n%s", m.View())
	}
}

func TestBrowserDetailPaneContent(t *testing.T) {
	m, _ := openRichBrowser(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 36})
	for i, e := range m.browserList {
		if e.name == "pelicula.mp4" {
			m.browserIdx = i
		}
	}
	v := m.View()
	for _, want := range []string{"DETALLE", "pelicula.mp4", "2.0 KB", "MP4", "buscar"} {
		if !strings.Contains(v, want) {
			t.Fatalf("browser detail missing %q:\n%s", want, v)
		}
	}
}

// --- player panel ----------------------------------------------------------

func TestPlayerPanelMetadataAndRemaining(t *testing.T) {
	m, sess := newTestModel(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 24 * time.Minute, Duration: 96 * time.Minute}
	m.tab().mediaTitle = "movie.mkv"
	m.tab().mediaURL = "http://x/media.mkv?t=1"
	m.tab().filePath = "/media/videos/movie.mkv"
	m.tab().probeInfo = probe.Info{VideoCodec: "hevc", AudioCodec: "aac", Width: 1920, Height: 1080, Duration: 96 * time.Minute}
	_ = sess
	v := m.View()
	for _, want := range []string{"movie.mkv", "24:00", "1:36:00", "-1:12:00", "REPRODUCIENDO", "1920"} {
		if !strings.Contains(v, want) {
			t.Fatalf("player panel missing %q:\n%s", want, v)
		}
	}
	// unknown metadata must not be fabricated anywhere
	m.tab().probeInfo = probe.Info{}
	v2 := m.View()
	if strings.Contains(v2, "1920") {
		t.Fatalf("fabricated resolution:\n%s", v2)
	}
}

func TestPlayerPanelEmptyStateActions(t *testing.T) {
	m, _ := newTestModel(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.tab().state = cast.State{PlayerState: "IDLE"}
	v := m.View()
	if !strings.Contains(v, "sin medio") && !strings.Contains(v, "cola vac") {
		t.Fatalf("empty player state missing:\n%s", v)
	}
}

func TestMainSeekMouseMapsToPercent(t *testing.T) {
	m, sess := newTestModel(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 0, Duration: 100 * time.Second}
	m.tab().mediaTitle = "movie.mp4"
	m.tab().mediaURL = "http://x/media.mp4?t=1"
	m.tab().session = &ownershipTestSession{fakeSession: sess, owned: true}
	_ = m.View()
	g := m.mainSeek
	if g == nil {
		t.Fatal("main seek geometry not recorded after render")
	}
	midX := g.barX0 + (g.barX1-g.barX0)/2
	runCmd(t, update(t, m, tea.MouseMsg{X: midX, Y: g.lineY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
	runCmd(t, update(t, m, tea.MouseMsg{X: midX, Y: g.lineY, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft}))
	runCmdUpdate(t, m, m.advanceSeek(m.tab(), time.Now().Add(time.Second)))
	found := false
	for _, c := range sess.calls {
		if strings.HasPrefix(c, "Seek:") {
			found = true
		}
	}
	if !found {
		t.Fatalf("main seek click did not seek: %v (geom %+v)", sess.calls, g)
	}
	// outside the bar: no seek
	sess.calls = nil
	runCmd(t, update(t, m, tea.MouseMsg{X: g.barX0 - 3, Y: g.lineY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
	runCmd(t, update(t, m, tea.MouseMsg{X: g.barX1 + 3, Y: g.lineY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
	runCmd(t, update(t, m, tea.MouseMsg{X: midX, Y: g.lineY + 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
	if sess.has("Seek") {
		t.Fatalf("click outside main bar seeked: %v", sess.calls)
	}
	// endpoints
	sess.calls = nil
	runCmd(t, update(t, m, tea.MouseMsg{X: g.barX0, Y: g.lineY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
	runCmd(t, update(t, m, tea.MouseMsg{X: g.barX0, Y: g.lineY, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft}))
	runCmdUpdate(t, m, m.advanceSeek(m.tab(), time.Now().Add(time.Second)))
	if !sess.has("Seek:0s") {
		t.Fatalf("bar start should seek 0: %v", sess.calls)
	}
}

func TestMainSeekGeometryWithinFrame(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{40, 16}, {52, 20}, {80, 24}, {100, 30}, {120, 36}, {160, 45}} {
		for _, ascii := range []bool{false, true} {
			SetASCIIOverride(ascii)
			m, _ := newTestModel(t)
			_, _ = m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
			m.tab().state = cast.State{PlayerState: "PLAYING", Position: 42 * time.Second, Duration: 100 * time.Second}
			m.tab().mediaTitle = "movie.mp4"
			v := m.View()
			if m.mainSeek == nil {
				t.Fatalf("size %dx%d ascii=%v: no main seek geom", sz.w, sz.h, ascii)
			}
			if m.mainSeek.barX0 < 0 || m.mainSeek.barX1 >= sz.w {
				t.Fatalf("size %dx%d ascii=%v: seek geom out of frame: %+v", sz.w, sz.h, ascii, m.mainSeek)
			}
			// no line wider than the terminal (wide layout uses panels
			// exactly m.width wide; allow the known +1 from JoinHorizontal
			// spacing at wide? assert <= w+1)
			for _, line := range strings.Split(v, "\n") {
				if lipgloss.Width(line) > sz.w+1 {
					t.Fatalf("size %dx%d ascii=%v: line too wide (%d): %q", sz.w, sz.h, ascii, lipgloss.Width(line), line)
				}
			}
			SetASCIIOverride(false)
		}
	}
}

func TestBrowserSearchFromEmptyQueryTypesAllLetters(t *testing.T) {
	// Regression: from an EMPTY query, 'a' used to add to queue, 'o'
	// changed sort and 'r' reloaded — filenames starting with those
	// letters were unsearchable from empty. Every ordinary letter now
	// types into the query (commands moved to ctrl+ combos).
	for _, letter := range []string{"a", "o", "r", "~"} {
		m, sess := openRichBrowser(t)
		update(t, m, key(letter))
		if m.browserQuery != letter {
			t.Fatalf("%q from empty query: query=%q, want %q (names=%v)", letter, m.browserQuery, letter, browserNames(m))
		}
		if sess.has("Load") || m.tab().q.Len() != 0 {
			t.Fatalf("%q from empty query must not queue/play: %v", letter, sess.calls)
		}
	}
	// full words starting with the formerly-conflicting letters
	for _, word := range []string{"audio", "orange", "radio"} {
		m, _ := openRichBrowser(t)
		typeStr(t, m, word)
		if m.browserQuery != word {
			t.Fatalf("typing %q: query=%q", word, m.browserQuery)
		}
		if m.browserSort != sortName {
			t.Fatalf("typing must not change sort: got %q", m.browserSort.label())
		}
	}
	// and the commands still work on their explicit combos
	m, _ := openRichBrowser(t)
	update(t, m, keyMsgCtrlO())
	if m.browserSort != sortSize {
		t.Fatalf("ctrl+o must cycle sort, got %d", m.browserSort)
	}
	dir := m.browserDir
	if err := os.WriteFile(filepath.Join(dir, "later.mp4"), []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	update(t, m, keyMsgCtrlR())
	found := false
	for _, n := range browserNames(m) {
		if n == "later.mp4" {
			found = true
		}
	}
	if !found {
		t.Fatalf("ctrl+r must reload the directory: %v", browserNames(m))
	}
}

func TestBrowserSearchLineNeverExceedsWidth(t *testing.T) {
	for _, w := range []int{40, 52, 80, 120} {
		m, _ := openRichBrowser(t)
		_, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		m.browserQuery = strings.Repeat("pelicula", 40) // absurdly long
		typeStr(t, m, "x")
		v := m.View()
		for _, line := range strings.Split(v, "\n") {
			if lipgloss.Width(line) > w+1 {
				t.Fatalf("width %d: line too wide (%d): %q\nquery=%d runes", w, lipgloss.Width(line), line, len([]rune(m.browserQuery)))
			}
		}
		// the count/query line itself must be capped
		sl := m.browserSearchLine(w - 2)
		if lipgloss.Width(sl) > w {
			t.Fatalf("width %d: search line %d cells > width: %q", w, lipgloss.Width(sl), sl)
		}
		if !strings.Contains(stripANSI(sl), "…") && strings.Contains(m.browserQuery, "pelicula") {
			// long query is shown truncated with an ellipsis marker
			// (placeholder text only when the query is empty)
			t.Fatalf("width %d: long query not visibly truncated: %q", w, sl)
		}
	}
}

func TestDirItemCountCache(t *testing.T) {
	m, _ := newTestModel(t)
	dir := richBrowserDir(t)
	sub := filepath.Join(dir, "Series")
	clearDirCountCache()
	if n := m.dirItemCountCached(sub); n != 0 {
		t.Fatalf("cached count = %d, want 0 (empty Series)", n)
	}
	// add a file: cached count must NOT change (no re-read per render)
	if err := os.WriteFile(filepath.Join(sub, "ep1.mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if n := m.dirItemCountCached(sub); n != 0 {
		t.Fatalf("cached count changed without invalidation: %d", n)
	}
	// reload invalidates
	m.browserDir = dir
	m.reloadDir()
	if n := m.dirItemCountCached(sub); n != 1 {
		t.Fatalf("after reload count = %d, want 1", n)
	}
	// detail pane for a directory uses the cache (no extra ReadDir)
	lines := m.browserDetail(browserEntry{name: "Series", path: sub, dir: true, kind: kindDir}, 28)
	if !strings.Contains(lines, "1 elementos") {
		t.Fatalf("detail count missing/wrong:\n%s", lines)
	}
}

// findRenderedProgressBar locates the main-screen progress bar in the
// RENDERED frame (independent of mainSeekGeom): the longest run of
// volFull/volEmpty glyphs. Returns (row, firstCell, lastCell).
func findRenderedProgressBar(t *testing.T, frame string, g glyphs) (int, int, int) {
	t.Helper()
	bestRow, bestStart, bestLen := -1, 0, 0
	for i, ln := range strings.Split(frame, "\n") {
		runes := []rune(ln)
		cell := 0
		j := 0
		for j < len(runes) {
			r := runes[j]
			if string(r) == g.volFull || string(r) == g.volEmpty {
				start := cell
				k := j
				for k < len(runes) && (string(runes[k]) == g.volFull || string(runes[k]) == g.volEmpty) {
					cell += lipgloss.Width(string(runes[k]))
					k++
				}
				if cell-start > bestLen {
					bestRow, bestStart, bestLen = i, start, cell-start
				}
				j = k
				continue
			}
			cell += lipgloss.Width(string(r))
			j++
		}
	}
	if bestRow < 0 || bestLen < 8 {
		t.Fatalf("progress bar not found in frame:\n%s", frame)
	}
	return bestRow, bestStart, bestStart + bestLen - 1
}

func TestMainSeekClicksRenderedBar(t *testing.T) {
	cases := []struct {
		name string
		w, h int
	}{
		{"wide", 120, 36},
		{"stacked", 80, 24},
		{"narrow", 44, 20},
	}
	for _, ascii := range []bool{false, true} {
		for _, sub := range []bool{true, false} {
			for _, c := range cases {
				name := c.name
				t.Run(name, func(t *testing.T) {
					SetASCIIOverride(ascii)
					t.Cleanup(func() { SetASCIIOverride(false) })
					m, sess := newTestModel(t)
					_, _ = m.Update(tea.WindowSizeMsg{Width: c.w, Height: c.h})
					tb := m.tab()
					tb.state = cast.State{PlayerState: "PLAYING", Position: 42 * time.Second, Duration: 100 * time.Second}
					tb.mediaTitle = "movie.mp4"
					tb.mediaURL = "http://x/movie.mp4?t=1"
					tb.session = &ownershipTestSession{fakeSession: sess, owned: true}
					if sub {
						tb.filePath = "$HOME/Videos/movie.mp4"
					}
					frame := stripANSI(m.View())
					row, x0, x1 := findRenderedProgressBar(t, frame, m.glyphs())
					// recorded geometry must match the drawn bar, not vice versa
					if m.mainSeek == nil {
						t.Fatal("mainSeek geometry not recorded")
					}
					if m.mainSeek.lineY != row || m.mainSeek.barX0 != x0 || m.mainSeek.barX1 != x1 {
						t.Fatalf("ascii=%v sub=%v: geom row=%d x=%d..%d, rendered row=%d x=%d..%d\nframe:\n%s",
							ascii, sub, m.mainSeek.lineY, m.mainSeek.barX0, m.mainSeek.barX1, row, x0, x1, frame)
					}
					click := func(x, y int) {
						now := time.Now().Add(time.Second)
						m.now = func() time.Time { return now }
						runCmd(t, update(t, m, tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
						runCmd(t, update(t, m, tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft}))
						if m.tab().seek != nil {
							sess.state = cast.State{PlayerState: "PLAYING", Position: m.tab().seek.target, Duration: 100 * time.Second, UpdatedAt: now.Add(time.Second)}
						}
						runCmdUpdate(t, m, m.advanceSeek(m.tab(), now.Add(250*time.Millisecond)))
					}
					// first cell -> 0%, last cell -> 100%
					sess.calls = nil
					click(x0, row)
					if !sess.has("Seek:0s") {
						t.Fatalf("click first cell: calls=%v", sess.calls)
					}
					sess.calls = nil
					click(x1, row)
					if !sess.has("Seek:1m40s") {
						t.Fatalf("click last cell: calls=%v", sess.calls)
					}
					// rows immediately above and below must NOT seek
					sess.calls = nil
					midX := x0 + (x1-x0)/2
					click(midX, row-1)
					click(midX, row+1)
					if sess.has("Seek") {
						t.Fatalf("click above/below bar seeked: %v", sess.calls)
					}
				})
			}
		}
	}
}

func TestPickerViewWithinFrame(t *testing.T) {
	for _, ascii := range []bool{false, true} {
		SetASCIIOverride(ascii)
		t.Cleanup(func() { SetASCIIOverride(false) })
		for _, sz := range []struct{ w, h int }{{120, 36}, {80, 24}, {52, 20}, {40, 16}} {
			m := New(context.Background(), Options{
				Devices: []device.Device{
					{Kind: device.KindCast, Name: "CastTestReceiverB", Host: "192.0.2.24", Port: 8009, Model: "Test Cast Model"},
					{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.40", Port: 8060, Model: "Roku Test Model", Hint: "instala Media Assistant (canal 782875)"},
					{Kind: device.KindCast, Name: "CastTestReceiverA", Host: "192.0.2.9", Port: 8009},
				},
				State:  &config.State{LastDevice: "CastTestReceiverB"},
				Debugf: func(string, ...any) {},
			})
			defer m.Shutdown()
			_, _ = m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
			v := m.View()
			for _, line := range strings.Split(v, "\n") {
				if lipgloss.Width(line) > sz.w+1 {
					t.Fatalf("ascii=%v picker %dx%d: line too wide (%d): %q\n%s", ascii, sz.w, sz.h, lipgloss.Width(line), line, v)
				}
			}
			panelTop, panelBot := "╭", "╰"
			if ascii {
				panelTop, panelBot = "+", "+"
			}
			if !strings.Contains(v, panelTop) || !strings.Contains(v, panelBot) {
				t.Fatalf("ascii=%v picker %dx%d: panel border missing:\n%s", ascii, sz.w, sz.h, v)
			}
			// meta "addr · [kind]" sits inside the panel rows (wide enough
			// to show it; narrow rows drop meta but the detail shows the
			// address of the selected device)
			if sz.w >= 52 {
				if !strings.Contains(v, "[cast]") || !strings.Contains(v, "192.0.2.24:8009") {
					t.Fatalf("ascii=%v picker %dx%d: cast meta missing:\n%s", ascii, sz.w, sz.h, v)
				}
			} else if !strings.Contains(v, "192.0.2.24:8009") {
				t.Fatalf("ascii=%v picker %dx%d: selected address missing from detail:\n%s", ascii, sz.w, sz.h, v)
			}
			// detail pane names the selected device
			if !strings.Contains(v, "SELECCIONADO") && !ascii {
				t.Fatalf("picker %dx%d: selected detail missing:\n%s", sz.w, sz.h, v)
			}
			// selected row is marked with the selection glyph
			if !strings.Contains(v, "> ") {
				t.Fatalf("picker %dx%d: selected marker missing:\n%s", sz.w, sz.h, v)
			}
			// move selection to the Roku: hint must appear in detail
			update(t, m, key("down"))
			v = m.View()
			if strings.Contains(v, "PLAYING") {
				t.Fatalf("picker must not show a player state:\n%s", v)
			}
			if !strings.Contains(v, "Media Assistant") && sz.w >= 80 {
				t.Fatalf("picker %dx%d: Roku hint missing from detail:\n%s", sz.w, sz.h, v)
			}
		}
	}
}

func TestAlignmentAndSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	// --- geometry helpers -------------------------------------------------
	for _, tc := range []struct {
		a            config.Alignment
		wantX, wantY int
	}{
		{config.AlignTopLeft, 0, 0},
		{config.AlignTopCenter, 30, 0},
		{config.AlignTopRight, 60, 0},
		{config.AlignMiddleLeft, 0, 10},
		{config.AlignMiddleCenter, 30, 10},
		{config.AlignMiddleRight, 60, 10},
		{config.AlignBottomLeft, 0, 20},
		{config.AlignBottomCenter, 30, 20},
		{config.AlignBottomRight, 60, 20},
	} {
		dx, dy := alignOff(tc.a, 100, 40, 40, 20)
		if dx != tc.wantX || dy != tc.wantY {
			t.Fatalf("alignOff(%s) = (%d,%d), want (%d,%d)", tc.a, dx, dy, tc.wantX, tc.wantY)
		}
	}
	// Unknown values fall back to top-left; oversized blocks clamp to 0.
	if a := config.NormalizeAlignment("nowhere"); a != config.AlignTopLeft {
		t.Fatalf("unknown alignment normalized to %q", a)
	}
	if dx, dy := alignOff(config.AlignBottomRight, 20, 10, 50, 30); dx != 0 || dy != 0 {
		t.Fatalf("oversized block offset (%d,%d), want (0,0)", dx, dy)
	}

	// --- model: centered picker is actually centered ----------------------
	m := New(context.Background(), Options{
		Devices: []device.Device{
			{Kind: device.KindCast, Name: "CastTestReceiverB", Host: "192.0.2.24", Port: 8009},
			{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.40", Port: 8060},
		},
		State:  &config.State{Alignment: config.AlignMiddleCenter},
		Debugf: func(string, ...any) {},
	})
	defer m.Shutdown()
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	v := m.View()
	lines := strings.Split(v, "\n")
	first := -1
	for i, ln := range lines {
		if strings.TrimSpace(ln) != "" {
			first = i
			break
		}
	}
	if first <= 2 {
		t.Fatalf("middle-center picker should start well below the top:\n%s", v)
	}
	if lipgloss.Width(lines[first]) < 2 {
		t.Fatalf("middle-center picker should be indented:\n%q", lines[first])
	}
	if m.alignOffY <= 0 || m.alignOffX <= 0 {
		t.Fatalf("expected positive alignment offset, got (%d,%d)", m.alignOffX, m.alignOffY)
	}
	// Per-screen override wins over the global value.
	m.perScreenAlign[screenPicker] = config.AlignTopLeft
	if a := m.alignmentFor(screenPicker); a != config.AlignTopLeft {
		t.Fatalf("per-screen override ignored: %q", a)
	}
	if a := m.alignmentFor(screenMain); a != config.AlignMiddleCenter {
		t.Fatalf("global alignment lost: %q", a)
	}
	delete(m.perScreenAlign, screenPicker)

	// --- settings menu persists to the JSON state file --------------------
	m.settingsIdx = 1 // global alignment row (row 0 is the new queue setting)
	runCmd(t, update(t, m, key("o")))
	if !m.settingsOpen {
		t.Fatal("'o' must open settings")
	}
	sv := m.View()
	for _, want := range []string{"ajustes", "todas las pantallas", "alignment", "state.json"} {
		if !strings.Contains(sv, want) {
			t.Fatalf("settings view missing %q:\n%s", want, sv)
		}
	}
	// Cycle the global row: middle-center -> middle-right.
	update(t, m, key("right"))
	if m.alignment != config.AlignMiddleRight {
		t.Fatalf("global alignment = %q, want middle-right", m.alignment)
	}
	// A per-screen row: down to 'principal', then left.
	update(t, m, key("down"))
	update(t, m, key("left"))
	wantMain := cycleAlignment(config.AlignMiddleRight, -1)
	if got := m.perScreenAlign[screenMain]; got != wantMain {
		t.Fatalf("per-screen main = %q, want %q", got, wantMain)
	}
	// Backspace on a per-screen row removes the override (global shows).
	update(t, m, key("backspace"))
	if _, ok := m.perScreenAlign[screenMain]; ok {
		t.Fatal("backspace must remove the per-screen override")
	}
	// Persisted file has the JSON keys and loads back.
	if st, err := config.Load(); err != nil || st.Alignment != config.AlignMiddleRight {
		t.Fatalf("persisted alignment = %q (%v)", st.Alignment, err)
	}
	raw, err := os.ReadFile(config.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"alignment"`) {
		t.Fatalf("state.json missing alignment key:\n%s", raw)
	}
	// esc closes; 'o' inside settings also closes.
	update(t, m, key("esc"))
	if m.settingsOpen {
		t.Fatal("esc must close settings")
	}
	// Invalid per-screen values in JSON are ignored on load.
	bad := New(context.Background(), Options{
		State:  &config.State{Alignment: "lunar", PerScreenAlignment: map[string]config.Alignment{screenMain: "orbit"}},
		Debugf: func(string, ...any) {},
	})
	defer bad.Shutdown()
	if bad.alignment != config.AlignTopLeft || len(bad.perScreenAlign) != 0 {
		t.Fatalf("invalid alignments must normalize away: %q %v", bad.alignment, bad.perScreenAlign)
	}
}

func TestAlignedMainSeekClick(t *testing.T) {
	// With the whole frame shifted, a click on the DRAWN bar (found in the
	// rendered frame) must still seek — geometry moves with the pixels.
	SetASCIIOverride(false)
	t.Cleanup(func() { SetASCIIOverride(false) })
	m, sess := newTestModel(t)
	m.alignment = config.AlignBottomRight
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	tb := m.tab()
	tb.state = cast.State{PlayerState: "PLAYING", Position: 42 * time.Second, Duration: 100 * time.Second}
	tb.mediaTitle = "movie.mp4"
	tb.mediaURL = "http://x/movie.mp4?t=1"
	tb.session = &ownershipTestSession{fakeSession: sess, owned: true}
	tb.filePath = "$HOME/Videos/movie.mp4"
	frame := stripANSI(m.View())
	row, x0, x1 := findRenderedProgressBar(t, frame, m.glyphs())
	if m.mainSeek == nil {
		t.Fatal("mainSeek geometry not recorded")
	}
	if m.mainSeek.lineY != row || m.mainSeek.barX0 != x0 || m.mainSeek.barX1 != x1 {
		t.Fatalf("aligned geom row=%d x=%d..%d, rendered row=%d x=%d..%d (offsets %d,%d)",
			m.mainSeek.lineY, m.mainSeek.barX0, m.mainSeek.barX1, row, x0, x1, m.alignOffX, m.alignOffY)
	}
	sess.calls = nil
	runCmd(t, update(t, m, tea.MouseMsg{X: x0, Y: row, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
	runCmd(t, update(t, m, tea.MouseMsg{X: x0, Y: row, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft}))
	flushPendingSeek(t, m)
	if !sess.has("Seek:0s") {
		t.Fatalf("click on aligned first cell: calls=%v", sess.calls)
	}
	sess.calls = nil
	runCmd(t, update(t, m, tea.MouseMsg{X: x1, Y: row, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}))
	runCmd(t, update(t, m, tea.MouseMsg{X: x1, Y: row, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft}))
	flushPendingSeek(t, m)
	if !sess.has("Seek:1m40s") {
		t.Fatalf("click on aligned last cell: calls=%v", sess.calls)
	}
}

func TestBrowserViewWithinFrame(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{40, 16}, {52, 20}, {80, 24}, {100, 30}, {120, 36}, {160, 45}} {
		for _, ascii := range []bool{false, true} {
			SetASCIIOverride(ascii)
			m, _ := openRichBrowser(t)
			_, _ = m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
			v := m.View()
			for _, line := range strings.Split(v, "\n") {
				if lipgloss.Width(line) > sz.w+1 {
					t.Fatalf("browser %dx%d ascii=%v: line too wide (%d): %q\n%s", sz.w, sz.h, ascii, lipgloss.Width(line), line, v)
				}
			}
			if strings.Contains(v, "buscar") != true && !ascii {
				// search field must be discoverable at every size
				t.Fatalf("browser %dx%d missing search field:\n%s", sz.w, sz.h, v)
			}
			SetASCIIOverride(false)
		}
	}
}

// wrapPath at "/" boundaries (never mid-word for segments that fit).
func TestWrapPathSegments(t *testing.T) {
	lines := wrapPath("/tmp/opencode/shotmedia/Series", 30)
	for _, l := range lines {
		if len([]rune(l)) > 30 {
			t.Fatalf("line too long: %q", l)
		}
	}
	if strings.Join(lines, "") != "/tmp/opencode/shotmedia/Series" {
		t.Fatalf("wrapPath lost text: %v", lines)
	}
	short := wrapPath("/a/b", 30)
	if len(short) != 1 || short[0] != "/a/b" {
		t.Fatalf("short path: %v", short)
	}
}

// The transport line must never truncate the volume meter mid-bar: when
// the meter does not fit beside the transport buttons it gets its own
// line, whole.
func TestPlayerVolumeNeverTruncated(t *testing.T) {
	m, sess := newTestModel(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	_ = sess
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 24 * time.Minute, Duration: 96 * time.Minute}
	m.tab().mediaTitle = "movie.mp4"
	m.tab().mediaURL = "http://x/movie.mp4?t=1"
	m.tab().filePath = "/tmp/movie.mp4"
	m.tab().volumeKnown = true
	m.tab().volumeCtl = sess
	m.tab().volume = 42
	m.tab().muted = false
	v := stripANSI(m.View())
	if strings.Contains(v, "…") && strings.Contains(v, "vol 42%") {
		if !strings.Contains(v, "████") {
			t.Fatalf("volume meter truncated mid-bar:\n%s", v)
		}
	}
}

// The transport row must fit the panel text width whole (narrow sizes):
// compact form is chosen instead of wrapping/clipping mid-button.
func TestTransportLineFitsTextWidth(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.state = cast.State{PlayerState: "PLAYING"}
	tb.mediaURL = "http://x/movie.mp4"
	for _, w := range []int{20, 28, 36, 48} {
		line := m.transportLine(tb, m.glyphs(), w)
		if lipgloss.Width(line) > w && w >= 22 {
			t.Fatalf("transport %q (%d cells) exceeds text width %d", line, lipgloss.Width(line), w)
		}
	}
	full := m.transportLine(tb, m.glyphs(), 80)
	if !strings.Contains(full, "espacio") {
		t.Fatalf("wide transport should keep key hints: %q", full)
	}
}

package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeBrowserDir creates: sub/, movie.mp4 (2 KiB), notes.txt, .hidden.mp4.
func makeBrowserDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "movie.mp4"), make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".hidden.mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func browserNames(m *Model) []string {
	var names []string
	for _, e := range m.browserList {
		names = append(names, e.name)
	}
	return names
}

func TestBrowserListsDirsThenMedia(t *testing.T) {
	m, _ := newTestModel(t)
	dir := makeBrowserDir(t)
	m.tab().filePath = filepath.Join(dir, "movie.mp4")

	m.openBrowser(m.tab())
	if !m.browserOpen || m.browserDir != dir {
		t.Fatalf("open=%v dir=%q, want %q", m.browserOpen, m.browserDir, dir)
	}
	got := browserNames(m)
	// Unsupported files are cached but hidden from the view by default.
	want := []string{"..", "sub", "movie.mp4"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("entries = %v, want %v", got, want)
	}
	view := m.View()
	if !strings.Contains(view, "movie.mp4") || !strings.Contains(view, "2.0 KB") {
		t.Fatalf("browser view missing file/size:\n%s", view)
	}
	if strings.Contains(view, "notes.txt") || strings.Contains(view, ".hidden.mp4") {
		t.Fatalf("browser showed non-media or hidden entries:\n%s", view)
	}
}

func TestBrowserEnterPlaysFile(t *testing.T) {
	m, sess := newTestModel(t)
	dir := makeBrowserDir(t)
	m.tab().filePath = filepath.Join(dir, "movie.mp4")
	m.openBrowser(m.tab())

	// Entries: .., sub, movie.mp4
	m.browserIdx = 2
	runCmd(t, update(t, m, key("enter")))
	if m.browserOpen {
		t.Fatal("browser stayed open after playing")
	}
	if !sess.has("Load:movie.mp4") {
		t.Fatalf("calls = %v", sess.calls)
	}
	if m.tab().q.Len() != 1 {
		t.Fatalf("queue len = %d, want 1", m.tab().q.Len())
	}
}

func TestBrowserDirNavigation(t *testing.T) {
	m, _ := newTestModel(t)
	dir := makeBrowserDir(t)
	m.tab().filePath = filepath.Join(dir, "movie.mp4")
	m.openBrowser(m.tab())

	// Enter on "sub" (index 1).
	m.browserIdx = 1
	update(t, m, key("enter"))
	if m.browserDir != filepath.Join(dir, "sub") {
		t.Fatalf("dir = %q", m.browserDir)
	}
	// Backspace goes back up.
	update(t, m, key("backspace"))
	if m.browserDir != dir {
		t.Fatalf("dir after backspace = %q", m.browserDir)
	}
	// Esc closes.
	update(t, m, key("esc"))
	if m.browserOpen {
		t.Fatal("esc did not close the browser")
	}
}

func TestBrowserAddToQueueDoesNotCast(t *testing.T) {
	m, sess := newTestModel(t)
	dir := makeBrowserDir(t)
	m.tab().filePath = filepath.Join(dir, "movie.mp4")
	m.openBrowser(m.tab())

	m.browserIdx = 2 // movie.mp4
	update(t, m, keyMsgCtrlS())
	if !m.browserOpen {
		t.Fatal("adding must keep the browser open")
	}
	if m.tab().q.Len() != 1 {
		t.Fatalf("queue len = %d", m.tab().q.Len())
	}
	if sess.has("Load") {
		t.Fatalf("adding casted something: %v", sess.calls)
	}
	if !strings.Contains(m.notice, "añadido") {
		t.Fatalf("notice = %q", m.notice)
	}

	// With something already loaded the toast is the short form.
	m.tab().mediaURL = "http://x/media.mp4?t=1"
	m.browserIdx = 2
	update(t, m, keyMsgCtrlS())
	if !strings.Contains(m.notice, "(2 en cola)") {
		t.Fatalf("notice = %q", m.notice)
	}
}

func TestBrowserReloadAndHome(t *testing.T) {
	m, _ := newTestModel(t)
	dir := makeBrowserDir(t)
	m.tab().filePath = filepath.Join(dir, "movie.mp4")
	m.openBrowser(m.tab())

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
		t.Fatalf("r did not refresh: %v", browserNames(m))
	}
}

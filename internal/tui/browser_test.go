package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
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
	view := renderString(m)
	if !strings.Contains(view, "movie.mp4") || !strings.Contains(view, "2.0 KB") {
		t.Fatalf("browser view missing file/size:\n%s", view)
	}
	if strings.Contains(view, "notes.txt") || strings.Contains(view, ".hidden.mp4") {
		t.Fatalf("browser showed non-media or hidden entries:\n%s", view)
	}
}

func TestBrowserSelectionSchedulesPreviewWithoutStartingPlayback(t *testing.T) {
	m, sess := newTestModel(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "photo.png"), artworkPNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "video.mp4"), []byte("video fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.opts.StartDir = dir
	m.openBrowser(m.tab())
	photoIndex := -1
	for i, entry := range m.browserList {
		if entry.name == "photo.png" {
			photoIndex = i
		}
	}
	if photoIndex < 0 {
		t.Fatalf("photo fixture missing from browser: %v", browserNames(m))
	}
	m.browserIdx = photoIndex
	cmd := update(t, m, key("down"))
	if cmd == nil {
		t.Fatal("changing the selected media did not schedule an asynchronous preview")
	}
	if m.tab().q.Len() != 0 || len(sess.calls) != 0 {
		t.Fatalf("preview selection started playback: queue=%d calls=%v", m.tab().q.Len(), sess.calls)
	}
}

func TestInitialBrowseDirPrefersExplicitOrWorkingDirectoryOverPersistedLastDir(t *testing.T) {
	m, _ := newTestModel(t)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	m.lastDir = makeBrowserDir(t)
	if got := m.initialBrowseDir(m.tab()); got != cwd {
		t.Fatalf("default directory = %q, want current working directory %q", got, cwd)
	}

	want := makeBrowserDir(t)
	m.opts.StartDir = want
	if got := m.initialBrowseDir(m.tab()); got != want {
		t.Fatalf("explicit start directory = %q, want %q", got, want)
	}
}

func TestDeviceTabsRestoreIndependentFilesBrowserState(t *testing.T) {
	m, sess := newTestModel(t)
	dirA := makeBrowserDir(t)
	dirB := makeBrowserDir(t)
	m.opts.StartDir = dirA

	tabA := m.tab()
	m.openBrowser(tabA)
	if m.browserDir != dirA {
		t.Fatalf("first tab directory = %q, want %q", m.browserDir, dirA)
	}
	m.browserQuery = "movie"
	m.browserFilter = filterVideo
	m.browserSort = sortDate
	m.browserIdx = 2
	m.browserOffset = 1

	m.newTab(device.Device{Kind: device.KindCast, Name: "CastTestReceiverB", Host: "192.0.2.25", Port: 8009})
	m.activateTab(1)
	if m.browserOpen || m.browserDir != "" {
		t.Fatalf("new tab inherited browser: open=%v dir=%q", m.browserOpen, m.browserDir)
	}
	tabB := m.tab()
	m.openBrowser(tabB)
	m.loadDir(dirB)
	m.browserQuery = "sub"
	m.browserFilter = filterImage
	m.browserSort = sortSize
	m.browserIdx = 1
	m.browserOffset = 1

	m.activateTab(0)
	if m.tab() != tabA || !m.browserOpen || m.browserDir != dirA || m.browserQuery != "movie" || m.browserFilter != filterVideo || m.browserSort != sortDate || m.browserIdx != 2 || m.browserOffset != 1 {
		t.Fatalf("first tab workspace was not restored: dir=%q query=%q filter=%d sort=%d index=%d offset=%d open=%v",
			m.browserDir, m.browserQuery, m.browserFilter, m.browserSort, m.browserIdx, m.browserOffset, m.browserOpen)
	}

	m.activateTab(1)
	if m.tab() != tabB || !m.browserOpen || m.browserDir != dirB || m.browserQuery != "sub" || m.browserFilter != filterImage || m.browserSort != sortSize || m.browserIdx != 1 || m.browserOffset != 1 {
		t.Fatalf("second tab workspace was not restored: dir=%q query=%q filter=%d sort=%d index=%d offset=%d open=%v",
			m.browserDir, m.browserQuery, m.browserFilter, m.browserSort, m.browserIdx, m.browserOffset, m.browserOpen)
	}
	if len(sess.calls) != 0 {
		t.Fatalf("workspace switches sent playback commands: %v", sess.calls)
	}
}

func TestDeviceTabsPreserveSeparateLibraryLocationsAndFilesLocations(t *testing.T) {
	m, _ := newTestModel(t)
	filesA := makeBrowserDir(t)
	filesB := makeBrowserDir(t)
	libraryRoot := t.TempDir()
	innerA := filepath.Join(libraryRoot, "A")
	innerB := filepath.Join(libraryRoot, "B")
	if err := os.Mkdir(innerA, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(innerB, 0o700); err != nil {
		t.Fatal(err)
	}
	state := config.State{}
	if !state.AddLibraryFolder(libraryRoot, "Shared") {
		t.Fatal("could not register shared library root")
	}
	m.cfgLibraryFolders = state.LibraryFolders
	m.opts.StartDir = filesA
	tabA := m.tab()
	m.openBrowser(tabA)
	m.switchBrowseMode(browseLibrary)
	update(t, m, key("enter"))
	m.loadDir(innerA)

	m.newTab(device.Device{Kind: device.KindCast, Name: "CastTestReceiverB", Host: "192.0.2.25", Port: 8009})
	m.activateTab(1)
	tabB := m.tab()
	m.openBrowser(tabB)
	m.loadDir(filesB)
	m.switchBrowseMode(browseLibrary)
	update(t, m, key("enter"))
	m.loadDir(innerB)

	m.activateTab(0)
	if m.browserMode != browseLibrary || m.browserDir != innerA || m.libraryRootPath != libraryRoot {
		t.Fatalf("tab A Library state = mode %d dir %q root %q", m.browserMode, m.browserDir, m.libraryRootPath)
	}
	m.activateTab(1)
	if m.browserMode != browseLibrary || m.browserDir != innerB || m.libraryRootPath != libraryRoot {
		t.Fatalf("tab B Library state = mode %d dir %q root %q", m.browserMode, m.browserDir, m.libraryRootPath)
	}
	m.switchBrowseMode(browseFiles)
	if m.browserDir != filesB {
		t.Fatalf("tab B Files location = %q, want %q", m.browserDir, filesB)
	}
	m.activateTab(0)
	if m.browserMode != browseLibrary || m.browserDir != innerA {
		t.Fatalf("tab A Library location lost after Files switch: mode %d dir %q", m.browserMode, m.browserDir)
	}
}

func TestFilesAndLibraryModesRegisterFoldersWithoutChangingFilesOrPlayback(t *testing.T) {
	m, sess := newTestModel(t)
	dir := makeBrowserDir(t)
	registeredPath := filepath.Join(dir, "sub")
	m.tab().filePath = filepath.Join(dir, "movie.mp4")
	m.openBrowser(m.tab())
	if m.browserMode != browseFiles || strings.Contains(strings.Join(browserNames(m), ","), "Library") {
		t.Fatal("Files mode unexpectedly showed Library content")
	}
	for i, entry := range m.browserList {
		if entry.path == registeredPath {
			m.browserIdx = i
		}
	}
	update(t, m, keyMsgCtrl('a'))
	if len(m.cfgLibraryFolders) != 1 || m.cfgLibraryFolders[0].Path != registeredPath || m.cfgLibraryFolders[0].Name != "sub" {
		t.Fatalf("folder reference = %+v", m.cfgLibraryFolders)
	}
	if _, err := os.Stat(registeredPath); err != nil {
		t.Fatalf("adding a library reference changed the directory: %v", err)
	}
	stored, err := config.Load()
	if err != nil || len(stored.LibraryFolders) != 1 {
		t.Fatalf("library registration was not persisted: folders=%+v err=%v", stored.LibraryFolders, err)
	}

	update(t, m, keyMsgCtrl('b'))
	if m.browserMode != browseLibrary || m.browserDir != "" || len(m.browserList) != 1 || m.browserList[0].name != "sub" {
		t.Fatalf("Library root = mode %d dir %q folders %v", m.browserMode, m.browserDir, browserNames(m))
	}
	update(t, m, keyMsgCtrl('e'))
	if !m.libraryRename {
		t.Fatal("rename action did not enter name editing")
	}
	update(t, m, key("Series"))
	update(t, m, key("enter"))
	if len(m.cfgLibraryFolders) != 1 || m.cfgLibraryFolders[0].Name != "Series" {
		t.Fatalf("renamed folder = %+v", m.cfgLibraryFolders)
	}
	update(t, m, key("enter"))
	if m.browserDir != registeredPath || len(m.browserList) != 0 {
		t.Fatalf("Library folder contents = dir %q entries %v", m.browserDir, browserNames(m))
	}
	update(t, m, key("left"))
	if m.browserDir != "" || len(m.browserList) != 1 {
		t.Fatalf("left escaped or failed to return to Library root: dir=%q entries=%v", m.browserDir, browserNames(m))
	}
	update(t, m, keyMsgCtrl('x'))
	if len(m.cfgLibraryFolders) != 0 {
		t.Fatalf("folder registration was not removed: %+v", m.cfgLibraryFolders)
	}
	if _, err := os.Stat(registeredPath); err != nil {
		t.Fatalf("removing a registration deleted the files: %v", err)
	}
	update(t, m, keyMsgCtrl('b'))
	if m.browserMode != browseFiles || m.browserDir != dir || m.browserIdx < 0 || m.browserIdx >= len(m.browserList) {
		t.Fatalf("Files state was not restored: mode=%d dir=%q index=%d list=%v", m.browserMode, m.browserDir, m.browserIdx, browserNames(m))
	}
	if len(sess.calls) != 0 {
		t.Fatalf("browsing changes affected playback: %v", sess.calls)
	}
}

func TestBrowserKeepsCurrentPlaybackVisibleInHeader(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.mediaTitle = "Current Movie"
	tb.state = cast.State{PlayerState: "PLAYING"}
	m.browserOpen = true
	view := renderString(m)
	if !strings.Contains(view, "Cast") || !strings.Contains(view, "Files") || !strings.Contains(view, "Library") || !strings.Contains(view, "Current Movie") {
		t.Fatalf("browser header lost mode or active playback context:\n%s", view)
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

func TestAddingToQueueDuringOwnedPlaybackOpensQueueWithoutInterruption(t *testing.T) {
	m, sess := newTestModel(t)
	dir := makeBrowserDir(t)
	tb := m.tab()
	tb.filePath = filepath.Join(dir, "movie.mp4")
	tb.q.Replace(qitem("current", "Current"))
	tb.mediaURL = "http://x/current.mp4?t=1"
	tb.mediaTitle = "Current"
	tb.state = cast.State{PlayerState: "PLAYING", MediaSessionID: 8}
	m.openBrowser(tb)
	m.browserIdx = 2 // movie.mp4

	update(t, m, keyMsgCtrlS())
	if m.browserOpen || !m.queueOpen || m.queueIdx != 1 || tb.q.Len() != 2 || tb.q.Index() != 0 {
		t.Fatalf("queue visibility/state: browser=%v queue=%v selected=%d len=%d current=%d", m.browserOpen, m.queueOpen, m.queueIdx, tb.q.Len(), tb.q.Index())
	}
	if tb.mediaURL != "http://x/current.mp4?t=1" || tb.mediaTitle != "Current" || len(sess.calls) != 0 {
		t.Fatalf("queue addition interrupted current playback: URL=%q title=%q calls=%v", tb.mediaURL, tb.mediaTitle, sess.calls)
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

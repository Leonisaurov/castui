package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/leonisauro/castui/internal/termimage"
)

func TestBrowserPhotoPreviewRendersSelectedImage(t *testing.T) {
	m, _ := newTestModel(t)
	dir := t.TempDir()
	photoPath := filepath.Join(dir, "photo.png")
	if err := os.WriteFile(photoPath, artworkPNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	m.opts.StartDir = dir
	m.width, m.height = 120, 30
	m.graphicsCaps = termimage.Caps{Backend: termimage.BackendUnicode, TrueColor: true, Interactive: true}
	m.openBrowser(m.tab())
	photoIndex := -1
	for i, entry := range m.browserList {
		if entry.path == photoPath {
			photoIndex = i
		}
	}
	if photoIndex < 0 {
		t.Fatalf("photo fixture missing from browser: %v", browserNames(m))
	}
	m.browserIdx = photoIndex
	cmd := m.requestBrowserPreview()
	if cmd == nil {
		t.Fatal("photo selection did not schedule preview loading")
	}
	msg, ok := cmd().(browserPreviewResultMsg)
	if !ok {
		t.Fatal("photo preview command returned no result")
	}
	m.updateBrowserPreview(msg)
	view := m.browserDetail(m.browserList[photoIndex], 30)
	if !strings.Contains(view, "VISTA PREVIA") || !strings.Contains(view, "▀") {
		t.Fatalf("selected photo was not rendered in the browser detail pane: %q", view)
	}
}

func TestBrowserVideoPreviewFallsBackWithoutFFmpeg(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m, _ := newTestModel(t)
	dir := t.TempDir()
	videoPath := filepath.Join(dir, "video.mp4")
	if err := os.WriteFile(videoPath, []byte("video fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.opts.StartDir = dir
	m.width, m.height = 120, 30
	m.openBrowser(m.tab())
	videoIndex := -1
	for i, entry := range m.browserList {
		if entry.path == videoPath {
			videoIndex = i
			break
		}
	}
	if videoIndex < 0 {
		t.Fatalf("video fixture missing from browser: %v", browserNames(m))
	}
	m.browserIdx = videoIndex
	cmd := m.requestBrowserPreview()
	if cmd == nil {
		t.Fatal("video selection did not schedule thumbnail generation")
	}
	msg, ok := cmd().(browserPreviewResultMsg)
	if !ok || msg.err == nil {
		t.Fatalf("missing ffmpeg result = %#v, want a preview error", msg)
	}
	m.updateBrowserPreview(msg)
	view := m.browserDetail(m.browserList[videoIndex], 30)
	if !strings.Contains(view, "VISTA PREVIA") || !strings.Contains(view, "vista previa no disponible") {
		t.Fatalf("missing-ffmpeg fallback was not shown: %q", view)
	}
	if m.tab().q.Len() != 0 {
		t.Fatal("preview fallback changed the playback queue")
	}
}

func TestBrowserPreviewResponsiveAcrossTerminalWidths(t *testing.T) {
	m, _ := newTestModel(t)
	dir := t.TempDir()
	photoPath := filepath.Join(dir, "photo.png")
	if err := os.WriteFile(photoPath, artworkPNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	m.opts.StartDir = dir
	m.graphicsCaps = termimage.Caps{Backend: termimage.BackendUnicode, TrueColor: true, Interactive: true}
	m.openBrowser(m.tab())
	for i, entry := range m.browserList {
		if entry.path == photoPath {
			m.browserIdx = i
			break
		}
	}
	cmd := m.requestBrowserPreview()
	if cmd == nil {
		t.Fatal("photo selection did not schedule preview loading")
	}
	msg, ok := cmd().(browserPreviewResultMsg)
	if !ok {
		t.Fatal("photo preview command returned no result")
	}
	m.updateBrowserPreview(msg)
	for _, size := range [][2]int{{60, 18}, {99, 24}, {120, 32}} {
		m.width, m.height = size[0], size[1]
		view := m.browserViewNew()
		for lineNo, line := range strings.Split(view, "\n") {
			if got := lipgloss.Width(line); got > size[0] {
				t.Errorf("width %d line %d uses %d cells", size[0], lineNo+1, got)
			}
		}
		if size[0] >= 100 && !strings.Contains(view, "VISTA PREVIA") {
			t.Errorf("width %d did not show the selected preview in the detail pane", size[0])
		}
		if size[0] < 100 && strings.Contains(view, "VISTA PREVIA") {
			t.Errorf("width %d showed detail content after the responsive layout hid the pane", size[0])
		}
	}
}

func TestBrowserPreviewDropsLateSelectionResult(t *testing.T) {
	m, _ := newTestModel(t)
	dir := t.TempDir()
	photoPath := filepath.Join(dir, "photo.png")
	videoPath := filepath.Join(dir, "video.mp4")
	if err := os.WriteFile(photoPath, artworkPNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(videoPath, []byte("video fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.opts.StartDir = dir
	m.openBrowser(m.tab())
	photoIndex, videoIndex := -1, -1
	for i, entry := range m.browserList {
		switch entry.path {
		case photoPath:
			photoIndex = i
		case videoPath:
			videoIndex = i
		}
	}
	if photoIndex < 0 || videoIndex < 0 {
		t.Fatalf("media fixtures missing from browser: %v", browserNames(m))
	}
	m.browserIdx = photoIndex
	photoCmd := m.requestBrowserPreview()
	if photoCmd == nil {
		t.Fatal("photo selection did not schedule preview loading")
	}
	photoResult, ok := photoCmd().(browserPreviewResultMsg)
	if !ok {
		t.Fatal("photo preview command returned no result")
	}
	m.browserIdx = videoIndex
	videoCmd := m.requestBrowserPreview()
	if videoCmd == nil || !m.browserPreviewPending || m.browserPreviewPath != videoPath {
		t.Fatal("video selection did not replace the pending preview")
	}
	m.updateBrowserPreview(photoResult)
	if m.browserPreviewPath != videoPath || !m.browserPreviewPending || len(m.browserPreviewData) != 0 {
		t.Fatal("late photo result replaced the current video preview state")
	}
}

func TestBrowserPreviewResultCancelsCompletedGenerationContext(t *testing.T) {
	m, _ := newTestModel(t)
	dir := t.TempDir()
	photoPath := filepath.Join(dir, "photo.png")
	if err := os.WriteFile(photoPath, artworkPNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	m.opts.StartDir = dir
	m.openBrowser(m.tab())
	for i, entry := range m.browserList {
		if entry.path == photoPath {
			m.browserIdx = i
			break
		}
	}
	cmd := m.requestBrowserPreview()
	if cmd == nil {
		t.Fatal("photo selection did not schedule preview loading")
	}
	msg, ok := cmd().(browserPreviewResultMsg)
	if !ok {
		t.Fatal("photo preview command returned no result")
	}
	cancelled := false
	cancel := m.browserPreviewCancel
	m.browserPreviewCancel = func() {
		cancel()
		cancelled = true
	}
	m.updateBrowserPreview(msg)
	if !cancelled {
		t.Fatal("completed preview generation context was not canceled")
	}
	if m.browserPreviewCancel != nil {
		t.Fatal("completed preview retained its cancel function")
	}
}

func TestBrowserPreviewCacheEvictsLeastRecentlyUsed(t *testing.T) {
	cache := newBrowserPreviewCache(4)
	cache.put("one", []byte("aa"))
	cache.put("two", []byte("bb"))
	if got := string(cache.get("one")); got != "aa" {
		t.Fatalf("cache lookup = %q, want aa", got)
	}
	cache.put("three", []byte("cc"))
	if got := cache.get("one"); got == nil {
		t.Fatal("recently used preview was evicted")
	}
	if got := cache.get("two"); got != nil {
		t.Fatal("least-recently-used preview was not evicted")
	}
}

func TestBrowserKeySelectionSchedulesPreview(t *testing.T) {
	m, _ := newTestModel(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "photo.png"), artworkPNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "video.mp4"), []byte("video fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.opts.StartDir = dir
	m.openBrowser(m.tab())
	for i, entry := range m.browserList {
		if entry.kind == kindImage {
			m.browserIdx = i
			break
		}
	}
	_, cmd := m.browserKeyMsg(tea.KeyMsg{Type: tea.KeyDown})
	if cmd == nil {
		t.Fatal("moving to a new media selection did not schedule a preview")
	}
}

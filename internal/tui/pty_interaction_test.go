package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/queue"
	"github.com/leonisauro/castui/internal/remote"
)

// Run this test only from an isolated real PTY. It is skipped in ordinary
// package/CI runs so it never assumes a controlling terminal.
func TestPTYInteractiveResizeAndSettings(t *testing.T) {
	if os.Getenv("CASTUI_PTY_INTERACTION") != "1" {
		t.Skip("requires an explicitly allocated controlling PTY")
	}
	m, _ := newTestModel(t)
	m.tab().mediaTitle = "Demo sintético"
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 25 * time.Second, Duration: 100 * time.Second}
	m.tab().q.Replace(
		queue.Item{ID: "one", Title: "Vídeo de prueba.mp4", Source: queue.Source{Path: "/fixture/video.mp4"}},
		queue.Item{ID: "two", Title: "Siguiente muestra.mkv", Source: queue.Source{Path: "/fixture/next.mkv"}},
	)
	fixtureDir := t.TempDir()
	for _, name := range []string{"Demo sintético.mp4", "Siguiente muestra.mkv"} {
		if err := os.WriteFile(filepath.Join(fixtureDir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m.browserDir = fixtureDir
	m.browserList = []browserEntry{
		{name: "Demo sintético.mp4", path: filepath.Join(fixtureDir, "Demo sintético.mp4"), kind: kindVideo, size: 1024},
		{name: "Siguiente muestra.mkv", path: filepath.Join(fixtureDir, "Siguiente muestra.mkv"), kind: kindVideo, size: 2048},
	}
	m.browserEntries = append([]browserEntry(nil), m.browserList...)
	p := tea.NewProgram(m)
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	if m.width != 100 || m.height != 40 {
		t.Fatalf("PTY resize = %dx%d, want 100x40", m.width, m.height)
	}
	if m.tab().workspace.mode != workspaceSettings {
		t.Fatalf("real PTY C key ended in workspace %v, want Settings", m.tab().workspace.mode)
	}
	if !m.quitting {
		t.Fatal("real PTY q key did not quit")
	}
}

// TestPTYVisualProofSettingsQueueRemote exercises the user-visible workspace
// flow in a real controlling PTY. The caller supplies keyboard/mouse input;
// tests remain skipped in ordinary CI. CASTUI_PTY_EXPECT_SIZE is used only to
// assert the terminal dimensions reported by Bubble Tea.
func TestPTYVisualProofSettingsQueueRemote(t *testing.T) {
	if os.Getenv("CASTUI_PTY_INTERACTION") != "1" {
		t.Skip("requires an explicitly allocated controlling PTY")
	}
	m, streamSession := newTestModel(t)
	remoteSession := &fakeRemoteSession{extra: []remote.Command{remote.CmdStop, remote.CmdPrev, remote.CmdNext, remote.CmdUnmute}}
	attachRemoteSvc(t, m, remoteSession, "SYNTHETIC-PTY-REMOTE")
	streamSession.state = cast.State{PlayerState: "PLAYING", Position: 25 * time.Second, Duration: 100 * time.Second}
	m.tab().state = streamSession.state
	m.tab().mediaTitle = "Demo sintético"
	m.tab().q.Replace(
		queue.Item{ID: "one", Title: "Vídeo seleccionado.mp4", Source: queue.Source{Path: "/fixture/selected.mp4"}},
		queue.Item{ID: "two", Title: "Siguiente muestra.mkv", Source: queue.Source{Path: "/fixture/next.mkv"}},
	)

	recorder := &ptyScreenRecorder{
		Model: m, seen: map[string]int{}, focusSeen: map[string]bool{},
		focusExpected: map[string]bool{}, queueSeen: map[int]bool{},
	}
	p := tea.NewProgram(recorder)
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	m = recorder.Model
	if expected := os.Getenv("CASTUI_PTY_EXPECT_SIZE"); expected != "" && expected != fmt.Sprintf("%dx%d", m.width, m.height) {
		t.Fatalf("PTY reported %dx%d, expected %s", m.width, m.height, expected)
	}
	if expected := os.Getenv("CASTUI_PTY_EXPECT_FINAL_SIZE"); expected != "" && expected != fmt.Sprintf("%dx%d", m.width, m.height) {
		t.Fatalf("PTY ended at %dx%d, expected final %s", m.width, m.height, expected)
	}
	if !m.quitting {
		t.Fatal("PTY flow did not quit cleanly")
	}
	for _, screen := range []string{screenSettings, screenQueue, screenRemote} {
		if recorder.seen[screen] == 0 {
			t.Fatalf("PTY flow did not render the %s screen; observed=%v", screen, recorder.seen)
		}
	}
	st, err := config.Load()
	if err != nil {
		t.Fatalf("load persisted PTY fixture config: %v", err)
	}
	if st.Appearance.ImageBackend != "none" {
		t.Fatalf("Settings change was not persisted: image backend=%q", st.Appearance.ImageBackend)
	}
	if !remoteSession.has("pause") {
		t.Fatalf("remote mouse action did not send Pause; commands=%v", remoteSession.calls)
	}
	if !recorder.queueSeen[1] {
		t.Error("real PTY queue flow never selected the second item")
	}
	if m.fullSettingsIdx != len(keybindingActions)-1 {
		t.Errorf("real PTY Settings flow ended before the last visible binding: selected=%d last=%d", m.fullSettingsIdx, len(keybindingActions)-1)
	}
	if m.tab().q.Len() != 2 || m.tab().mediaTitle != "Demo sintético" {
		t.Fatalf("queue/playback fixture changed unexpectedly: queue=%d title=%q", m.tab().q.Len(), m.tab().mediaTitle)
	}
	if len(remoteSession.calls) != 1 {
		t.Fatalf("expected one user click command, got %v", remoteSession.calls)
	}
	for id := range recorder.focusExpected {
		if !recorder.focusSeen[id] {
			t.Errorf("real PTY keyboard traversal never focused enabled button %q", id)
		}
	}
	t.Logf("real PTY verified %dx%d; last Settings binding=%d/%d; remote focus visited=%d/%d; visible click commands=%v", m.width, m.height, m.fullSettingsIdx+1, len(keybindingActions), len(recorder.focusSeen), len(recorder.focusExpected), remoteSession.calls)
}

type ptyScreenRecorder struct {
	*Model
	seen          map[string]int
	focusSeen     map[string]bool
	focusExpected map[string]bool
	queueSeen     map[int]bool
}

func (r *ptyScreenRecorder) Init() tea.Cmd { return r.Model.Init() }

func (r *ptyScreenRecorder) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	model, cmd := r.Model.Update(msg)
	if updated, ok := model.(*Model); ok {
		r.Model = updated
		if r.Model.remoteFocus != "" && (r.Model.remoteOpen || r.Model.showRemoteInline) {
			r.focusSeen[r.Model.remoteFocus] = true
		}
		if r.Model.queueOpen {
			r.queueSeen[r.Model.queueIdx] = true
		}
	}
	return r, cmd
}

func (r *ptyScreenRecorder) View() tea.View {
	_, screen := r.Model.frameAndScreen()
	r.seen[screen]++
	if screen == screenRemote && r.Model.remoteFocus != "" {
		r.focusSeen[r.Model.remoteFocus] = true
		for _, button := range r.Model.focusableButtons(r.Model.tab()) {
			r.focusExpected[button.id] = true
		}
	}
	if screen == screenQueue {
		r.queueSeen[r.Model.queueIdx] = true
	}
	return r.Model.View()
}

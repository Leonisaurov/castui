package tui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/queue"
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

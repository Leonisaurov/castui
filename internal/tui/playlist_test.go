package tui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/queue"
)

func playlistKeys(t *testing.T, m *Model, keys ...string) {
	t.Helper()
	for _, s := range keys {
		if update(t, m, key(s)) != nil {
			t.Fatalf("unexpected command from %q", s)
		}
	}
}

func TestPlaylistQueueRoundTrip(t *testing.T) {
	m, sess := newTestModel(t)
	tb := m.tab()
	dir := t.TempDir()
	a, b, c := filepath.Join(dir, "a.mp4"), filepath.Join(dir, "b.mp4"), filepath.Join(dir, "c.mp4")
	for _, path := range []string{a, b, c} {
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	missing := filepath.Join(dir, "missing.mp4")
	tb.q.Replace(m.localItem(a), m.localItem(b), m.localItem(c), m.localItem(missing), queue.Item{Source: queue.Source{URL: "https://example.invalid/private"}})
	tb.state.PlayerState = "PLAYING"
	tb.mediaURL = "active"
	playlistKeys(t, m, "c", "p", "n", "A", "enter", "r", "Cine", "enter", "e", "down", "[", "down", "down", "x", "esc", "enter")
	if m.playlist == nil || !strings.Contains(renderString(m), "Cine") || tb.q.Len() != 5 || tb.mediaURL != "active" || len(sess.calls) != 0 {
		t.Fatalf("active queue: %s", renderString(m))
	}
	if _, err := os.Stat(c); err != nil {
		t.Fatal(err)
	}
	loaded := New(context.Background(), Options{})
	if len(loaded.playlists) != 1 || loaded.playlists[0].Name != "Cine" || !slices.Equal(loaded.playlists[0].Paths, []string{b, a, missing}) {
		t.Fatalf("saved: %+v", loaded.playlists)
	}
	m.playlists = loaded.playlists
	tb.state.PlayerState = "IDLE"
	tb.mediaURL = ""
	playlistKeys(t, m, "enter")
	it, _ := tb.q.Current()
	if tb.q.Len() != 2 || it.Source.Path != b || !tb.advanceBlocked || tb.autoplay || len(sess.calls) != 0 || !strings.Contains(m.queueView(), "1 ausentes") {
		t.Fatal(m.queueView())
	}
	playlistKeys(t, m, "p", "x")
	st, err := config.Load()
	if err != nil || len(st.Playlists) != 0 || tb.q.Len() != 2 {
		t.Fatal(st, err)
	}
	if _, err := os.Stat(a); err != nil {
		t.Fatal(err)
	}
}

func TestPlaylistMissingAndFailedWrite(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.q.Replace(m.localItem("original"))
	m.playlists = []config.Playlist{{Name: "List", Paths: []string{filepath.Join(t.TempDir(), "gone.mp4")}}}
	if err := os.MkdirAll(config.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.Path(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	playlistKeys(t, m, "c", "p", "enter", "e", "x")
	data, err := os.ReadFile(config.Path())
	it, _ := tb.q.Current()
	if err != nil || string(data) != "{" || it.Source.Path != "original" || len(m.playlists[0].Paths) != 1 || !strings.Contains(renderString(m), "No se pudo guardar") {
		t.Fatal(renderString(m), err)
	}
}

func TestPlaylistOrderNamesAndCancel(t *testing.T) {
	m, _ := newTestModel(t)
	m.tab().q.Replace(m.localItem("a.mp4"))
	playlistKeys(t, m, "c", "p", "n", "A", "enter", "n", "B", "enter", "[", "r", "a", "enter")
	if !strings.Contains(renderString(m), "Nombre en uso") {
		t.Fatal(renderString(m))
	}
	playlistKeys(t, m, "esc", "esc", "p")
	st, err := config.Load()
	if err != nil || len(st.Playlists) != 2 || st.Playlists[0].Name != "B" || st.Playlists[1].Name != "A" {
		t.Fatal(st, err)
	}
}

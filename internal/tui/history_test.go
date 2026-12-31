package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/streaming"
)

type historySession struct {
	*fakeSession
	idle, owned, seek bool
}

func (s *historySession) IdleForHistory(context.Context) bool { return s.idle }
func (s *historySession) OwnsPlayback() bool                  { return s.owned }
func (s *historySession) Capabilities() streaming.Capabilities {
	return streaming.Capabilities{Seek: s.seek}
}
func (s *historySession) SeekIfOwned(ctx context.Context, url string, pos time.Duration) error {
	if !s.owned || url == "" || !s.seek {
		return fmt.Errorf("unconfirmed")
	}
	return s.Seek(ctx, pos)
}
func historyFixture(t *testing.T) (*Model, *historySession, config.Bookmark) {
	t.Helper()
	m, f := newTestModel(t)
	s := &historySession{fakeSession: f, idle: true, owned: true, seek: true}
	m.tab().dev.ID = "fixture-one"
	m.tab().session = s
	path := filepath.Join(t.TempDir(), "fixture.mp4")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	return m, s, config.Bookmark{Path: path, Position: 15 * time.Second, Duration: time.Minute}
}
func TestHistoryPrivacyRetentionAndOptOut(t *testing.T) {
	m, s, b := historyFixture(t)
	tb := m.tab()
	id := historyID(tb)
	tb.filePath = b.Path
	tb.mediaURL = "https://example.invalid/private"
	now := time.Now()
	s.state = streaming.State{PlayerState: "PLAYING", Position: b.Position, Duration: b.Duration, UpdatedAt: now}
	update(t, m, tickMsg(now))
	if len(m.history) != 0 {
		t.Fatal("history default on")
	}
	playlistKeys(t, m, "c", "h", "a", "esc", "esc")
	update(t, m, tickMsg(time.Now()))
	restored := New(context.Background(), Options{})
	if len(restored.history[id]) != 1 || restored.history[id][0] != b || len(s.calls) != 0 {
		t.Fatal(restored.history, s.calls)
	}
	data, err := os.ReadFile(config.Path())
	if err != nil || strings.Contains(string(data), "private") || strings.Contains(string(data), "fixture-one") {
		t.Fatal("privacy")
	}
	tb.dev.ID = "fixture-two"
	playlistKeys(t, m, "c", "h")
	if !strings.Contains(renderString(m), "Desactivado") || strings.Contains(renderString(m), "fixture.mp4") {
		t.Fatal(renderString(m))
	}
	tb.dev.ID = ""
	playlistKeys(t, m, "a")
	if len(m.history) != 1 || !strings.Contains(renderString(m), "persistente") {
		t.Fatal(renderString(m))
	}
	tb.dev.ID = "fixture-one"
	playlistKeys(t, m, "esc", "esc")
	now = time.Now()
	for i := 1; i <= 21; i++ {
		at := now.Add(time.Duration(i) * time.Minute)
		tb.filePath = filepath.Join(filepath.Dir(b.Path), fmt.Sprintf("%d.mp4", i))
		tb.acceptSample(streaming.State{PlayerState: "PLAYING", Position: time.Duration(i) * time.Second, Duration: time.Minute, UpdatedAt: at})
		m.recordHistory(tb, at)
	}
	if len(m.history[id]) != 20 || filepath.Base(m.history[id][0].Path) != "21.mp4" {
		t.Fatal(m.history)
	}
	tb.filePath = "https://example.invalid/private.mp4"
	m.recordHistory(tb, now.Add(time.Hour))
	if filepath.Base(m.history[id][0].Path) != "21.mp4" {
		t.Fatal("stored URL")
	}
	playlistKeys(t, m, "c", "h", "x")
	if len(m.history[id]) != 19 {
		t.Fatal("remove")
	}
	playlistKeys(t, m, "X")
	if entries, on := m.history[id]; !on || len(entries) != 0 {
		t.Fatal("clear")
	}
	playlistKeys(t, m, "a")
	st, err := config.Load()
	if err != nil || len(st.History) != 0 || len(m.history) != 0 {
		t.Fatal(st.History, err)
	}
}

func TestHistoryRecordsReceiverSampleNotProjectedProgress(t *testing.T) {
	m, _, b := historyFixture(t)
	tb := m.tab()
	id := historyID(tb)
	tb.filePath = b.Path
	tb.mediaURL = "http://127.0.0.1:9000/owned.mp4"
	m.history = map[string][]config.Bookmark{id: {}}
	sampleAt := time.Date(2026, 12, 31, 7, 0, 0, 0, time.UTC)
	tb.acceptSample(streaming.State{PlayerState: "PLAYING", Position: 24 * time.Second, Duration: time.Minute, UpdatedAt: sampleAt})
	tb.state = tb.observed.ProgressAt(sampleAt.Add(5 * time.Second))
	m.recordHistory(tb, sampleAt.Add(5*time.Second))
	if got := m.history[id]; len(got) != 1 || got[0].Position != 24*time.Second {
		t.Fatalf("history retained projected position instead of receiver sample: %+v", got)
	}
}

func TestAuditUnknownReceiverPositionDoesNotOverwriteBookmark(t *testing.T) {
	m, _, b := historyFixture(t)
	tb := m.tab()
	id := historyID(tb)
	tb.filePath = b.Path
	tb.mediaURL = "http://127.0.0.1:9000/owned.mp4"
	b.Position = 24 * time.Second
	if !m.saveHistory(id, []config.Bookmark{b}, true) {
		t.Fatal("save fixture")
	}
	now := time.Date(2026, 12, 31, 7, 0, 0, 0, time.UTC)
	tb.acceptSample(streaming.State{PlayerState: "PLAYING", PositionUnknown: true, Position: 0, Duration: time.Minute, UpdatedAt: now})
	m.recordHistory(tb, now)
	got := m.history[id]
	if len(got) != 1 || got[0].Position != 24*time.Second {
		t.Fatalf("unknown receiver sample destroyed confirmed resume point: got=%+v", got)
	}
	// Explicit, fresh zero is different from an absent receiver position and
	// is allowed to replace a bookmark with a deliberate restart point.
	tb.acceptSample(streaming.State{PlayerState: "PLAYING", Position: 0, Duration: time.Minute, UpdatedAt: now.Add(time.Second)})
	m.recordHistory(tb, now.Add(time.Second))
	if got = m.history[id]; len(got) != 1 || got[0].Position != 0 {
		t.Fatalf("fresh explicit zero was not recorded: got=%+v", got)
	}
	b.Position = 24 * time.Second
	if !m.saveHistory(id, []config.Bookmark{b}, true) {
		t.Fatal("restore bookmark fixture")
	}
	tb.observed = streaming.State{}
	tb.acceptSample(streaming.State{PlayerState: "PLAYING", Position: 0, Duration: time.Minute, UpdatedAt: now.Add(-8 * time.Second)})
	m.recordHistory(tb, now.Add(time.Second))
	if got = m.history[id]; len(got) != 1 || got[0].Position != 24*time.Second {
		t.Fatalf("stale receiver sample overwrote bookmark: got=%+v", got)
	}
}

func TestHistoryExplicitPlayback(t *testing.T) {
	for _, mode := range []string{"resume", "restart", "no seek", "ownership lost", "busy receiver", "busy tab", "missing", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			m, s, b := historyFixture(t)
			tb := m.tab()
			tb.q.Replace(m.localItem("old.mp4"))
			action := "enter"
			switch mode {
			case "restart":
				action = "r"
			case "no seek":
				s.seek = false
			case "ownership lost":
				s.owned = false
			case "busy receiver":
				s.idle = false
			case "busy tab":
				tb.state.PlayerState = "PAUSED"
			case "missing":
				b.Path += ".missing.mp4"
			case "invalid":
				b.Position = b.Duration
			}
			if !m.saveHistory(historyID(tb), []config.Bookmark{b}, true) {
				t.Fatal("save")
			}
			m.history = New(context.Background(), Options{}).history
			playlistKeys(t, m, "c", "h")
			if len(s.calls) != 0 || tb.autoplay {
				t.Fatal("auto-start")
			}
			cmd := update(t, m, key(action))
			switch mode {
			case "missing", "busy tab":
				if cmd != nil || len(s.calls) != 0 || m.historyPanel == nil || m.historyPanel.status == "" {
					t.Fatal(renderString(m))
				}
				return
			case "invalid", "no seek":
				if cmd != nil || !strings.Contains(renderString(m), "r reiniciar") {
					t.Fatal(renderString(m))
				}
				cmd = update(t, m, key("r"))
			}
			if cmd == nil {
				t.Fatal(renderString(m))
			}
			update(t, m, cmd())
			it, _ := tb.q.Current()
			if mode == "busy receiver" {
				if it.Source.Path != "old.mp4" || len(s.calls) != 0 {
					t.Fatal(s.calls, it)
				}
				return
			}
			if it.Source.Path != b.Path || !s.has("Load") || s.has("Seek") != (mode == "resume") {
				t.Fatal(s.calls, it)
			}
			if mode == "resume" && fmt.Sprint(s.calls) != "[Load:fixture.mp4 Seek:15s]" {
				t.Fatal(s.calls)
			}
		})
	}
}
func TestHistoryWriteFailure(t *testing.T) {
	m, _, b := historyFixture(t)
	id := historyID(m.tab())
	if !m.saveHistory(id, []config.Bookmark{b}, true) {
		t.Fatal("initial save")
	}
	if err := os.WriteFile(config.Path(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	playlistKeys(t, m, "c", "h", "a")
	data, err := os.ReadFile(config.Path())
	if err != nil || string(data) != "{" || len(m.history[id]) != 1 || !strings.Contains(renderString(m), "Error al guardar") {
		t.Fatal(renderString(m), err)
	}
}

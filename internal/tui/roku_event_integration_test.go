package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/queue"
	"github.com/leonisauro/castui/internal/roku"
)

// This crosses the real ECP client/session boundary: the fake Roku HTTP
// receiver emits the terminal event, then Bubble Tea handles it and loads B.
func TestRokuSessionFinishedEventAdvancesTUIExactlyOnce(t *testing.T) {
	var mu sync.Mutex
	loaded := false
	endPolls := 0
	var loads []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/input/") {
			mu.Lock()
			loads = append(loads, r.URL.Query().Get("videoName"))
			loaded = true
			endPolls = 0
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			return
		}
		switch r.URL.Path {
		case "/query/device-info":
			_, _ = w.Write([]byte(`<device-info><friendly-device-name>Fixture Roku</friendly-device-name><model-name>Fixture</model-name><model-number>F1</model-number><serial-number>fixture</serial-number></device-info>`))
		case "/query/apps":
			_, _ = w.Write([]byte(`<apps><app id="782875" type="appl">Media Assistant</app></apps>`))
		case "/query/active-app":
			_, _ = w.Write([]byte(`<active-app><app id="782875" type="appl">Media Assistant</app></active-app>`))
		case "/query/media-player":
			mu.Lock()
			isLoaded := loaded
			if isLoaded {
				endPolls++
			}
			poll := endPolls
			mu.Unlock()
			if !isLoaded {
				_, _ = w.Write([]byte(`<player state="close" error="false"><plugin id="782875"/></player>`))
				return
			}
			position := time.Second
			if poll > 2 {
				position = 10 * time.Second
			}
			_, _ = w.Write([]byte(fmt.Sprintf(`<player state="play" error="false"><plugin id="782875"/><position>%d ms</position><duration>10000 ms</duration></player>`, position.Milliseconds())))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := roku.NewClient("fixture.invalid", 8060)
	client.BaseURL = server.URL
	client.HTTP = server.Client()
	session, err := roku.NewSessionClient(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.session = session
	tb.events = session.Events()
	tb.media = &fakeMedia{}
	m.bindSessionCapabilities(tb)
	tb.q.Replace(qitem("a", "A"), qitem("b", "B"))

	first := m.playItemCmd(tb, queue.Item{ID: "a", Title: "A", Source: queue.Source{Path: "/videos/a.mp4", MIME: "video/mp4"}})
	runCmdUpdate(t, m, first)
	if tb.loadGeneration == 0 || tb.mediaURL == "" {
		t.Fatalf("first TUI Load did not establish an owned generation: generation=%d URL=%q err=%q", tb.loadGeneration, tb.mediaURL, m.errLine)
	}
	session.SetDuration(10 * time.Second)

	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	var finishEventFound bool
	for !finishEventFound {
		select {
		case ev := <-session.Events():
			if ev.Type != cast.EventFinished || ev.State.IdleReason != "FINISHED" {
				continue
			}
			if ev.State.LoadGeneration != tb.loadGeneration {
				t.Fatalf("Roku event generation=%d, TUI generation=%d", ev.State.LoadGeneration, tb.loadGeneration)
			}
			cmd := m.handleCastEvent(tb, ev)
			if cmd == nil {
				t.Fatal("real Roku FINISHED event did not queue the next TUI Load")
			}
			runCmdUpdate(t, m, cmd)
			finishEventFound = true
		case <-deadline.C:
			t.Fatal("timed out waiting for Roku ECP natural-finish event")
		}
	}

	mu.Lock()
	got := append([]string(nil), loads...)
	mu.Unlock()
	if len(got) != 2 || got[0] != "A" || got[1] != "B" {
		t.Fatalf("ECP load sequence=%v, want exactly [A B]", got)
	}
	if tb.q.Index() != 1 || tb.mediaTitle != "B" || tb.loadGeneration <= 1 {
		t.Fatalf("TUI did not commit the next load: index=%d title=%q generation=%d", tb.q.Index(), tb.mediaTitle, tb.loadGeneration)
	}
}

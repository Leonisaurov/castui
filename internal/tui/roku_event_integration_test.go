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
	qualifyRokuFinishOrder(t, false, "")
}

func TestRokuFinishArrivesBeforeLoadResult(t *testing.T) {
	qualifyRokuFinishOrder(t, true, "")
}

func TestRokuFinishAfterTickBeforeEvent(t *testing.T) {
	qualifyRokuFinishOrder(t, false, "tick")
}

func TestRokuFinishAfterDelayedPollAndStatus(t *testing.T) {
	qualifyRokuFinishOrder(t, false, "late-status")
}

func TestRokuCloseFinishAfterRepeatedClose(t *testing.T) {
	qualifyRokuFinishOrder(t, false, "close-echo")
}

func TestRokuFinishAfterForeignDurationDoesNotAdvance(t *testing.T) {
	qualifyRokuFinishOrder(t, false, "foreign")
}

func TestRokuDelayedFinishWithoutTickCannotOverrideForeignDuration(t *testing.T) {
	qualifyRokuFinishOrder(t, false, "foreign-direct")
}

func qualifyRokuFinishOrder(t *testing.T, delayResult bool, interleave string) {
	t.Helper()
	var mu sync.Mutex
	loaded := false
	endPolls := 0
	var loads []string
	foreign := false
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
			foreignDuration := foreign
			mu.Unlock()
			if !isLoaded {
				_, _ = w.Write([]byte(`<player state="close" error="false"><plugin id="782875"/></player>`))
				return
			}
			position := time.Second
			if poll > 2 {
				position = 10 * time.Second
			}
			state := "play"
			if interleave == "close-echo" && poll > 3 {
				state = "close"
			}
			duration := 10000
			if foreignDuration {
				duration = 20000
			}
			_, _ = w.Write([]byte(fmt.Sprintf(`<player state="%s" error="false"><plugin id="782875"/><position>%d ms</position><duration>%d ms</duration></player>`, state, position.Milliseconds(), duration)))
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
	result := first()
	if !delayResult {
		update(t, m, result)
	}
	generation := result.(playResultMsg).loadGeneration
	if !delayResult && (tb.loadGeneration == 0 || tb.mediaURL == "") {
		t.Fatalf("first TUI Load did not establish an owned generation: generation=%d URL=%q err=%q", tb.loadGeneration, tb.mediaURL, m.errLine)
	}
	session.SetDuration(10 * time.Second)

	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	var finishEventFound bool
	var prior cast.Event
	for !finishEventFound {
		select {
		case ev := <-session.Events():
			if ev.Type != cast.EventFinished || ev.State.IdleReason != "FINISHED" {
				if ev.Type == cast.EventStatus {
					prior = ev
				}
				if delayResult {
					m.handleCastEvent(tb, ev)
				}
				continue
			}
			if ev.State.LoadGeneration != generation {
				t.Fatalf("Roku event generation=%d, TUI generation=%d", ev.State.LoadGeneration, tb.loadGeneration)
			}
			if interleave == "late-status" || interleave == "close-echo" || strings.HasPrefix(interleave, "foreign") {
				initial := session.Snapshot(time.Now()).UpdatedAt
				if strings.HasPrefix(interleave, "foreign") {
					mu.Lock()
					foreign = true
					mu.Unlock()
				}
				wait := time.Now().Add(3 * time.Second)
				for !session.Snapshot(time.Now()).UpdatedAt.After(initial) {
					if time.Now().After(wait) {
						t.Fatal("no subsequent ECP poll")
					}
					time.Sleep(10 * time.Millisecond)
				}
				t.Logf("subsequent ECP poll generation=%d", session.Snapshot(time.Now()).LoadGeneration)
				if interleave == "late-status" {
					if prior.Type != cast.EventStatus || prior.State.LoadGeneration != generation {
						t.Fatal("missing prior owned status")
					}
					m.handleCastEvent(tb, prior)
				}
			}
			if interleave != "" && interleave != "foreign-direct" {
				snapshot := session.Snapshot(time.Now())
				t.Logf("before tick: owned=%v snapshot=%s/%s generation=%d tabGeneration=%d", session.OwnsPlayback(), snapshot.PlayerState, snapshot.IdleReason, snapshot.LoadGeneration, tb.loadGeneration)
				update(t, m, tickMsg(time.Now()))
				t.Logf("after tick: queue=%d tabGeneration=%d", tb.q.Index(), tb.loadGeneration)
			}
			cmd := m.handleCastEvent(tb, ev)
			if strings.HasPrefix(interleave, "foreign") {
				if cmd != nil || tb.q.Index() != 0 {
					t.Fatal("foreign duration advanced the queue")
				}
				mu.Lock()
				got := append([]string(nil), loads...)
				mu.Unlock()
				t.Logf("ECP load sequence=%v, foreign observation clears ownership", got)
				if len(got) != 1 || got[0] != "A" {
					t.Fatalf("unexpected loads %v", got)
				}
				return
			}
			if delayResult {
				if cmd != nil {
					t.Fatal("advanced before load result was confirmed")
				}
				cmd = update(t, m, result)
				t.Logf("ECP FINISHED generation=%d delivered before result; queue index=%d, screen=%s, next command=%v", ev.State.LoadGeneration, tb.q.Index(), tb.state.PlayerState, cmd != nil)
			}
			if cmd == nil {
				t.Fatal("real Roku FINISHED event did not queue the next TUI Load")
			}
			runCmdUpdate(t, m, cmd)
			if duplicate := m.handleCastEvent(tb, ev); duplicate != nil {
				t.Fatal("duplicate terminal event queued another Load")
			}
			finishEventFound = true
		case <-deadline.C:
			t.Fatal("timed out waiting for Roku ECP natural-finish event")
		}
	}

	mu.Lock()
	got := append([]string(nil), loads...)
	mu.Unlock()
	t.Logf("ECP load sequence=%v", got)
	if len(got) != 2 || got[0] != "A" || got[1] != "B" {
		t.Fatalf("ECP load sequence=%v, want exactly [A B]", got)
	}
	if tb.q.Index() != 1 || tb.mediaTitle != "B" || tb.loadGeneration <= 1 {
		t.Fatalf("TUI did not commit the next load: index=%d title=%q generation=%d", tb.q.Index(), tb.mediaTitle, tb.loadGeneration)
	}
}

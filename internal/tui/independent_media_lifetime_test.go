package tui

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/media"
	"github.com/leonisauro/castui/internal/queue"
	"github.com/leonisauro/castui/internal/roku"
)

func TestIndependentRokuRejectedReplacementPreservesOldMedia(t *testing.T) {
	var mu sync.Mutex
	var oldURL, newURL string
	var seen [4]string
	var accepted, ambiguous bool
	clientHTTP := &http.Client{Timeout: time.Second}
	fetch := func(raw string) string {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			return "request error"
		}
		req.Header.Set("Range", "bytes=0-2")
		resp, err := clientHTTP.Do(req)
		if err != nil {
			return "transport error"
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode == http.StatusPartialContent {
			return fmt.Sprintf("%d:%s", resp.StatusCode, b)
		}
		return fmt.Sprint(resp.StatusCode)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/input/") {
			mu.Lock()
			defer mu.Unlock()
			url, title := r.URL.Query().Get("u"), r.URL.Query().Get("videoName")
			if title == "A" {
				oldURL = url
				seen[0] = fetch(url)
				w.WriteHeader(200)
				return
			}
			newURL = url
			seen[1], seen[2] = fetch(oldURL), fetch(newURL)
			if ambiguous {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					_ = conn.Close()
				}
				return
			}
			if !accepted {
				w.WriteHeader(403)
				return
			}
			w.WriteHeader(200)
			return
		}
		switch r.URL.Path {
		case "/keypress/Home":
			w.WriteHeader(200)
		case "/query/device-info":
			fmt.Fprint(w, "<device-info><friendly-device-name>Fixture Roku</friendly-device-name><model-name>Fixture</model-name></device-info>")
		case "/query/apps":
			fmt.Fprint(w, `<apps><app id="782875" type="appl">Media Assistant</app></apps>`)
		case "/query/active-app":
			fmt.Fprint(w, `<active-app><app id="782875" type="appl">Media Assistant</app></active-app>`)
		case "/query/media-player":
			fmt.Fprint(w, `<player state="play" error="false"><plugin id="782875"/><position>1000 ms</position><duration>10000 ms</duration></player>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	rclient := roku.NewClient("fixture.invalid", 8060)
	rclient.BaseURL = server.URL
	rclient.HTTP = server.Client()
	sess, err := roku.NewSessionClient(context.Background(), rclient)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	ms, err := media.NewForPeer("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	defer ms.Close()
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.session = sess
	tb.media = ms
	m.bindSessionCapabilities(tb)
	dir := t.TempDir()
	makeItem := func(id, title, body string) queue.Item {
		p := filepath.Join(dir, id+".mp4")
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return queue.Item{ID: id, Title: title, Source: queue.Source{Path: p, MIME: "video/mp4"}}
	}
	a, b := makeItem("a", "A", "AAABBB"), makeItem("b", "B", "XXXYYY")
	update(t, m, m.playItemCmd(tb, a)())
	if tb.mediaTitle != "A" {
		t.Fatal("first load failed")
	}
	rejected := m.playItemCmd(tb, b)().(playResultMsg)
	if rejected.err == nil {
		t.Fatal("expected receiver refusal")
	}
	update(t, m, rejected)
	mu.Lock()
	old, newer := oldURL, newURL
	first, oldDuring, newDuring := seen[0], seen[1], seen[2]
	mu.Unlock()
	oldAfter, newAfter := fetch(old), fetch(newer)
	t.Logf("HTTP first=%s old_during=%s candidate_during=%s old_after_403=%s candidate_after_403=%s TUI=%q", first, oldDuring, newDuring, oldAfter, newAfter, tb.mediaTitle)
	if first != "206:AAA" || oldDuring != "206:AAA" || newDuring != "206:XXX" || oldAfter != "206:AAA" || newAfter != "404" || tb.mediaTitle != "A" {
		t.Fatal("failed replacement invalidated old media or retained definitely rejected capability")
	}
	mu.Lock()
	ambiguous = true
	mu.Unlock()
	c := makeItem("c", "C", "CCCDDD")
	uncertain := m.playItemCmd(tb, c)().(playResultMsg)
	if uncertain.err == nil {
		t.Fatal("expected dropped response")
	}
	update(t, m, uncertain)
	mu.Lock()
	ambiguous = false
	uncertainURL := newURL
	mu.Unlock()
	t.Logf("response dropped: old=%s uncertain=%s", fetch(old), fetch(uncertainURL))
	if fetch(old) != "206:AAA" || fetch(uncertainURL) != "206:CCC" {
		t.Fatal("ambiguous receiver acceptance invalidated media")
	}
	// A later definite rejection must not destroy the previous uncertain capability.
	update(t, m, m.playItemCmd(tb, b)())
	if fetch(old) != "206:AAA" || fetch(uncertainURL) != "206:CCC" {
		t.Fatal("definite rejection destroyed prior uncertain selection")
	}
	mu.Lock()
	accepted = true
	mu.Unlock()
	update(t, m, m.playItemCmd(tb, b)())
	mu.Lock()
	latest := newURL
	oldDuring, newDuring = seen[1], seen[2]
	mu.Unlock()
	t.Logf("accepted replacement: old_during=%s candidate_during=%s old_after=%s latest_after=%s TUI=%q", oldDuring, newDuring, fetch(old), fetch(latest), tb.mediaTitle)
	if oldDuring != "206:AAA" || newDuring != "206:XXX" || fetch(old) != "404" || fetch(latest) != "206:XXX" || fetch(uncertainURL) != "404" || tb.mediaTitle != "B" {
		t.Fatal("accepted replacement did not retire old capability")
	}
	if cmd := m.stopOwnMediaCmd(tb); cmd != nil {
		update(t, m, cmd())
	} else {
		t.Fatal("stop not scheduled")
	}
	t.Logf("acknowledged Stop: latest=%s", fetch(latest))
	if fetch(latest) != "404" {
		t.Fatal("acknowledged Stop retained capability")
	}
}

func TestIndependentRemoteReplacementOnlyRetiresLocalAfterAcceptance(t *testing.T) {
	m, f := newTestModel(t)
	tb := m.tab()
	ms, err := media.NewForPeer("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	defer ms.Close()
	tb.media = ms
	path := filepath.Join(t.TempDir(), "a.mp4")
	if err := os.WriteFile(path, []byte("AAA"), 0600); err != nil {
		t.Fatal(err)
	}
	update(t, m, m.playItemCmd(tb, queue.Item{ID: "a", Title: "Local", Source: queue.Source{Path: path, MIME: "video/mp4"}})())
	local := tb.mediaURL
	response := func() int {
		r, err := http.Get(local)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		return r.StatusCode
	}
	if response() != 200 {
		t.Fatal("local stream absent")
	}
	f.cmdErr = fmt.Errorf("synthetic ambiguous remote load")
	update(t, m, m.playItemCmd(tb, auditItem("b", "Remote"))())
	if response() != 200 {
		t.Fatal("failed remote load unexpectedly revoked local stream")
	}
	f.cmdErr = nil
	update(t, m, m.playItemCmd(tb, auditItem("b", "Remote"))())
	t.Logf("accepted remote replacement: prior local HTTP=%d", response())
	if response() != 404 {
		t.Fatal("accepted remote load left prior local media exposed")
	}
}

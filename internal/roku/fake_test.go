package roku

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeECP is an in-memory Roku ECP endpoint for tests.
type fakeECP struct {
	mu                sync.Mutex
	deviceInfo        string
	apps              string
	activeApp         string
	mediaPlayer       string
	mediaQueue        []string
	mediaErr          bool
	posts             []string
	postDelayKey      string
	postDelay         time.Duration
	failPostKey       string
	failPostLeft      int
	simulateMediaKeys bool
}

func newFakeECP() *fakeECP {
	return &fakeECP{
		deviceInfo:  fixtureDeviceInfo("RokuTestReceiver", "Roku Test Model", "MODEL-TEST-1", "SERIAL-TEST-1", "PowerOn", false),
		apps:        fixtureApps("12", "Netflix", "782875", "Media Assistant"),
		activeApp:   fixtureActiveApp("562859", "Home"),
		mediaPlayer: fixtureMediaPlayer("close", false, 0, 0),
	}
}

func (f *fakeECP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	if r.Method == http.MethodPost {
		// Record the wire-escaped path (EscapedPath), not the decoded
		// URL.Path, so encoding assertions (e.g. Lit_%20) verify what
		// actually went on the wire.
		rec := r.URL.EscapedPath()
		if r.URL.RawQuery != "" {
			rec += "?" + r.URL.RawQuery
		}
		f.posts = append(f.posts, rec)
		if f.simulateMediaKeys && strings.EqualFold(path.Dir(r.URL.Path), "/keypress") {
			if mp, err := parseMediaPlayer([]byte(f.mediaPlayer)); err == nil {
				switch strings.ToLower(path.Base(r.URL.Path)) {
				case "fwd":
					mp.State = "pause"
					mp.Position = min(mp.Duration, mp.Position+10*time.Second)
				case "rev":
					mp.State = "pause"
					mp.Position -= 10 * time.Second
					if mp.Position < 0 {
						mp.Position = 0
					}
				case "play":
					mp.State = "play"
				case "pause":
					mp.State = "pause"
				}
				f.mediaPlayer = fixtureMediaPlayerPlugin(mp.State, false, mp.PluginID, mp.Position, mp.Duration)
			}
		}
		delay := time.Duration(0)
		if f.postDelayKey != "" && strings.EqualFold(path.Base(r.URL.Path), f.postDelayKey) {
			delay = f.postDelay
		}
		fail := false
		if f.failPostLeft > 0 && strings.EqualFold(path.Base(r.URL.Path), f.failPostKey) {
			fail = true
			f.failPostLeft--
		}
		f.mu.Unlock()
		if delay > 0 {
			time.Sleep(delay) // emulate a receiver that accepted but delayed its reply
		}
		if fail {
			http.Error(w, "fixture key rejection", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/query/device-info":
		io.WriteString(w, f.deviceInfo)
	case "/query/apps":
		io.WriteString(w, f.apps)
	case "/query/active-app":
		io.WriteString(w, f.activeApp)
	case "/query/media-player":
		if f.mediaErr {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		resp := f.mediaPlayer
		if len(f.mediaQueue) > 0 {
			resp = f.mediaQueue[0]
			f.mediaQueue = f.mediaQueue[1:]
		}
		io.WriteString(w, resp)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeECP) setDeviceInfo(x string) { f.mu.Lock(); f.deviceInfo = x; f.mu.Unlock() }
func (f *fakeECP) setApps(x string)       { f.mu.Lock(); f.apps = x; f.mu.Unlock() }
func (f *fakeECP) setActive(id, name string) {
	f.mu.Lock()
	f.activeApp = fixtureActiveApp(id, name)
	f.mu.Unlock()
}
func (f *fakeECP) setMedia(x string)  { f.mu.Lock(); f.mediaPlayer = x; f.mu.Unlock() }
func (f *fakeECP) setMediaErr(b bool) { f.mu.Lock(); f.mediaErr = b; f.mu.Unlock() }
func (f *fakeECP) delayPost(key string, delay time.Duration) {
	f.mu.Lock()
	f.postDelayKey, f.postDelay = key, delay
	f.mu.Unlock()
}
func (f *fakeECP) failPost(key string, count int) {
	f.mu.Lock()
	f.failPostKey, f.failPostLeft = key, count
	f.mu.Unlock()
}
func (f *fakeECP) simulatePlaybackKeys() { f.mu.Lock(); f.simulateMediaKeys = true; f.mu.Unlock() }
func (f *fakeECP) enqueueMedia(xs ...string) {
	f.mu.Lock()
	f.mediaQueue = append(f.mediaQueue, xs...)
	f.mu.Unlock()
}
func (f *fakeECP) postList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.posts...)
}

func fakeClient(t *testing.T, f *fakeECP) *Client {
	t.Helper()
	ts := httptest.NewServer(f)
	t.Cleanup(ts.Close)
	c := NewClient("127.0.0.1", ECPPort)
	c.BaseURL = ts.URL
	return c
}

func fixtureDeviceInfo(name, model, number, serial, power string, hasPlayOnRoku bool) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" ?>
<device-info>
  <friendly-device-name>%s</friendly-device-name>
  <model-name>%s</model-name>
  <model-number>%s</model-number>
  <serial-number>%s</serial-number>
  <power-mode>%s</power-mode>
  <ecp-setting-mode>enabled</ecp-setting-mode>
  <has-play-on-roku>%v</has-play-on-roku>
  <supports-airplay>true</supports-airplay>
</device-info>`, name, model, number, serial, power, hasPlayOnRoku)
}

// fixtureApps takes id/name pairs.
func fixtureApps(pairs ...string) string {
	s := "<?xml version=\"1.0\" encoding=\"UTF-8\" ?>\n<apps>\n"
	for i := 0; i+1 < len(pairs); i += 2 {
		s += fmt.Sprintf("\t<app id=%q type=\"appl\" version=\"1.0\">%s</app>\n", pairs[i], pairs[i+1])
	}
	return s + "</apps>"
}

func fixtureActiveApp(id, name string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" ?>
<active-app>
  <app id=%q type="appl" version="1.0">%s</app>
</active-app>`, id, name)
}

func fixtureMediaPlayer(state string, isErr bool, pos, dur time.Duration) string {
	return fixtureMediaPlayerPlugin(state, isErr, MediaAssistantAppID, pos, dur)
}

func fixtureMediaPlayerPlugin(state string, isErr bool, pluginID string, pos, dur time.Duration) string {
	s := fmt.Sprintf(`<player state=%q error="%v">`, state, isErr)
	s += fmt.Sprintf("\n  <plugin id=%q name=\"Media Assistant\" bandwidth=\"0\"/>", pluginID)
	if pos >= 0 {
		s += fmt.Sprintf("\n  <position>%d ms</position>", pos.Milliseconds())
	}
	if dur > 0 {
		s += fmt.Sprintf("\n  <duration>%d ms</duration>", dur.Milliseconds())
	}
	return s + "\n</player>"
}

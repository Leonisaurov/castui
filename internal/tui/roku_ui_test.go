package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
)

// fakeRoku implements Session + RelativeVolume + Hinter but deliberately NOT
// VolumeController, mirroring the real Roku session.
type fakeRoku struct {
	calls  []string
	events chan cast.Event
	state  cast.State
	hint   string
	keyErr error
	owns   bool
	closed bool
}

func newFakeRoku() *fakeRoku {
	return &fakeRoku{events: make(chan cast.Event, 8), state: cast.State{PlayerState: "IDLE"}, owns: true}
}

func (f *fakeRoku) record(s string) { f.calls = append(f.calls, s) }

func (f *fakeRoku) has(prefix string) bool {
	for _, c := range f.calls {
		if c == prefix || strings.HasPrefix(c, prefix+":") {
			return true
		}
	}
	return false
}

func (f *fakeRoku) Load(_ context.Context, m cast.Media) error {
	f.record("Load:" + m.Title)
	return nil
}
func (f *fakeRoku) Play(context.Context) error  { f.record("Play"); return nil }
func (f *fakeRoku) Pause(context.Context) error { f.record("Pause"); return nil }
func (f *fakeRoku) Stop(context.Context) error  { f.record("Stop"); return nil }
func (f *fakeRoku) Seek(_ context.Context, pos time.Duration) error {
	f.record("Seek:" + pos.String())
	return nil
}
func (f *fakeRoku) Status(context.Context) (cast.State, error) {
	f.record("Status")
	return f.state, nil
}
func (f *fakeRoku) Snapshot(time.Time) cast.State { return f.state }
func (f *fakeRoku) Events() <-chan cast.Event     { return f.events }
func (f *fakeRoku) Close() error                  { f.record("Close"); f.closed = true; return nil }
func (f *fakeRoku) VolumeStep(_ context.Context, up bool) error {
	f.record(fmt.Sprintf("VolumeStep:%v", up))
	return nil
}
func (f *fakeRoku) ToggleMute(context.Context) error { f.record("ToggleMute"); return nil }
func (f *fakeRoku) Hint() string                     { return f.hint }
func (f *fakeRoku) OwnsPlayback() bool               { return f.owns }
func (f *fakeRoku) Key(_ context.Context, key string) error {
	f.record("Key:" + key)
	return f.keyErr
}

func TestRokuRelativeVolumeUI(t *testing.T) {
	m, _ := newTestModel(t)
	r := newFakeRoku()
	m.tab().session = r
	m.tab().events = r.events
	m.bindSessionCapabilities(m.tab())

	if _, ok := any(r).(VolumeController); ok {
		t.Fatal("the Roku fake must not implement VolumeController")
	}
	if m.tab().volumeCtl != nil || m.tab().relVol == nil {
		t.Fatalf("capabilities: absolute=%v relative=%v", m.tab().volumeCtl != nil, m.tab().relVol != nil)
	}

	m.tab().volumeKnown = true
	m.tab().volume = 50
	runCmd(t, update(t, m, key("up")))
	if !r.has("VolumeStep:true") {
		t.Fatalf("up did not call VolumeStep(true): %v", r.calls)
	}
	if m.tab().volume != 50 {
		t.Fatalf("absolute volume changed in relative mode: %d", m.tab().volume)
	}
	runCmd(t, update(t, m, key("down")))
	if !r.has("VolumeStep:false") {
		t.Fatalf("down did not call VolumeStep(false): %v", r.calls)
	}
	runCmd(t, update(t, m, key("m")))
	if !r.has("ToggleMute") || !m.tab().muted {
		t.Fatalf("m did not toggle mute: calls=%v muted=%v", r.calls, m.tab().muted)
	}

	before := len(r.calls)
	runCmd(t, update(t, m, key("r")))
	for _, c := range r.calls[before:] {
		if strings.HasPrefix(c, "ReceiverVolume") || strings.HasPrefix(c, "SetVolume") {
			t.Fatalf("r called absolute volume on Roku: %v", r.calls[before:])
		}
	}
	if !r.has("Status") {
		t.Fatal("r did not refresh status")
	}

	view := renderString(m)
	if !strings.Contains(view, "vol sistema (↑/↓)") {
		t.Fatalf("view does not show relative volume:\n%s", view)
	}
}

func TestPickerShowsRokuHint(t *testing.T) {
	m := New(context.Background(), Options{
		Devices: []device.Device{
			{Kind: device.KindCast, Name: "CastTestReceiverA", Host: "192.0.2.24", Port: 8009},
			{Kind: device.KindRoku, Name: "RokuTestReceiver", Host: "192.0.2.40", Port: 8060,
				Model: "Roku Test Model", Hint: "instala Media Assistant (canal 782875)"},
		},
		State:  &config.State{},
		Debugf: func(string, ...any) {},
	})
	defer m.Shutdown()
	m.width = 100

	view := renderString(m)
	if !strings.Contains(view, "CastTestReceiverA") || !strings.Contains(view, "[roku-ecp]") {
		t.Fatalf("picker view:\n%s", view)
	}
	if strings.Contains(view, "↳") {
		t.Fatalf("hint shown for the non-selected Cast device:\n%s", view)
	}
	update(t, m, key("down"))
	view = renderString(m)
	if !strings.Contains(view, "↳ instala Media Assistant (canal 782875)") {
		t.Fatalf("selected Roku hint missing:\n%s", view)
	}
}

func TestRokuHintBannerAfterConnect(t *testing.T) {
	m, _ := newTestModel(t)
	r := newFakeRoku()
	r.hint = "instala Media Assistant (canal 782875)"
	m.tab().session = r
	m.bindSessionCapabilities(m.tab())
	if m.tab().hintBanner != r.hint {
		t.Fatalf("hintBanner = %q", m.tab().hintBanner)
	}
	if view := renderString(m); !strings.Contains(view, "Roku: instala Media Assistant") {
		t.Fatalf("banner missing:\n%s", view)
	}
}

func TestRokuAutoAdvanceOnFinished(t *testing.T) {
	m, _ := newTestModel(t)
	startOwnedLoad(m.tab())
	r := newFakeRoku()
	m.tab().session = r
	m.tab().events = r.events
	m.bindSessionCapabilities(m.tab())
	m.tab().q.Replace(qitem("a", "A"), qitem("b", "B"))
	m.tab().state = cast.State{PlayerState: "PLAYING", MediaSessionID: 1}
	m.tab().mediaURL = "http://x/media.mp4?t=1"

	cmd := m.handleCastEvent(m.tab(), cast.Event{
		Type:  cast.EventFinished,
		State: cast.State{PlayerState: "IDLE", IdleReason: "FINISHED", MediaSessionID: 1, LoadGeneration: 1},
	})
	if cmd == nil {
		t.Fatal("no auto-advance command")
	}
	runCmd(t, cmd)
	if !r.has("Load:B") {
		t.Fatalf("next item not loaded on Roku: %v", r.calls)
	}
}

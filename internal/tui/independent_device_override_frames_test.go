package tui

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/queue"
	"github.com/leonisauro/castui/internal/termimage"
)

func TestIndependentDeviceOverridesActualFrames(t *testing.T) {
	d := t.TempDir()
	aPath := independentVideo(t, d, "alpha", "red", "2")
	bPath := independentVideo(t, d, "beta", "blue", "2")
	m, _ := newTestModel(t)
	a := m.tab()
	a.dev = device.Device{Kind: device.KindRoku, ID: "fixture-alpha", Name: "Alpha"}
	b := addTab(t, m, device.Device{Kind: device.KindRoku, ID: "fixture-beta", Name: "Beta"}, newFakeRoku())
	m.cfgAppearance.VideoArtwork = "off"
	m.cfgAppearance.ImageBackend = "none"
	m.cfgDeviceAppearance = map[string]config.DeviceAppearance{a.dev.PhysicalID(): {VideoArtwork: "auto", ImageBackend: "unicode"}}
	m.graphicsCaps = termimage.Caps{Backend: termimage.BackendUnicode, TrueColor: true, Interactive: true, Source: "synthetic"}
	for _, p := range []struct {
		tb          *tab
		path, title string
	}{{a, aPath, "Alpha"}, {b, bPath, "Beta"}} {
		p.tb.nextLoadGeneration = 1
		_, cmd := m.Update(playResultMsg{tabID: p.tb.id, loadGeneration: 1, item: queue.Item{Title: p.title, Source: queue.Source{Path: p.path}}, url: "http://fixture.invalid/" + p.title + ".mp4"})
		r := independentArtResult(t, cmd)
		if r.err != nil {
			t.Fatal(r.err)
		}
		m.Update(r)
	}
	aa := m.artworkTile(a, kindVideo, 12, 4)
	bb := m.artworkTile(b, kindVideo, 12, 4)
	t.Logf("global=%s/%s A=%s/%s A_frame_bytes=%d A_drawn=%t B=%s/%s B_frame_bytes=%d B_drawn=%t", m.currentVideoArtwork(), m.currentImageBackend(), m.videoArtworkPreference(a), m.imageBackendPreference(a), len(a.artwork), strings.Contains(aa, "▀"), m.videoArtworkPreference(b), m.imageBackendPreference(b), len(b.artwork), strings.Contains(bb, "▀"))
	if len(a.artwork) == 0 || !a.artworkGenerated || !strings.Contains(aa, "▀") || len(b.artwork) != 0 || strings.Contains(bb, "▀") {
		t.Fatal("device override isolated rendering failed")
	}
}

// TestPTYDeviceArtworkOverrideFrames presents actual, separately decoded
// synthetic clips in the production F1 Bubble Tea screen. The user can switch
// between two stable IDs with Tab/Shift+Tab; each view keeps its own pixels,
// queue and playback state while the global preference is off.
func TestPTYDeviceArtworkOverrideFrames(t *testing.T) {
	if os.Getenv("CASTUI_PTY_ARTWORK") != "1" {
		t.Skip("requires an explicitly allocated PTY and synthetic local media")
	}
	dir := t.TempDir()
	red := independentVideo(t, dir, "pty-red", "red", "2")
	blue := independentVideo(t, dir, "pty-blue", "blue", "2")
	m, _ := newTestModel(t)
	a := m.tab()
	a.dev = device.Device{Kind: device.KindRoku, ID: "fixture-pty-alpha", Name: "Alpha red"}
	b := m.newTab(device.Device{Kind: device.KindRoku, ID: "fixture-pty-beta", Name: "Beta blue"})
	aID, bID := a.dev.PhysicalID(), b.dev.PhysicalID()
	b.connecting = false
	b.connected = true
	m.cfgAppearance = config.Appearance{VideoArtwork: "off", ImageBackend: "none"}
	m.cfgDeviceAppearance = map[string]config.DeviceAppearance{
		a.dev.PhysicalID(): {VideoArtwork: "auto", ImageBackend: "unicode"},
		b.dev.PhysicalID(): {VideoArtwork: "auto", ImageBackend: "unicode"},
	}
	m.graphicsCaps = termimage.Caps{Backend: termimage.BackendUnicode, TrueColor: true, Interactive: true, Source: "synthetic PTY fixture"}
	for _, spec := range []struct {
		tb    *tab
		path  string
		title string
	}{{a, red, "Alpha red"}, {b, blue, "Beta blue"}} {
		spec.tb.nextLoadGeneration = 1
		_, cmd := m.Update(playResultMsg{tabID: spec.tb.id, loadGeneration: 1,
			item: queue.Item{ID: spec.title, Title: spec.title, Source: queue.Source{Path: spec.path}},
			url:  "http://fixture.invalid/" + strings.ReplaceAll(spec.title, " ", "-") + ".mp4"})
		art := independentArtResult(t, cmd)
		if art.err != nil || len(art.data) == 0 || !art.generatedVideo {
			t.Fatalf("could not decode %s F1 frame: bytes=%d generated=%t err=%v", spec.title, len(art.data), art.generatedVideo, art.err)
		}
		m.Update(art)
	}
	if len(a.artwork) == 0 || len(b.artwork) == 0 || !a.artworkGenerated || !b.artworkGenerated {
		t.Fatal("both device-specific real frames must be ready before opening F1")
	}
	aState, bState := a.state, b.state
	aItems, bItems := a.q.Items(), b.q.Items()
	aURL, bURL := a.mediaURL, b.mediaURL
	p := tea.NewProgram(m)
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	if expected := os.Getenv("CASTUI_PTY_EXPECT_SIZE"); expected != "" && expected != fmt.Sprintf("%dx%d", m.width, m.height) {
		t.Fatalf("PTY reported %dx%d, expected %s", m.width, m.height, expected)
	}
	if m.active != 0 || m.tab() != a {
		t.Fatalf("return from Beta did not restore Alpha F1: active=%d", m.active)
	}
	if a.dev.PhysicalID() != aID || b.dev.PhysicalID() != bID || aID == bID {
		t.Fatalf("device identities changed while switching views: %q %q", a.dev.PhysicalID(), b.dev.PhysicalID())
	}
	if a.state != aState || b.state != bState || !reflect.DeepEqual(a.q.Items(), aItems) || !reflect.DeepEqual(b.q.Items(), bItems) || a.mediaURL != aURL || b.mediaURL != bURL {
		t.Fatal("artwork or tab navigation changed playback, queue, or media URL")
	}
	t.Logf("real F1 PTY %dx%d; global=off/none; alpha=%dB red frame, beta=%dB blue frame; stable IDs preserved; queues/playback unchanged", m.width, m.height, len(a.artwork), len(b.artwork))
}

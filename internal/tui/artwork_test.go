package tui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/leonisauro/castui/internal/termimage"
)

func TestArtworkLoadDropsStaleTabResults(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	mediaPath := filepath.Join(t.TempDir(), "track.mp3")
	if err := os.WriteFile(mediaPath, []byte("fixture media"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(mediaPath), "cover.png"), artworkPNG(t), 0600); err != nil {
		t.Fatal(err)
	}
	tb.filePath = mediaPath
	tb.artworkGen = 1
	stale := m.artworkCmd(tb, mediaPath, tb.artworkGen)().(artworkResultMsg)
	if stale.err != nil || len(stale.data) == 0 {
		t.Fatalf("local artwork load = %d bytes, %v", len(stale.data), stale.err)
	}

	m.clearArtwork(tb)
	m.Update(stale)
	if len(tb.artwork) != 0 {
		t.Fatal("stale artwork result overwrote the current tab")
	}
	current := m.artworkCmd(tb, mediaPath, tb.artworkGen)().(artworkResultMsg)
	m.Update(current)
	if len(tb.artwork) == 0 || tb.artworkPath == "" {
		t.Fatal("current local artwork was not attached to its tab")
	}
}

func TestArtworkDisplayCleansOnViewChangeAndResize(t *testing.T) {
	m, _ := newTestModel(t)
	m.graphicsCaps = termimage.Caps{Backend: termimage.BackendKitty, TrueColor: true, Interactive: true, Source: "test"}
	m.cfgAppearance.ImageBackend = "kitty"
	tb := m.tab()
	tb.mediaURL = "http://fixture.invalid/media"
	tb.artwork = artworkPNG(t)

	first := renderString(m)
	if !strings.Contains(first, "\x1b_Ga=T") || !m.artworkDisplay.Visible() {
		t.Fatal("player view did not display Kitty artwork")
	}
	m.Update(tea.WindowSizeMsg{Width: 96, Height: 28})
	resized := renderString(m)
	if !strings.Contains(resized, "a=d") || !strings.Contains(resized, "\x1b_Ga=T") {
		t.Fatal("resize did not clear and redraw Kitty artwork")
	}
	m.fullSettingsOpen = true
	settings := renderString(m)
	if !strings.Contains(settings, "a=d") || m.artworkDisplay.Visible() {
		t.Fatal("view transition did not clear the Kitty placement")
	}
}

func TestDisabledGraphicsUseExistingTextTile(t *testing.T) {
	m, _ := newTestModel(t)
	m.graphicsCaps = termimage.Caps{Backend: termimage.BackendKitty, Interactive: true, Source: "test"}
	m.cfgAppearance.ImageBackend = "none"
	tb := m.tab()
	tb.mediaURL = "http://fixture.invalid/media"
	tb.artwork = artworkPNG(t)
	got := m.artworkTile(tb, kindVideo, 8, 4)
	if strings.Contains(got, "\x1b_G") || strings.Contains(got, "\x1bPq") || strings.Contains(got, "▀") {
		t.Fatal("disabled graphics mode emitted an image; expected the text tile")
	}
}

func TestGraphicsCleanupOnExit(t *testing.T) {
	m, _ := newTestModel(t)
	m.graphicsCaps = termimage.Caps{Backend: termimage.BackendKitty, Interactive: true, Source: "test"}
	m.cfgAppearance.ImageBackend = "kitty"
	tb := m.tab()
	tb.mediaURL = "http://fixture.invalid/media"
	tb.artwork = artworkPNG(t)
	if !strings.Contains(renderString(m), "\x1b_Ga=T") {
		t.Fatal("precondition: image was not rendered")
	}
	if cleanup := m.GraphicsCleanup(); !strings.Contains(cleanup, "a=d") || m.artworkDisplay.Visible() {
		t.Fatalf("exit cleanup = %q, visible=%t", cleanup, m.artworkDisplay.Visible())
	}
}

func artworkPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 20, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 20; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 11), G: uint8(y * 19), B: 100, A: 255})
		}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

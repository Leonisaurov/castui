package tui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/termimage"
)

func TestArtworkCommandExtractsVideoFrameAfterSidecarLookup(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("optional local ffmpeg is unavailable")
	}
	mediaPath := filepath.Join(t.TempDir(), "fixture.mp4")
	cmd := exec.Command(ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-threads", "1", "-f", "lavfi", "-i", "color=c=red:s=64x48:d=2", "-t", "2", "-pix_fmt", "yuv420p", mediaPath)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create synthetic local video: %v: %s", err, output)
	}

	m, _ := newTestModel(t)
	tb := m.tab()
	tb.filePath = mediaPath
	tb.artworkGen = 1
	msg, ok := m.artworkCmd(tb, mediaPath, tb.artworkGen)().(artworkResultMsg)
	if !ok || msg.err != nil || msg.mediaPath != mediaPath || msg.artworkPath != mediaPath || len(msg.data) == 0 {
		t.Fatalf("video artwork = (%t, %q, %d bytes, %v)", ok, msg.artworkPath, len(msg.data), msg.err)
	}
	if _, _, err := image.Decode(bytes.NewReader(msg.data)); err != nil {
		t.Fatalf("ffmpeg frame is not a real supported image: %v", err)
	}
	if _, err := os.Stat(mediaPath); err != nil {
		t.Fatalf("synthetic source video was modified or removed: %v", err)
	}
}

func TestArtworkClearCancelsCurrentExtractionAndDropsStaleResult(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	parent, cancelParent := context.WithCancel(context.Background())
	defer cancelParent()
	tb.subCtx = parent
	tb.filePath = filepath.Join(t.TempDir(), "missing.mp4")
	tb.artworkGen = 1
	oldGen := tb.artworkGen
	cmd := m.artworkCmd(tb, tb.filePath, oldGen)
	if tb.artworkCancel == nil {
		t.Fatal("artwork command did not retain a cancellation function")
	}
	m.clearArtwork(tb)
	if err := tb.subCtx.Err(); err != nil {
		t.Fatal("clearing artwork cancelled the entire tab context")
	}
	if tb.artworkCancel != nil || tb.artworkGen == oldGen {
		t.Fatal("clear did not cancel and invalidate the active artwork generation")
	}
	if got := cmd(); got != nil {
		t.Fatalf("cancelled pre-dispatch artwork command returned stale result: %T", got)
	}
}

func TestVideoArtworkOffSkipsFFmpegAndKeepsTileFallback(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	mediaPath := filepath.Join(t.TempDir(), "fixture.mp4")
	if err := os.WriteFile(mediaPath, []byte("synthetic video container"), 0600); err != nil {
		t.Fatal(err)
	}
	tb.filePath = mediaPath
	tb.artworkGen = 1
	m.cfgAppearance.VideoArtwork = "off"
	msg, ok := m.artworkCmd(tb, mediaPath, tb.artworkGen)().(artworkResultMsg)
	if !ok || msg.err != nil || len(msg.data) != 0 {
		t.Fatalf("disabled thumbnail result = (%t, %d bytes, %v)", ok, len(msg.data), msg.err)
	}
	tb.mediaURL = "http://fixture.invalid/owned.mp4"
	if got := m.artworkTile(tb, kindVideo, 8, 4); got == "" || strings.Contains(got, "\x1b_G") || strings.Contains(got, "\x1bPq") {
		t.Fatalf("missing video art did not fall back to the text tile: %q", got)
	}
}

func TestVideoArtworkSettingOffInvalidatesPendingGeneratedThumbnail(t *testing.T) {
	mediaPath := independentVideoPath(t, t.TempDir(), "pending")
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.filePath = mediaPath
	tb.mediaURL = "http://fixture.invalid/pending.mp4"
	tb.artworkGen = 4
	m.cfgAppearance.VideoArtwork = "auto"
	_ = m.artworkCmd(tb, mediaPath, tb.artworkGen) // retain an in-flight generation without invoking ffmpeg
	late := artworkResultMsg{tabID: tb.id, gen: tb.artworkGen, mediaPath: mediaPath, artworkPath: mediaPath, generatedVideo: true, data: artworkPNG(t)}
	m.fullSettingsTab = fullTabAppearance
	m.fullSettingsIdx = 1
	offCmd := m.fullSettingsAdjust(1)
	if m.currentVideoArtwork() != "off" || offCmd == nil || tb.artworkGen == late.gen {
		t.Fatalf("off transition did not invalidate pending frame: mode=%q cmd=%t oldgen=%d newgen=%d", m.currentVideoArtwork(), offCmd != nil, late.gen, tb.artworkGen)
	}
	m.Update(late)
	if len(tb.artwork) != 0 {
		t.Fatal("late generated frame became visible after turning automatic artwork off")
	}
	current, ok := offCmd().(artworkResultMsg)
	if !ok || current.err != nil || current.generatedVideo || len(current.data) != 0 {
		t.Fatalf("off-mode replacement = (%t, generated:%t bytes:%d err:%v)", ok, current.generatedVideo, len(current.data), current.err)
	}
	m.Update(current)
	if len(tb.artwork) != 0 || tb.artworkGenerated {
		t.Fatal("off mode retained a generated thumbnail")
	}
}

func TestVideoArtworkSettingOffPreservesExplicitSidecar(t *testing.T) {
	mediaPath := independentVideoPath(t, t.TempDir(), "explicit")
	explicit := filepath.Join(filepath.Dir(mediaPath), "explicit.cover.png")
	want := artworkPNG(t)
	if err := os.WriteFile(explicit, want, 0600); err != nil {
		t.Fatal(err)
	}
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.filePath = mediaPath
	tb.mediaURL = "http://fixture.invalid/explicit.mp4"
	tb.artworkGen = 5
	m.cfgAppearance.VideoArtwork = "auto"
	msg, ok := m.artworkCmd(tb, mediaPath, tb.artworkGen)().(artworkResultMsg)
	if !ok || msg.err != nil || msg.generatedVideo || msg.artworkPath != explicit || len(msg.data) == 0 {
		t.Fatalf("explicit sidecar result = (%t, path:%q generated:%t bytes:%d err:%v)", ok, msg.artworkPath, msg.generatedVideo, len(msg.data), msg.err)
	}
	m.Update(msg)
	before := append([]byte(nil), tb.artwork...)
	m.fullSettingsTab = fullTabAppearance
	m.fullSettingsIdx = 1
	if cmd := m.fullSettingsAdjust(1); cmd != nil {
		t.Fatal("turning off auto artwork unnecessarily reloaded an already visible explicit sidecar")
	}
	if m.currentVideoArtwork() != "off" || tb.artworkGenerated || tb.artworkPath != explicit || !bytes.Equal(tb.artwork, before) {
		t.Fatal("turning off automatic thumbnails removed or replaced explicit artwork")
	}
}

func TestGlobalVideoArtworkOffPreservesBackgroundExplicitSidecar(t *testing.T) {
	dir := t.TempDir()
	video := independentVideoPath(t, dir, "background-explicit")
	sidecar := filepath.Join(dir, "background-explicit.cover.png")
	want := artworkPNG(t)
	if err := os.WriteFile(sidecar, want, 0600); err != nil {
		t.Fatal(err)
	}
	m, _ := newTestModel(t)
	active := m.tab()
	active.filePath, active.mediaURL = independentVideoPath(t, dir, "active-generated"), "http://fixture.invalid/a.mp4"
	background := addTab(t, m, device.Device{Kind: device.KindRoku, Name: "FixtureArt", Host: "192.0.2.45", Port: 8060}, newFakeRoku())
	background.filePath, background.mediaURL = video, "http://fixture.invalid/b.mp4"
	msg, ok := m.artworkCmd(background, video, background.artworkGen)().(artworkResultMsg)
	if !ok || msg.err != nil || msg.generatedVideo || msg.artworkPath != sidecar || !bytes.Equal(msg.data, want) {
		t.Fatalf("background explicit sidecar precondition = (%t path:%q generated:%t bytes:%d err:%v)", ok, msg.artworkPath, msg.generatedVideo, len(msg.data), msg.err)
	}
	m.Update(msg)
	m.fullSettingsTab, m.fullSettingsIdx = fullTabAppearance, 1
	off := m.fullSettingsAdjust(1)
	applyArtworkSettingCmd(t, m, off)
	if m.currentVideoArtwork() != "off" || background.artworkPath != sidecar || background.artworkGenerated || !bytes.Equal(background.artwork, want) {
		t.Fatal("global off removed or replaced an explicit background sidecar")
	}
}

func TestVideoArtworkExtractionFailureKeepsFallbackAndCanBeDisabled(t *testing.T) {
	m, _ := newTestModel(t)
	tb := m.tab()
	path := independentVideoPath(t, t.TempDir(), "invalid-container")
	tb.filePath, tb.mediaURL = path, "http://fixture.invalid/broken.mp4"
	failed, ok := m.artworkCmd(tb, path, tb.artworkGen)().(artworkResultMsg)
	if !ok || failed.err == nil || len(failed.data) != 0 {
		t.Fatalf("unsupported local video should fail to produce art cleanly: valid=%t bytes=%d err=%v", ok, len(failed.data), failed.err)
	}
	m.Update(failed)
	if len(tb.artwork) != 0 || tb.artworkGenerated {
		t.Fatal("failed extraction left generated art visible")
	}
	m.fullSettingsTab, m.fullSettingsIdx = fullTabAppearance, 1
	off := m.fullSettingsAdjust(1)
	applyArtworkSettingCmd(t, m, off)
	if m.currentVideoArtwork() != "off" || len(tb.artwork) != 0 || tb.artworkGenerated {
		t.Fatal("disabling failed extraction did not retain a clean fallback tile")
	}
}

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

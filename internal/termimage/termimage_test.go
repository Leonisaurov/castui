package termimage

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDetectEnvironmentIsConservativeAndMultiplexerAware(t *testing.T) {
	cases := []struct {
		name        string
		env         map[string]string
		interactive bool
		want        Backend
		wantSource  string
	}{
		{name: "kitty", env: map[string]string{"TERM": "xterm-kitty", "TERM_PROGRAM": "kitty", "KITTY_WINDOW_ID": "42", "COLORTERM": "truecolor"}, interactive: true, want: BackendKitty, wantSource: "env:kitty"},
		{name: "term alone is not enough through ssh", env: map[string]string{"TERM": "xterm-kitty", "SSH_TTY": "1"}, interactive: true, want: BackendUnicode, wantSource: "env:ssh"},
		{name: "multiplexer is conservative", env: map[string]string{"TERM_PROGRAM": "kitty", "TMUX": "session"}, interactive: true, want: BackendUnicode, wantSource: "env:multiplexer"},
		{name: "explicit sixel terminal hint", env: map[string]string{"TERM": "xterm-256color", "CASTUI_SIXEL": "1"}, interactive: true, want: BackendSixel, wantSource: "env:CASTUI_SIXEL"},
		{name: "truecolor fallback", env: map[string]string{"TERM": "xterm-256color", "COLORTERM": "24bit"}, interactive: true, want: BackendUnicode, wantSource: "env:COLORTERM"},
		{name: "plain fallback", env: map[string]string{"TERM": "xterm-256color"}, interactive: true, want: BackendUnicode, wantSource: "default"},
		{name: "dumb terminal", env: map[string]string{"TERM": "dumb", "TERM_PROGRAM": "kitty"}, interactive: true, want: BackendNone, wantSource: "env:TERM=dumb"},
		{name: "redirected output", env: map[string]string{"TERM_PROGRAM": "kitty", "KITTY_WINDOW_ID": "42"}, want: BackendNone, wantSource: "not-a-tty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DetectEnvironment(tc.env, tc.interactive)
			if got.Backend != tc.want || got.Source != tc.wantSource {
				t.Fatalf("DetectEnvironment() = %+v, want backend=%s source=%s", got, tc.want, tc.wantSource)
			}
		})
	}
}

func TestResolvePreference(t *testing.T) {
	caps := Caps{Backend: BackendUnicode, TrueColor: true, Interactive: true, Source: "default"}
	for _, tc := range []struct {
		preference  string
		interactive bool
		want        Backend
	}{
		{preference: "auto", interactive: true, want: BackendUnicode},
		{preference: "kitty", interactive: true, want: BackendKitty},
		{preference: "sixel", interactive: true, want: BackendSixel},
		{preference: "none", interactive: true, want: BackendNone},
		{preference: "unknown", interactive: true, want: BackendUnicode},
		{preference: "kitty", interactive: false, want: BackendNone},
	} {
		t.Run(tc.preference, func(t *testing.T) {
			local := caps
			local.Interactive = tc.interactive
			if got := Resolve(tc.preference, local); got != tc.want {
				t.Fatalf("Resolve(%q) = %q, want %q", tc.preference, got, tc.want)
			}
		})
	}
}

func TestDetectionDoesNotWaitForTerminalResponse(t *testing.T) {
	done := make(chan Caps, 1)
	go func() {
		done <- DetectEnvironment(map[string]string{"TERM": "xterm-256color"}, true)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("metadata-only terminal detection waited for a response")
	}
}

func TestRenderersAndCleanup(t *testing.T) {
	art := pngFixture(t, 12, 8)
	kitty := NewRenderer(BackendKitty, true).Render(art, 8, 4)
	for _, want := range []string{"\x1b_Ga=T", "f=100", "c=8,r=4", "\x1b\\"} {
		if !strings.Contains(kitty, want) {
			t.Errorf("Kitty output missing %q", want)
		}
	}
	if got := Clear(BackendKitty, art); !strings.Contains(got, "a=d") {
		t.Fatalf("Kitty cleanup missing delete command: %q", got)
	}
	display := &Display{}
	display.Render(NewCache(1<<20), BackendKitty, art, 8, 4, true)
	if got := display.Hide(); !strings.Contains(got, "a=d") || display.Visible() {
		t.Fatalf("Display.Hide() = %q, visible=%t", got, display.Visible())
	}

	sixel := NewRenderer(BackendSixel, false).Render(art, 8, 4)
	if !strings.Contains(sixel, "\x1bPq") || !strings.Contains(sixel, "\x1b\\") {
		t.Fatalf("Sixel output is not a DCS image: %q", sixel[:min(len(sixel), 32)])
	}
	if !strings.Contains(sixel, "\x1b[s") || !strings.Contains(sixel, "\x1b[u") {
		t.Fatal("Sixel output must restore the cursor around the inline image")
	}

	unicode := NewRenderer(BackendUnicode, false).Render(art, 8, 4)
	if !strings.Contains(unicode, "▀") || !strings.Contains(unicode, "\x1b[38;5;") {
		t.Fatalf("Unicode renderer did not produce colored half-block output")
	}
	if got := NewRenderer(BackendNone, true).Render(art, 8, 4); got != "" {
		t.Fatalf("disabled backend emitted output: %q", got)
	}
}

func TestCellPixelsFromTerminalDimensions(t *testing.T) {
	if got, want := CellPixelsFromTerminalSize(80, 24, 800, 480), (CellPixels{Width: 10, Height: 20}); got != want {
		t.Fatalf("CellPixelsFromTerminalSize() = %+v, want %+v", got, want)
	}
	for _, dimensions := range [][4]int{{0, 24, 800, 480}, {80, 0, 800, 480}, {80, 24, 0, 480}, {80, 24, 800, 0}} {
		if got := CellPixelsFromTerminalSize(dimensions[0], dimensions[1], dimensions[2], dimensions[3]); got != DefaultCellPixels() {
			t.Errorf("invalid terminal dimensions %v yielded %+v, want fallback %+v", dimensions, got, DefaultCellPixels())
		}
	}
}

func TestSixelUsesReportedCellPixelGeometry(t *testing.T) {
	art := pngFixture(t, 12, 8)
	got := NewRendererWithCellPixels(BackendSixel, false, 10, 20).Render(art, 3, 2)
	if !strings.Contains(got, "\x1bPq\"1;1;30;40") {
		t.Fatalf("Sixel canvas did not use 10x20 pixel cells: %q", got[:min(len(got), 40)])
	}
}

func TestDisplayInvalidatesArtworkWhenCellGeometryChanges(t *testing.T) {
	art := pngFixture(t, 12, 8)
	display := &Display{}
	cache := NewCache(1 << 20)
	display.RenderWithCellPixels(cache, BackendKitty, art, 3, 2, true, 8, 16)
	got := display.RenderWithCellPixels(cache, BackendKitty, art, 3, 2, true, 10, 20)
	if !strings.Contains(got, "a=d") || !strings.Contains(got, "a=T") {
		t.Fatalf("geometry change did not delete and redraw Kitty artwork: %q", got[:min(len(got), 100)])
	}
}

func TestFitPreservesAspectRatio(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 4; x++ {
			if x < 2 {
				src.Set(x, y, color.RGBA{R: 255, A: 255})
			} else {
				src.Set(x, y, color.RGBA{B: 255, A: 255})
			}
		}
	}
	got := Fit(src, 4, 4)
	if got.Bounds().Dx() != 4 || got.Bounds().Dy() != 4 {
		t.Fatalf("Fit bounds = %v, want 4x4", got.Bounds())
	}
	if got.RGBAAt(1, 0).A != 0 || got.RGBAAt(1, 1).R < 200 || got.RGBAAt(2, 1).B < 200 {
		t.Fatalf("Fit did not letterbox a wide source without distorting it")
	}
}

func TestArtworkDimensionLimits(t *testing.T) {
	for _, bounds := range [][2]int{{0, 1}, {1, 0}, {MaxArtworkDimension + 1, 1}, {MaxArtworkDimension, MaxArtworkDimension}} {
		if !invalidDimensions(bounds[0], bounds[1]) {
			t.Errorf("invalidDimensions(%d, %d) = false", bounds[0], bounds[1])
		}
	}
	if invalidDimensions(3999, 3999) {
		t.Fatal("valid dimensions below the pixel cap were rejected")
	}
}

func TestRenderCacheAndInvalidArtwork(t *testing.T) {
	art := pngFixture(t, 6, 6)
	cache := NewCache(1 << 20)
	first := cache.Render(BackendUnicode, art, 8, 4, true)
	second := cache.Render(BackendUnicode, art, 8, 4, true)
	if first == "" || first != second || cache.hits != 1 {
		t.Fatalf("cache did not reuse the rendered image (hits=%d)", cache.hits)
	}
	if got := cache.Render(BackendKitty, []byte("not an image"), 8, 4, true); got != "" {
		t.Fatalf("invalid artwork produced terminal output: %q", got)
	}

	firstArt := pngFixture(t, 6, 6)
	secondArt := pngFixture(t, 7, 6)
	firstFrame := NewRenderer(BackendUnicode, true).Render(firstArt, 8, 4)
	bounded := NewCache(len(firstFrame) + 1)
	bounded.Render(BackendUnicode, firstArt, 8, 4, true)
	bounded.Render(BackendUnicode, secondArt, 8, 4, true)
	if bounded.used > bounded.max || bounded.lru.Len() != 1 {
		t.Fatalf("cache exceeded its LRU budget: used=%d max=%d entries=%d", bounded.used, bounded.max, bounded.lru.Len())
	}
}

func TestKittyChunkedPayloadUsesMatchingDeleteID(t *testing.T) {
	art := noisyPNG(t, 256, 256)
	output := NewRenderer(BackendKitty, true).Render(art, 8, 4)
	if strings.Count(output, "\x1b_G") < 2 || !strings.Contains(output, "m=1") || !strings.Contains(output, "m=0") {
		t.Fatal("large Kitty payload was not split into continuation chunks")
	}
	first := strings.SplitN(output, "\x1b\\", 2)[0]
	imageID := ""
	for _, field := range strings.Split(first, ",") {
		if strings.HasPrefix(field, "i=") {
			imageID = strings.TrimPrefix(field, "i=")
		}
	}
	cleanup := Clear(BackendKitty, art)
	if imageID == "" || !strings.Contains(cleanup, "i="+imageID) {
		t.Fatalf("Kitty delete ID does not match transmitted image: transmit=%q cleanup=%q", imageID, cleanup)
	}
}

func TestDisplayReplacesExistingArtwork(t *testing.T) {
	display := &Display{}
	cache := NewCache(1 << 20)
	first := pngFixture(t, 6, 6)
	second := pngFixture(t, 7, 6)
	display.Render(cache, BackendKitty, first, 8, 4, true)
	replacement := display.Render(cache, BackendKitty, second, 8, 4, true)
	if !strings.Contains(replacement, "a=d") || !strings.Contains(replacement, "a=T") {
		t.Fatal("replacing artwork did not delete the old Kitty image and draw the new one")
	}
}

func TestFindAndLoadLocalArtwork(t *testing.T) {
	dir := t.TempDir()
	mediaPath := filepath.Join(dir, "track.flac")
	if err := os.WriteFile(mediaPath, []byte("media"), 0600); err != nil {
		t.Fatal(err)
	}
	coverPath := filepath.Join(dir, "cover.png")
	if err := os.WriteFile(coverPath, pngFixture(t, 3, 2), 0600); err != nil {
		t.Fatal(err)
	}
	if got := FindArtwork(mediaPath); got != coverPath {
		t.Fatalf("FindArtwork() = %q, want %q", got, coverPath)
	}
	data, gotPath, err := LoadForMedia(mediaPath)
	if err != nil || gotPath != coverPath || len(data) == 0 {
		t.Fatalf("LoadForMedia() = (%d bytes, %q, %v)", len(data), gotPath, err)
	}
	if err := os.WriteFile(coverPath, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadForMedia(mediaPath); err == nil {
		t.Fatal("invalid sidecar artwork must return a decode error")
	}
	file, err := os.Create(coverPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(MaxArtworkBytes + 1); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadForMedia(mediaPath); err == nil {
		t.Fatal("oversized sidecar artwork was accepted")
	}
}

func TestLoadForMediaExtractsEmbeddedID3Artwork(t *testing.T) {
	for _, version := range []byte{3, 4} {
		t.Run(fmt.Sprintf("v2.%d", version), func(t *testing.T) {
			mediaPath := filepath.Join(t.TempDir(), "track.mp3")
			want := pngFixture(t, 3, 2)
			if err := os.WriteFile(mediaPath, id3APICFixture(version, want), 0600); err != nil {
				t.Fatal(err)
			}
			got, source, err := LoadForMedia(mediaPath)
			if err != nil || source != mediaPath || !bytes.Equal(got, want) {
				t.Fatalf("LoadForMedia() = (%d bytes, %q, %v), want embedded front cover from %q", len(got), source, err, mediaPath)
			}
		})
	}
}

func TestLoadForMediaPrefersSidecarToEmbeddedArtwork(t *testing.T) {
	dir := t.TempDir()
	mediaPath := filepath.Join(dir, "track.mp3")
	embedded := pngFixture(t, 3, 2)
	if err := os.WriteFile(mediaPath, id3APICFixture(4, embedded), 0600); err != nil {
		t.Fatal(err)
	}
	sidecar := pngFixture(t, 2, 3)
	coverPath := filepath.Join(dir, "cover.png")
	if err := os.WriteFile(coverPath, sidecar, 0600); err != nil {
		t.Fatal(err)
	}
	got, source, err := LoadForMedia(mediaPath)
	if err != nil || source != coverPath || !bytes.Equal(got, sidecar) {
		t.Fatalf("LoadForMedia() = (%d bytes, %q, %v), want sidecar %q", len(got), source, err, coverPath)
	}
}

func TestLoadForMediaExtractsID3v24ArtworkBeforeFooter(t *testing.T) {
	mediaPath := filepath.Join(t.TempDir(), "track.mp3")
	want := pngFixture(t, 3, 2)
	data := id3APICFixture(4, want)
	data[5] |= 0x10
	footer := append([]byte(nil), data[:10]...)
	copy(footer[:3], []byte("3DI"))
	data = append(data, footer...)
	if err := os.WriteFile(mediaPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	got, source, err := LoadForMedia(mediaPath)
	if err != nil || source != mediaPath || !bytes.Equal(got, want) {
		t.Fatalf("LoadForMedia() = (%d bytes, %q, %v), want embedded cover before footer", len(got), source, err)
	}
}

func TestLoadForMediaSkipsUnsynchronizedEmbeddedArtwork(t *testing.T) {
	mediaPath := filepath.Join(t.TempDir(), "track.mp3")
	data := id3APICFixture(3, pngFixture(t, 3, 2))
	data[5] |= 0x80
	if err := os.WriteFile(mediaPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	got, source, err := LoadForMedia(mediaPath)
	if err != nil || len(got) != 0 || source != "" {
		t.Fatalf("unsupported unsynchronized tag = (%d bytes, %q, %v), want no artwork", len(got), source, err)
	}
}

func TestLoadForMediaSkipsTagWithUnsynchronizedNonArtworkFrame(t *testing.T) {
	mediaPath := filepath.Join(t.TempDir(), "track.mp3")
	frame := []byte("TIT2")
	frame = append(frame, syncSafeFixtureSize(2)...)
	frame = append(frame, 0, 0x02, 0, 'x')
	frame = append(frame, id3APICFixture(4, pngFixture(t, 3, 2))[10:]...)
	data := append(id3HeaderFixture(4, 0, len(frame)), frame...)
	if err := os.WriteFile(mediaPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	got, source, err := LoadForMedia(mediaPath)
	if err != nil || len(got) != 0 || source != "" {
		t.Fatalf("tag with unsupported frame = (%d bytes, %q, %v), want no artwork", len(got), source, err)
	}
}

func TestLoadForMediaRejectsMalformedAndOversizedID3Tags(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{name: "truncated body", data: append(id3HeaderFixture(4, 0, 8), 0x00, 0x01)},
		{name: "oversized body", data: id3HeaderFixture(4, 0, maxEmbeddedID3TagBytes+1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mediaPath := filepath.Join(t.TempDir(), "track.mp3")
			if err := os.WriteFile(mediaPath, tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := LoadForMedia(mediaPath); err == nil {
				t.Fatal("malformed or oversized ID3 tag was accepted")
			}
		})
	}
}

func TestLoadForMediaExtractsEmbeddedFLACPicture(t *testing.T) {
	mediaPath := filepath.Join(t.TempDir(), "track.flac")
	want := pngFixture(t, 3, 2)
	if err := os.WriteFile(mediaPath, flacPictureFixture(3, want), 0600); err != nil {
		t.Fatal(err)
	}
	got, source, err := LoadForMedia(mediaPath)
	if err != nil || source != mediaPath || !bytes.Equal(got, want) {
		t.Fatalf("LoadForMedia() = (%d bytes, %q, %v), want embedded FLAC cover", len(got), source, err)
	}
}

func TestLoadForMediaExtractsEmbeddedMP4Artwork(t *testing.T) {
	for _, ext := range []string{".mp4", ".m4a"} {
		t.Run(ext, func(t *testing.T) {
			mediaPath := filepath.Join(t.TempDir(), "track"+ext)
			want := pngFixture(t, 3, 2)
			if err := os.WriteFile(mediaPath, mp4CoverFixture(want), 0600); err != nil {
				t.Fatal(err)
			}
			got, source, err := LoadForMedia(mediaPath)
			if err != nil || source != mediaPath || !bytes.Equal(got, want) {
				t.Fatalf("LoadForMedia() = (%d bytes, %q, %v), want embedded MP4 cover", len(got), source, err)
			}
		})
	}
}

func TestLoadForMediaPrefersSidecarToEmbeddedMP4Artwork(t *testing.T) {
	dir := t.TempDir()
	mediaPath := filepath.Join(dir, "track.m4a")
	embedded := pngFixture(t, 3, 2)
	if err := os.WriteFile(mediaPath, mp4CoverFixture(embedded), 0600); err != nil {
		t.Fatal(err)
	}
	sidecar := pngFixture(t, 2, 3)
	coverPath := filepath.Join(dir, "cover.png")
	if err := os.WriteFile(coverPath, sidecar, 0600); err != nil {
		t.Fatal(err)
	}
	got, source, err := LoadForMedia(mediaPath)
	if err != nil || source != coverPath || !bytes.Equal(got, sidecar) {
		t.Fatalf("LoadForMedia() = (%d bytes, %q, %v), want sidecar %q", len(got), source, err, coverPath)
	}
}

func TestFindArtworkPrefersMediaSpecificSidecarOverGenericCover(t *testing.T) {
	dir := t.TempDir()
	mediaPath := filepath.Join(dir, "selected.mp4")
	if err := os.WriteFile(mediaPath, []byte("synthetic video"), 0600); err != nil {
		t.Fatal(err)
	}
	generic := filepath.Join(dir, "cover.png")
	specific := filepath.Join(dir, "selected.jpg")
	if err := os.WriteFile(generic, pngFixture(t, 3, 2), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(specific, pngFixture(t, 2, 3), 0600); err != nil {
		t.Fatal(err)
	}
	if got := FindArtwork(mediaPath); got != specific {
		t.Fatalf("FindArtwork() = %q, want specific sidecar %q before generic %q", got, specific, generic)
	}
}

func TestLoadForMediaRejectsTruncatedEmbeddedArtworkContainers(t *testing.T) {
	cases := []struct {
		name string
		ext  string
		data []byte
	}{
		{name: "flac picture", ext: ".flac", data: append([]byte("fLaC"), 0x86, 0, 0, 12, 0, 0)},
		{name: "mp4 atom", ext: ".m4a", data: append(mp4FtypFixture(), mp4TestBox("moov", []byte{0, 0, 0, 20, 'u', 'd', 't', 'a'})...)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mediaPath := filepath.Join(t.TempDir(), "broken"+tc.ext)
			if err := os.WriteFile(mediaPath, tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := LoadForMedia(mediaPath); err == nil {
				t.Fatal("truncated embedded-artwork metadata was accepted")
			}
		})
	}
}

func flacPictureFixture(pictureType uint32, artwork []byte) []byte {
	var block []byte
	appendUint32 := func(value uint32) {
		var encoded [4]byte
		binary.BigEndian.PutUint32(encoded[:], value)
		block = append(block, encoded[:]...)
	}
	appendText := func(value string) {
		appendUint32(uint32(len(value)))
		block = append(block, value...)
	}
	appendUint32(pictureType)
	appendText("image/png")
	appendText("")
	appendUint32(3)
	appendUint32(2)
	appendUint32(24)
	appendUint32(0)
	appendUint32(uint32(len(artwork)))
	block = append(block, artwork...)
	data := []byte("fLaC")
	streamInfo := make([]byte, 34)
	binary.BigEndian.PutUint16(streamInfo[:2], 4096)
	binary.BigEndian.PutUint16(streamInfo[2:4], 4096)
	binary.BigEndian.PutUint64(streamInfo[10:18], uint64(44100)<<44|uint64(1)<<41|uint64(15)<<36)
	data = append(data, 0, 0, 0, 34)
	data = append(data, streamInfo...)
	data = append(data, 0x86, byte(len(block)>>16), byte(len(block)>>8), byte(len(block)))
	return append(data, block...)
}

func mp4CoverFixture(artwork []byte) []byte {
	data := []byte{0, 0, 0, 14, 0, 0, 0, 0}
	data = append(data, artwork...)
	covr := mp4TestBox("covr", mp4TestBox("data", data))
	ilst := mp4TestBox("ilst", covr)
	meta := mp4TestBox("meta", append([]byte{0, 0, 0, 0}, ilst...))
	udta := mp4TestBox("udta", meta)
	return append(mp4FtypFixture(), mp4TestBox("moov", udta)...)
}

func mp4FtypFixture() []byte {
	return mp4TestBox("ftyp", []byte{'i', 's', 'o', 'm', 0, 0, 0, 0, 'i', 's', 'o', 'm'})
}

func mp4TestBox(kind string, body []byte) []byte {
	box := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(box[:4], uint32(8+len(body)))
	copy(box[4:], kind)
	return append(box, body...)
}

func id3APICFixture(version byte, artwork []byte) []byte {
	payload := append([]byte{0}, []byte("image/png")...)
	payload = append(payload, 0, 3, 0)
	payload = append(payload, artwork...)
	frame := []byte("APIC")
	if version == 3 {
		size := make([]byte, 4)
		binary.BigEndian.PutUint32(size, uint32(len(payload)))
		frame = append(frame, size...)
	} else {
		frame = append(frame, syncSafeFixtureSize(len(payload))...)
	}
	frame = append(frame, 0, 0)
	frame = append(frame, payload...)
	return append(id3HeaderFixture(version, 0, len(frame)), frame...)
}

func id3HeaderFixture(version, flags byte, size int) []byte {
	header := []byte{'I', 'D', '3', version, 0, flags}
	return append(header, syncSafeFixtureSize(size)...)
}

func syncSafeFixtureSize(size int) []byte {
	return []byte{byte(size >> 21 & 0x7f), byte(size >> 14 & 0x7f), byte(size >> 7 & 0x7f), byte(size & 0x7f)}
}

func pngFixture(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 13), G: uint8(y * 17), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func noisyPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	rng := rand.New(rand.NewSource(42))
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(rng.Intn(256)), G: uint8(rng.Intn(256)), B: uint8(rng.Intn(256)), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

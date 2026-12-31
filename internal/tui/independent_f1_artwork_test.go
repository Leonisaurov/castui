package tui

import (
	"bytes"
	"errors"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leonisauro/castui/internal/queue"
)

func independentVideo(t *testing.T, dir, name, color, seconds string) string {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("real synthetic-video artwork qualification requires optional ffmpeg")
	}
	path := filepath.Join(dir, name+".mp4")
	if out, err := exec.Command(ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-threads", "1", "-f", "lavfi", "-i", "color=c="+color+":s=64x48:d="+seconds, "-t", seconds, "-pix_fmt", "yuv420p", path).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg synthetic fixture: %v %s", err, out)
	}
	return path
}

func independentVideoPath(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name+".mp4")
	if err := os.WriteFile(path, []byte("synthetic local video path"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func independentArtResult(t *testing.T, cmd tea.Cmd) artworkResultMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("no accepted load commands")
	}
	for _, c := range cmd().(tea.BatchMsg) {
		if got, ok := c().(artworkResultMsg); ok {
			return got
		}
	}
	t.Fatal("no artwork result")
	return artworkResultMsg{}
}
func TestIndependentF1ArtworkRejectedAndLateReplacement(t *testing.T) {
	dir := t.TempDir()
	a := independentVideo(t, dir, "A", "red", "2")
	b := independentVideo(t, dir, "B", "blue", "2")
	m, _ := newTestModel(t)
	tb := m.tab()
	accept := func(path, title string, gen uint64) tea.Cmd {
		tb.nextLoadGeneration = gen
		_, cmd := m.Update(playResultMsg{tabID: tb.id, loadGeneration: gen, item: queue.Item{Title: title, Source: queue.Source{Path: path}}, url: "http://fixture.invalid/" + title + ".mp4"})
		return cmd
	}
	c := accept(a, "A", 1)
	ar := independentArtResult(t, c)
	if ar.err != nil || len(ar.data) == 0 {
		t.Fatalf("A frame: %v", ar.err)
	}
	m.Update(ar)
	tb.nextLoadGeneration = 2
	m.Update(playResultMsg{tabID: tb.id, loadGeneration: 2, err: errors.New("synthetic rejection")})
	retained := tb.mediaTitle == "A" && bytes.Equal(tb.artwork, ar.data)
	c = accept(b, "B", 3)
	br := independentArtResult(t, c)
	if br.err != nil || len(br.data) == 0 {
		t.Fatalf("B frame: %v", br.err)
	}
	m.Update(br)
	m.Update(ar)
	imgA, _, err := image.Decode(bytes.NewReader(ar.data))
	if err != nil {
		t.Fatal(err)
	}
	imgB, _, err := image.Decode(bytes.NewReader(br.data))
	if err != nil {
		t.Fatal(err)
	}
	ra, _, ba, _ := imgA.At(0, 0).RGBA()
	rb, _, bb, _ := imgB.At(0, 0).RGBA()
	staleDropped := tb.mediaTitle == "B" && bytes.Equal(tb.artwork, br.data) && ra > ba && bb > rb
	t.Logf("rejected_B_preserves_A=%t late_A_does_not_overwrite_B=%t real_distinct_colors=%t", retained, staleDropped, ra > ba && bb > rb)
	if !retained || !staleDropped {
		t.Fail()
	}
}

func TestIndependentF1ShortVideoAutoThumbnail(t *testing.T) {
	p := independentVideo(t, t.TempDir(), "short", "green", "0.4")
	m, _ := newTestModel(t)
	tb := m.tab()
	tb.nextLoadGeneration = 1
	_, cmd := m.Update(playResultMsg{tabID: tb.id, loadGeneration: 1, item: queue.Item{Title: "short", Source: queue.Source{Path: p}}, url: "http://fixture.invalid/short.mp4"})
	r := independentArtResult(t, cmd)
	m.Update(r)
	t.Logf("valid_0.4s_video frame_bytes=%d error=%v", len(tb.artwork), r.err)
	if len(tb.artwork) == 0 {
		t.Error("ordinary valid short video has no automatic frame")
	}
}

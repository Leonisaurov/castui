package probe

import (
	"context"
	"strings"
	"testing"
	"time"
)

const fixtureH264AAC = `{
  "streams": [
    {"index": 0, "codec_name": "h264", "profile": "High", "codec_type": "video", "width": 1920, "height": 1036},
    {"index": 1, "codec_name": "aac", "profile": "LC", "codec_type": "audio"}
  ],
  "format": {"duration": "66.411020", "format_name": "mov,mp4,m4a,3gp,3g2,mj2"}
}`

func TestParseH264AAC(t *testing.T) {
	info, err := Parse([]byte(fixtureH264AAC))
	if err != nil {
		t.Fatal(err)
	}
	if info.VideoCodec != "h264" || info.AudioCodec != "aac" || info.Profile != "High" {
		t.Fatalf("info = %+v", info)
	}
	if info.Width != 1920 || info.Height != 1036 {
		t.Fatalf("resolution = %dx%d", info.Width, info.Height)
	}
	if info.Duration < 66*time.Second || info.Duration > 67*time.Second {
		t.Fatalf("duration = %v", info.Duration)
	}
	if !strings.Contains(info.Container, "mp4") {
		t.Fatalf("container = %q", info.Container)
	}
	if w := info.Warning(); w != "" {
		t.Fatalf("Warning() = %q, want empty for H.264+AAC", w)
	}
	summary := info.Summary()
	for _, want := range []string{"H.264", "AAC", "1920×1036", "01:06"} {
		if !strings.Contains(summary, want) {
			t.Errorf("Summary() = %q, missing %q", summary, want)
		}
	}
}

func TestParseAC3Warns(t *testing.T) {
	info, err := Parse([]byte(`{
      "streams": [
        {"codec_name": "h264", "codec_type": "video", "width": 1280, "height": 720},
        {"codec_name": "ac3", "codec_type": "audio"}
      ],
      "format": {"duration": "10.5", "format_name": "matroska,webm"}
    }`))
	if err != nil {
		t.Fatal(err)
	}
	if info.AudioCodec != "ac3" {
		t.Fatalf("audio = %q", info.AudioCodec)
	}
	if w := info.Warning(); !strings.Contains(w, "audio ac3") {
		t.Fatalf("Warning() = %q", w)
	}
	if !strings.Contains(info.Container, "matroska") {
		t.Fatalf("container = %q", info.Container)
	}
}

func TestParseVP9Warns(t *testing.T) {
	info, err := Parse([]byte(`{
      "streams": [
        {"codec_name": "vp9", "codec_type": "video", "width": 640, "height": 360},
        {"codec_name": "opus", "codec_type": "audio"}
      ],
      "format": {"duration": "3", "format_name": "webm"}
    }`))
	if err != nil {
		t.Fatal(err)
	}
	w := info.Warning()
	if !strings.Contains(w, "vídeo vp9") {
		t.Fatalf("Warning() = %q", w)
	}
	if strings.Contains(w, "audio") {
		t.Fatalf("opus must not warn: %q", w)
	}
}

func TestParseWithoutAudio(t *testing.T) {
	info, err := Parse([]byte(`{
      "streams": [{"codec_name": "h264", "codec_type": "video", "width": 320, "height": 240}],
      "format": {"format_name": "mp4"}
    }`))
	if err != nil {
		t.Fatal(err)
	}
	if info.AudioCodec != "" || info.Duration != 0 {
		t.Fatalf("info = %+v", info)
	}
	if w := info.Warning(); w != "" {
		t.Fatalf("Warning() = %q", w)
	}
}

func TestParseInvalidJSON(t *testing.T) {
	if _, err := Parse([]byte("{not json")); err == nil {
		t.Fatal("want an error")
	}
}

func TestParseBadDuration(t *testing.T) {
	if _, err := Parse([]byte(`{"format":{"duration":"abc"},"streams":[]}`)); err == nil {
		t.Fatal("want an error")
	}
}

func TestProbeWithoutBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no ffprobe here
	_, err := Probe(context.Background(), "whatever.mp4")
	if err == nil || !strings.Contains(err.Error(), "ffprobe") {
		t.Fatalf("err = %v, want an ffprobe error", err)
	}
}

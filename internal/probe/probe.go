// Package probe inspects a media file with ffprobe before casting it, so the
// TUI can warn about codecs a Chromecast may not play.
package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Info is the useful slice of ffprobe output.
type Info struct {
	VideoCodec string
	AudioCodec string
	Profile    string
	Width      int
	Height     int
	Duration   time.Duration
	Container  string
}

// Probe runs ffprobe (2s timeout) on path. A missing ffprobe is an error the
// caller may simply ignore.
func Probe(ctx context.Context, path string) (Info, error) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return Info{}, fmt.Errorf("ffprobe no disponible: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-print_format", "json",
		"-show_entries", "format=duration,format_name:stream=index,codec_type,codec_name,profile,width,height",
		"-of", "json",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return Info{}, fmt.Errorf("ffprobe %s: %w", path, err)
	}
	return Parse(out)
}

// ffprobeJSON mirrors the subset of ffprobe's JSON we ask for.
type ffprobeJSON struct {
	Streams []struct {
		CodecName string `json:"codec_name"`
		Profile   string `json:"profile"`
		CodecType string `json:"codec_type"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
	} `json:"streams"`
	Format struct {
		Duration   string `json:"duration"`
		FormatName string `json:"format_name"`
	} `json:"format"`
}

// Parse decodes ffprobe JSON (exported for tests and reuse).
func Parse(data []byte) (Info, error) {
	var raw ffprobeJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return Info{}, fmt.Errorf("ffprobe JSON: %w", err)
	}
	info := Info{Container: raw.Format.FormatName}
	if raw.Format.Duration != "" {
		sec, err := strconv.ParseFloat(raw.Format.Duration, 64)
		if err != nil {
			return Info{}, fmt.Errorf("ffprobe duration %q: %w", raw.Format.Duration, err)
		}
		info.Duration = time.Duration(sec * float64(time.Second))
	}
	for _, st := range raw.Streams {
		switch st.CodecType {
		case "video":
			if info.VideoCodec == "" {
				info.VideoCodec = st.CodecName
				info.Profile = st.Profile
				info.Width, info.Height = st.Width, st.Height
			}
		case "audio":
			if info.AudioCodec == "" {
				info.AudioCodec = st.CodecName
				if info.Profile == "" {
					info.Profile = st.Profile
				}
			}
		}
	}
	return info, nil
}

// Warning is a human-readable hint when the codecs are unlikely to play on a
// Chromecast, or "" when there is nothing to worry about.
func (i Info) Warning() string {
	var warns []string
	switch i.VideoCodec {
	case "", "h264", "hevc":
	default:
		warns = append(warns, fmt.Sprintf("vídeo %s: puede no reproducirse en Chromecast", i.VideoCodec))
	}
	switch i.AudioCodec {
	case "", "aac", "mp3", "opus":
	default:
		warns = append(warns, fmt.Sprintf("audio %s: probablemente falle", i.AudioCodec))
	}
	return strings.Join(warns, "; ")
}

// Summary is the one-line card label, e.g. "H.264 · AAC · 1920×1036 · 01:06".
func (i Info) Summary() string {
	var parts []string
	if i.VideoCodec != "" {
		parts = append(parts, codecLabel(i.VideoCodec))
	}
	if i.AudioCodec != "" {
		parts = append(parts, codecLabel(i.AudioCodec))
	}
	if i.Width > 0 && i.Height > 0 {
		parts = append(parts, fmt.Sprintf("%d×%d", i.Width, i.Height))
	}
	if i.Duration > 0 {
		parts = append(parts, formatDuration(i.Duration))
	}
	return strings.Join(parts, " · ")
}

// Resolution renders e.g. "1920×1080" or "" when unknown.
func (i Info) Resolution() string {
	if i.Width > 0 && i.Height > 0 {
		return fmt.Sprintf("%d\u00d7%d", i.Width, i.Height)
	}
	return ""
}

func codecLabel(codec string) string {
	switch codec {
	case "h264":
		return "H.264"
	case "hevc":
		return "H.265"
	case "aac":
		return "AAC"
	case "ac3":
		return "AC3"
	case "eac3":
		return "E-AC3"
	case "mp3":
		return "MP3"
	case "opus":
		return "Opus"
	case "vp9":
		return "VP9"
	case "av1":
		return "AV1"
	default:
		return codec
	}
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d.Round(time.Second) / time.Second)
	h := total / 3600
	min := (total % 3600) / 60
	sec := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, min, sec)
	}
	return fmt.Sprintf("%02d:%02d", min, sec)
}

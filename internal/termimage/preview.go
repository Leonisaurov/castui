package termimage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"
)

const videoThumbnailTimeout = 4 * time.Second

var errNoVideoFrame = errors.New("video has no decodable preview frame")

// GenerateVideoThumbnail extracts one bounded PNG frame using an optional
// local ffmpeg installation. It never writes beside or modifies the source.
func GenerateVideoThumbnail(ctx context.Context, mediaPath string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if mediaPath == "" {
		return nil, fmt.Errorf("empty video path")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, fmt.Errorf("video previews require ffmpeg on PATH")
	}
	ctx, cancel := context.WithTimeout(ctx, videoThumbnailTimeout)
	defer cancel()

	// Keep both attempts under the same deadline. Seeking one second into a
	// short but valid clip can land past EOF, so retry at the beginning only
	// when the first bounded ffmpeg run produced no frame.
	for _, seek := range []string{"1", "0"} {
		data, err := extractVideoFrame(ctx, ffmpeg, mediaPath, seek)
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, errNoVideoFrame) || seek == "0" {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, fmt.Errorf("video thumbnail extraction timed out")
			}
			if errors.Is(ctx.Err(), context.Canceled) {
				return nil, ctx.Err()
			}
			return nil, err
		}
	}
	return nil, errNoVideoFrame
}

func extractVideoFrame(ctx context.Context, ffmpeg, mediaPath, seek string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, ffmpeg,
		"-nostdin", "-hide_banner", "-loglevel", "error",
		"-threads", "1", "-filter_threads", "1",
		"-protocol_whitelist", "file,pipe",
		"-ss", seek, "-i", mediaPath,
		"-map", "0:v:0", "-frames:v", "1",
		"-vf", "scale=640:360:force_original_aspect_ratio=decrease",
		"-f", "image2pipe", "-vcodec", "png", "pipe:1",
	)
	cmd.Stderr = io.Discard
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("open video thumbnail output: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start video thumbnail extraction: %w", err)
	}
	data, readErr := io.ReadAll(io.LimitReader(stdout, MaxArtworkBytes+1))
	if len(data) > MaxArtworkBytes {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("video thumbnail exceeds image size limit")
	}
	waitErr := cmd.Wait()
	if readErr != nil {
		return nil, fmt.Errorf("read video thumbnail: %w", readErr)
	}
	if waitErr != nil {
		if len(data) == 0 && ctx.Err() == nil {
			return nil, errNoVideoFrame
		}
		return nil, fmt.Errorf("video thumbnail extraction failed")
	}
	if len(data) == 0 {
		return nil, errNoVideoFrame
	}
	if _, err := decodeConfig(data); err != nil {
		return nil, fmt.Errorf("video thumbnail is not a supported image: %w", err)
	}
	return data, nil
}

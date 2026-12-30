package termimage

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadPhotoValidatesAndBoundsLocalImage(t *testing.T) {
	data := pngFixture(t, 12, 8)
	path := filepath.Join(t.TempDir(), "photo.png")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPhoto(path)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("LoadPhoto() = %d bytes, %v; want original %d-byte image", len(got), err, len(data))
	}

	corrupt := filepath.Join(filepath.Dir(path), "corrupt.png")
	if err := os.WriteFile(corrupt, []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPhoto(corrupt); err == nil {
		t.Fatal("LoadPhoto accepted corrupt image data")
	}

	oversized := filepath.Join(filepath.Dir(path), "large.png")
	if err := os.WriteFile(oversized, make([]byte, MaxArtworkBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPhoto(oversized); err == nil {
		t.Fatal("LoadPhoto accepted an image above the configured byte limit")
	}
}

func TestGenerateVideoThumbnailUsesLocalBoundedFFmpeg(t *testing.T) {
	dir := t.TempDir()
	fixturePath := filepath.Join(dir, "frame.png")
	fixture := pngFixture(t, 12, 8)
	if err := os.WriteFile(fixturePath, fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	argsPath := filepath.Join(dir, "args.txt")
	ffmpeg := filepath.Join(dir, "ffmpeg")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$CASTUI_PREVIEW_ARGS\"\ncat \"$CASTUI_PREVIEW_FIXTURE\"\n"
	if err := os.WriteFile(ffmpeg, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	oldPath := os.Getenv("PATH")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+oldPath)
	t.Setenv("CASTUI_PREVIEW_FIXTURE", fixturePath)
	t.Setenv("CASTUI_PREVIEW_ARGS", argsPath)
	videoPath := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(videoPath, []byte("video fixture"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := GenerateVideoThumbnail(context.Background(), videoPath)
	if err != nil || !bytes.Equal(got, fixture) {
		t.Fatalf("GenerateVideoThumbnail() = %d bytes, %v; want fixture frame", len(got), err)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"-nostdin", "-protocol_whitelist", "file,pipe", videoPath, "-frames:v", "1", "pipe:1"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("ffmpeg args missing %q: %s", want, args)
		}
	}
}

func TestGenerateVideoThumbnailFailsClearlyWithoutFFmpeg(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := GenerateVideoThumbnail(context.Background(), "local.mp4"); err == nil {
		t.Fatal("thumbnail generation succeeded without ffmpeg")
	}
}

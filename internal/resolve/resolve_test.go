package resolve

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeYtdlp installs a fake yt-dlp script in a temp dir and returns that dir.
func writeYtdlp(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "yt-dlp")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestResolveDirectURLSkipsYtdlp(t *testing.T) {
	// With no yt-dlp in PATH a direct media URL must still resolve.
	t.Setenv("PATH", t.TempDir())
	item, err := Resolve(context.Background(), "http://192.0.2.55:8000/zodiaco_short.mp4?token=1")
	if err != nil {
		t.Fatal(err)
	}
	if item.MIME != "video/mp4" {
		t.Errorf("MIME = %q", item.MIME)
	}
	if item.Title != "zodiaco_short.mp4" {
		t.Errorf("Title = %q", item.Title)
	}
	if !strings.Contains(item.URL, "token=1") {
		t.Errorf("URL = %q", item.URL)
	}
}

func TestResolveViaYtdlp(t *testing.T) {
	dir := writeYtdlp(t, `echo "Mi vídeo"
echo "https://example.com/stream.mp4"`)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	item, err := Resolve(context.Background(), "https://youtu.be/abc123")
	if err != nil {
		t.Fatal(err)
	}
	if item.Title != "Mi vídeo" || item.URL != "https://example.com/stream.mp4" || item.MIME != "video/mp4" {
		t.Fatalf("item = %+v", item)
	}
}

func TestResolveYtdlpFirstValidURL(t *testing.T) {
	dir := writeYtdlp(t, `echo "T"
echo "not-a-url"
echo "https://one.example/a.m3u8"
echo "https://two.example/b.mp4"`)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	item, err := Resolve(context.Background(), "https://example.com/page")
	if err != nil {
		t.Fatal(err)
	}
	if item.URL != "https://one.example/a.m3u8" {
		t.Fatalf("URL = %q", item.URL)
	}
	if item.MIME != "application/vnd.apple.mpegurl" {
		t.Fatalf("MIME = %q", item.MIME)
	}
}

func TestResolveNoYtdlp(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := Resolve(context.Background(), "https://youtu.be/abc123")
	if err == nil || !strings.Contains(err.Error(), "yt-dlp no disponible") {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveYtdlpFails(t *testing.T) {
	dir := writeYtdlp(t, `echo "boom" >&2
exit 2`)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	_, err := Resolve(context.Background(), "https://youtu.be/abc123")
	if err == nil || !strings.Contains(err.Error(), "yt-dlp falló") {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveYtdlpNoURL(t *testing.T) {
	dir := writeYtdlp(t, `echo "solo título"`)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	_, err := Resolve(context.Background(), "https://youtu.be/abc123")
	if err == nil || !strings.Contains(err.Error(), "URL http(s)") {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveYtdlpTimeout(t *testing.T) {
	dir := writeYtdlp(t, `exec sleep 5
echo "late"`)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := Resolve(ctx, "https://youtu.be/abc123")
	if err == nil {
		t.Fatal("want a timeout error")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("took %v; the context was not honored", time.Since(start))
	}
}

func TestResolveInvalidURL(t *testing.T) {
	for _, raw := range []string{"", "not a url", "ftp://example.com/x.mp4"} {
		if _, err := Resolve(context.Background(), raw); err == nil {
			t.Errorf("%q: want an error", raw)
		}
	}
}

func TestParseOutput(t *testing.T) {
	title, url := parseOutput("Título\nhttps://a.example/x.mp4\nhttps://b.example/y.mp4\n")
	if title != "Título" || url != "https://a.example/x.mp4" {
		t.Fatalf("title=%q url=%q", title, url)
	}
	title, url = parseOutput("Solo título")
	if title != "Solo título" || url != "" {
		t.Fatalf("title=%q url=%q", title, url)
	}
}

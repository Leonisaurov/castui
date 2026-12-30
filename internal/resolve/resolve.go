// Package resolve turns a user-entered URL into something the Cast receiver
// can fetch: a direct media URL, or one extracted with yt-dlp.
package resolve

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"path"
	"strings"
	"time"

	"github.com/leonisauro/castui/internal/media"
)

// Item is a resolved playable URL.
type Item struct {
	Title string
	URL   string
	MIME  string
}

// ytdlpTimeout bounds the external extraction (the TUI also bounds it).
const ytdlpTimeout = 25 * time.Second

// Resolve returns a playable item for raw. A URL whose path has a known media
// extension is used directly (no subprocess); otherwise yt-dlp is asked for a
// single mp4 stream URL.
func Resolve(ctx context.Context, raw string) (Item, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Item{}, fmt.Errorf("URL vacía")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return Item{}, fmt.Errorf("URL inválida: %q", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return Item{}, fmt.Errorf("esquema no soportado %q (solo http/https)", u.Scheme)
	}
	if mime, ok := media.MIMEForPath(u.Path); ok {
		title := path.Base(u.Path)
		if title == "" || title == "/" || title == "." {
			title = u.Host
		}
		return Item{Title: title, URL: u.String(), MIME: mime}, nil
	}
	return resolveWithYtdlp(ctx, raw)
}

func resolveWithYtdlp(ctx context.Context, raw string) (Item, error) {
	bin, err := exec.LookPath("yt-dlp")
	if err != nil {
		return Item{}, fmt.Errorf("URL no soportada y yt-dlp no disponible: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, ytdlpTimeout)
	defer cancel()

	// No shell: the URL is one argv element, never interpolated.
	cmd := exec.CommandContext(ctx, bin,
		"--no-playlist", "--no-warnings",
		"-f", "b[ext=mp4][acodec!=none][vcodec!=none]/b",
		"--print", "title", "--print", "urls",
		raw,
	)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return Item{}, fmt.Errorf("yt-dlp: %w", ctx.Err())
		}
		var exitErr *exec.ExitError
		detail := ""
		if errors.As(err, &exitErr) {
			if se := strings.TrimSpace(string(exitErr.Stderr)); se != "" {
				detail = ": " + se
			}
		}
		return Item{}, fmt.Errorf("yt-dlp falló: %v%s", err, detail)
	}

	title, mediaURL := parseOutput(string(out))
	if mediaURL == "" {
		return Item{}, fmt.Errorf("yt-dlp no devolvió una URL http(s) reproducible")
	}
	mime := "video/mp4"
	if u, err := url.Parse(mediaURL); err == nil {
		if mm, ok := media.MIMEForPath(u.Path); ok {
			mime = mm
		}
	}
	if title == "" {
		title = path.Base(mediaURL)
	}
	return Item{Title: title, URL: mediaURL, MIME: mime}, nil
}

// parseOutput reads yt-dlp's "--print title --print urls": the first line is
// the title, the first http(s) line after it is the stream URL.
func parseOutput(out string) (title, mediaURL string) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) > 0 {
		title = strings.TrimSpace(lines[0])
	}
	for _, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://") {
			return title, line
		}
	}
	return title, ""
}

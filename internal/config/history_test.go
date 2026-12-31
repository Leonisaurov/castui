package config

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistorySanitization(t *testing.T) {
	id := strings.Repeat("a", 64)
	path := filepath.Join(t.TempDir(), "media.mp4")
	for _, pos := range []time.Duration{-time.Second, 0, time.Minute, time.Hour} {
		h := CleanHistory(History{"unknown": nil, id: {
			{Path: "https://example.invalid/media.mp4"},
			{Path: "relative.mp4"},
			{Path: path + "\x1b"},
			{Path: path, Position: pos, Duration: time.Minute},
			{Path: path, Position: time.Second, Duration: time.Minute},
		}})
		if len(h) != 1 || len(h[id]) != 1 || h[id][0].Path != path || h[id][0].Position != 0 {
			t.Fatal(h)
		}
	}
}

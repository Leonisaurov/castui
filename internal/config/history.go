package config

import (
	"encoding/hex"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// Presence of a hashed persistent device ID means explicit opt-in.
type History map[string][]Bookmark
type Bookmark struct {
	Path     string        `json:"path"`
	Position time.Duration `json:"position_ns"`
	Duration time.Duration `json:"duration_ns"`
}

const HistoryLimit = 20

func (b Bookmark) Resumable() bool {
	return b.Position > 0 && b.Position < b.Duration
}

// CleanHistory also applies on unrelated settings saves. Never accept a
// remote URI, a relative reference, or terminal controls from a settings file.
func CleanHistory(h History) History {
	if len(h) == 0 {
		return nil
	}
	out := make(History)
	for id, entries := range h {
		raw, err := hex.DecodeString(id)
		if err != nil || len(raw) != 32 {
			continue
		}
		out[id] = []Bookmark{}
		seen := map[string]bool{}
		for _, b := range entries {
			if !filepath.IsAbs(b.Path) || strings.Contains(b.Path, "://") || strings.IndexFunc(b.Path, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 || seen[b.Path] {
				continue
			}
			seen[b.Path] = true
			if !b.Resumable() {
				b.Position = 0
			}
			if b.Duration < 0 {
				b.Duration = 0
			}
			out[id] = append(out[id], b)
			if len(out[id]) == HistoryLimit {
				break
			}
		}
	}
	return out
}

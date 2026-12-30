package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/leonisauro/castui/internal/media"
)

// ---------------------------------------------------------------------------
// Media browser: classification, search, filtering, sorting.
//
// The directory is read ONCE per navigation/reload into browserEntries
// (all entries, including unsupported files flagged kindUnsupported).
// Search text, the kind filter and the sort order only re-derive
// browserView from that cache — typing never touches the filesystem, so
// browsing stays responsive in huge directories. Metadata shown is what
// the directory read already knows (size, extension/format, mtime); no
// ffprobe runs happen here, so nothing fabricates a duration.
// ---------------------------------------------------------------------------

type mediaKind int

const (
	kindDir mediaKind = iota
	kindVideo
	kindAudio
	kindImage
	kindPlaylist // .m3u8 (HLS media/playlist)
	kindUnsupported
)

func (k mediaKind) String() string {
	switch k {
	case kindDir:
		return "dir"
	case kindVideo:
		return "video"
	case kindAudio:
		return "audio"
	case kindImage:
		return "image"
	case kindPlaylist:
		return "playlist"
	default:
		return "?"
	}
}

type mediaKindFilter int

type browseMode uint8

const (
	browseFiles browseMode = iota
	browseLibrary
)

func (m browseMode) label() string {
	if m == browseLibrary {
		return "Library"
	}
	return "Files"
}

const (
	filterAll mediaKindFilter = iota
	filterVideo
	filterAudio
	filterImage
)

func (f mediaKindFilter) label(ascii bool) string {
	switch f {
	case filterVideo:
		return "video"
	case filterAudio:
		return "audio"
	case filterImage:
		return "imagen"
	default:
		return "todo"
	}
}

// classifyPath maps a filename to a media kind from its extension's MIME.
func classifyPath(name string) mediaKind {
	mime, ok := media.MIMEForPath(name)
	if !ok {
		return kindUnsupported
	}
	switch {
	case strings.HasPrefix(mime, "video/"):
		return kindVideo
	case strings.HasPrefix(mime, "audio/"):
		return kindAudio
	case strings.HasPrefix(mime, "image/"):
		return kindImage
	case mime == "application/vnd.apple.mpegurl":
		return kindPlaylist
	}
	return kindUnsupported
}

type browserSortMode int

const (
	sortName browserSortMode = iota
	sortSize
	sortDate
)

func (s browserSortMode) label() string {
	switch s {
	case sortSize:
		return "tamaño"
	case sortDate:
		return "fecha"
	default:
		return "nombre"
	}
}

// extOf returns the upper-case extension without dot ("" when none).
func extOf(name string) string {
	e := strings.ToUpper(strings.TrimPrefix(filepath.Ext(name), "."))
	if e == "" {
		return "-"
	}
	return e
}

// browserIconFor returns the type glyph (1 cell) for an entry, mode-aware.
func (m *Model) browserIconFor(e browserEntry) string {
	g := m.glyphs()
	_ = g
	if m.isASCII() {
		switch {
		case e.up:
			return "^"
		case e.dir:
			return "+"
		}
		switch e.kind {
		case kindVideo:
			return ">"
		case kindAudio:
			return "*"
		case kindImage:
			return "@"
		case kindPlaylist:
			return "#"
		default:
			return "-"
		}
	}
	switch {
	case e.up:
		return "⤒" // parent
	case e.dir:
		return "▸"
	}
	switch e.kind {
	case kindVideo:
		return "▶"
	case kindAudio:
		return "♪"
	case kindImage:
		return "◉"
	case kindPlaylist:
		return "☰"
	default:
		return "·"
	}
}

// browserMeta is the right-aligned metadata text for one entry: size and
// extension for files ("2.0 KB · MP4"); directories show the items hint
// only in the detail pane, so rows stay scannable.
func (m *Model) browserMeta(e browserEntry) string {
	if e.libraryUnavailable {
		return "no disponible"
	}
	if e.dir {
		return ""
	}
	return fmt.Sprintf("%s · %s", humanBytes(e.size), extOf(e.name))
}

// applyBrowserView re-derives browserView from browserEntries using the
// current query, kind filter, unsupported visibility and sort order, and
// clamps the cursor. Case-insensitive substring match on the name.
func (m *Model) applyBrowserView() {
	q := foldLower(strings.TrimSpace(m.browserQuery))
	out := make([]browserEntry, 0, len(m.browserEntries))
	if m.browserMode == browseLibrary && m.browserDir == "" {
		for _, e := range m.browserEntries {
			if q == "" || strings.Contains(foldLower(e.name), q) {
				out = append(out, e)
			}
		}
		m.browserList = out
		if m.browserIdx >= len(out) {
			m.browserIdx = max(0, len(out)-1)
		}
		if m.browserIdx < 0 {
			m.browserIdx = 0
		}
		m.ensureBrowserVisible()
		return
	}
	for _, e := range m.browserEntries {
		if !e.dir && e.kind == kindUnsupported && !m.browserShowUnsup {
			continue
		}
		if !e.dir && m.browserFilter != filterAll && !kindMatches(m.browserFilter, e.kind) {
			continue
		}
		if q != "" && !e.up && !strings.Contains(foldLower(e.name), q) {
			continue
		}
		out = append(out, e)
	}
	sortBrowserEntries(out, m.browserSort)
	m.browserList = out
	// On a fresh directory (no query) land on the first real entry, not
	// "..": applyBrowserView is also called while typing, where the
	// cursor reset to 0 is intentional, so only skip ".." when the
	// previous selection was the ".." row itself and query is empty.
	if m.browserQuery == "" && len(out) > 1 && out[0].up {
		if m.browserIdx == 0 {
			m.browserIdx = 1
		}
	}
	if m.browserIdx >= len(out) {
		m.browserIdx = max(0, len(out)-1)
	}
	if m.browserIdx < 0 {
		m.browserIdx = 0
	}
	m.ensureBrowserVisible()
}

func kindMatches(f mediaKindFilter, k mediaKind) bool {
	switch f {
	case filterVideo:
		return k == kindVideo
	case filterAudio:
		return k == kindAudio
	case filterImage:
		return k == kindImage
	}
	return true
}

// sortBrowserEntries: directories (incl. "..") always first; within a
// group, by the active key, name as tiebreak.
func sortBrowserEntries(list []browserEntry, mode browserSortMode) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.dir != b.dir {
			return a.dir
		}
		if a.up != b.up {
			return a.up
		}
		switch mode {
		case sortSize:
			if a.size != b.size {
				return a.size > b.size
			}
		case sortDate:
			if !a.mtime.Equal(b.mtime) {
				return a.mtime.After(b.mtime)
			}
		}
		return strings.ToLower(a.name) < strings.ToLower(b.name)
	})
}

// foldLower is a small case fold (also strips accents? No — deliberate:
// substring search in Spanish filenames must match "película" typed with
// or without accent, so we fold the common accented vowels to ASCII).
func foldLower(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		switch r {
		case 'á', 'à', 'ä', 'â':
			r = 'a'
		case 'é', 'è', 'ë', 'ê':
			r = 'e'
		case 'í', 'ì', 'ï', 'î':
			r = 'i'
		case 'ó', 'ò', 'ö', 'ô':
			r = 'o'
		case 'ú', 'ù', 'ü', 'û':
			r = 'u'
		case 'ñ':
			r = 'n'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// readBrowserDir reads dir once and builds browserEntries (name/path/kind/
// size/mtime). Unsupported files are kept (flagged) so the "show all"
// toggle can reveal them without a rescan.
func readBrowserDir(dir string) ([]browserEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var list []browserEntry
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue // hidden
		}
		full := filepath.Join(dir, name)
		fi, err := os.Stat(full) // follows symlinks
		if err != nil {
			continue
		}
		if fi.IsDir() {
			list = append(list, browserEntry{name: name, path: full, dir: true, kind: kindDir, mtime: fi.ModTime()})
			continue
		}
		if !fi.Mode().IsRegular() {
			continue
		}
		list = append(list, browserEntry{
			name:  name,
			path:  full,
			size:  fi.Size(),
			mtime: fi.ModTime(),
			kind:  classifyPath(name),
		})
	}
	if parent := filepath.Dir(dir); parent != dir {
		list = append([]browserEntry{{name: "..", path: parent, dir: true, up: true, kind: kindDir}}, list...)
	}
	sortBrowserEntries(list, sortName)
	return list, nil
}

// dirItemCount reports how many visible entries a directory would show
// (for the detail pane). Cheap ReadDir; only for the selected directory.
func dirItemCount(path string) int {
	entries, err := os.ReadDir(path)
	if err != nil {
		return -1
	}
	n := 0
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			n++
		}
	}
	return n
}

// cachedDirCounts caches dirItemCount results keyed by path, so a keystroke
// (search filter) or a selection change re-rendering the detail pane never
// re-reads a directory just to show its count. Invalidated wholesale on
// navigation/reload (reloadDir/loadDir), when counts may be stale.
//
// Concurrency invariant: this package-level cache has no mutex because it
// is only touched from Model.Update/View (Bubble Tea's single goroutine)
// and from helpers those call. It must never be read from a tea.Cmd
// goroutine; if a future async path needs counts, move the cache into
// the Model or guard it.
var cachedDirCounts = map[string]int{}

const maxCachedDirCounts = 256

// dirItemCountCached is the cached variant used by the render path.
func (m *Model) dirItemCountCached(path string) int {
	if n, ok := cachedDirCounts[path]; ok {
		return n
	}
	n := dirItemCount(path)
	if len(cachedDirCounts) >= maxCachedDirCounts {
		cachedDirCounts = map[string]int{}
	}
	cachedDirCounts[path] = n
	return n
}

// clearDirCountCache drops every cached count (navigation / reload).
func clearDirCountCache() { cachedDirCounts = map[string]int{} }

// formatModTime renders an mtime as 2006-01-02 (detail pane only).
func formatModTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Format("2006-01-02")
}

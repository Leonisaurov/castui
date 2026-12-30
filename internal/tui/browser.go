package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// browserEntry is one row of the file browser.
type browserEntry struct {
	name  string
	path  string
	dir   bool
	up    bool
	size  int64
	kind  mediaKind
	mtime time.Time
}

// initialBrowseDir picks the starting directory: the argument/current file's
// folder, then the persisted last directory, then the process cwd.
func (m *Model) initialBrowseDir(tb *tab) string {
	candidates := []string{}
	if tb != nil && tb.filePath != "" {
		candidates = append(candidates, filepath.Dir(tb.filePath))
	}
	if m.opts.FilePath != "" {
		candidates = append(candidates, filepath.Dir(m.opts.FilePath))
	}
	if m.lastDir != "" {
		candidates = append(candidates, m.lastDir)
	}
	for _, dir := range candidates {
		if isDir(dir) {
			return dir
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	return "."
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func (m *Model) openBrowser(tb *tab) {
	if tb == nil {
		return
	}
	m.browserOpen = true
	m.browserErr = ""
	m.loadDir(m.initialBrowseDir(tb))
}

// loadDir switches directory, resets the cursor and persists the choice.
func (m *Model) loadDir(dir string) {
	m.browserDir = dir
	m.browserIdx = 0 // applyBrowserView moves it past ".." (see below)
	m.browserOffset = 0
	m.lastDir = dir
	m.saveConfig()
	clearDirCountCache()
	m.reloadDir()
}

// reloadDir re-reads the current directory into the cache
// (browserEntries) and re-derives the filtered view. This is the ONLY
// filesystem read in the browser: called on navigation and on r.
func (m *Model) reloadDir() {
	m.browserErr = ""
	clearDirCountCache()
	list, err := readBrowserDir(m.browserDir)
	if err != nil {
		m.browserErr = fmt.Sprintf("%s: %v", m.browserDir, err)
		m.browserEntries = nil
		m.browserList = nil
		m.browserIdx = 0
		return
	}
	m.browserEntries = list
	m.applyBrowserView()
}

// browserWindowSize is how many rows the list shows: fills the terminal
// height instead of a fixed 18 (the view caps total height itself).
func (m *Model) browserWindowSize() int {
	h := m.height - 12
	if h < 5 {
		h = 5
	}
	return h
}

func (m *Model) browserWindow() int { return m.browserWindowSize() }

func (m *Model) ensureBrowserVisible() {
	win := m.browserWindow()
	if m.browserIdx < m.browserOffset {
		m.browserOffset = m.browserIdx
	}
	if m.browserIdx >= m.browserOffset+win {
		m.browserOffset = m.browserIdx - win + 1
	}
	if m.browserOffset < 0 {
		m.browserOffset = 0
	}
}

func (m *Model) browserSelected() (browserEntry, bool) {
	if m.browserIdx < 0 || m.browserIdx >= len(m.browserList) {
		return browserEntry{}, false
	}
	return m.browserList[m.browserIdx], true
}

// browserKey handles keys while the browser is open. Typing edits the
// search field LIVE (the view re-filters from the cache on every key —
// no filesystem access). EVERY ordinary runes key goes to the query,
// even from an empty one — commands (sort, reload, add, home, show-
// unsupported) live on explicit ctrl+ combos so filenames starting with
// any letter stay searchable. Navigation keys keep working while
// searching.
func (m *Model) browserKey(key string) (tea.Model, tea.Cmd) {
	return m.browserKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
}

func (m *Model) browserKeyMsg(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	tb := m.tab()
	if tb == nil {
		m.browserOpen = false
		return m, nil
	}
	key := k.String()
	switch key {
	case "esc":
		if strings.TrimSpace(m.browserQuery) != "" {
			m.browserQuery = ""
			m.browserIdx = 0
			m.browserOffset = 0
			m.applyBrowserView()
			return m, nil
		}
		m.browserOpen = false // lastDir already persisted by loadDir
		return m, nil
	case "?":
		m.browserOpen = false
		m.showHelp = true
		return m, nil
	case "up", "ctrl+p":
		if m.browserIdx > 0 {
			m.browserIdx--
		}
		m.ensureBrowserVisible()
	case "down", "ctrl+n":
		if m.browserIdx < len(m.browserList)-1 {
			m.browserIdx++
		}
		m.ensureBrowserVisible()
	case "pgup":
		m.browserIdx = max(0, m.browserIdx-m.browserWindowSize())
		m.ensureBrowserVisible()
	case "pgdown":
		m.browserIdx = min(max(0, len(m.browserList)-1), m.browserIdx+m.browserWindowSize())
		m.ensureBrowserVisible()
	case "home":
		m.browserIdx = 0
		m.ensureBrowserVisible()
	case "end":
		m.browserIdx = max(0, len(m.browserList)-1)
		m.ensureBrowserVisible()
	case "left", "backspace":
		if m.browserQuery != "" {
			return m.browserBackspace()
		}
		if parent := filepath.Dir(m.browserDir); parent != m.browserDir {
			m.loadDir(parent)
		}
	case "ctrl+w":
		m.browserQuery = ""
		m.browserIdx = 0
		m.browserOffset = 0
		m.applyBrowserView()
	case "ctrl+u":
		m.browserQuery = ""
		m.browserIdx = 0
		m.browserOffset = 0
		m.applyBrowserView()
	case "ctrl+s":
		return m.browserAddSelected(tb)
	case "ctrl+o":
		m.browserSort = (m.browserSort + 1) % 3
		m.applyBrowserView()
		m.setNotice("orden: "+m.browserSort.label(), noticeInfo)
	case "ctrl+r":
		// Reload re-reads the current directory into the cache and
		// re-derives the view under the current query/filter/sort.
		m.reloadDir()
	case "ctrl+t":
		m.browserShowUnsup = !m.browserShowUnsup
		m.browserIdx = 0
		m.browserOffset = 0
		m.applyBrowserView()
		if m.browserShowUnsup {
			m.setNotice("mostrar no soportados: sí", noticeInfo)
		} else {
			m.setNotice("mostrar no soportados: no", noticeInfo)
		}
	case "ctrl+h":
		return m.browserBackspace()
	case "ctrl+l":
		if home, err := os.UserHomeDir(); err == nil {
			m.loadDir(home)
		}
	case "right", "enter":
		e, ok := m.browserSelected()
		if !ok {
			return m, nil
		}
		if e.dir {
			// keep the search? No: a new directory starts fresh, but keep
			// the kind filter/sort preferences across navigation.
			m.browserQuery = ""
			m.loadDir(e.path)
			return m, nil
		}
		if e.kind == kindUnsupported {
			m.setNotice("formato no soportado: "+e.name, noticeWarn)
			return m, nil
		}
		it := m.localItem(e.path)
		tb.q.Replace(it)
		m.browserOpen = false // lastDir already persisted by loadDir
		tb.advanceBlocked = false
		tb.advancing = true
		return m, m.playItemCmd(tb, it)
	case "tab":
		m.browserFilter = (m.browserFilter + 1) % 4
		m.browserIdx = 0
		m.browserOffset = 0
		m.applyBrowserView()
	case "shift+tab":
		m.browserFilter = (m.browserFilter + 3) % 4
		m.browserIdx = 0
		m.browserOffset = 0
		m.applyBrowserView()
	// Every ordinary runes key — including a, o, r, ~, digits and space —
	// types into the search from an empty query (filenames may start with
	// any of them). Commands use the ctrl+ combos above.
	default:
		if k.Type == tea.KeyRunes {
			return m.browserTypeRunes(k)
		}
	}
	return m, nil
}

// browserTypeRunes appends typed runes to the live search query and
// re-filters instantly from the cached listing.
func (m *Model) browserTypeRunes(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.browserQuery += string(k.Runes)
	m.browserIdx = 0
	m.browserOffset = 0
	m.applyBrowserView()
	return m, nil
}

func (m *Model) browserBackspace() (tea.Model, tea.Cmd) {
	if r := []rune(m.browserQuery); len(r) > 0 {
		m.browserQuery = string(r[:len(r)-1])
		m.browserIdx = 0
		m.browserOffset = 0
		m.applyBrowserView()
	}
	return m, nil
}

func (m *Model) browserAddSelected(tb *tab) (tea.Model, tea.Cmd) {
	e, ok := m.browserSelected()
	if !ok || e.dir {
		return m, nil
	}
	if e.kind == kindUnsupported {
		m.setNotice("formato no soportado: "+e.name, noticeWarn)
		return m, nil
	}
	tb.q.Add(m.localItem(e.path))
	if tb.mediaURL == "" && !isActiveState(tb.state.PlayerState) {
		m.setNotice(fmt.Sprintf("añadido a cola (%d); pulsa n o abre la cola (c) para reproducir", tb.q.Len()), noticeInfo)
	} else {
		m.setNotice(fmt.Sprintf("añadido: %s (%d en cola)", e.name, tb.q.Len()), noticeInfo)
	}
	return m, nil
}

// isActiveState reports whether the receiver is busy with media (used before
// stopping and for contextual toasts).
func isActiveState(playerState string) bool {
	switch playerState {
	case "PLAYING", "PAUSED", "BUFFERING", "LOADING":
		return true
	}
	return false
}

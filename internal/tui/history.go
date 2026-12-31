package tui

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/media"
)

type historyPanel struct {
	row    int
	status string
}

// Resume must bind the seek to the exact URL issued by this load. The
// generic Seek method could otherwise target a replacement session.
type ownedSeeker interface {
	CapabilityReporter
	OwnershipReporter
	SeekIfOwned(context.Context, string, time.Duration) error
}

func resumeOwned(ctx context.Context, s Session, url string, pos time.Duration) bool {
	backend, ok := s.(ownedSeeker)
	return ok && pos > 0 && url != "" && backend.Capabilities().Seek && backend.OwnsPlayback() && backend.SeekIfOwned(ctx, url, pos) == nil
}

func historyID(tb *tab) string {
	if tb == nil {
		return ""
	}
	d := tb.dev.Physical()
	if d.IdentityKind != device.IdentityPersistent || d.ID == "" || device.IsProvisionalID(d.ID) {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(d.ID)))
}

func (m *Model) saveHistory(id string, entries []config.Bookmark, enabled bool) bool {
	old := m.history
	next := maps.Clone(old)
	if next == nil {
		next = config.History{}
	}
	if enabled {
		next[id] = entries
	} else {
		delete(next, id)
	}
	m.history = config.CleanHistory(next)
	if !m.saveConfig() {
		m.history = old
		return false
	}
	return true
}

func (m *Model) recordHistory(tb *tab, now time.Time) {
	if tb.historySuppressed || len(m.history) == 0 || tb.advancing || !tb.connected || tb.filePath == "" || tb.mediaURL == "" || now.Sub(tb.lastBookmark) < 10*time.Second {
		return
	}
	if m.queueOpen && m.historyPanel != nil && m.tabIsActive(tb) {
		return
	}
	st := tb.observed
	if st.PlayerState != "PLAYING" && st.PlayerState != "PAUSED" {
		return
	}
	// A receiver's missing position is not an observed restart at zero. Do
	// not erase a usable resume point with unknown or expired samples.
	if st.PositionUnknown || st.UpdatedAt.IsZero() || now.Before(st.UpdatedAt) || now.Sub(st.UpdatedAt) > 7*time.Second {
		return
	}
	id := historyID(tb)
	entries, enabled := m.history[id]
	owner, ok := tb.session.(OwnershipReporter)
	if !enabled || !ok || !owner.OwnsPlayback() {
		return
	}
	path, err := filepath.Abs(tb.filePath)
	if err != nil || !printable(path) || strings.Contains(tb.filePath, "://") {
		return
	}
	if _, ok := media.MIMEForPath(path); !ok {
		return
	}
	b := config.Bookmark{Path: path, Position: st.Position, Duration: st.Duration}
	if !b.Resumable() {
		b.Position = 0
	}
	tb.lastBookmark = now
	if len(entries) > 0 && entries[0] == b {
		return
	}
	m.saveHistory(id, append([]config.Bookmark{b}, entries...), true)
}

func (m *Model) historyKey(key string) tea.Cmd {
	p, tb := m.historyPanel, m.tab()
	id := historyID(tb)
	if key == "esc" || key == "h" || tb == nil {
		m.historyPanel = nil
		return nil
	}
	if id == "" {
		return nil
	}
	entries, on := m.history[id]
	p.status = ""
	switch key {
	case "a", "X":
		if !on && key == "X" {
			return nil
		}
		if !m.saveHistory(id, nil, key == "X" || !on) {
			p.status = "Error al guardar. Sin cambios."
			return nil
		}
		p.row = 0
		tb.lastBookmark = time.Time{}
		tb.historySuppressed = key == "X"
		return nil
	}
	if len(entries) == 0 {
		return nil
	}
	p.row = min(p.row, len(entries)-1)
	b := entries[p.row]
	switch key {
	case "up", "k":
		p.row = max(0, p.row-1)
	case "down", "j":
		p.row = min(len(entries)-1, p.row+1)
	case "x":
		if !m.saveHistory(id, slices.Delete(slices.Clone(entries), p.row, p.row+1), true) {
			p.status = "Error al guardar. Sin cambios."
		} else {
			p.row = max(0, min(p.row, len(entries)-2))
			if path, err := filepath.Abs(tb.filePath); err == nil && path == b.Path {
				tb.historySuppressed = true
			}
		}
	case "r", "enter":
		if !tb.connected || tb.session == nil || tb.connecting || tb.autoplay || tb.advancing || tb.mediaURL != "" || isActiveState(tb.state.PlayerState) {
			p.status = "Sesión ocupada o desconectada. Sin cambios."
			return nil
		}
		for _, other := range m.tabs {
			if other != tb && historyID(other) == id && (other.advancing || other.mediaURL != "" || isActiveState(other.state.PlayerState)) {
				p.status = "Otra sesión ocupa el dispositivo."
				return nil
			}
		}
		info, err := os.Stat(b.Path)
		_, supported := media.MIMEForPath(b.Path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || !supported {
			p.status = "Archivo ausente o no disponible. x quitar."
			return nil
		}
		if key == "r" {
			b.Position = 0
		} else {
			if !b.Resumable() {
				p.status = "Tiempo no válido. r reiniciar."
				return nil
			}
			seeker, ok := tb.session.(ownedSeeker)
			if !ok || !seeker.Capabilities().Seek {
				p.status = "Sin búsqueda segura. r reiniciar."
				return nil
			}
		}
		m.historyPanel = nil
		m.queueOpen = false
		tb.advancing = true
		return m.loadItem(tb, m.localItem(b.Path), &b)
	}
	return nil
}

func (m *Model) historyView() string {
	p, id := m.historyPanel, historyID(m.tab())
	var out strings.Builder
	line := func(s string) { fmt.Fprintln(&out, m.truncate(s, m.width)) }
	line("Historial del dispositivo · esc volver")
	if id == "" {
		line("Se requiere una identidad persistente.")
		return out.String()
	}
	entries, on := m.history[id]
	if !on {
		line("Desactivado · a guardar las últimas 20 rutas locales y tiempos")
	} else {
		line("a desactivar y borrar · x quitar · X vaciar")
		line("↑/↓ elegir · enter reanudar · r reiniciar")
	}
	line(p.status)
	win := max(1, m.height-10)
	start := max(0, p.row-win+1)
	for i := start; i < len(entries) && i < start+win; i++ {
		mark := "  "
		if p.row == i {
			mark = "> "
		}
		b := entries[i]
		line(fmt.Sprintf("%s%s · %s", mark, b.Position.Truncate(time.Second), filepath.Base(b.Path)))
	}
	return out.String()
}

package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/queue"
)

type playlistPanel struct {
	list, row             int
	editing               bool
	prompt, input, status string
}

func printable(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

// Commit copy-on-write so failed saves cannot leak into a later settings write.
func (m *Model) storeLists(next []config.Playlist) bool {
	old := m.playlists
	m.playlists = next
	if !m.saveConfig() {
		m.playlists = old
		m.playlist.status = "No se pudo guardar. Se conserva la versión anterior."
		return false
	}
	m.playlist.status = "Guardado"
	return true
}

func (m *Model) playlistKey(k tea.KeyMsg) {
	p, tb := m.playlist, m.tab()
	if tb == nil {
		m.playlist = nil
		return
	}
	key := k.String()
	p.status = ""
	lists := m.playlists
	if p.prompt != "" {
		switch key {
		case "esc":
			p.prompt, p.input = "", ""
		case "backspace":
			r := []rune(p.input)
			if len(r) > 0 {
				p.input = string(r[:len(r)-1])
			}
		case "enter":
			name := strings.TrimSpace(p.input)
			if name == "" {
				p.status = "Escribe un nombre"
				return
			}
			for i, l := range lists {
				if strings.EqualFold(l.Name, name) && (p.prompt == "Nueva" || i != p.list) {
					p.status = "Nombre en uso"
					return
				}
			}
			next := slices.Clone(lists)
			target := p.list
			if p.prompt == "Nueva" {
				var paths []string
				for _, it := range tb.q.Items() {
					if it.Source.IsURL() || it.Source.Path == "" {
						continue
					}
					path, err := filepath.Abs(it.Source.Path)
					if err != nil || !printable(path) {
						p.status = "Ruta no válida"
						return
					}
					paths = append(paths, path)
				}
				if len(paths) == 0 {
					p.status = "La cola no contiene archivos locales"
					return
				}
				target = len(next)
				next = append(next, config.Playlist{Name: name, Paths: paths})
			} else {
				next[target].Name = name
			}
			if m.storeLists(next) {
				p.list = target
				p.prompt, p.input = "", ""
			}
		default:
			if k.Type == tea.KeySpace {
				k.Runes = []rune{' '}
			}
			if len([]rune(p.input))+len(k.Runes) <= 64 && printable(string(k.Runes)) {
				p.input += string(k.Runes)
			}
		}
		return
	}
	if key == "esc" {
		if p.editing {
			p.editing = false
		} else {
			m.playlist = nil
		}
		return
	}
	if !p.editing && key == "n" {
		p.prompt = "Nueva"
		return
	}
	if len(lists) == 0 {
		return
	}
	l := lists[p.list]
	idx, size := &p.list, len(lists)
	if p.editing {
		idx, size = &p.row, len(l.Paths)
	}
	switch key {
	case "up", "k":
		*idx = max(0, *idx-1)
	case "down", "j":
		*idx = max(0, min(size-1, *idx+1))
	case "r":
		if !p.editing {
			p.prompt = "Renombrar"
		}
	case "right", "e":
		if !p.editing {
			p.editing = true
			p.row = 0
		}
	case "enter":
		m.restorePlaylist(tb, l)
	case "x", "[", "]":
		if size == 0 {
			return
		}
		to := *idx
		if key == "[" {
			to--
		} else if key == "]" {
			to++
		}
		if to < 0 || to >= size {
			return
		}
		next := slices.Clone(lists)
		if p.editing {
			next[p.list].Paths = editReferences(l.Paths, *idx, to, key == "x")
		} else {
			next = editReferences(lists, *idx, to, key == "x")
		}
		if m.storeLists(next) {
			if key == "x" {
				to = max(0, min(to, size-2))
			}
			*idx = to
		}
	}
}

func editReferences[T any](items []T, from, to int, remove bool) []T {
	out := slices.Clone(items)
	if remove {
		return slices.Delete(out, from, from+1)
	}
	out[from], out[to] = out[to], out[from]
	return out
}

func (m *Model) restorePlaylist(tb *tab, l config.Playlist) {
	if tb.mediaURL != "" || isActiveState(tb.state.PlayerState) || tb.advancing || tb.autoplay || tb.connecting {
		m.playlist.status = "Reproducción activa o pendiente. Cola intacta."
		return
	}
	var items []queue.Item
	for _, path := range l.Paths {
		if !filepath.IsAbs(path) || !printable(path) {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			items = append(items, m.localItem(path))
		}
	}
	if len(items) == 0 {
		m.playlist.status = "Sin archivos disponibles. Cola intacta."
		return
	}
	tb.q.Replace(items...)
	tb.advanceBlocked = true
	m.queueIdx = 0
	m.playlist = nil
	m.setNotice(fmt.Sprintf("%d en cola · %d ausentes · enter para reproducir", len(items), len(l.Paths)-len(items)), noticeInfo)
}

func (m *Model) playlistView() string {
	p := m.playlist
	var b strings.Builder
	line := func(s string) { fmt.Fprintln(&b, m.truncate(s, m.width)) }
	line("Listas · n guardar cola local (sin URLs) · r renombrar · e pistas")
	line("↑/↓ elegir · [/] mover · x quitar · enter sustituir cola · esc volver")
	if p.prompt != "" {
		line(p.prompt + " > " + p.input + "█ · enter guardar · esc cancelar")
	}
	line(p.status)
	idx, n := p.list, len(m.playlists)
	if p.editing {
		idx, n = p.row, len(m.playlists[p.list].Paths)
		line("Pistas · x solo quita la referencia")
	}
	if n == 0 {
		line("(vacío)")
	}
	win := max(1, m.height-10)
	start := max(0, idx-win+1)
	for i := start; i < n && i < start+win; i++ {
		mark := "  "
		if i == idx {
			mark = "> "
		}
		var label string
		if p.editing {
			label = m.playlists[p.list].Paths[i]
		} else {
			l := m.playlists[i]
			label = fmt.Sprintf("%s (%d)", l.Name, len(l.Paths))
		}
		line(mark + strings.Map(func(r rune) rune {
			if !unicode.IsPrint(r) {
				return '?'
			}
			return r
		}, label))
	}
	return b.String()
}

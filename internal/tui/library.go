package tui

import (
	"path/filepath"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonisauro/castui/internal/config"
)

func (m *Model) addLibraryFolder(path string) {
	if !isDir(path) {
		m.setNotice("selecciona una carpeta disponible para añadirla a Library", noticeWarn)
		return
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		m.setNotice("no se pudo resolver la carpeta: "+err.Error(), noticeWarn)
		return
	}
	name := filepath.Base(filepath.Clean(absolute))
	if name == "." || name == string(filepath.Separator) {
		name = absolute
	}
	st := config.State{LibraryFolders: append([]config.LibraryFolder(nil), m.cfgLibraryFolders...)}
	if !st.AddLibraryFolder(absolute, name) {
		m.setNotice("esa carpeta ya está en Library", noticeInfo)
		return
	}
	m.cfgLibraryFolders = st.LibraryFolders
	if !m.saveConfig() {
		return
	}
	m.setNotice("añadida a Library: "+name, noticeInfo)
}

func (m *Model) removeSelectedLibraryFolder() {
	e, ok := m.browserSelected()
	if !ok || m.browserMode != browseLibrary || m.browserDir != "" {
		return
	}
	st := config.State{LibraryFolders: append([]config.LibraryFolder(nil), m.cfgLibraryFolders...)}
	if !st.RemoveLibraryFolder(e.path) {
		m.setNotice("no se pudo quitar la carpeta de Library", noticeWarn)
		return
	}
	m.cfgLibraryFolders = st.LibraryFolders
	m.loadLibraryRoot()
	if !m.saveConfig() {
		return
	}
	m.setNotice("carpeta quitada de Library; los archivos no se modificaron", noticeInfo)
}

func (m *Model) moveSelectedLibraryFolder(delta int) {
	e, ok := m.browserSelected()
	if !ok || m.browserMode != browseLibrary || m.browserDir != "" {
		return
	}
	st := config.State{LibraryFolders: append([]config.LibraryFolder(nil), m.cfgLibraryFolders...)}
	if !st.MoveLibraryFolder(e.path, delta) {
		return
	}
	m.cfgLibraryFolders = st.LibraryFolders
	m.loadLibraryRoot()
	for i, folder := range m.browserList {
		if folder.path == e.path {
			m.browserIdx = i
			break
		}
	}
	if !m.saveConfig() {
		return
	}
	if m.browserIdx < len(m.browserList) {
		m.ensureBrowserVisible()
	}
}

func (m *Model) beginLibraryRename() {
	e, ok := m.browserSelected()
	if !ok || m.browserMode != browseLibrary || m.browserDir != "" {
		return
	}
	for _, folder := range m.cfgLibraryFolders {
		if folder.Path == e.path {
			m.libraryRename = true
			m.libraryRenamePath = folder.Path
			m.libraryRenameInput = folder.Name
			m.libraryRenameReplace = true
			return
		}
	}
}

func (m *Model) libraryRenameKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.libraryRename = false
		m.libraryRenamePath = ""
		m.libraryRenameInput = ""
		m.libraryRenameReplace = false
	case "enter":
		name := strings.TrimSpace(m.libraryRenameInput)
		st := config.State{LibraryFolders: append([]config.LibraryFolder(nil), m.cfgLibraryFolders...)}
		if name == "" || !st.RenameLibraryFolder(m.libraryRenamePath, name) {
			m.setNotice("escribe un nombre válido para la carpeta", noticeWarn)
		} else {
			m.cfgLibraryFolders = st.LibraryFolders
			m.loadLibraryRoot()
			if m.saveConfig() {
				m.setNotice("nombre de carpeta actualizado", noticeInfo)
			}
		}
		m.libraryRename = false
		m.libraryRenamePath = ""
		m.libraryRenameInput = ""
		m.libraryRenameReplace = false
	case "backspace", "ctrl+h":
		m.libraryRenameReplace = false
		if m.libraryRenameInput != "" {
			_, size := utf8.DecodeLastRuneInString(m.libraryRenameInput)
			m.libraryRenameInput = m.libraryRenameInput[:len(m.libraryRenameInput)-size]
		}
	default:
		if k.Type == tea.KeyRunes {
			if m.libraryRenameReplace {
				m.libraryRenameInput = ""
				m.libraryRenameReplace = false
			}
			if utf8.RuneCountInString(m.libraryRenameInput)+len(k.Runes) <= 64 {
				m.libraryRenameInput += string(k.Runes)
			}
		}
	}
	return m, nil
}

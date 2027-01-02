package tui

import tea "charm.land/bubbletea/v2"

type workspaceMode uint8

const (
	workspaceCast workspaceMode = iota
	workspaceRemote
	workspaceSettings
)

func (mode workspaceMode) valid() bool {
	return mode <= workspaceSettings
}

type browserState struct {
	initialized bool
	dir         string
	rootPath    string
	entries     []browserEntry
	list        []browserEntry
	index       int
	offset      int
	err         string
	query       string
	filter      mediaKindFilter
	showAll     bool
	sort        browserSortMode
}

type workspaceState struct {
	initialized bool
	mode        workspaceMode
	browserOpen bool
	browseMode  browseMode
	files       browserState
	library     browserState
	queueOpen   bool
	queueIdx    int
	remoteProto string
	remoteFocus string
	remoteFull  bool
	settingsTab int
	settingsIdx int
}

func (m *Model) captureBrowserState() browserState {
	return browserState{
		initialized: true,
		dir:         m.browserDir,
		rootPath:    m.libraryRootPath,
		entries:     append([]browserEntry(nil), m.browserEntries...),
		list:        append([]browserEntry(nil), m.browserList...),
		index:       m.browserIdx,
		offset:      m.browserOffset,
		err:         m.browserErr,
		query:       m.browserQuery,
		filter:      m.browserFilter,
		showAll:     m.browserShowUnsup,
		sort:        m.browserSort,
	}
}

func (m *Model) restoreBrowserState(s browserState) {
	m.browserDir = s.dir
	m.libraryRootPath = s.rootPath
	m.browserEntries = append([]browserEntry(nil), s.entries...)
	m.browserList = append([]browserEntry(nil), s.list...)
	m.browserIdx = s.index
	m.browserOffset = s.offset
	m.browserErr = s.err
	m.browserQuery = s.query
	m.browserFilter = s.filter
	m.browserShowUnsup = s.showAll
	m.browserSort = s.sort
}

func (m *Model) saveWorkspace(tb *tab) {
	if tb == nil {
		return
	}
	s := tb.workspace
	if !s.mode.valid() {
		s.mode = workspaceCast
	}
	s.initialized = true
	if tb == m.tab() {
		switch s.mode {
		case workspaceCast:
			s.browserOpen = m.browserOpen
			s.browseMode = m.browserMode
			if m.browserMode == browseLibrary {
				s.library = m.captureBrowserState()
			} else {
				s.files = m.captureBrowserState()
			}
			s.queueOpen = m.queueOpen
			s.queueIdx = m.queueIdx
		case workspaceRemote:
			if m.remoteDeviceID == tb.dev.Physical().ID {
				s.remoteProto = m.remoteTransportProto
				s.remoteFocus = m.remoteFocus
				s.remoteFull = m.remoteFull
			}
		case workspaceSettings:
			s.settingsTab = m.fullSettingsTab
			s.settingsIdx = m.fullSettingsIdx
		}
	}
	tb.workspace = s
}

func (m *Model) restoreWorkspace(tb *tab) {
	if tb == nil {
		m.clearWorkspaceView()
		return
	}
	m.fullSettingsErr = ""
	m.fullSettingsMsg = ""
	m.fullSettingsCapture = false
	m.fullSettingsAction = ""
	if !tb.workspace.initialized {
		tb.workspace = workspaceState{initialized: true, mode: workspaceCast, browseMode: browseFiles}
		m.clearWorkspaceView()
		return
	}
	s := tb.workspace
	if !s.mode.valid() {
		s.mode = workspaceCast
		tb.workspace.mode = workspaceCast
	}
	m.browserOpen = s.mode == workspaceCast && s.browserOpen
	m.browserMode = s.browseMode
	browser := s.files
	if m.browserMode == browseLibrary {
		browser = s.library
	}
	if browser.initialized {
		m.restoreBrowserState(browser)
	} else {
		m.clearBrowserState()
		if m.browserOpen {
			if m.browserMode == browseLibrary {
				m.reloadDir()
			} else {
				m.loadDir(m.initialBrowseDir(tb))
			}
		}
	}
	if m.browserMode == browseLibrary {
		rootRegistered := m.libraryRootPath == ""
		for _, folder := range m.cfgLibraryFolders {
			if folder.Path == m.libraryRootPath {
				rootRegistered = true
				break
			}
		}
		if !rootRegistered {
			m.browserDir = ""
			m.libraryRootPath = ""
			m.browserErr = ""
		}
		if m.browserDir == "" {
			selectedPath := ""
			if selected, ok := m.browserSelected(); ok {
				selectedPath = selected.path
			}
			m.loadLibraryRoot()
			for i, folder := range m.browserList {
				if folder.path == selectedPath {
					m.browserIdx = i
					break
				}
			}
			m.ensureBrowserVisible()
		}
	}
	m.queueOpen = s.mode == workspaceCast && s.queueOpen
	m.queueIdx = s.queueIdx
	if m.queueIdx < 0 {
		m.queueIdx = 0
	}
	if tb.q.Len() == 0 {
		m.queueIdx = 0
	} else if m.queueIdx >= tb.q.Len() {
		m.queueIdx = tb.q.Len() - 1
	}
	if m.browserDir != "" && m.browserOpen && !isDir(m.browserDir) {
		m.browserErr = "directorio no disponible: " + m.browserDir
		m.browserEntries = nil
		m.browserList = nil
		m.browserIdx = 0
		m.browserOffset = 0
	}
	m.fullSettingsTab = s.settingsTab
	m.fullSettingsIdx = s.settingsIdx
	m.clampFullSettingsIdx()
	if s.mode == workspaceRemote {
		m.remoteTransportProto = s.remoteProto
		m.remoteFocus = s.remoteFocus
		m.remoteFull = s.remoteFull
	}
}

func (m *Model) clearWorkspaceView() {
	m.browserOpen = false
	m.browserMode = browseFiles
	m.clearBrowserState()
	m.queueOpen = false
	m.queueIdx = 0
}

func (m *Model) switchBrowseMode(mode browseMode) {
	if mode == m.browserMode {
		return
	}
	tb := m.tab()
	m.saveWorkspace(tb)
	if tb != nil {
		tb.workspace.browseMode = mode
		tb.workspace.browserOpen = true
		m.restoreWorkspace(tb)
	} else {
		m.browserMode = mode
		m.browserOpen = true
		m.clearBrowserState()
		if mode == browseLibrary {
			m.reloadDir()
		} else {
			m.loadDir(m.initialBrowseDir(nil))
		}
	}
	m.saveWorkspace(tb)
}

func (m *Model) switchWorkspaceMode(mode workspaceMode) tea.Cmd {
	tb := m.tab()
	if tb == nil || !mode.valid() {
		return nil
	}
	if !tb.workspace.initialized {
		tb.workspace = workspaceState{initialized: true, mode: workspaceCast, browseMode: browseFiles}
	}
	if tb.workspace.mode == mode {
		if mode == workspaceRemote && m.remoteDeviceID != tb.dev.Physical().ID {
			return m.openWorkspaceRemote(tb)
		}
		return nil
	}
	m.setWorkbenchPanelFocus(workbenchFocusNone)
	// Mouse seek previews belong to the currently drawn F1 geometry. Leaving
	// that workspace invalidates the gesture before any later release arrives.
	if tb.seek != nil && tb.seek.drag != nil {
		tb.cancelSeek()
	}
	m.saveWorkspace(tb)
	tb.workspace.mode = mode
	m.browserOpen = false
	m.queueOpen = false
	m.settingsOpen = false
	m.fullSettingsOpen = false
	m.showRemoteInline = false
	m.remoteOpen = false
	m.closeRemoteModes()
	var cmd tea.Cmd
	switch mode {
	case workspaceCast:
		m.restoreWorkspace(tb)
	case workspaceRemote:
		cmd = m.openWorkspaceRemote(tb)
	case workspaceSettings:
		m.fullSettingsTab = tb.workspace.settingsTab
		m.fullSettingsIdx = tb.workspace.settingsIdx
		m.clampFullSettingsIdx()
		m.fullSettingsErr = ""
		m.fullSettingsMsg = ""
		m.fullSettingsCapture = false
		m.fullSettingsAction = ""
	}
	return tea.Batch(cmd, m.requestBrowserPreview())
}

func (m *Model) openWorkspaceRemote(tb *tab) tea.Cmd {
	if tb == nil {
		return nil
	}
	deviceID := tb.dev.Physical().ID
	if deviceID == "" {
		m.setNotice("el dispositivo no tiene una identidad estable para el mando", noticeWarn)
		return nil
	}
	if m.devicesSvc != nil {
		originalID := deviceID
		physical, err := m.devicesSvc.Register(tb.dev.Physical())
		if err != nil {
			m.remoteErr = "registro: " + err.Error()
			m.setNotice(m.remoteErr, noticeWarn)
			return nil
		}
		registered := *physical
		tb.dev.PhysicalDevice = &registered
		deviceID = physical.ID
		for _, other := range m.tabs {
			if other != tb && other.dev.Physical().ID == originalID {
				other.dev.PhysicalDevice = &registered
			}
		}
	}
	_, cmd := m.openRemoteForDeviceWithProto(deviceID, tb.workspace.remoteProto)
	m.remoteFocus = tb.workspace.remoteFocus
	m.remoteFull = tb.workspace.remoteFull
	return cmd
}

func (m *Model) clearBrowserState() {
	m.browserDir = ""
	m.libraryRootPath = ""
	m.browserEntries = nil
	m.browserList = nil
	m.browserIdx = 0
	m.browserOffset = 0
	m.browserErr = ""
	m.browserQuery = ""
	m.browserFilter = filterAll
	m.browserShowUnsup = false
	m.browserSort = sortName
}

func (m *Model) activateTab(i int) tea.Cmd {
	if i < 0 || i >= len(m.tabs) || i == m.active {
		return nil
	}
	m.setWorkbenchPanelFocus(workbenchFocusNone)
	previous := m.tab()
	if previous != nil {
		previous.cancelSeek()
	}
	m.saveWorkspace(previous)
	if previous != nil && (m.remoteOpen || m.showRemoteInline) {
		m.remoteOpen = false
		m.showRemoteInline = false
		m.closeRemoteModes()
	}
	m.active = i
	m.errLine = ""
	m.deviceErr = ""
	m.restoreWorkspace(m.tab())
	var cmd tea.Cmd
	if tb := m.tab(); tb != nil && tb.workspace.mode == workspaceRemote {
		cmd = m.openWorkspaceRemote(tb)
	}
	return tea.Batch(cmd, m.requestBrowserPreview())
}

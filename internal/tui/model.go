// Package tui is the Bubble Tea interface of castui: a device picker and a
// multi-tab player driving one Cast or Roku session per tab, with a playback
// queue, modals for files, URLs and devices, and a Roku remote.
package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/devicesvc"
	"github.com/leonisauro/castui/internal/media"
	"github.com/leonisauro/castui/internal/probe"
	"github.com/leonisauro/castui/internal/queue"
	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/resolve"
	"github.com/leonisauro/castui/internal/streaming"
)

// Session is the protocol-independent playback surface the TUI needs.
type Session interface {
	Load(ctx context.Context, m streaming.Media) error
	Play(ctx context.Context) error
	Pause(ctx context.Context) error
	Stop(ctx context.Context) error
	Seek(ctx context.Context, pos time.Duration) error
	Status(ctx context.Context) (streaming.State, error)
	Snapshot(now time.Time) streaming.State
	Events() <-chan streaming.Event
	Close() error
}

// CapabilityReporter exposes protocol playback features without making them
// part of ownership or autonomous remote-control behavior.
type CapabilityReporter interface {
	Capabilities() streaming.Capabilities
}

// VolumeController is the optional absolute-volume capability (Cast only).
type VolumeController interface {
	SetVolume(ctx context.Context, percent int) error
	SetMuted(ctx context.Context, muted bool) error
	ReceiverVolume(ctx context.Context) (level int, muted bool, err error)
}

// RelativeVolume is the optional relative-volume capability (Roku).
type RelativeVolume interface {
	VolumeStep(ctx context.Context, up bool) error
	ToggleMute(ctx context.Context) error
}

// NOTE: there is deliberately no streaming-session remote interface.
// Remote control is the autonomous devicesvc/remote.Session path keyed by
// physical device ID (see remote.go); a streaming tab's Key-like methods
// (e.g. roku.Session.Key) serve streaming synthesis only and must never
// route remote-overlay commands.

// OwnershipReporter lets a backend say whether the current playback is still
// the media castui loaded (Roku drops it when the TV moves to external
// content).
type OwnershipReporter interface {
	OwnsPlayback() bool
}

// OwnedPlaybackStopper revalidates ownership at the receiver before the TUI
// teardown path sends Stop; ordinary user-triggered Stop remains separate.
type OwnedPlaybackStopper interface {
	StopIfOwned(context.Context) (bool, error)
}

// DurationSetter lets a backend accept the ffprobe duration early.
type DurationSetter interface {
	SetDuration(d time.Duration)
}

// Hinter exposes a persistent instruction (e.g. "install Media Assistant").
type Hinter interface {
	Hint() string
}

// MediaServer is the slice of media.Server the TUI uses.
type MediaServer interface {
	SetFile(path string) (url, mime string, err error)
	URL() string
	Stats() media.Stats
	Close() error
}

// Target is what a successful connection yields.
type Target struct {
	Session   Session
	Media     MediaServer
	ServerURL string
}

// ConnectFunc connects to one device (backend session + media server).
type ConnectFunc func(ctx context.Context, dev device.Device) (Target, error)

// ScanFunc re-runs discovery.
type ScanFunc func(ctx context.Context) ([]device.Device, error)

// ProbeFunc inspects a media file (ffprobe by default, injectable in tests).
type ProbeFunc func(ctx context.Context, path string) (probe.Info, error)

// ResolveFunc turns a URL into a playable source (resolve.Resolve by default).
type ResolveFunc func(ctx context.Context, rawurl string) (resolve.Item, error)

// Options configures a Model.
type Options struct {
	Devices  []device.Device
	Device   *device.Device // preselected target (-d); nil shows the picker
	FilePath string
	// State overrides the persisted state (tests); nil loads from disk.
	State *config.State

	Connect ConnectFunc
	Scan    ScanFunc
	Probe   ProbeFunc
	Resolve ResolveFunc
	Debugf  func(format string, args ...any)

	// DevicesSvc is the universal device service (physical devices +
	// autonomous remote sessions). Nil keeps legacy behaviour.
	DevicesSvc *devicesvc.Service
}

// Message types flowing through Update. Every asynchronous message tied to a
// backend carries the tab id it belongs to.
type (
	tickMsg time.Time
	// remoteOpenedMsg reports the result of the autonomous
	// devicesvc.OpenRemote call issued when the remote overlay opens.
	remoteOpenedMsg struct {
		deviceID string
		protocol string
		err      error
	}
	// remoteAppsMsg reports a devicesvc.RemoteApps enumeration for the
	// app-launch mode. gen is the per-overlay generation at issue: a
	// reply for a superseded request (or a different device) is stale
	// and dropped, mirroring the scan-generation guard.
	remoteAppsMsg struct {
		deviceID string
		gen      int
		apps     []remote.App
		err      error
	}
	castEventMsg struct {
		tabID int
		ev    cast.Event
	}
	connectedMsg struct {
		tabID  int
		dev    device.Device
		target Target
		err    error
	}
	statusMsg struct {
		tabID int
		gen   uint64 // tab op generation at issue; stale results dropped
		state cast.State
		err   error
	}
	volumeMsg struct {
		tabID int
		gen   uint64
		level int
		muted bool
		err   error
	}
	playResultMsg struct {
		tabID int
		gen   uint64
		item  queue.Item
		url   string
		mime  string
		err   error
	}
	probeResultMsg struct {
		tabID int
		gen   uint64
		path  string
		info  probe.Info
		err   error
	}
	resolveResultMsg struct {
		tabID int
		raw   string
		item  resolve.Item
		err   error
	}
	commandMsg struct {
		tabID  int
		gen    uint64
		action string
		err    error
	}
	// remoteMsg kept for compatibility with older tests; the remote now
	// reports via remoteResultMsg in remote.go.
	remoteMsg  = remoteResultMsg
	devicesMsg struct {
		source  string // "picker" or "device"
		gen     int    // scan generation; stale generations are dropped
		devices []device.Device
		err     error
	}
)

// noticeKind colors a transient message.
type noticeKind int

const (
	noticeInfo noticeKind = iota
	noticeWarn
	noticeError
)

// tab is one TV: its own session, media server, queue and playback state.
type tab struct {
	id  int
	dev device.Device

	connecting bool
	connected  bool
	connErr    error

	session   Session
	media     MediaServer
	events    <-chan cast.Event
	waiting   bool
	subCtx    context.Context
	subCancel context.CancelFunc

	volumeCtl   VolumeController
	relVol      RelativeVolume
	volume      int
	muted       bool
	volumeKnown bool

	state cast.State

	filePath   string
	mediaTitle string
	mediaURL   string
	serverURL  string

	q *queue.Queue

	probeInfo probe.Info
	probePath string

	stats          media.Stats
	lastNetRefresh time.Time

	advancing         bool
	advanceBlocked    bool
	lastFinishedMedia int
	// opGen increments on every issued async tab operation; results
	// carrying an older generation are stale (superseded by a newer
	// load/status/volume command) and dropped in Update, so a slow
	// response can never overwrite newer tab state. Zero = unguarded
	// (legacy fixtures constructing messages directly).
	opGen uint64

	autoplay   bool
	hintBanner string
}

// Model is the Bubble Tea model.
type Model struct {
	ctx    context.Context
	cancel context.CancelFunc
	opts   Options
	debugf func(format string, args ...any)

	tabs   []*tab
	active int
	tabSeq int
	idSeq  int

	devices   []device.Device
	picker    bool
	pickerIdx int
	scanning  bool
	scanGen   int // incremented per scan start; devicesMsg carries it

	queueOpen bool
	queueIdx  int

	browserOpen    bool
	browserDir     string
	browserEntries []browserEntry // unfiltered, sorted directory listing
	browserList    []browserEntry // entries after search + kind filter
	browserIdx     int            // index into browserView
	browserOffset  int
	browserErr     string

	// Media-browser state (search/filter/sort). Listings are cached in
	// browserEntries and only re-read on navigation/reload (r); filtering
	// and sorting operate on the cache, never re-scan the filesystem.
	browserQuery     string
	browserFilter    mediaKindFilter // all/video/audio/image
	browserShowUnsup bool            // include non-media files in the listing
	browserSort      browserSortMode

	// Main-screen seek bar (mouse). Geometry is per-render like the remote:
	// mainSeekGeom describes the drawn bar of the latest View(); a click
	// before any render (or after resize, which clears it) is ignored.
	mainSeek *mainSeekGeom
	// pendingSeek is set by nowPlayingNew during a render and consumed by
	// mainView2 (frame-relative -> absolute) immediately after; it is never
	// read across frames by mouse handling (that uses mainSeek).
	pendingSeek *mainSeekGeom

	urlOpen  bool
	urlInput string
	urlErr   string
	urlBusy  bool

	deviceOpen     bool
	deviceList     []device.Device
	deviceIdx      int
	deviceScanning bool
	deviceErr      string

	// Device action step. Selecting a device (picker enter or add-tab
	// selector enter) opens this step instead of starting streaming. The
	// choose list is derived from the device's real capabilities; Info and
	// Capabilities are read-only pages over the same selection.
	deviceActionOpen bool
	deviceActionFrom string // "picker" or "device"
	deviceActionDev  device.Device
	deviceActionList []deviceAction
	deviceActionIdx  int
	deviceActionView int // 0 choose, 1 info, 2 capabilities

	remoteOpen       bool
	remoteErr        string
	remoteLast       string
	remoteFocus      string
	remoteFlash      string
	remoteFlashUntil time.Time
	showRemoteInline bool
	focusArea        focusArea
	// Autonomous remote session (devicesvc), keyed by physical device ID.
	// remoteDeviceID is the device the overlay controls; it is NOT derived
	// from the active streaming tab's session. remoteCaps is the open
	// session's advertised capabilities (nil until opened). The overlay
	// works with no streaming tab at all when the device has a verified
	// remote endpoint with a registered connector.
	remoteDeviceID string
	remoteCaps     *remote.Caps
	remoteOpening  bool
	// Generic text-input and app-launch modes of the remote overlay
	// (protocol-independent: enabled from live caps, dispatched via
	// devicesvc as CmdText/CmdDigit/CmdLaunchApp). remoteTextInput is
	// the locally accumulated line ("" = mode closed); remoteAppList/
	// remoteAppIdx/remoteAppErr back the app picker (nil list = never
	// loaded for the current device). All are reset whenever the
	// overlay opens for a (possibly different) device, and results are
	// matched against remoteDeviceID so stale async replies drop.
	remoteTextOpen  bool
	remoteTextInput string
	remoteAppList   []remote.App
	remoteAppLoaded bool
	remoteAppIdx    int
	remoteAppErr    string
	remoteAppMode   bool
	remoteAppGen    int
	// Generic pairing sub-mode (remote.PairField declared by the adapter):
	// values are transient in-memory pairing input (secret fields are
	// masked and cleared after submit/cancel/reset); nothing here is ever
	// persisted or logged. remotePairGen invalidates late async results
	// after cancel/device switch.
	remotePairOpen     bool
	remotePairFields   []remote.PairField
	remotePairValues   []string
	remotePairIdx      int
	remotePairBusy     bool
	remotePairErr      string
	remotePairGen      int
	remotePairCancel   context.CancelFunc
	remotePairStarting bool
	remotePairProtocol string
	remotePairLive     remote.PairSession
	// Transport selection / capability inspection panel ('v' in the remote
	// overlay). Lists every remote transport of the targeted device with
	// verification, session state and per-transport capabilities; the
	// user can inspect unavailable capabilities and choose which
	// transport opens next, independently of streaming.
	remoteTransportOpen bool
	remoteTransportList []devicesvc.RemoteTransport
	remoteTransportIdx  int
	remoteTransportErr  string
	// Explicit transport selected for the remote overlay ("" = service
	// default). Kept separate from any streaming tab.
	remoteTransportProto string
	// Manual app-link input used when the transport supports launch_app
	// but cannot enumerate apps (e.g. Android TV Remote v2).
	remoteAppManual bool
	remoteAppInput  string
	// remoteFull is the historical 'a' toggle inside the remote overlay.
	// In the universal model it no longer remaps anything: commands are
	// never reinterpreted, so the toggle only records the user's mode
	// preference for rendering. Kept so the key keeps its muscle memory.
	remoteFull bool

	notice      string
	noticeKind  noticeKind
	noticeUntil time.Time

	lastDevice string
	lastHost   string
	lastDir    string
	// lastDeviceID is the stable physical ID of the last connected
	// device (identity pin; see config.State.LastDeviceID).
	lastDeviceID string

	// Alignment of every screen's content block in the terminal
	// (top-left by default; see align.go and the settings menu).
	alignment      config.Alignment
	perScreenAlign map[string]config.Alignment

	// Settings overlay (key "o" on the main/picker screens).
	settingsOpen bool
	settingsIdx  int // index into alignmentScreens + 0=global row first
	settingsErr  string

	// Full settings screen (key "C"): appearance, keybindings, registered
	// devices and alignment. Distinct from the "o" alignment overlay.
	fullSettingsOpen    bool
	fullSettingsTab     int // 0 appearance, 1 keybindings, 2 devices, 3 alignment
	fullSettingsIdx     int
	fullSettingsErr     string
	fullSettingsMsg     string
	fullSettingsCapture bool   // waiting for the next key to bind
	fullSettingsAction  string // action being rebound

	// Versioned settings document (config.State v2 fields), loaded in New
	// and written back by saveConfig. The C settings screen edits these;
	// "o" keeps the alignment overlay.
	cfgDevices         []config.RegisteredDevice
	cfgKeybindings     map[string]string
	cfgAppearance      config.Appearance
	cfgRemoteLayouts   map[string]map[string]string
	cfgAdapterSettings map[string]map[string]string

	// Universal device service: physical devices + autonomous remote
	// sessions, keyed by stable device ID. Wired by the composition root
	// (tui.Options.DevicesSvc). When non-nil, the remote overlay routes
	// every command through OpenRemote/SendRemote; the per-tab streaming
	// sessions remain untouched and independent.
	devicesSvc *devicesvc.Service

	// Last alignment offset applied by placeInFrame + the screen it
	// belongs to. Browser/queue mouse handlers (row-only geometry)
	// subtract it before hit-testing; main-seek and remote geometry are
	// already stored shifted. Cleared on resize (geometry invalid then).
	alignOffX, alignOffY int
	alignOffScreen       string

	errLine  string
	showHelp bool
	quitting bool

	width, height int

	// Character-set mode snapshot taken in New (env/override at startup).
	// Colour/ascii are independent: NO_COLOR is lipgloss's job.
	ascii        bool
	gset         glyphs
	remoteLayout atomic.Pointer[remoteLayout]

	shutdownOnce sync.Once
}

// New builds a model. The parent context should be the process context; the
// model derives its own cancellable child that shutdown cancels.
func New(parent context.Context, opts Options) *Model {
	ctx, cancel := context.WithCancel(parent)
	m := &Model{
		ctx:     ctx,
		cancel:  cancel,
		opts:    opts,
		debugf:  opts.Debugf,
		devices: append([]device.Device(nil), opts.Devices...),
		picker:  opts.Device == nil,
		width:   80,
		ascii:   asciiMode(),
		gset:    glyphSet(asciiMode()),
	}
	if m.debugf == nil {
		m.debugf = func(string, ...any) {}
	}
	if m.opts.Probe == nil {
		m.opts.Probe = probe.Probe
	}
	if m.opts.Resolve == nil {
		m.opts.Resolve = resolve.Resolve
	}

	var st config.State
	if opts.State != nil {
		st = *opts.State
	} else if loaded, err := config.Load(); err == nil {
		st = loaded
	} else {
		// Corrupt (or unreadable) state file: run with zero state in
		// memory, but never overwrite the file — Save refuses while it
		// stays corrupt. Surfaced in the UI as well as the debug log:
		// a user who never opens the log must learn their settings
		// are not being persisted, not silently lose them.
		m.debugf("CONFIG load failed (file preserved): %v", err)
		m.setNotice("configuración corrupta: no se guardará nada hasta que la corrijas o borres "+config.Path(), noticeWarn)
	}
	m.lastDevice, m.lastHost, m.lastDir, m.lastDeviceID = st.LastDevice, st.LastHost, st.LastDir, st.LastDeviceID
	m.cfgDevices = st.Devices
	m.cfgKeybindings = st.Keybindings
	m.cfgAppearance = st.Appearance
	m.cfgRemoteLayouts = st.RemoteLayouts
	m.cfgAdapterSettings = st.AdapterSettings
	m.devicesSvc = opts.DevicesSvc
	m.alignment = config.NormalizeAlignment(st.Alignment)
	m.perScreenAlign = map[string]config.Alignment{}
	for k, v := range st.PerScreenAlignment {
		if config.ValidAlignment(v) {
			m.perScreenAlign[k] = config.NormalizeAlignment(v)
		}
	}
	if m.alignment == config.AlignTopLeft && st.Alignment == "" {
		// Empty means default; keep empty internally is fine too, but a
		// normalized top-left renders identically.
		m.alignment = config.AlignTopLeft
	}

	if opts.Device != nil {
		tb := m.newTab(*opts.Device)
		if opts.FilePath != "" {
			tb.q.Add(m.localItem(opts.FilePath))
			tb.autoplay = true
		}
		m.active = len(m.tabs) - 1
	} else {
		m.preselectPicker()
	}
	return m
}

func (m *Model) nextID() string {
	m.idSeq++
	return fmt.Sprintf("item-%d", m.idSeq)
}

// localItem builds a queue item for a local file (MIME may be empty when the
// extension is unsupported; playing it then surfaces the error).
func (m *Model) localItem(path string) queue.Item {
	mime, _ := media.MIMEForPath(path)
	return queue.Item{
		ID:     m.nextID(),
		Title:  filepath.Base(path),
		Source: queue.Source{Path: path, MIME: mime},
	}
}

// newTab creates a tab with its own session context (canceled on close).
func (m *Model) newTab(dev device.Device) *tab {
	m.tabSeq++
	tb := &tab{id: m.tabSeq, dev: dev, q: queue.New(), connecting: true}
	tb.subCtx, tb.subCancel = context.WithCancel(m.ctx)
	m.tabs = append(m.tabs, tb)
	m.debugf("TAB create id=%d dev=%s", tb.id, dev.String())
	return tb
}

// tab returns the active tab (nil when there are none).
func (m *Model) tab() *tab {
	if m.active < 0 || m.active >= len(m.tabs) {
		return nil
	}
	return m.tabs[m.active]
}

// tabByID finds a tab by id; nil means it was closed and its messages must be
// discarded.
func (m *Model) tabByID(id int) *tab {
	for _, tb := range m.tabs {
		if tb.id == id {
			return tb
		}
	}
	return nil
}

func (m *Model) tabIsActive(tb *tab) bool {
	cur := m.tab()
	return cur != nil && tb != nil && cur.id == tb.id
}

// noteExternal labels playback the tab did not load itself (a Roku mirroring
// another sender) without pretending castui owns it (mediaURL stays empty).
func (m *Model) noteExternal(tb *tab) {
	if tb == nil || tb.mediaURL != "" {
		return
	}
	if isActiveState(tb.state.PlayerState) {
		if tb.mediaTitle == "" {
			tb.mediaTitle = "reproducción externa"
		}
	} else if tb.mediaTitle == "reproducción externa" {
		tb.mediaTitle = ""
	}
}

// syncOwnership drops castui's claim on the media when the backend reports the
// TV is now playing something else. This is what keeps s/ctrl+w/q from sending
// Home for external playback.
func (m *Model) syncOwnership(tb *tab) {
	if tb == nil || tb.mediaURL == "" || !isActiveState(tb.state.PlayerState) {
		return
	}
	or, ok := tb.session.(OwnershipReporter)
	if !ok || or.OwnsPlayback() {
		return
	}
	m.debugf("OWNERSHIP tab=%d lost; the TV plays external media", tb.id)
	tb.mediaURL = ""
	tb.mediaTitle = "reproducción externa"
	tb.probeInfo = probe.Info{}
	tb.probePath = ""
	if m.tabIsActive(tb) {
		m.setNotice("la TV pasó a reproducción externa; castui ya no controla ese medio", noticeWarn)
	}
}

// tabForDevice finds an open tab for the same physical device. Identity
// is the stable physical ID (never host or display name alone); a legacy
// kind+host match is accepted only when the candidate has no persistent
// identity to compare (both sides endpoint-derived with empty persistent
// IDs), which keeps pre-service test fixtures working without making
// host equality an identity rule in production.
func (m *Model) tabForDevice(d device.Device) *tab {
	id := d.Physical().ID
	for _, tb := range m.tabs {
		if tb.dev.Physical().ID == id {
			return tb
		}
	}
	if device.IsProvisionalID(id) {
		for _, tb := range m.tabs {
			if tb.dev.Kind == d.Kind && tb.dev.Host == d.Host {
				return tb
			}
		}
	}
	return nil
}

// Init starts the 500ms tick and connects the tabs that are still connecting
// (the initial -d tab).
func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{tickCmd()}
	for _, tb := range m.tabs {
		if tb.connecting && tb.session == nil {
			cmds = append(cmds, m.connectCmd(tb))
		}
	}
	return tea.Batch(cmds...)
}

func tickCmd() tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Update handles one message. It never blocks on the network: every backend
// operation runs in a tea.Cmd with its own timeout.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.remoteLayout.Store(nil)
		m.mainSeek = nil
		m.alignOffX, m.alignOffY, m.alignOffScreen = 0, 0, ""
		return m, nil

	case tickMsg:
		if m.quitting {
			return m, nil
		}
		now := time.Now()
		var cmds []tea.Cmd
		for _, tb := range m.tabs {
			if tb.session != nil {
				tb.state = tb.session.Snapshot(now)
			}
			if tb.media != nil {
				tb.stats = tb.media.Stats()
			}
			m.syncOwnership(tb)
			if tb.session != nil && tb.connected && !tb.advancing &&
				time.Since(tb.lastNetRefresh) >= 5*time.Second {
				tb.lastNetRefresh = now
				caps, reportsCaps := tb.session.(CapabilityReporter)
				if !reportsCaps || !caps.Capabilities().PushStatus {
					cmds = append(cmds, m.statusCmd(tb))
				}
			}
		}
		m.expireNotice(now)
		m.flashExpired(now)
		// A remote session that died/evicted since the last render must
		// stop enabling buttons; revalidate the cache every tick.
		if m.remoteDeviceID != "" {
			m.refreshRemoteCaps()
		}
		cmds = append(cmds, tickCmd())
		return m, tea.Batch(cmds...)

	case castEventMsg:
		tb := m.tabByID(msg.tabID)
		if tb == nil {
			return m, nil // tab closed: discard
		}
		tb.waiting = false
		cmd := m.handleCastEvent(tb, msg.ev)
		// Re-arm only for a live, connected tab with a live subscription.
		if m.tabByID(tb.id) != nil && tb.connected && tb.subCtx != nil &&
			tb.subCtx.Err() == nil && !m.quitting {
			tb.waiting = true
			return m, tea.Batch(cmd, waitCastEvent(tb.subCtx, tb.events, tb.id))
		}
		return m, cmd

	case connectedMsg:
		tb := m.tabByID(msg.tabID)
		if tb == nil {
			// The tab was closed while connecting: release whatever the
			// connect produced instead of leaking a session/server.
			if msg.target.Session != nil {
				if err := msg.target.Session.Close(); err != nil {
					m.debugf("CONNECT orphan session close tab=%d: %v", msg.tabID, err)
				}
			}
			if msg.target.Media != nil {
				if err := msg.target.Media.Close(); err != nil {
					m.debugf("CONNECT orphan media close tab=%d: %v", msg.tabID, err)
				}
			}
			m.debugf("CONNECT tab=%d already closed: target released", msg.tabID)
			return m, nil
		}
		tb.connecting = false
		if msg.err != nil {
			tb.connErr = msg.err
			if m.tabIsActive(tb) {
				m.errLine = "conexión: " + msg.err.Error()
			}
			m.debugf("CONNECT failed tab=%d dev=%s err=%v", tb.id, msg.dev.Name, msg.err)
			return m, nil
		}
		tb.dev = msg.dev
		tb.session = msg.target.Session
		tb.media = msg.target.Media
		tb.serverURL = msg.target.ServerURL
		tb.events = tb.session.Events()
		tb.connected = true
		tb.connErr = nil
		tb.lastNetRefresh = time.Now()
		m.lastDevice, m.lastHost = msg.dev.Name, msg.dev.Host
		m.lastDeviceID = msg.dev.Physical().ID
		m.pinDevice(msg.dev)
		m.saveConfig()
		m.bindSessionCapabilities(tb)
		if m.tabIsActive(tb) {
			m.picker = false
		}
		m.debugf("CONNECTED tab=%d dev=%s server=%s", tb.id, tb.dev.String(), tb.serverURL)

		var cmds []tea.Cmd
		tb.waiting = true
		cmds = append(cmds, waitCastEvent(tb.subCtx, tb.events, tb.id), m.statusCmd(tb))
		if c := m.volumeCmd(tb); c != nil {
			cmds = append(cmds, c)
		}
		if tb.autoplay && tb.q.Len() > 0 {
			tb.autoplay = false
			tb.advancing = true
			tb.advanceBlocked = false
			cmds = append(cmds, m.playCurrentCmd(tb))
		}
		return m, tea.Batch(cmds...)

	case statusMsg:
		tb := m.tabByID(msg.tabID)
		if tb == nil || (msg.gen != 0 && msg.gen < tb.opGen) {
			return m, nil // tab gone or result superseded by a newer op
		}
		if msg.err != nil {
			if !m.quitting && tb.subCtx.Err() == nil && m.tabIsActive(tb) {
				m.errLine = "status: " + msg.err.Error()
			}
			return m, nil
		}
		tb.state = msg.state
		m.noteExternal(tb)
		m.syncOwnership(tb)
		m.debugf("STATUS tab=%d playerState=%s idleReason=%s pos=%s dur=%s mediaSessionId=%d errorCode=%d",
			tb.id, msg.state.PlayerState, msg.state.IdleReason, msg.state.Position, msg.state.Duration,
			msg.state.MediaSessionID, msg.state.ErrorCode)
		return m, nil

	case volumeMsg:
		tb := m.tabByID(msg.tabID)
		if tb == nil || (msg.gen != 0 && msg.gen < tb.opGen) {
			return m, nil
		}
		if msg.err != nil {
			if !m.quitting && tb.subCtx.Err() == nil && m.tabIsActive(tb) {
				m.errLine = "volumen: " + msg.err.Error()
			}
			return m, nil
		}
		tb.volume, tb.muted, tb.volumeKnown = msg.level, msg.muted, true
		m.debugf("VOLUME tab=%d level=%d muted=%v", tb.id, msg.level, msg.muted)
		return m, nil

	case playResultMsg:
		tb := m.tabByID(msg.tabID)
		if tb == nil {
			return m, nil
		}
		if msg.gen != 0 && msg.gen < tb.opGen {
			// Superseded load: do not touch this tab's queues/state, and
			// do not clear `advancing` for a load that is still running.
			m.debugf("LOAD stale tab=%d gen=%d cur=%d item=%q dropped", tb.id, msg.gen, tb.opGen, msg.item.Title)
			return m, nil
		}
		tb.advancing = false
		if h, ok := tb.session.(Hinter); ok {
			tb.hintBanner = h.Hint()
		}
		if msg.err != nil {
			tb.advanceBlocked = true
			if m.tabIsActive(tb) {
				m.errLine = "carga: " + msg.err.Error()
			}
			m.debugf("LOAD failed tab=%d item=%q err=%v", tb.id, msg.item.Title, msg.err)
			return m, nil
		}
		tb.advanceBlocked = false
		if m.tabIsActive(tb) {
			m.errLine = ""
		}
		tb.mediaURL = msg.url
		tb.mediaTitle = msg.item.Title
		tb.state = cast.State{PlayerState: "BUFFERING"}
		if msg.item.Source.Path != "" {
			tb.filePath = msg.item.Source.Path
			tb.probePath = msg.item.Source.Path
			tb.probeInfo = probe.Info{}
			m.debugf("LOADED tab=%d title=%q mime=%s url=%s", tb.id, msg.item.Title, msg.mime, msg.url)
			return m, m.probeCmd(tb, msg.item.Source.Path)
		}
		tb.probeInfo = probe.Info{}
		tb.probePath = ""
		m.debugf("LOADED tab=%d title=%q mime=%s url=%s", tb.id, msg.item.Title, msg.mime, msg.url)
		return m, nil

	case probeResultMsg:
		tb := m.tabByID(msg.tabID)
		if tb == nil || msg.path != tb.probePath || (msg.gen != 0 && msg.gen < tb.opGen) {
			return m, nil
		}
		if msg.err != nil {
			m.debugf("PROBE tab=%d %s: %v", tb.id, msg.path, msg.err)
			return m, nil
		}
		tb.probeInfo = msg.info
		if msg.info.Duration > 0 {
			if ds, ok := tb.session.(DurationSetter); ok {
				ds.SetDuration(msg.info.Duration)
			}
		}
		m.debugf("PROBE tab=%d %s: %s warning=%q", tb.id, msg.path, msg.info.Summary(), msg.info.Warning())
		return m, nil

	case resolveResultMsg:
		tb := m.tabByID(msg.tabID)
		if tb == nil {
			return m, nil
		}
		m.urlBusy = false
		if msg.err != nil {
			m.urlErr = msg.err.Error()
			m.debugf("RESOLVE tab=%d %q failed: %v", tb.id, msg.raw, msg.err)
			return m, nil
		}
		title := msg.item.Title
		if title == "" {
			title = msg.item.URL
		}
		it := queue.Item{
			ID:     m.nextID(),
			Title:  title,
			Source: queue.Source{URL: msg.item.URL, MIME: msg.item.MIME, Title: title},
		}
		tb.q.Replace(it)
		m.urlOpen = false
		m.urlErr = ""
		tb.advanceBlocked = false
		tb.advancing = true
		m.debugf("RESOLVE tab=%d %q -> title=%q url=%s mime=%s", tb.id, msg.raw, title, msg.item.URL, msg.item.MIME)
		return m, m.playItemCmd(tb, it)

	case commandMsg:
		tb := m.tabByID(msg.tabID)
		if tb == nil || (msg.gen != 0 && msg.gen < tb.opGen) {
			return m, nil
		}
		if msg.err != nil {
			if m.tabIsActive(tb) {
				m.errLine = msg.action + ": " + msg.err.Error()
			}
			m.debugf("COMMAND tab=%d %s failed err=%v", tb.id, msg.action, msg.err)
			return m, nil
		}
		if m.tabIsActive(tb) && m.errLine != "" {
			m.errLine = ""
		}
		if tb.relVol == nil && (msg.action == "volumen" || msg.action == "mute") {
			return m, m.volumeCmd(tb)
		}
		return m, nil

	case remoteResultMsg:
		// Routed by physical device ID, not by tab: a result for a device
		// the overlay no longer controls is stale and dropped.
		if msg.deviceID != "" && msg.deviceID != m.remoteDeviceID {
			return m, nil
		}
		if msg.err != nil {
			m.remoteErr = msg.err.Error()
			m.debugf("REMOTE device=%s %s failed: %v", msg.deviceID, msg.label, msg.err)
			return m, nil
		}
		m.remoteErr = ""
		m.remoteLast = msg.label
		m.debugf("REMOTE device=%s sent %s", msg.deviceID, msg.label)
		return m, nil

	case remoteAppsMsg:
		// Same stale-first rule as remoteOpenedMsg: a reply for another
		// device or an older enumeration request is dropped entirely.
		if msg.deviceID != m.remoteDeviceID || msg.gen != m.remoteAppGen {
			return m, nil
		}
		if msg.err != nil {
			if errors.Is(msg.err, remote.ErrUnsupported) {
				if caps := m.liveRemoteCaps(); caps != nil && caps.Supported(remote.CmdLaunchApp) {
					// Transport can launch app links but has no app
					// enumeration: accept a package/app id or URL instead.
					m.remoteAppMode = false
					m.remoteAppManual = true
					m.remoteAppInput = ""
					m.remoteAppErr = ""
					m.remoteAppLoaded = true
					return m, nil
				}
			}
			m.remoteAppErr = msg.err.Error()
			m.remoteAppLoaded = true
			m.debugf("REMOTE apps device=%s failed: %v", msg.deviceID, msg.err)
			return m, nil
		}
		m.remoteAppList = msg.apps
		m.remoteAppLoaded = true
		m.remoteAppErr = ""
		if m.remoteAppIdx >= len(msg.apps) {
			m.remoteAppIdx = max(0, len(msg.apps)-1)
		}
		m.debugf("REMOTE apps device=%s count=%d", msg.deviceID, len(msg.apps))
		return m, nil

	case remotePairedMsg:
		return m.handleRemotePaired(msg)

	case remotePairStartedMsg:
		return m.handleRemotePairStarted(msg)

	case remoteOpenedMsg:
		// Stale check FIRST: a late result for a superseded device must
		// not clear the current device's opening flag, caps or error.
		if msg.deviceID != m.remoteDeviceID || msg.protocol != m.remoteTransportProto {
			return m, nil
		}
		m.remoteOpening = false
		if msg.err != nil {
			// Surface the failure; the overlay stays open (or the inline
			// remote stays) so the user sees why control is unavailable.
			m.remoteErr = msg.err.Error()
			m.remoteCaps = nil
			m.debugf("REMOTE open device=%s protocol=%s failed: %v", msg.deviceID, msg.protocol, msg.err)
			if errors.Is(msg.err, remote.ErrAuthRequired) {
				// Pairing/auth is a separate explicit step: offer the
				// adapter-declared pairing form instead of retrying
				// Connect or inventing credentials.
				return m, m.beginPairing(msg.err.Error())
			}
			return m, nil
		}
		var sess remote.Session
		var ok bool
		if msg.protocol != "" {
			sess, ok = m.devicesSvc.RemoteSessionFor(msg.deviceID, msg.protocol)
		} else {
			sess, ok = m.devicesSvc.RemoteSession(msg.deviceID)
		}
		if ok && sess != nil {
			caps := m.refreshRemoteCaps()
			m.ensureRemoteFocus()
			m.debugf("REMOTE open device=%s protocol=%s caps=%+v", msg.deviceID, sess.Protocol(), caps)
		}
		return m, nil

	case devicesMsg:
		// Stale scan generations (superseded by a newer scan) must not
		// overwrite the lists, clear the scanning flag of the newer
		// scan, or replace a newer error with an obsolete one.
		if msg.gen != 0 && msg.gen < m.scanGen {
			return m, nil
		}
		if msg.err != nil {
			if msg.source == "device" {
				m.deviceScanning = false
				m.deviceErr = msg.err.Error()
			} else {
				m.scanning = false
				m.errLine = "escaneo: " + msg.err.Error()
			}
			return m, nil
		}
		// Register every scan result with the device service so opened
		// remotes and future scans agree on physical identity. Scans are
		// observations: RegisterObservation stamps source provenance and
		// endpoint freshness, which per-endpoint expiry relies on.
		// Failures are surfaced, never silently discarded.
		if m.devicesSvc != nil {
			for _, d := range msg.devices {
				source := d.Source
				if source == "" {
					source = msg.source
				}
				obs := device.Observation{
					Source:     source,
					Device:     d.Physical(),
					ObservedAt: time.Now(),
				}
				if _, err := m.devicesSvc.RegisterObservation(obs); err != nil {
					m.debugf("RES CAN register device=%s failed: %v", d.String(), err)
					if msg.source == "device" {
						m.deviceErr = "registro: " + err.Error()
					} else {
						m.errLine = "registro: " + err.Error()
					}
				}
			}
		}
		if msg.source == "device" {
			m.deviceScanning = false
			m.deviceList = msg.devices
			m.deviceIdx = m.preselectDevice(msg.devices)
			return m, nil
		}
		m.scanning = false
		m.devices = msg.devices
		// Re-derive the picker position from identity (pinned last
		// device / active tab), not merely clamp the old index: after a
		// rescan the same device may sit at a different row.
		m.preselectPicker()
		if m.pickerIdx >= len(m.devices) {
			m.pickerIdx = max(0, len(m.devices)-1)
		}
		return m, nil

	case tea.MouseMsg:
		if m.browserOpen {
			return m.handleBrowserMouse(m.unalignMouse(msg, screenBrowser))
		}
		if m.queueOpen {
			return m.handleQueueMouse(m.unalignMouse(msg, screenQueue))
		}
		if m.remoteOpen || m.showRemoteInline {
			return m.handleRemoteMouse(msg)
		}
		// Main-screen clickable seek bar (mouse press on the drawn bar).
		return m.handleMainSeekMouse(msg)

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// bindSessionCapabilities records which optional interfaces the backend
// exposes: Cast has absolute volume, Roku relative volume and a remote.
func (m *Model) bindSessionCapabilities(tb *tab) {
	tb.volumeCtl = nil
	tb.relVol = nil
	tb.hintBanner = ""
	if tb.session == nil {
		return
	}
	if vc, ok := tb.session.(VolumeController); ok {
		tb.volumeCtl = vc
	}
	if rv, ok := tb.session.(RelativeVolume); ok {
		tb.relVol = rv
	}
	if h, ok := tb.session.(Hinter); ok {
		tb.hintBanner = h.Hint()
	}
	m.debugf("SESSION tab=%d capabilities absoluteVolume=%v relativeVolume=%v hint=%q",
		tb.id, tb.volumeCtl != nil, tb.relVol != nil, tb.hintBanner)
}

func (m *Model) handleCastEvent(tb *tab, ev cast.Event) tea.Cmd {
	m.debugf("EVENT tab=%d type=%s playerState=%s idleReason=%s errorCode=%d err=%v",
		tb.id, ev.Type, ev.State.PlayerState, ev.State.IdleReason, ev.State.ErrorCode, ev.Err)
	switch ev.Type {
	case cast.EventStatus:
		tb.state = ev.State
		m.noteExternal(tb)
		if tb.state.PlayerState == "IDLE" && tb.mediaURL != "" {
			m.debugf("OWNERSHIP tab=%d cleared on IDLE/%s", tb.id, tb.state.IdleReason)
			tb.mediaURL = ""
		}
		m.syncOwnership(tb)
	case cast.EventFinished:
		tb.state = ev.State
		m.noteExternal(tb)
		dup := ev.State.MediaSessionID != 0 && ev.State.MediaSessionID == tb.lastFinishedMedia
		cmd := m.maybeAutoAdvance(tb, ev)
		if cmd == nil && !tb.advancing && !dup {
			// No advance happened: drop ownership so a later external
			// playback cannot inherit the item that just ended.
			tb.mediaURL = ""
		}
		return cmd
	case cast.EventFailed:
		tb.state = ev.State
		tb.mediaURL = ""
		tb.advanceBlocked = true
		if m.tabIsActive(tb) {
			if ev.Err != nil {
				m.errLine = ev.Err.Error()
			} else {
				m.errLine = "fallo de reproducción"
			}
		}
	case cast.EventDisconnected:
		tb.connected = false
		if m.tabIsActive(tb) {
			if ev.Err != nil {
				m.errLine = "desconectado: " + ev.Err.Error()
			} else {
				m.errLine = "dispositivo desconectado"
			}
		}
	}
	return nil
}

func (m *Model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := k.String()

	// Ctrl+C always quits, even inside a modal.
	if key == "ctrl+c" {
		return m.quit()
	}

	// Modals capture the keyboard; only the keys they implement are active.
	// Pairing is a sub-mode of the remote overlay and captures first so
	// codes/digits are not interpreted as remote shortcuts.
	if (m.remoteOpen || m.showRemoteInline) && m.remotePairOpen {
		return m.remotePairKey(k, key)
	}
	if (m.remoteOpen || m.showRemoteInline) && m.remoteTransportOpen {
		return m.remoteTransportKey(k, key)
	}
	// The remote text/app modes are sub-modes of the remote overlay: they
	// capture before remoteKey so ordinary runes type instead of firing
	// remote shortcuts (see remoteTextKey in remote.go).
	if (m.remoteOpen || m.showRemoteInline) && (m.remoteTextInputActive() || m.remoteAppMode || m.remoteAppManual) {
		return m.remoteTextKey(k, key)
	}
	switch {
	case m.fullSettingsOpen:
		return m.fullSettingsKey(key)
	case m.settingsOpen:
		return m.settingsKey(key)
	case m.showHelp:
		return m.helpKey(key)
	case m.browserOpen:
		return m.browserKeyMsg(k)
	case m.urlOpen:
		return m.urlKey(k)
	case m.deviceOpen:
		return m.deviceKey(key)
	case m.queueOpen:
		return m.queueKey(key)
	case m.remoteOpen:
		return m.remoteKey(key)
	}

	if m.picker {
		return m.pickerKey(key)
	}
	// The inline remote owns the keyboard while visible (focusRemote):
	// its keys — including the text/app modes and digits — must reach
	// remoteKey, not the streaming/global shortcuts. The toggle key
	// still closes it (checked first so visibility clears).
	if m.showRemoteInline && !m.remoteTextInputActive() && !m.remoteAppMode {
		if key == m.effectiveKey(config.KeyToggleRemote) {
			m.showRemoteInline = false
			m.focusArea = focusTransport
			m.closeRemoteModes()
			return m, nil
		}
		if m.focusArea == focusRemote {
			return m.remoteKey(key)
		}
	}
	tb := m.tab()
	if tb == nil {
		// No streaming tab: remote control is still a genuine workflow.
		// The remote keys ('k' dedicated, 'g' inline) and the device
		// picker resolve a device from the registry/service; no tab is
		// created merely to make the remote work.
		if key == m.effectiveKey(config.KeyQuit) {
			return m.quit()
		}
		if key == m.effectiveKey(config.KeyOpenRemote) {
			return m.openRemote(nil)
		}
		if key == m.effectiveKey(config.KeyToggleRemote) {
			if m.showRemoteInline {
				m.showRemoteInline = false
				m.focusArea = focusTransport
				m.resetPairing()
				return m, nil
			}
			return m.openInlineRemote()
		}
		if key == m.effectiveKey(config.KeyDevicePicker) || key == "+" || key == "d" {
			return m.openDeviceSelector()
		}
		if key == m.effectiveKey(config.KeyOpenSettings) {
			m.openFullSettings()
			return m, nil
		}
		if key == m.effectiveKey(config.KeyAlignment) {
			m.openSettings()
			return m, nil
		}
		return m, nil
	}
	return m.globalKey(tb, key)
}

func (m *Model) pickerKey(key string) (tea.Model, tea.Cmd) {
	if m.deviceActionOpen {
		return m.deviceActionKey(key)
	}
	if key == m.effectiveKey(config.KeyOpenSettings) {
		m.openFullSettings()
		return m, nil
	}
	switch key {
	case "up", "k":
		if m.pickerIdx > 0 {
			m.pickerIdx--
		}
	case "down", "j":
		if m.pickerIdx < len(m.devices)-1 {
			m.pickerIdx++
		}
	case "enter":
		if len(m.devices) == 0 {
			return m, nil
		}
		// Selecting a device opens the explicit action step; streaming
		// only starts when the user chooses Reproducir.
		m.openDeviceActions(m.devices[m.pickerIdx], "picker")
		return m, nil
	case "r":
		if m.opts.Scan != nil && !m.scanning {
			m.scanning = true
			return m, m.scanCmd("picker")
		}
	case "m":
		// Open the autonomous remote for the highlighted device without
		// creating a streaming tab (shared device-ID path); enter still
		// connects streaming as before.
		if len(m.devices) == 0 {
			return m, nil
		}
		dev := m.devices[m.pickerIdx]
		id := dev.Physical().ID
		if m.devicesSvc != nil {
			phys, err := m.devicesSvc.Register(dev.Physical())
			if err != nil {
				m.errLine = "registro: " + err.Error()
				return m, nil
			}
			id = phys.ID
		}
		m.picker = false
		return m.openRemoteForDevice(id)
	case "o":
		if key == m.effectiveKey(config.KeyAlignment) {
			m.openSettings()
		}
	case "q":
		if key == m.effectiveKey(config.KeyQuit) {
			return m.quit()
		}
	}
	return m, nil
}

// effectiveKey resolves an action to its configured key (falling back to
// built-in defaults), so keybindings in state.json actually drive dispatch
// (audit: previously stored but never consumed).
func (m *Model) effectiveKey(action string) string {
	if m.cfgKeybindings != nil {
		if k, ok := m.cfgKeybindings[action]; ok && k != "" {
			return k
		}
	}
	return config.DefaultKeybindings()[action]
}

func (m *Model) globalKey(tb *tab, key string) (tea.Model, tea.Cmd) {
	// Configurable global actions (quit/remote open/settings/browser/
	// queue/url/device picker/help/alignment) resolve through
	// effectiveKey; hardcoded keys are the historical defaults.
	if key == m.effectiveKey(config.KeyQuit) {
		return m.quit()
	}
	if key == m.effectiveKey(config.KeyOpenRemote) {
		return m.openRemote(tb)
	}
	if key == m.effectiveKey(config.KeyToggleRemote) {
		if m.showRemoteInline {
			// Closing the inline remote: hide it. The autonomous remote
			// session stays open (remote lifecycle is independent) and
			// can be reopened without reconnecting.
			m.showRemoteInline = false
			m.focusArea = focusTransport
			m.resetPairing()
			return m, nil
		}
		// Showing the inline remote must open the session through the
		// same shared path as 'k' — first use works with no prior 'k'
		// and no streaming tab.
		return m.openInlineRemote()
	}
	if key == m.effectiveKey(config.KeyDevicePicker) {
		return m.openDeviceSelector()
	}
	if key == m.effectiveKey(config.KeyQueue) {
		m.openQueue(tb)
		return m, nil
	}
	if key == m.effectiveKey(config.KeyOpenSettings) {
		m.openFullSettings()
		return m, nil
	}
	if key == m.effectiveKey(config.KeyAlignment) {
		m.openSettings()
		return m, nil
	}
	if key == m.effectiveKey(config.KeyBrowser) {
		m.openBrowser(tb)
		return m, nil
	}
	if key == m.effectiveKey(config.KeyURL) {
		m.openURLInput(tb)
		return m, nil
	}
	if key == m.effectiveKey(config.KeyHelp) {
		m.showHelp = true
		return m, nil
	}
	switch key {
	case "ctrl+w":
		m.closeTab(m.active)
		return m, nil
	case "tab":
		m.cycleTab(1)
		return m, nil
	case "shift+tab":
		m.cycleTab(-1)
		return m, nil
	case "+", "d":
		// Historical device-picker aliases that are not configurable
		// actions; "t" itself goes through effectiveKey above.
		return m.openDeviceSelector()
	}
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		m.jumpTab(int(key[0] - '1'))
		return m, nil
	}

	if tb.session == nil {
		return m, nil
	}
	switch key {
	case " ":
		switch tb.state.PlayerState {
		case "PAUSED":
			return m, m.opCmd(tb, "play", tb.session.Play)
		case "PLAYING", "BUFFERING":
			return m, m.opCmd(tb, "pause", tb.session.Pause)
		default:
			return m, m.opCmd(tb, "play", tb.session.Play)
		}
	case "s":
		owns := tb.ownsActiveMedia()
		cmd := m.stopOwnMediaCmd(tb)
		if !owns && isActiveState(tb.state.PlayerState) {
			// Not ours: never send Stop/Home. Block auto-advance too, so a
			// FINISHED event already in flight cannot start our next item.
			tb.advanceBlocked = true
			m.setNotice("no se detiene: castui no cargó este medio", noticeWarn)
			return m, nil
		}
		tb.state = cast.State{PlayerState: "IDLE"}
		tb.mediaTitle = ""
		tb.mediaURL = ""
		tb.probeInfo = probe.Info{}
		tb.probePath = ""
		// A FINISHED event may already be in flight; block it so a manual
		// stop never auto-advances. Any new play clears the block.
		tb.advanceBlocked = true
		return m, cmd
	case "left":
		return m, m.seekCmd(tb, -10*time.Second)
	case "right":
		return m, m.seekCmd(tb, 10*time.Second)
	case "[", "h":
		return m, m.seekCmd(tb, -60*time.Second)
	case "]":
		return m, m.seekCmd(tb, 60*time.Second)
	case "up":
		return m, m.volumeDelta(tb, 5)
	case "down":
		return m, m.volumeDelta(tb, -5)
	case "m":
		if tb.relVol != nil {
			tb.muted = !tb.muted
			rel := tb.relVol
			return m, m.opCmd(tb, "mute", func(ctx context.Context) error { return rel.ToggleMute(ctx) })
		}
		tb.muted = !tb.muted
		tb.volumeKnown = true
		vc := tb.volumeCtl
		if vc == nil {
			return m, nil
		}
		want := tb.muted
		return m, m.opCmd(tb, "mute", func(ctx context.Context) error { return vc.SetMuted(ctx, want) })
	case "r":
		tb.lastNetRefresh = time.Now()
		if h, ok := tb.session.(Hinter); ok {
			tb.hintBanner = h.Hint()
		}
		if tb.relVol != nil || tb.volumeCtl == nil {
			return m, m.statusCmd(tb)
		}
		return m, tea.Batch(m.statusCmd(tb), m.volumeCmd(tb))
	case "n":
		return m, m.nextCmd(tb)
	case "p":
		return m, m.prevCmd(tb)
	}
	return m, nil
}

// cycleTab moves through tabs; only the active tab is affected.
func (m *Model) cycleTab(delta int) {
	if len(m.tabs) < 2 {
		return
	}
	m.active = (m.active + delta + len(m.tabs)) % len(m.tabs)
}

func (m *Model) jumpTab(i int) {
	if i >= 0 && i < len(m.tabs) {
		m.active = i
	}
}

// closeTab tears down one tab: cancel its context, stop only media castui
// loaded, close session and server, then fix the active index (or fall back to
// the picker when none remain).
func (m *Model) closeTab(idx int) {
	if idx < 0 || idx >= len(m.tabs) {
		return
	}
	tb := m.tabs[idx]
	m.debugf("TAB close id=%d dev=%s", tb.id, tb.dev.String())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	if err := m.stopIfOwnMedia(tb, ctx); err != nil {
		m.debugf("TAB close stop id=%d: %v", tb.id, err)
	}
	cancel()
	if tb.subCancel != nil {
		tb.subCancel()
	}
	if tb.session != nil {
		if err := tb.session.Close(); err != nil {
			m.debugf("TAB close session id=%d: %v", tb.id, err)
		}
	}
	if tb.media != nil {
		if err := tb.media.Close(); err != nil {
			m.debugf("TAB close media id=%d: %v", tb.id, err)
		}
	}
	m.tabs = append(m.tabs[:idx], m.tabs[idx+1:]...)
	// If the inline/full remote was targeting the closed tab's device,
	// hide it and clear its state: it must not keep targeting a device
	// whose streaming tab is gone via stale state. (The autonomous
	// remote session itself is independent and is not closed here;
	// reopening re-resolves the target through the shared path.)
	if m.remoteDeviceID != "" {
		closedID := tb.dev.Physical().ID
		if closedID == m.remoteDeviceID {
			m.remoteOpen = false
			m.showRemoteInline = false
			m.remoteCaps = nil
			m.remoteOpening = false
			m.remoteDeviceID = ""
			m.closeRemoteModes()
		}
	}
	if len(m.tabs) == 0 {
		m.active = 0
		m.picker = true
		m.queueOpen = false
		return
	}
	if idx < m.active {
		m.active--
	}
	if m.active >= len(m.tabs) {
		m.active = len(m.tabs) - 1
	}
}

// ownsActiveMedia is the one rule for stopping: castui loaded the media
// (mediaURL set), the receiver is actually playing something and, when the
// backend reports ownership, that playback is still ours. A Roku tab that
// only mirrors external playback has mediaURL == "" and must never get Home
// from stop/close.
func (tb *tab) ownsActiveMedia() bool {
	if tb == nil || tb.mediaURL == "" || !isActiveState(tb.state.PlayerState) {
		return false
	}
	if or, ok := tb.session.(OwnershipReporter); ok && !or.OwnsPlayback() {
		return false
	}
	return true
}

// stopOwned is the single stop rule: send Stop only when the tab owns the
// media and a session exists.
func stopOwned(sess Session, owns bool, ctx context.Context) error {
	if sess == nil || !owns {
		return nil
	}
	if ownedStopper, ok := sess.(OwnedPlaybackStopper); ok {
		_, err := ownedStopper.StopIfOwned(ctx)
		return err
	}
	return sess.Stop(ctx)
}

// stopIfOwnMedia is the single stop helper used by s, queue removal, tab close
// and shutdown.
func (m *Model) stopIfOwnMedia(tb *tab, ctx context.Context) error {
	if tb == nil {
		return nil
	}
	return stopOwned(tb.session, tb.ownsActiveMedia(), ctx)
}

func (m *Model) stopOwnMediaCmd(tb *tab) tea.Cmd {
	if tb == nil || tb.session == nil || !tb.ownsActiveMedia() {
		return nil
	}
	sess, id := tb.session, tb.id
	return func() tea.Msg {
		ctx, cancel := m.timeoutCtx(tb, 5*time.Second)
		defer cancel()
		return commandMsg{tabID: id, action: "stop", err: stopOwned(sess, true, ctx)}
	}
}

func (m *Model) quit() (tea.Model, tea.Cmd) {
	m.quitting = true
	m.shutdown()
	return m, tea.Quit
}

// Shutdown performs the ordered teardown once: cancel the model context, stop
// only the media castui loaded on each tab, close every session and media
// server. Safe to call more than once and from main after the program returns.
func (m *Model) Shutdown() { m.shutdown() }

func (m *Model) shutdown() {
	m.shutdownOnce.Do(func() {
		m.debugf("SHUTDOWN begin tabs=%d", len(m.tabs))
		m.cancel()
		for _, tb := range m.tabs {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			if err := m.stopIfOwnMedia(tb, ctx); err != nil {
				m.debugf("SHUTDOWN stop tab=%d: %v", tb.id, err)
			}
			cancel()
			if tb.session != nil {
				if err := tb.session.Close(); err != nil {
					m.debugf("SHUTDOWN session close tab=%d: %v", tb.id, err)
				}
			}
			// Autonomous remote sessions close at process shutdown, separately
			// from streaming sessions (both simply end here). Closing a
			// tab never touches them (see closeTab); only shutdown does.
			if tb.media != nil {
				if err := tb.media.Close(); err != nil {
					m.debugf("SHUTDOWN media close tab=%d: %v", tb.id, err)
				}
			}
		}
		if m.devicesSvc != nil {
			if err := m.devicesSvc.CloseAll(); err != nil {
				m.debugf("SHUTDOWN remote close all: %v", err)
			}
		}
		m.debugf("SHUTDOWN done")
	})
}

// waitCastEvent is one tab's event subscription: one event or the tab context
// ending, whichever comes first. Re-armed only when its message arrives.
func waitCastEvent(ctx context.Context, ch <-chan cast.Event, tabID int) tea.Cmd {
	return func() tea.Msg {
		select {
		case ev := <-ch:
			return castEventMsg{tabID: tabID, ev: ev}
		case <-ctx.Done():
			return nil
		}
	}
}

func (m *Model) connectCmd(tb *tab) tea.Cmd {
	dev := tb.dev
	id := tb.id
	ctx := tb.subCtx
	return func() tea.Msg {
		if m.opts.Connect == nil {
			return connectedMsg{tabID: id, dev: dev, err: errors.New("no hay conector de dispositivos")}
		}
		target, err := m.opts.Connect(ctx, dev)
		return connectedMsg{tabID: id, dev: dev, target: target, err: err}
	}
}

func (m *Model) scanCmd(source string) tea.Cmd {
	// Generation is captured now (scan start); a newer scan supersedes
	// this one and its late result is dropped in Update.
	m.scanGen++
	gen := m.scanGen
	return func() tea.Msg {
		if m.opts.Scan == nil {
			return devicesMsg{source: source, gen: gen, err: errors.New("escaneo no disponible")}
		}
		devices, err := m.opts.Scan(m.ctx)
		return devicesMsg{source: source, gen: gen, devices: devices, err: err}
	}
}

// timeoutCtx bounds a per-tab operation with the tab's own context, so closing
// the tab cancels everything still in flight.
func (m *Model) timeoutCtx(tb *tab, d time.Duration) (context.Context, context.CancelFunc) {
	base := m.ctx
	if tb != nil && tb.subCtx != nil {
		base = tb.subCtx
	}
	return context.WithTimeout(base, d)
}

func (m *Model) statusCmd(tb *tab) tea.Cmd {
	if tb == nil || tb.session == nil {
		return nil
	}
	sess := tb.session
	id := tb.id
	tb.opGen++
	gen := tb.opGen
	return func() tea.Msg {
		ctx, cancel := m.timeoutCtx(tb, 3*time.Second)
		defer cancel()
		st, err := sess.Status(ctx)
		return statusMsg{tabID: id, gen: gen, state: st, err: err}
	}
}

func (m *Model) volumeCmd(tb *tab) tea.Cmd {
	if tb == nil || tb.volumeCtl == nil {
		return nil
	}
	vc := tb.volumeCtl
	id := tb.id
	tb.opGen++
	gen := tb.opGen
	return func() tea.Msg {
		ctx, cancel := m.timeoutCtx(tb, 3*time.Second)
		defer cancel()
		level, muted, err := vc.ReceiverVolume(ctx)
		return volumeMsg{tabID: id, gen: gen, level: level, muted: muted, err: err}
	}
}

func (m *Model) volumeDelta(tb *tab, delta int) tea.Cmd {
	if tb == nil {
		return nil
	}
	up := delta > 0
	if tb.relVol != nil {
		rel := tb.relVol
		return m.opCmd(tb, "volumen", func(ctx context.Context) error { return rel.VolumeStep(ctx, up) })
	}
	vc := tb.volumeCtl
	if vc == nil {
		return nil
	}
	target := clamp(tb.volume+delta, 0, 100)
	tb.volume = target
	tb.volumeKnown = true
	return m.opCmd(tb, "volumen", func(ctx context.Context) error { return vc.SetVolume(ctx, target) })
}

// duration prefers the receiver's duration and falls back to ffprobe's.
func (m *Model) duration(tb *tab) time.Duration {
	if tb == nil {
		return 0
	}
	if tb.state.Duration > 0 {
		return tb.state.Duration
	}
	return tb.probeInfo.Duration
}

func (m *Model) seekCmd(tb *tab, delta time.Duration) tea.Cmd {
	if tb == nil || tb.session == nil {
		return nil
	}
	pos := tb.state.Position + delta
	if pos < 0 {
		pos = 0
	}
	if dur := m.duration(tb); dur > 0 && pos > dur {
		pos = dur
	}
	tb.state.Position = pos
	sess := tb.session
	return m.opCmd(tb, "seek", func(ctx context.Context) error { return sess.Seek(ctx, pos) })
}

func (m *Model) opCmd(tb *tab, action string, fn func(context.Context) error) tea.Cmd {
	id := 0
	var gen uint64
	if tb != nil {
		id = tb.id
		tb.opGen++
		gen = tb.opGen
	}
	return func() tea.Msg {
		ctx, cancel := m.timeoutCtx(tb, 5*time.Second)
		defer cancel()
		return commandMsg{tabID: id, gen: gen, action: action, err: fn(ctx)}
	}
}

func (m *Model) setNotice(text string, kind noticeKind) {
	m.notice = text
	m.noticeKind = kind
	m.noticeUntil = time.Now().Add(4 * time.Second)
	m.debugf("NOTICE kind=%d: %s", kind, text)
}

func (m *Model) expireNotice(now time.Time) {
	if m.notice != "" && !m.noticeUntil.IsZero() && now.After(m.noticeUntil) {
		m.notice = ""
		m.noticeUntil = time.Time{}
	}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

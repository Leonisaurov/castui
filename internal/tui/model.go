// Package tui is the Bubble Tea interface of castui: a device picker and a
// multi-tab player driving one Cast or Roku session per tab, with a playback
// queue, modals for files, URLs and devices, and a Roku remote.
package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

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
	"github.com/leonisauro/castui/internal/termimage"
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

// ExplicitStatusRefresher performs a fresh, bounded read when the user asks
// for one. Ordinary display refreshes continue to use Session.Status.
type ExplicitStatusRefresher interface {
	RefreshStatus(context.Context) (streaming.State, error)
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

// TerminalGenerationReporter lets a backend reject a queued terminal event
// whose identity has already been contradicted by a later receiver poll.
type TerminalGenerationReporter interface {
	ConfirmsFinish(generation uint64) bool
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

// ProgressScanFunc reports each completed discovery-source batch as it
// arrives. It must honor ctx and must not open streaming or remote sessions.
type ProgressScanFunc func(ctx context.Context, publish func([]device.Device)) error

// ProgressScanStatusFunc additionally reports whether every discovery source
// completed successfully. Partial observations may still be published, but
// they must not be used as an endpoint-expiry boundary.
type ProgressScanStatusFunc func(ctx context.Context, publish func([]device.Device)) (complete bool, err error)

// DeviceResolveFunc resolves one explicitly entered device name or address.
type DeviceResolveFunc func(ctx context.Context, target string) (device.Device, error)

// ProbeFunc inspects a media file (ffprobe by default, injectable in tests).
type ProbeFunc func(ctx context.Context, path string) (probe.Info, error)

// ResolveFunc turns a URL into a playable source (resolve.Resolve by default).
type ResolveFunc func(ctx context.Context, rawurl string) (resolve.Item, error)

// Options configures a Model.
type Options struct {
	Devices      []device.Device
	Device       *device.Device // preselected target (-d); nil shows the picker
	StartRemote  bool           // open a selected remote-only device without Cast
	DeferConnect bool           // browse a selected target before opening streaming
	FilePath     string
	StartDir     string
	// State overrides the persisted state (tests); nil loads from disk.
	State *config.State

	Connect            ConnectFunc
	Scan               ScanFunc
	ProgressScan       ProgressScanFunc
	ProgressScanStatus ProgressScanStatusFunc
	ResolveDevice      DeviceResolveFunc
	Probe              ProbeFunc
	Resolve            ResolveFunc
	Debugf             func(format string, args ...any)

	// DevicesSvc is the universal device service (physical devices +
	// autonomous remote sessions). Nil keeps legacy behaviour.
	DevicesSvc *devicesvc.Service
	// SetDLNANearEndStopAsFinish mirrors the persisted opt-in into the
	// composition root so subsequently opened DLNA sessions inherit it.
	SetDLNANearEndStopAsFinish func(bool)
}

// Message types flowing through Update. Every asynchronous message tied to a
// backend carries the tab id it belongs to.
type (
	tickMsg time.Time
	// remoteOpenedMsg reports the result of the autonomous
	// devicesvc.OpenRemote call issued when the remote overlay opens.
	remoteOpenedMsg struct {
		gen      uint64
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
		protocol string
		endpoint string
		gen      int
		apps     []remote.App
		err      error
	}
	remoteAppIconMsg struct {
		deviceID  string
		protocol  string
		endpoint  string
		appID     string
		appGen    int
		remoteGen uint64
		data      []byte
		err       error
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
		tabID     int
		gen       uint64 // tab op generation at issue; stale results dropped
		refreshID uint64 // nonzero only for an explicit, coalesced refresh
		state     cast.State
		err       error
	}
	volumeMsg struct {
		tabID int
		gen   uint64
		level int
		muted bool
		err   error
	}
	playResultMsg struct {
		fromHistory, resumeFailed bool
		tabID                     int
		gen                       uint64
		loadGeneration            uint64
		item                      queue.Item
		url                       string
		mime                      string
		err                       error
	}
	probeResultMsg struct {
		tabID int
		gen   uint64
		path  string
		info  probe.Info
		err   error
	}
	artworkResultMsg struct {
		tabID          int
		gen            uint64
		mediaPath      string
		artworkPath    string
		generatedVideo bool
		data           []byte
		err            error
	}
	resolveResultMsg struct {
		tabID int
		raw   string
		item  resolve.Item
		err   error
	}
	commandMsg struct {
		playbackGeneration uint64
		tabID              int
		gen                uint64
		action             string
		err                error
	}
	// remoteMsg kept for compatibility with older tests; the remote now
	// reports via remoteResultMsg in remote.go.
	remoteMsg  = remoteResultMsg
	devicesMsg struct {
		source   string // "picker" or "device"
		gen      int    // scan generation; stale generations are dropped
		devices  []device.Device
		err      error
		done     bool
		complete bool
		ctx      context.Context
		events   <-chan devicesMsg
	}
	deviceResolvedMsg struct {
		gen    uint64
		source string
		raw    string
		device device.Device
		err    error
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

	state              cast.State // screen state; may include bounded progress projection
	observed           cast.State // last receiver sample, never extrapolated
	loadGeneration     uint64     // current successful CastUI-owned Load identity
	nextLoadGeneration uint64     // latest playback intent (load or stop)
	playbackCancel     context.CancelFunc
	playbackGate       chan struct{}
	loadPending        bool
	pendingLoadEvent   *cast.Event // newest observation of the in-flight owned load
	seek               *seekPlan
	seekFlight         *seekPlan
	seekCancel         context.CancelFunc
	seekEntry          bool
	seekText           string

	lastBookmark      time.Time
	historySuppressed bool
	filePath          string
	mediaTitle        string
	mediaURL          string
	serverURL         string
	artworkPath       string
	artwork           []byte
	artworkGenerated  bool
	artworkGen        uint64
	artworkCancel     context.CancelFunc

	q *queue.Queue

	repeat    repeatMode
	workspace workspaceState

	probeInfo probe.Info
	probePath string

	stats          media.Stats
	lastNetRefresh time.Time

	advancing              bool
	advanceBlocked         bool
	lastFinishedMedia      int
	lastFinishedGeneration uint64
	// opGen increments on every issued async tab operation; results
	// carrying an older generation are stale (superseded by a newer
	// load/status/volume command) and dropped in Update, so a slow
	// response can never overwrite newer tab state. Zero = unguarded
	// (legacy fixtures constructing messages directly).
	opGen                   uint64
	statusRefreshID         uint64
	statusRefreshPending    bool
	statusRefreshLoadIntent uint64

	autoplay   bool
	hintBanner string
}

// Model is the Bubble Tea model.
type Model struct {
	viewMu sync.Mutex // View records per-frame widget geometry on the model.
	now    func() time.Time

	ctx    context.Context
	cancel context.CancelFunc
	opts   Options
	debugf func(format string, args ...any)

	tabs   []*tab
	active int
	tabSeq int
	idSeq  int

	devices         []device.Device
	picker          bool
	pickerIdx       int
	scanning        bool
	scanGen         int // incremented per scan start; devicesMsg carries it
	scanStartedAt   time.Time
	scanCancel      context.CancelFunc
	scanSource      string
	scanResults     []device.Device
	lastScanResults []device.Device

	history      config.History
	historyPanel *historyPanel
	queueOpen    bool
	playlists    []config.Playlist
	playlist     *playlistPanel
	queueIdx     int

	browserOpen          bool
	browserMode          browseMode
	browserDir           string
	libraryRootPath      string
	browserEntries       []browserEntry // unfiltered, sorted directory listing
	browserList          []browserEntry // entries after search + kind filter
	browserIdx           int            // index into browserView
	browserOffset        int
	browserErr           string
	libraryRename        bool
	libraryRenamePath    string
	libraryRenameInput   string
	libraryRenameReplace bool

	browserPreviewGen     uint64
	browserPreviewTabID   int
	browserPreviewPath    string
	browserPreviewKey     string
	browserPreviewData    []byte
	browserPreviewPending bool
	browserPreviewErr     bool
	browserPreviewCancel  context.CancelFunc
	browserPreviewCache   *browserPreviewCache
	browserPreviewDisplay termimage.Display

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
	// workbench stores the common per-render region plan for the modular wide
	// player/controller/files composition. Its rectangles are shared by panel
	// placement and the child seek/remote geometries.
	workbench *modularWorkbenchLayout
	// workbenchFilesFocus gives the embedded file list an explicit keyboard
	// focus without opening the full-screen browser or changing playback.
	workbenchFilesFocus bool
	workbenchAppsFocus  bool
	workbenchAppsID     string
	workbenchAppsOffset int
	// layoutEditDraft is a local preview only until the user confirms it.
	layoutEditOpen     bool
	layoutEditDraft    config.WorkbenchPanels
	layoutEditSelected int
	layoutEditErr      string
	layoutEditDrag     *layoutEditPointerDrag
	// pendingSeek is set by nowPlayingNew during a render and consumed by
	// mainView2 (frame-relative -> absolute) immediately after; it is never
	// read across frames by mouse handling (that uses mainSeek).
	pendingSeek *mainSeekGeom

	urlOpen  bool
	urlInput string
	urlErr   string
	urlBusy  bool

	deviceOpen        bool
	deviceList        []device.Device
	deviceIdx         int
	deviceScanning    bool
	deviceErr         string
	deviceInputOpen   bool
	deviceInputValue  string
	deviceInputBusy   bool
	deviceInputGen    uint64
	deviceInputSource string
	deviceInputCancel context.CancelFunc

	// Device action step. Selecting a device (picker enter or add-tab
	// selector enter) opens this step instead of starting streaming. The
	// choose list is derived from the device's real capabilities; Info and
	// Capabilities are read-only pages over the same selection.
	deviceActionOpen          bool
	deviceActionFrom          string // "picker" or "device"
	deviceActionDev           device.Device
	deviceActionList          []deviceAction
	deviceActionIdx           int
	deviceActionView          int // 0 choose, 1 info, 2 capabilities, 3 link target, 4 confirmation
	deviceActionLinkTargets   []device.Device
	deviceActionLinkIdx       int
	deviceActionLinkAnchor    config.DevicePresentationMember
	deviceActionLinkTarget    config.DevicePresentationMember
	deviceActionUnlinkID      string
	deviceActionPendingUnlink bool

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
	remoteDeviceID                     string
	remoteCaps                         *remote.Caps
	remoteOpening                      bool
	remoteGen                          uint64
	remoteScope                        context.Context
	remoteCancel                       context.CancelFunc
	remoteDeadline, remotePairDeadline time.Time
	remoteStopped                      map[remoteRoute]bool
	remotePairEndpoint                 device.Endpoint
	// Generic text-input and app-launch modes of the remote overlay
	// (protocol-independent: enabled from live caps, dispatched via
	// devicesvc as CmdText/CmdDigit/CmdLaunchApp). remoteTextInput is
	// the locally accumulated line ("" = mode closed); remoteAppList/
	// remoteAppIdx/remoteAppErr back the app picker (nil list = never
	// loaded for the current device). All are reset whenever the
	// overlay opens for a (possibly different) device, and results are
	// matched against remoteDeviceID so stale async replies drop.
	remoteTextOpen          bool
	remoteTextInput         string
	remoteTextDirect        bool
	remoteTextBusy          bool
	remoteTextQueue         []remoteTextAction
	remoteTextGen           uint64
	remoteTextDevice        string
	remoteTextCancel        context.CancelFunc
	remoteAppList           []remote.App
	remoteAppLoaded         bool
	remoteAppIdx            int
	remoteAppErr            string
	remoteAppDeviceID       string
	remoteAppProtocol       string
	remoteAppTargetEndpoint string
	remoteAppMode           bool
	remoteAppGen            int
	remoteAppIcons          map[string]remoteAppIconEntry
	remoteAppIconJobs       map[string]bool
	remoteAppScope          context.Context
	remoteAppCancel         context.CancelFunc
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
	// Independent target chooser for the autonomous remote. Browsing is
	// read-only; a target session opens only after explicit confirmation.
	remoteTargetOpen bool
	remoteTargetList []remoteTargetOption
	remoteTargetIdx  int
	remoteTargetErr  string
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
	cfgDevices                 []config.RegisteredDevice
	cfgDeviceLinks             []config.DevicePresentationLink
	cfgLibraryFolders          []config.LibraryFolder
	cfgKeybindings             map[string]string
	cfgAppearance              config.Appearance
	cfgDeviceAppearance        map[string]config.DeviceAppearance
	cfgRemoteLayouts           map[string]map[string]string
	cfgAdapterSettings         map[string]map[string]string
	autoAdvance                bool
	dlnaNearEndStopAsFinish    bool
	setDLNANearEndStopAsFinish func(bool)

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

	graphicsCaps   termimage.Caps
	cellPixels     termimage.CellPixels
	artworkCache   *termimage.Cache
	artworkDisplay termimage.Display
	// artworkSlots bounds local cover/frame decoding across all device tabs.
	// Global artwork-setting changes can enqueue several pending lookups at once.
	artworkSlots    chan struct{}
	pendingGraphics string

	shutdownOnce sync.Once
}

type workbenchPanelFocus uint8

const (
	workbenchFocusNone workbenchPanelFocus = iota
	workbenchFocusFiles
	workbenchFocusApps
)

// setWorkbenchPanelFocus is the sole production write path for embedded
// workbench focus. The two existing booleans are presentation/input adapters
// for their panels; this setter makes them mutually exclusive atomically.
func (m *Model) setWorkbenchPanelFocus(focus workbenchPanelFocus) {
	m.workbenchFilesFocus = focus == workbenchFocusFiles
	m.workbenchAppsFocus = focus == workbenchFocusApps
}

// New builds a model. The parent context should be the process context; the
// model derives its own cancellable child that shutdown cancels.
func New(parent context.Context, opts Options) *Model {
	ctx, cancel := context.WithCancel(parent)
	m := &Model{
		ctx:                 ctx,
		cancel:              cancel,
		opts:                opts,
		debugf:              opts.Debugf,
		devices:             append([]device.Device(nil), opts.Devices...),
		picker:              opts.Device == nil,
		width:               80,
		ascii:               asciiMode(),
		gset:                glyphSet(asciiMode()),
		graphicsCaps:        termimage.Detect(),
		artworkCache:        termimage.NewCache(8 << 20),
		artworkSlots:        make(chan struct{}, 1),
		browserPreviewCache: newBrowserPreviewCache(browserPreviewCacheBytes),
	}
	if m.debugf == nil {
		m.debugf = func(string, ...any) {}
	}
	m.cellPixels = termimage.DetectCellPixels(os.Stdout.Fd())
	if m.opts.Probe == nil {
		m.opts.Probe = probe.Probe
	}
	if m.opts.Resolve == nil {
		m.opts.Resolve = resolve.Resolve
	}
	if m.opts.ResolveDevice == nil {
		m.opts.ResolveDevice = device.Resolve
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
	m.cfgDeviceLinks = config.SanitizeDevicePresentationLinks(st.DeviceLinks)
	m.history = config.CleanHistory(st.History)
	m.playlists = st.Playlists
	m.cfgLibraryFolders = config.SanitizeLibraryFolders(st.LibraryFolders)
	m.cfgKeybindings = st.Keybindings
	m.cfgAppearance = st.Appearance
	m.cfgDeviceAppearance = config.SanitizeDeviceAppearance(st.DeviceAppearance)
	m.cfgAppearance.ImageBackend = config.NormalizeImageBackend(m.cfgAppearance.ImageBackend)
	m.cfgAppearance.VideoArtwork = config.NormalizeVideoArtwork(m.cfgAppearance.VideoArtwork)
	m.cfgRemoteLayouts = st.RemoteLayouts
	m.cfgAdapterSettings = st.AdapterSettings
	m.autoAdvance = st.AutoAdvance == nil || *st.AutoAdvance
	m.dlnaNearEndStopAsFinish = st.DLNANearEndStopAsFinish
	m.setDLNANearEndStopAsFinish = opts.SetDLNANearEndStopAsFinish
	if m.setDLNANearEndStopAsFinish != nil {
		m.setDLNANearEndStopAsFinish(m.dlnaNearEndStopAsFinish)
	}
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
		if opts.StartRemote || opts.DeferConnect {
			tb.connecting = false
		}
		if opts.FilePath != "" {
			tb.q.Add(m.localItem(opts.FilePath))
			tb.autoplay = true
		}
		m.active = len(m.tabs) - 1
		if opts.FilePath == "" && !opts.StartRemote {
			m.openBrowser(tb)
		}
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
	if tb.filePath != "" {
		tb.filePath = ""
		m.clearArtwork(tb)
	}
	if isActiveState(tb.state.PlayerState) {
		if title := strings.TrimSpace(tb.state.MediaTitle); title != "" {
			tb.mediaTitle = title
		} else if tb.mediaTitle == "" {
			tb.mediaTitle = "reproducción externa"
		}
	} else {
		tb.mediaTitle = ""
	}
}

// syncOwnership drops castui's claim on the media when the backend reports the
// TV is now playing something else. This is what keeps s/ctrl+w/q from sending
// Home for external playback.
// A completed load no longer grants transport control, but its identified
// terminal snapshot must survive until the separately queued FINISHED event.
func (m *Model) awaitingOwnedFinish(tb *tab) bool {
	if tb == nil || tb.session == nil || tb.loadGeneration == 0 || tb.advanceBlocked ||
		tb.loadGeneration == tb.lastFinishedGeneration {
		return false
	}
	if reporter, ok := tb.session.(TerminalGenerationReporter); ok {
		return reporter.ConfirmsFinish(tb.loadGeneration)
	}
	st := tb.session.Snapshot(m.clockNow())
	return st.PlayerState == "IDLE" && st.IdleReason == "FINISHED" &&
		st.LoadGeneration == tb.loadGeneration
}

func (m *Model) syncOwnership(tb *tab) {
	if tb == nil || tb.mediaURL == "" {
		return
	}
	or, ok := tb.session.(OwnershipReporter)
	if !ok || or.OwnsPlayback() || m.awaitingOwnedFinish(tb) {
		return
	}
	m.debugf("OWNERSHIP tab=%d lost; the TV plays external media", tb.id)
	tb.mediaURL = ""
	tb.loadGeneration = 0
	tb.observed = cast.State{}
	if isActiveState(tb.state.PlayerState) {
		tb.mediaTitle = strings.TrimSpace(tb.state.MediaTitle)
		if tb.mediaTitle == "" {
			tb.mediaTitle = "reproducción externa"
		}
	} else {
		tb.mediaTitle = ""
	}
	tb.filePath = ""
	m.clearArtwork(tb)
	tb.probeInfo = probe.Info{}
	tb.probePath = ""
	if isActiveState(tb.state.PlayerState) && m.tabIsActive(tb) {
		m.setNotice("la TV pasó a reproducción externa; castui ya no controla ese medio", noticeWarn)
	}
}

// tabForDevice finds an open tab for the same physical device. Identity is
// the stable physical ID or explicitly shared hardware ID, never a host or
// display name by itself.
func (m *Model) tabForDevice(d device.Device) *tab {
	identity := d.Physical()
	for _, tb := range m.tabs {
		physical := tb.dev.Physical()
		if physical.ID == identity.ID || identity.HardwareID != "" && physical.HardwareID == identity.HardwareID {
			return tb
		}
	}
	return nil
}

// Init starts the 500ms tick and connects the tabs that are still connecting
// (the initial -d tab).
func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{tickCmd()}
	if m.picker && len(m.devices) == 0 && m.canScan() {
		m.scanning = true
		cmds = append(cmds, m.scanCmd("picker"))
	}
	if m.browserOpen {
		cmds = append(cmds, m.requestBrowserPreview())
	}
	if m.opts.StartRemote {
		m.opts.StartRemote = false
		if m.tab() != nil {
			cmds = append(cmds, m.switchWorkspaceMode(workspaceRemote))
		}
	}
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
		// A pointer drag is frame-relative. A resize invalidates its capture so
		// a later release cannot apply a stale coordinate to the draft.
		m.layoutEditDrag = nil
		if tb := m.tab(); tb != nil && tb.seek != nil && tb.seek.drag != nil {
			tb.cancelSeek()
		}
		m.width, m.height = msg.Width, msg.Height
		m.cellPixels = termimage.DetectCellPixels(os.Stdout.Fd())
		m.pendingGraphics += m.artworkDisplay.Hide()
		m.pendingGraphics += m.browserPreviewDisplay.Hide()
		m.remoteLayout.Store(nil)
		m.mainSeek = nil
		m.workbench = nil
		m.setWorkbenchPanelFocus(workbenchFocusNone)
		m.alignOffX, m.alignOffY, m.alignOffScreen = 0, 0, ""
		if (m.remoteOpen || m.showRemoteInline) && m.remoteFocus != "" {
			m.ensureRemoteFocus()
		}
		if m.remoteAppMode {
			return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
		}
		return m, nil

	case tickMsg:
		if m.quitting {
			return m, nil
		}
		now := time.Now()
		if m.now != nil {
			now = m.now()
		}
		var cmds []tea.Cmd
		for _, tb := range m.tabs {
			if tb.session != nil {
				sample := tb.session.Snapshot(now)
				tb.acceptSample(sample)
			}
			if cmd := m.advanceSeek(tb, now); cmd != nil {
				cmds = append(cmds, cmd)
			}
			if tb.media != nil {
				tb.stats = tb.media.Stats()
			}
			m.syncOwnership(tb)
			m.recordHistory(tb, now)
			if tb.session != nil && tb.connected && !tb.advancing &&
				now.Sub(tb.lastNetRefresh) >= 5*time.Second {
				tb.lastNetRefresh = now
				caps, reportsCaps := tb.session.(CapabilityReporter)
				if !reportsCaps || !caps.Capabilities().PushStatus {
					cmds = append(cmds, m.statusCmd(tb))
				}
			}
		}
		m.expireRemoteWork(now)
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
			if tb.autoplay {
				tb.autoplay = false
				tb.advancing = false
				tb.advanceBlocked = true
			}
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
		if tb == nil {
			return m, nil
		}
		if msg.refreshID != 0 && tb.statusRefreshID == msg.refreshID {
			tb.statusRefreshPending = false
		}
		if msg.gen != 0 && msg.gen < tb.opGen {
			return m, nil // tab gone or result superseded by a newer op
		}
		if msg.err != nil {
			if !m.quitting && tb.subCtx.Err() == nil && m.tabIsActive(tb) {
				m.errLine = "status: " + msg.err.Error()
			}
			return m, nil
		}
		tb.acceptSample(msg.state)
		m.noteExternal(tb)
		m.syncOwnership(tb)
		m.debugf("STATUS tab=%d playerState=%s idleReason=%s pos=%s dur=%s mediaSessionId=%d errorCode=%d",
			tb.id, msg.state.PlayerState, msg.state.IdleReason, msg.state.Position, msg.state.Duration,
			msg.state.MediaSessionID, msg.state.ErrorCode)
		return m, nil
	case seekReply:
		return m, m.seekResult(msg)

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
		if (msg.loadGeneration != 0 && msg.loadGeneration != tb.nextLoadGeneration) ||
			(msg.loadGeneration == 0 && msg.gen != 0 && msg.gen < tb.opGen) {
			// Superseded load: do not touch this tab's queues/state, and
			// do not clear `advancing` for a load that is still running.
			m.debugf("LOAD stale tab=%d gen=%d cur=%d dropped", tb.id, msg.gen, tb.opGen)
			return m, nil
		}
		early := tb.pendingLoadEvent
		tb.pendingLoadEvent = nil
		tb.advancing = false
		tb.loadPending = false
		tb.playbackCancel = nil
		if h, ok := tb.session.(Hinter); ok {
			tb.hintBanner = h.Hint()
		}
		if msg.err != nil {
			tb.advanceBlocked = true
			if m.tabIsActive(tb) {
				m.errLine = "carga: " + msg.err.Error()
			}
			m.debugf("LOAD failed tab=%d generation=%d errorType=%T", tb.id, msg.loadGeneration, msg.err)
			return m, nil
		}
		tb.advanceBlocked = false
		if m.tabIsActive(tb) {
			m.errLine = ""
		}
		if msg.fromHistory {
			tb.q.Replace(msg.item)
			m.queueIdx = 0
			if msg.resumeFailed {
				m.setNotice("Sin búsqueda confirmada. Puede reproducirse desde el inicio.", noticeWarn)
			}
		}
		tb.lastBookmark = time.Time{}
		tb.historySuppressed = false
		tb.mediaURL = msg.url
		tb.mediaTitle = msg.item.Title
		tb.loadGeneration = msg.loadGeneration
		tb.observed = cast.State{}
		tb.state = cast.State{PlayerState: "BUFFERING", LoadGeneration: msg.loadGeneration}
		m.clearArtwork(tb)
		if early != nil {
			if early.State.LoadGeneration == msg.loadGeneration {
				if cmd := m.handleCastEvent(tb, *early); cmd != nil {
					return m, cmd
				}
			} else {
				// A later external observation invalidated this early terminal event.
				m.syncOwnership(tb)
				if tb.loadGeneration == 0 {
					m.handleCastEvent(tb, *early)
				}
			}
			// The receiver has already finished, failed, or lost ownership.
			// Do not install stale local paths, probes or artwork.
			if tb.mediaURL == "" {
				return m, nil
			}
		}
		if msg.item.Source.Path != "" {
			tb.filePath = msg.item.Source.Path
			tb.probePath = msg.item.Source.Path
			tb.probeInfo = probe.Info{}
			m.debugf("LOADED tab=%d generation=%d local=%v", tb.id, msg.loadGeneration, msg.item.Source.Path != "")
			return m, tea.Batch(m.probeCmd(tb, msg.item.Source.Path), m.artworkCmd(tb, msg.item.Source.Path, tb.artworkGen))
		}
		tb.filePath = ""
		tb.probeInfo = probe.Info{}
		tb.probePath = ""
		m.debugf("LOADED tab=%d generation=%d local=%v", tb.id, msg.loadGeneration, msg.item.Source.Path != "")
		return m, nil

	case artworkResultMsg:
		tb := m.tabByID(msg.tabID)
		if tb == nil || msg.gen != tb.artworkGen || msg.mediaPath != tb.filePath {
			return m, nil
		}
		if tb.artworkCancel != nil {
			tb.artworkCancel()
			tb.artworkCancel = nil
		}
		if msg.err != nil {
			return m, nil
		}
		tb.artworkPath = msg.artworkPath
		tb.artwork = append(tb.artwork[:0], msg.data...)
		tb.artworkGenerated = msg.generatedVideo
		return m, nil

	case browserPreviewResultMsg:
		m.updateBrowserPreview(msg)
		return m, nil

	case probeResultMsg:
		tb := m.tabByID(msg.tabID)
		if tb == nil || msg.path != tb.probePath || (msg.gen != 0 && msg.gen < tb.opGen) {
			return m, nil
		}
		if msg.err != nil {
			m.debugf("PROBE tab=%d failed errorType=%T", tb.id, msg.err)
			return m, nil
		}
		tb.probeInfo = msg.info
		if msg.info.Duration > 0 {
			if ds, ok := tb.session.(DurationSetter); ok {
				ds.SetDuration(msg.info.Duration)
			}
		}
		m.debugf("PROBE tab=%d duration=%s", tb.id, msg.info.Duration)
		return m, nil

	case resolveResultMsg:
		tb := m.tabByID(msg.tabID)
		if tb == nil {
			return m, nil
		}
		m.urlBusy = false
		if msg.err != nil {
			m.urlErr = msg.err.Error()
			m.debugf("RESOLVE tab=%d failed errorType=%T", tb.id, msg.err)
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
		m.debugf("RESOLVE tab=%d succeeded", tb.id)
		return m, m.playItemCmd(tb, it)

	case commandMsg:
		tb := m.tabByID(msg.tabID)
		if tb == nil || (msg.playbackGeneration != 0 && msg.playbackGeneration != tb.nextLoadGeneration) || (msg.gen != 0 && msg.gen < tb.opGen) {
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
		if msg.action == "stop" {
			tb.mediaURL = ""
			tb.loadGeneration = 0
			tb.observed = cast.State{}
			tb.mediaTitle = ""
			tb.filePath = ""
			m.clearArtwork(tb)
			tb.probePath = ""
			tb.probeInfo = probe.Info{}
		}
		if tb.relVol == nil && (msg.action == "volumen" || msg.action == "mute") {
			return m, m.volumeCmd(tb)
		}
		return m, nil

	case remoteResultMsg:
		// Routed by physical device ID, not by tab: a result for a device
		// the overlay no longer controls is stale and dropped.
		if msg.gen != m.remoteGen || msg.deviceID != m.remoteDeviceID {
			return m, nil
		}
		if msg.err != nil {
			if msg.sensitive {
				m.remoteErr = "respuesta de texto incierta; el televisor pudo recibir parte del contenido"
				m.setNotice("texto: respuesta incierta; revisa el televisor antes de volver a enviar", noticeWarn)
				return m, nil
			}
			m.remoteErr = msg.err.Error()
			m.debugf("REMOTE device=%s %s failed: %v", msg.deviceID, msg.label, msg.err)
			return m, nil
		}
		m.remoteErr = ""
		m.remoteLast = msg.label
		m.debugf("REMOTE device=%s sent %s", msg.deviceID, msg.label)
		return m, nil

	case remoteTextActionMsg:
		if msg.gen != m.remoteTextGen || msg.deviceID != m.remoteDeviceID || msg.deviceID != m.remoteTextDevice {
			return m, nil
		}
		m.remoteTextBusy = false
		if m.remoteTextCancel != nil {
			m.remoteTextCancel()
			m.remoteTextCancel = nil
		}
		if msg.err != nil {
			// Do not expose adapter diagnostics or retry a text action: a failed
			// HTTP/protocol response may have arrived after the receiver applied it.
			m.remoteTextQueue = nil
			m.remoteTextDirect = false
			m.setNotice("texto directo: respuesta incierta; revisa el televisor antes de continuar", noticeWarn)
			return m, nil
		}
		if len(m.remoteTextQueue) > 0 {
			m.remoteTextQueue = m.remoteTextQueue[1:]
		}
		return m, m.startRemoteTextAction()

	case remoteAppsMsg:
		// Same stale-first rule as remoteOpenedMsg: a reply for another
		// device or an older enumeration request is dropped entirely.
		if msg.deviceID != m.remoteDeviceID || msg.gen != m.remoteAppGen || msg.protocol != m.remoteProvider() || msg.endpoint != m.remoteAppEndpoint() {
			return m, nil
		}
		if msg.err != nil {
			if errors.Is(msg.err, remote.ErrUnsupported) {
				if caps := m.liveRemoteCaps(); caps != nil && caps.Supported(remote.CmdLaunchApp) {
					m.cancelRemoteAppWork()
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
		m.remoteAppDeviceID = msg.deviceID
		m.remoteAppProtocol = msg.protocol
		m.remoteAppTargetEndpoint = msg.endpoint
		if !containsRemoteAppID(msg.apps, m.workbenchAppsID) {
			m.workbenchAppsID = ""
		}
		if m.workbenchAppsID == "" && len(msg.apps) > 0 {
			m.workbenchAppsID = msg.apps[min(max(0, m.workbenchAppsOffset), len(msg.apps)-1)].ID
		}
		if m.remoteAppIdx >= len(msg.apps) {
			m.remoteAppIdx = max(0, len(msg.apps)-1)
		}
		m.debugf("REMOTE apps device=%s count=%d", msg.deviceID, len(msg.apps))
		return m, tea.Batch(m.remoteVisibleAppIconCmds()...)

	case remoteAppIconMsg:
		key := remoteAppIconKey(msg.deviceID, msg.protocol, msg.endpoint, msg.appID, msg.remoteGen)
		if m.remoteAppIconJobs != nil {
			delete(m.remoteAppIconJobs, remoteAppIconJobKey(key, msg.appGen))
		}
		workbenchApps := m.modularWorkbenchEnabled() && m.workbenchAppsVisible() && m.workbenchAppsTargetCurrent()
		if msg.deviceID != m.remoteDeviceID || msg.protocol != m.remoteProvider() || msg.endpoint == "" || msg.endpoint != m.remoteAppEndpoint() || msg.appGen != m.remoteAppGen || msg.remoteGen != m.remoteGen || (!m.remoteAppMode && !workbenchApps) {
			return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
		}
		if m.remoteAppIcons == nil {
			m.remoteAppIcons = make(map[string]remoteAppIconEntry)
		}
		if len(m.remoteAppIcons) >= remoteAppIconCacheMax {
			m.remoteAppIcons = make(map[string]remoteAppIconEntry)
		}
		if msg.err == nil && len(msg.data) > 0 && len(msg.data) <= 512<<10 {
			m.remoteAppIcons[key] = remoteAppIconEntry{data: msg.data, expires: time.Now().Add(remoteAppIconTTL)}
		} else {
			// Keep a short negative entry so scrolling or redraws do not
			// repeatedly request a missing/broken optional icon.
			m.remoteAppIcons[key] = remoteAppIconEntry{failed: true, expires: time.Now().Add(remoteAppIconNegativeTTL)}
		}
		return m, tea.Batch(m.remoteVisibleAppIconCmds()...)

	case remotePairedMsg:
		return m.handleRemotePaired(msg)

	case remotePairStartedMsg:
		return m.handleRemotePairStarted(msg)

	case remoteOpenedMsg:
		// Stale check FIRST: a late result for a superseded device must
		// not clear the current device's opening flag, caps or error.
		if msg.gen != m.remoteGen || !m.remoteOpening || msg.deviceID != m.remoteDeviceID || msg.protocol != m.remoteTransportProto {
			return m, nil
		}
		m.remoteOpening = false
		m.remoteDeadline = time.Time{}
		if msg.err != nil {
			m.remoteErr = remoteOpenError(msg.err)
			m.remoteCaps = nil
			return m, nil
		}
		var sess remote.Session
		var ok bool
		if msg.protocol != "" {
			sess, ok = m.devicesSvc.RemoteSessionFor(msg.deviceID, msg.protocol)
		} else {
			sess, ok = m.devicesSvc.RemoteSession(msg.deviceID)
		}
		if ok && sess != nil && sess.State().Usable() {
			caps := m.refreshRemoteCaps()
			m.ensureRemoteFocus()
			m.debugf("REMOTE open device=%s protocol=%s caps=%+v", msg.deviceID, sess.Protocol(), caps)
		} else {
			m.remoteErr = "Mando desconectado. Ctrl+R reintentar."
		}
		return m, nil

	case devicesMsg:
		// Stale scan generations (superseded by a newer scan) must not
		// overwrite the lists, clear the scanning flag of the newer
		// scan, or replace a newer error with an obsolete one.
		if msg.gen != 0 && msg.gen < m.scanGen {
			return m, nil
		}
		var previous []device.Device
		previousIndex := -1
		if msg.source == "device" {
			previous, previousIndex = m.deviceList, m.deviceIdx
		} else {
			previous, previousIndex = m.devices, m.pickerIdx
		}
		if len(msg.devices) > 0 {
			// Register only the newly completed source batch. Re-registering
			// earlier batches would falsely refresh their endpoint timestamps.
			if m.devicesSvc != nil {
				for _, d := range msg.devices {
					source := d.Source
					if source == "" {
						source = msg.source
					}
					obs := device.Observation{
						Source:     source,
						Device:     d.Physical(),
						ObservedAt: m.clockNow(),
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
			m.scanResults = device.MergeDiscoveredDevices(m.scanResults, msg.devices)
			for _, discovered := range msg.devices {
				m.mergeDeviceIntoTabs(discovered)
			}
			if msg.source == "device" {
				m.deviceList = device.MergeDiscoveredDevices(m.deviceList, msg.devices)
				m.deviceIdx = preserveDeviceIndex(previous, previousIndex, m.deviceList)
				if m.deviceIdx < 0 {
					m.deviceIdx = m.preselectDevice(m.deviceList)
				}
			} else {
				m.devices = device.MergeDiscoveredDevices(m.devices, msg.devices)
				m.pickerIdx = preserveDeviceIndex(previous, previousIndex, m.devices)
				if m.pickerIdx < 0 {
					m.preselectPicker()
				}
			}
		}
		if msg.err != nil && !(msg.done && len(m.scanResults) > 0 && errors.Is(msg.err, context.DeadlineExceeded)) {
			if msg.source == "device" {
				m.deviceErr = msg.err.Error()
				if m.remoteTargetOpen {
					m.remoteTargetErr = "escaneo: " + msg.err.Error()
				}
			} else {
				m.errLine = "escaneo: " + msg.err.Error()
			}
		}
		if !msg.done {
			if msg.ctx != nil && msg.events != nil {
				return m, scanResultCmd(msg.ctx, msg.events, msg.source, msg.gen)
			}
			return m, nil
		}
		if m.scanCancel != nil {
			m.scanCancel()
			m.scanCancel = nil
		}
		if msg.source == "device" {
			m.deviceScanning = false
			if m.remoteTargetOpen && msg.err == nil {
				m.remoteTargetsStart()
			}
		} else {
			m.scanning = false
		}
		// A clean, complete scan is an authoritative freshness boundary. Drop
		// only capabilities not observed since its start; interrupted or
		// partial scans must not age out endpoints. The service defers expiry
		// for any capability with an active remote session.
		if msg.done && msg.complete && msg.err == nil && m.devicesSvc != nil && !m.scanStartedAt.IsZero() {
			var activeStreaming []device.PhysicalDevice
			for _, tb := range m.tabs {
				if tb != nil && tb.connected && tb.session != nil {
					activeStreaming = append(activeStreaming, tb.dev.Physical())
				}
			}
			m.devicesSvc.ExpireEndpointsOlderThan(m.scanStartedAt, activeStreaming...)
			m.refreshDiscoveredCapabilities(&m.devices)
			m.refreshDiscoveredCapabilities(&m.deviceList)
		}
		m.lastScanResults = append([]device.Device(nil), m.scanResults...)
		m.scanSource = ""
		m.scanResults = nil
		return m, nil

	case deviceResolvedMsg:
		if msg.gen != m.deviceInputGen || !m.deviceInputOpen {
			return m, nil
		}
		if m.deviceInputCancel != nil {
			m.deviceInputCancel()
			m.deviceInputCancel = nil
		}
		m.deviceInputBusy = false
		m.deviceInputOpen = false
		m.deviceInputValue = ""
		if msg.err != nil {
			if msg.source == "device" {
				m.deviceErr = msg.err.Error()
			} else {
				m.errLine = msg.err.Error()
			}
			return m, nil
		}
		if m.devicesSvc != nil {
			obs := device.Observation{Source: msg.device.Source, Device: msg.device.Physical(), ObservedAt: time.Now()}
			if obs.Source == "" {
				obs.Source = "explicit-address"
			}
			registered, err := m.devicesSvc.RegisterObservation(obs)
			if err != nil {
				if msg.source == "device" {
					m.deviceErr = "registro: " + err.Error()
				} else {
					m.errLine = "registro: " + err.Error()
				}
				return m, nil
			}
			registeredCopy := registered.Clone()
			msg.device.PhysicalDevice = &registeredCopy
		}
		if m.scanning || m.deviceScanning {
			m.scanResults = device.MergeDiscoveredDevices(m.scanResults, []device.Device{msg.device})
		} else {
			m.lastScanResults = device.MergeDiscoveredDevices(m.lastScanResults, []device.Device{msg.device})
		}
		if msg.source == "device" {
			m.deviceList = appendDeviceUnique(m.deviceList, msg.device)
			m.deviceIdx = indexOfDevice(m.deviceList, msg.device)
		} else {
			m.devices = appendDeviceUnique(m.devices, msg.device)
			m.pickerIdx = indexOfDevice(m.devices, msg.device)
		}
		m.openDeviceActions(msg.device, msg.source)
		return m, nil

	case tea.MouseMsg:
		return m.updateMouse(mouseFromTea(msg))

	case tea.KeyPressMsg:
		return m.handleKey(keyFromTea(msg))
	case tea.KeyReleaseMsg:
		// A release is informational only. Seek movement uses debounced key
		// presses and a finite backend gesture, so terminals that omit release
		// reports cannot leave a receiver key held or emit further Fwd/Rev.
		return m, nil
	}
	return m, nil
}

func (m *Model) updateMouse(mouse tuiMouseMsg) (tea.Model, tea.Cmd) {
	if m.layoutEditOpen {
		return m.workbenchLayoutEditorMouse(mouse)
	}
	// Text entry is a modal local/direct surface. Pointer input cannot fall
	// through to the remote underneath and accidentally launch an action.
	if m.remoteTextInputActive() {
		return m, nil
	}
	if tb := m.tab(); tb != nil && tb.seek != nil && tb.seek.drag != nil {
		g := *tb.seek.drag
		switch mouse.Action {
		case tuiMouseMotion:
			m.dragSeek(tb, g, mouse.X, false)
			return m, nil
		case tuiMouseRelease:
			m.dragSeek(tb, g, mouse.X, true)
			return m, nil
		}
	}
	// A modal owns pointer input even while the previous main frame's child
	// geometry is still cached. Never let hidden workbench hits leak through it.
	if m.browserOpen {
		return m.handleBrowserMouse(m.unalignMouse(mouse, screenBrowser))
	}
	if m.queueOpen {
		if m.playlist != nil || m.historyPanel != nil {
			return m, nil
		}
		return m.handleQueueMouse(m.unalignMouse(mouse, screenQueue))
	}
	if m.layoutEditOpen || m.fullSettingsOpen || m.settingsOpen || m.showHelp || m.urlOpen || m.deviceOpen || m.picker || m.remotePairOpen || m.remoteTargetOpen || m.remoteTransportOpen {
		return m, nil
	}
	if m.modularWorkbenchEnabled() && m.workbenchFilesVisible() && m.currentMainInputActive() && mouse.Action == tuiMousePress && mouse.Button == tuiMouseLeft {
		for _, hit := range m.workbench.FileHits {
			if mouse.Y == hit.Y && mouse.X >= hit.X0 && mouse.X <= hit.X1 {
				m.browserIdx = hit.Index
				m.setWorkbenchPanelFocus(workbenchFocusFiles)
				m.ensureBrowserVisible()
				return m, nil // selection is explicit; Enter is the playback action
			}
		}
	}
	if m.modularWorkbenchEnabled() && m.workbenchAppsVisible() && mouse.Action == tuiMousePress && mouse.Button == tuiMouseLeft {
		for _, hit := range m.workbench.AppHits {
			if mouse.Y < hit.Y0 || mouse.Y >= hit.Y1 || mouse.X < hit.X0 || mouse.X > hit.X1 || !m.workbenchAppsTargetCurrent() || hit.Index < 0 || hit.Index >= len(m.remoteAppList) || m.remoteAppList[hit.Index].ID != hit.AppID {
				continue
			}
			m.workbenchAppsID = hit.AppID
			m.workbenchAppsOffset = hit.Index
			m.setWorkbenchPanelFocus(workbenchFocusApps)
			return m, nil // select and focus; Enter is the explicit launch action
		}
	}
	if m.remoteOpen || m.workbenchRemoteVisible() {
		// Route by the geometry published by the last render, not by the
		// visibility flag. Inline remotes share a frame with the player; a
		// seek-bar click outside the actual remote controls still belongs to
		// F1. Conversely, blank space in a remote panel never becomes a seek.
		if l := m.layout(); l != nil {
			if _, hit := l.hitAt(mouse.X, mouse.Y); hit {
				return m.handleRemoteMouse(mouse)
			}
		}
		return m.handleMainSeekMouse(mouse)
	}
	// Main-screen clickable seek bar (mouse press on the drawn bar).
	return m.handleMainSeekMouse(mouse)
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

// Early events and Load results arrive through separate asynchronous commands.
// Preserve only the current intent's newest relevant observation until the
// successful Load result commits ownership; never advance an unaccepted load.
func (m *Model) rememberLoadEvent(tb *tab, ev cast.Event) bool {
	if !tb.loadPending {
		return false
	}
	old := tb.pendingLoadEvent
	if ev.State.LoadGeneration != 0 && ev.State.LoadGeneration == tb.nextLoadGeneration {
		if old != nil {
			// Once an external active observation or disconnect invalidated
			// this pending load, a delayed event cannot restore its claim.
			if old.Type == cast.EventDisconnected || old.State.LoadGeneration != tb.nextLoadGeneration {
				return true
			}
			if !ev.State.UpdatedAt.IsZero() && !old.State.UpdatedAt.IsZero() &&
				ev.State.UpdatedAt.Before(old.State.UpdatedAt) {
				return true
			}
			// A generic idle status is not stronger than the terminal notification.
			if old.Type != cast.EventStatus && ev.Type == cast.EventStatus &&
				(!isActiveState(ev.State.PlayerState) || !ev.State.UpdatedAt.After(old.State.UpdatedAt)) {
				return true
			}
		}
		copyEvent := ev
		tb.pendingLoadEvent = &copyEvent
		return true
	}
	// After a matching event, an observed unowned active media or disconnect
	// prevents delayed FINISHED replay. Do not treat a normal ownership-free
	// idle echo after natural completion as an external takeover.
	if old != nil && ((ev.State.LoadGeneration == 0 && isActiveState(ev.State.PlayerState)) || ev.Type == cast.EventDisconnected) {
		if ev.State.UpdatedAt.IsZero() || old.State.UpdatedAt.IsZero() || !ev.State.UpdatedAt.Before(old.State.UpdatedAt) {
			copyEvent := ev
			tb.pendingLoadEvent = &copyEvent
		}
	}
	return false
}

func (m *Model) handleCastEvent(tb *tab, ev cast.Event) tea.Cmd {
	if m.rememberLoadEvent(tb, ev) {
		return nil
	}
	m.debugf("EVENT tab=%d type=%s playerState=%s idleReason=%s errorCode=%d err=%v",
		tb.id, ev.Type, ev.State.PlayerState, ev.State.IdleReason, ev.State.ErrorCode, ev.Err)
	switch ev.Type {
	case cast.EventStatus:
		if !tb.acceptSample(ev.State) {
			// A current Roku observation can legitimately identify a receiver
			// takeover with no owned load generation. Drop local ownership while
			// keeping stale samples from replacing the visible confirmed state.
			m.syncOwnership(tb)
			return nil
		}
		m.noteExternal(tb)
		terminalOwned := ev.State.PlayerState == "IDLE" && ev.State.IdleReason == "FINISHED" &&
			ev.State.LoadGeneration != 0 && ev.State.LoadGeneration == tb.loadGeneration
		if !terminalOwned {
			m.syncOwnership(tb)
		}
		if ev.State.PlayerState == "IDLE" && !tb.advancing && !terminalOwned {
			stillOwned := false
			if reporter, ok := tb.session.(OwnershipReporter); ok {
				stillOwned = reporter.OwnsPlayback()
			}
			if !stillOwned && !m.awaitingOwnedFinish(tb) {
				tb.mediaURL = ""
				tb.loadGeneration = 0
				tb.observed = cast.State{}
				tb.filePath = ""
				m.clearArtwork(tb)
				tb.probePath = ""
				tb.probeInfo = probe.Info{}
			}
		}
	case cast.EventFinished:
		if !tb.acceptSample(ev.State) {
			// A terminal status from an unowned generation can still be the
			// signal that an external controller replaced our current media.
			m.syncOwnership(tb)
			return nil
		}
		cmd := m.maybeAutoAdvance(tb, ev)
		if cmd != nil {
			return cmd
		}
		m.noteExternal(tb)
		m.syncOwnership(tb)
		if !tb.advancing {
			// No advance happened: drop ownership so a later external
			// playback cannot inherit the item that just ended.
			tb.mediaURL = ""
			tb.loadGeneration = 0
			tb.observed = cast.State{}
			tb.filePath = ""
			m.clearArtwork(tb)
			tb.probePath = ""
			tb.probeInfo = probe.Info{}
		}
		return nil
	case cast.EventFailed:
		if !tb.acceptSample(ev.State) {
			m.syncOwnership(tb)
			return nil // failure belongs to a stale or unowned load
		}
		tb.cancelSeek()
		tb.mediaURL = ""
		tb.loadGeneration = 0
		tb.observed = cast.State{}
		tb.filePath = ""
		m.clearArtwork(tb)
		tb.probePath = ""
		tb.probeInfo = probe.Info{}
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
		tb.cancelSeek()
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

func (m *Model) handleKey(k tuiKeyMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	if (m.workbenchFilesFocus || m.workbenchAppsFocus) && (m.browserOpen || m.queueOpen || m.fullSettingsOpen || m.settingsOpen || m.showHelp || m.urlOpen || m.deviceOpen || m.remoteOpen || m.remotePairOpen || m.remoteTargetOpen || m.remoteTransportOpen || !m.currentMainInputActive()) {
		m.setWorkbenchPanelFocus(workbenchFocusNone)
	}
	if key == "ctrl+c" {
		return m.quit()
	}
	if m.layoutEditOpen {
		return m.workbenchLayoutEditorKey(key)
	}
	if tb := m.tab(); tb != nil && tb.seekEntry {
		m.seekInput(tb, key)
		return m, nil
	}
	if key == "esc" {
		if tb := m.tab(); tb != nil && (tb.seek != nil || tb.seekFlight != nil) {
			tb.cancelSeek()
			m.setNotice("búsqueda cancelada", noticeInfo)
			return m, nil
		}
	}

	// Ctrl+C always quits, even inside a modal.
	if m.queueOpen && m.historyPanel != nil {
		return m, m.historyKey(key)
	}
	if m.queueOpen && m.playlist != nil {
		m.playlistKey(k)
		return m, nil
	}
	// Modals capture the keyboard; only the keys they implement are active.
	// Pairing is a sub-mode of the remote overlay and captures first so
	// codes/digits are not interpreted as remote shortcuts.
	if m.remotePairStarting && key == "esc" {
		m.resetPairing()
		return m, nil
	}
	if (m.remoteOpen || m.showRemoteInline) && m.remotePairOpen {
		return m.remotePairKey(k, key)
	}
	if (m.remoteOpen || m.showRemoteInline) && m.remoteTargetOpen {
		return m.remoteTargetKey(key)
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
	if m.currentMainInputActive() && m.modularWorkbenchEnabled() && (m.workbenchFilesVisible() || m.workbenchAppsVisible()) {
		switch key {
		case "tab":
			m.moveWorkbenchPanelFocus(false)
			return m, nil
		case "shift+tab":
			m.moveWorkbenchPanelFocus(true)
			return m, nil
		}
	}
	if m.workbenchAppsFocus && m.workbenchAppsVisible() {
		switch key {
		case "esc":
			m.setWorkbenchPanelFocus(workbenchFocusNone)
			return m, nil
		case "up", "k":
			m.moveWorkbenchAppSelection(-1)
			return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
		case "down", "j":
			m.moveWorkbenchAppSelection(1)
			return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
		case "pgup":
			m.moveWorkbenchAppSelection(-5)
			return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
		case "pgdown":
			m.moveWorkbenchAppSelection(5)
			return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
		case "enter":
			if !m.workbenchAppsTargetCurrent() {
				return m, nil
			}
			idx := remoteAppIndexByID(m.remoteAppList, m.workbenchAppsID)
			if idx < 0 {
				return m, nil
			}
			app := m.remoteAppList[idx]
			m.setWorkbenchPanelFocus(workbenchFocusNone)
			return m, m.dispatchRemoteCmd(remote.CmdLaunchApp, app.ID, "app "+safeWorkbenchAppName(app.Name), "apps")
		case "space":
			return m, nil // a focused launcher never doubles as playback control
		}
	}
	if key == "a" && m.currentMainInputActive() && m.modularWorkbenchEnabled() && m.workbenchAppsVisible() {
		m.setWorkbenchPanelFocus(workbenchFocusApps)
		if !m.workbenchAppsTargetCurrent() {
			return m, m.remoteAppsStart()
		}
		return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
	}
	if tb := m.tab(); tb != nil && !m.picker && !m.showHelp && !m.deviceOpen && !m.urlOpen && !m.settingsOpen && !m.fullSettingsOpen && !m.libraryRename {
		mode := tb.workspace.mode
		if mode == workspaceSettings && m.fullSettingsCapture {
			return m.fullSettingsKey(key)
		}
		switch key {
		case "alt+left":
			return m, m.cycleTab(-1)
		case "alt+right":
			return m, m.cycleTab(1)
		case "f1":
			return m, m.switchWorkspaceMode(workspaceCast)
		case "f2":
			return m, m.switchWorkspaceMode(workspaceRemote)
		case "f3":
			return m, m.switchWorkspaceMode(workspaceSettings)
		case "esc":
			if mode == workspaceRemote || mode == workspaceSettings {
				return m, m.switchWorkspaceMode(workspaceCast)
			}
		case "ctrl+b":
			if mode == workspaceCast && !m.browserOpen {
				if m.browserMode == browseLibrary {
					m.switchBrowseMode(browseFiles)
				} else {
					m.switchBrowseMode(browseLibrary)
				}
				return m, nil
			}
		}
		if mode == workspaceRemote {
			return m.remoteKey(key)
		}
		if mode == workspaceSettings {
			return m.fullSettingsKey(key)
		}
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
	if m.workbenchFilesFocus && !m.workbenchFilesVisible() {
		m.setWorkbenchPanelFocus(workbenchFocusNone)
		switch key {
		case "up", "down", "pgup", "pgdown", "home", "end", "left", "backspace", "enter":
			// The cached selection is outside the current frame. Consume this
			// key instead of playing a hidden row or invoking another shortcut.
			return m, nil
		}
	}
	if m.modularWorkbenchEnabled() && key == "ctrl+f" {
		if m.workbenchFilesFocus {
			m.setWorkbenchPanelFocus(workbenchFocusNone)
			return m, nil
		}
		if m.workbenchFilesVisible() {
			m.setWorkbenchPanelFocus(workbenchFocusFiles)
			if len(m.browserList) == 0 {
				if tb := m.tab(); tb != nil {
					m.openBrowser(tb)
					m.browserOpen = false
				}
			}
			return m, nil
		}
		if tb := m.tab(); tb != nil {
			m.openBrowser(tb) // full browser is the visible fallback
		}
		return m, nil
	}
	if m.modularWorkbenchEnabled() && key == m.effectiveKey(config.KeyBrowser) {
		if m.workbenchFilesVisible() {
			m.setWorkbenchPanelFocus(workbenchFocusFiles)
			if tb := m.tab(); tb != nil {
				m.openBrowser(tb)
				m.browserOpen = false
			}
		} else if tb := m.tab(); tb != nil {
			m.setWorkbenchPanelFocus(workbenchFocusNone)
			m.openBrowser(tb)
		}
		return m, nil
	}
	if m.currentWorkbenchLayout() == "modular" && key == "e" && m.currentMainInputActive() {
		if tb := m.tab(); tb != nil && tb.seek != nil && tb.seek.drag != nil {
			tb.cancelSeek()
		}
		m.layoutEditOpen = true
		m.layoutEditDraft = config.NormalizeWorkbenchPanels(m.cfgAppearance.WorkbenchPanels)
		m.layoutEditSelected = 0
		m.setWorkbenchPanelFocus(workbenchFocusNone)
		return m, func() tea.Msg { return tea.ClearScreen() }
	}
	if m.modularWorkbenchEnabled() && m.workbenchFilesFocus {
		switch key {
		case "up", "down", "pgup", "pgdown", "home", "end", "left", "backspace", "enter":
			return m.browserKeyMsgCore(k)
		case "space":
			return m, nil // panel focus must not leak a media shortcut
		case "esc":
			m.setWorkbenchPanelFocus(workbenchFocusNone)
			return m, nil
		}
	}
	// The inline remote owns the keyboard while visible (focusRemote):
	// its keys — including the text/app modes and digits — must reach
	// remoteKey, not the streaming/global shortcuts. The toggle key
	// still closes it (checked first so visibility clears).
	if m.workbenchRemoteVisible() && !m.remoteTextInputActive() && !m.remoteAppMode {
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
		// Device selection leads to a per-device workspace; remote control
		// remains available without creating a Cast session.
		if key == m.effectiveKey(config.KeyQuit) {
			return m.quit()
		}
		if key == m.effectiveKey(config.KeyOpenRemote) {
			return m.openDeviceSelector()
		}
		if key == m.effectiveKey(config.KeyToggleRemote) {
			return m.openDeviceSelector()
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

func (m *Model) moveWorkbenchPanelFocus(reverse bool) {
	files, apps := m.workbenchFilesVisible(), m.workbenchAppsVisible()
	if !files && !apps {
		m.setWorkbenchPanelFocus(workbenchFocusNone)
		return
	}
	if files && !apps {
		if m.workbenchFilesFocus {
			m.setWorkbenchPanelFocus(workbenchFocusNone)
		} else {
			m.setWorkbenchPanelFocus(workbenchFocusFiles)
		}
		return
	}
	if apps && !files {
		if m.workbenchAppsFocus {
			m.setWorkbenchPanelFocus(workbenchFocusNone)
		} else {
			m.setWorkbenchPanelFocus(workbenchFocusApps)
		}
		return
	}
	if reverse {
		if m.workbenchFilesFocus || !m.workbenchFilesFocus && !m.workbenchAppsFocus {
			m.setWorkbenchPanelFocus(workbenchFocusApps)
		} else {
			m.setWorkbenchPanelFocus(workbenchFocusFiles)
		}
		return
	}
	if m.workbenchAppsFocus || !m.workbenchAppsFocus && !m.workbenchFilesFocus {
		m.setWorkbenchPanelFocus(workbenchFocusFiles)
	} else {
		m.setWorkbenchPanelFocus(workbenchFocusApps)
	}
}

func (m *Model) moveWorkbenchAppSelection(delta int) {
	if !m.workbenchAppsTargetCurrent() || len(m.remoteAppList) == 0 {
		return
	}
	idx := remoteAppIndexByID(m.remoteAppList, m.workbenchAppsID)
	if idx < 0 {
		idx = 0
	}
	idx = max(0, min(len(m.remoteAppList)-1, idx+delta))
	m.workbenchAppsID = m.remoteAppList[idx].ID
	m.workbenchAppsOffset = idx
}

func (m *Model) pickerKey(key string) (tea.Model, tea.Cmd) {
	if m.deviceInputOpen {
		return m.deviceInputKey(key)
	}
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
		if m.canScan() && !m.scanning {
			m.scanning = true
			return m, m.scanCmd("picker")
		}
	case "i":
		m.openDeviceIPInput("picker")
	case "m":
		// Preserve the remote shortcut while routing it through the same
		// workspace action that binds the endpoint to a device tab.
		if len(m.devices) == 0 {
			return m, nil
		}
		return m.openDeviceRemoteAction(m.devices[m.pickerIdx], "picker")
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
			return normalizeKeybinding(k)
		}
	}
	return normalizeKeybinding(config.DefaultKeybindings()[action])
}

// normalizeKeybinding keeps the v1 persisted literal-space spelling usable
// after Bubble Tea v2 began naming that key "space". New captures persist the
// canonical name; old state.json entries continue to dispatch unchanged.
func normalizeKeybinding(key string) string {
	if key == " " {
		return "space"
	}
	return key
}

func (m *Model) globalKey(tb *tab, key string) (tea.Model, tea.Cmd) {
	// Configurable global actions (quit/remote open/settings/browser/
	// queue/url/device picker/help/alignment) resolve through
	// effectiveKey; hardcoded keys are the historical defaults.
	if key == m.effectiveKey(config.KeyQuit) {
		return m.quit()
	}
	if key == m.effectiveKey(config.KeyOpenRemote) {
		return m, m.switchWorkspaceMode(workspaceRemote)
	}
	if key == m.effectiveKey(config.KeyToggleRemote) {
		if m.showRemoteInline {
			// Closing the inline remote: hide it. The autonomous remote
			// session stays open (remote lifecycle is independent) and
			// can be reopened without reconnecting.
			m.showRemoteInline = false
			m.focusArea = focusTransport
			m.closeRemoteModes()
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
		return m, m.switchWorkspaceMode(workspaceSettings)
	}
	if key == m.effectiveKey(config.KeyAlignment) {
		m.openSettings()
		return m, nil
	}
	if key == m.effectiveKey(config.KeyBrowser) {
		if m.modularWorkbenchEnabled() {
			m.openBrowser(tb)
			m.browserOpen = false // load via the existing browser; stay in the workbench
			m.setWorkbenchPanelFocus(workbenchFocusFiles)
			return m, nil
		}
		m.openBrowser(tb)
		return m, nil
	}
	if key == "ctrl+f" && m.modularWorkbenchEnabled() {
		m.setWorkbenchPanelFocus(workbenchFocusFiles)
		if len(m.browserList) == 0 {
			m.openBrowser(tb)
			m.browserOpen = false
		}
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
	if key == m.effectiveKey(config.KeySeekBack) {
		return m, m.seekCmd(tb, -10*time.Second)
	}
	if key == m.effectiveKey(config.KeySeekForward) {
		return m, m.seekCmd(tb, 10*time.Second)
	}
	if key == m.effectiveKey(config.KeySeekFineBack) {
		return m, m.seekCmd(tb, -time.Second)
	}
	if key == m.effectiveKey(config.KeySeekFineAhead) {
		return m, m.seekCmd(tb, time.Second)
	}
	switch key {
	case "ctrl+w":
		return m, m.closeTab(m.active)
	case "tab":
		return m, m.cycleTab(1)
	case "shift+tab":
		return m, m.cycleTab(-1)
	case "+", "d":
		// Historical device-picker aliases that are not configurable
		// actions; "t" itself goes through effectiveKey above.
		return m.openDeviceSelector()
	}
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		return m, m.jumpTab(int(key[0] - '1'))
	}

	if tb.session == nil {
		return m, nil
	}
	switch key {
	case "space":
		switch tb.state.PlayerState {
		case "PAUSED":
			if !capabilitiesFor(tb).Play {
				m.setNotice("reanudar no disponible: el transporte no admite Play", noticeWarn)
				return m, nil
			}
			return m, m.opCmd(tb, "play", tb.session.Play)
		case "PLAYING", "BUFFERING":
			if !capabilitiesFor(tb).Pause {
				m.setNotice("pausa no disponible: el transporte no admite Pause", noticeWarn)
				return m, nil
			}
			return m, m.opCmd(tb, "pause", tb.session.Pause)
		default:
			if !capabilitiesFor(tb).Play {
				m.setNotice("reproducir no disponible: el transporte no admite Play", noticeWarn)
				return m, nil
			}
			return m, m.opCmd(tb, "play", tb.session.Play)
		}
	case "s":
		owns := tb.ownsActiveMedia()
		if !owns && isActiveState(tb.state.PlayerState) && !tb.loadPending {
			// Not ours: never send Stop/Home. Block auto-advance too, so a
			// FINISHED event already in flight cannot start our next item.
			tb.advanceBlocked = true
			m.setNotice("no se detiene: castui no cargó este medio", noticeWarn)
			return m, nil
		}
		if owns && !capabilitiesFor(tb).Stop {
			m.setNotice("detener no disponible: el transporte no admite Stop", noticeWarn)
			return m, nil
		}
		cmd := m.stopOwnMediaCmd(tb)
		tb.state = cast.State{PlayerState: "IDLE"}
		tb.loadGeneration = 0
		tb.observed = cast.State{}
		tb.mediaTitle = ""
		tb.mediaURL = ""
		tb.loadGeneration = 0
		tb.observed = cast.State{}
		tb.filePath = ""
		m.clearArtwork(tb)
		tb.probeInfo = probe.Info{}
		tb.probePath = ""
		// A FINISHED event may already be in flight; block it so a manual
		// stop never auto-advances. Any new play clears the block.
		tb.advanceBlocked = true
		return m, cmd
	case "ctrl+g":
		tb.seekEntry = true
		tb.seekText = ""
		return m, nil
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
		tb.lastNetRefresh = m.clockNow()
		if h, ok := tb.session.(Hinter); ok {
			tb.hintBanner = h.Hint()
		}
		status := m.explicitStatusCmd(tb)
		if tb.relVol != nil || tb.volumeCtl == nil {
			return m, status
		}
		return m, tea.Batch(status, m.volumeCmd(tb))
	case "n":
		return m, m.nextCmd(tb)
	case "p":
		return m, m.prevCmd(tb)
	}
	return m, nil
}

// cycleTab moves through tabs; only the active tab is affected.
func (m *Model) cycleTab(delta int) tea.Cmd {
	if len(m.tabs) < 2 {
		return nil
	}
	return m.activateTab((m.active + delta + len(m.tabs)) % len(m.tabs))
}

func (m *Model) jumpTab(i int) tea.Cmd {
	if i >= 0 && i < len(m.tabs) {
		return m.activateTab(i)
	}
	return nil
}

// closeTab tears down one tab: cancel its context, stop only media castui
// loaded, close session and server, then fix the active index (or fall back to
// the picker when none remain).
func (m *Model) closeTab(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.tabs) {
		return nil
	}
	tb := m.tabs[idx]
	tb.cancelSeek()
	wasActive := idx == m.active
	if wasActive {
		m.saveWorkspace(tb)
	}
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
		m.clearWorkspaceView()
		return nil
	}
	if idx < m.active {
		m.active--
	}
	if m.active >= len(m.tabs) {
		m.active = len(m.tabs) - 1
	}
	if wasActive {
		m.restoreWorkspace(m.tab())
		if tb := m.tab(); tb != nil && tb.workspace.mode == workspaceRemote {
			return m.openWorkspaceRemote(tb)
		}
	}
	return nil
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
	_, err := stopOwnedResult(sess, owns, ctx)
	return err
}
func stopOwnedResult(sess Session, owns bool, ctx context.Context) (bool, error) {
	if sess == nil || !owns {
		return false, nil
	}
	if reporter, ok := sess.(CapabilityReporter); ok && !reporter.Capabilities().Stop {
		return false, nil
	}
	if ownedStopper, ok := sess.(OwnedPlaybackStopper); ok {
		return ownedStopper.StopIfOwned(ctx)
	}
	err := sess.Stop(ctx)
	return err == nil, err
}
func clearAcknowledgedMedia(msrv MediaServer, stopped bool, err error) {
	if stopped && err == nil {
		if lifecycle, ok := msrv.(interface{ ClearFiles() }); ok {
			lifecycle.ClearFiles()
		}
	}
}

// stopIfOwnMedia is the single stop helper used by s, queue removal, tab close
// and shutdown.
func (m *Model) stopIfOwnMedia(tb *tab, ctx context.Context) error {
	if tb == nil {
		return nil
	}
	owns, pending := tb.ownsActiveMedia(), tb.loadPending
	tb.cancelPlaybackIntent()
	if !owns && !pending {
		return nil
	}
	gate := tb.ensurePlaybackGate()
	if err := acquirePlayback(ctx, gate); err != nil {
		return err
	}
	defer func() { <-gate }()
	stopped, err := stopOwnedResult(tb.session, playbackOwnedNow(tb.session, owns), ctx)
	clearAcknowledgedMedia(tb.media, stopped, err)
	return err
}

// Pending operations may have established ownership while waiting for the
// gate. Never infer it solely from a queued load or a stale screen.
func playbackOwnedNow(sess Session, previous bool) bool {
	if reporter, ok := sess.(OwnershipReporter); ok {
		return reporter.OwnsPlayback()
	}
	return previous
}

func (m *Model) stopOwnMediaCmd(tb *tab) tea.Cmd {
	if tb == nil {
		return nil
	}
	owns, pending := tb.ownsActiveMedia(), tb.loadPending
	tb.cancelSeek()
	tb.cancelPlaybackIntent()
	if tb.session == nil || (!owns && !pending) {
		return nil
	}
	sess, msrv, id := tb.session, tb.media, tb.id
	intent, cancelIntent, generation, gate := m.beginPlaybackIntent(tb)
	return func() tea.Msg {
		defer cancelIntent()
		ctx, cancel := context.WithTimeout(intent, 5*time.Second)
		defer cancel()
		msg := commandMsg{tabID: id, action: "stop", playbackGeneration: generation}
		if err := acquirePlayback(ctx, gate); err != nil {
			msg.err = err
			return msg
		}
		defer func() { <-gate }()
		stopped, err := stopOwnedResult(sess, playbackOwnedNow(sess, owns), ctx)
		clearAcknowledgedMedia(msrv, stopped, err)
		msg.err = err
		return msg
	}
}

func (m *Model) quit() (tea.Model, tea.Cmd) {
	m.quitting = true
	m.pendingGraphics += m.artworkDisplay.Hide()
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
		if m.scanCancel != nil {
			m.scanCancel()
			m.scanCancel = nil
		}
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

const deviceDiscoveryTimeout = 10 * time.Second

func (m *Model) canScan() bool {
	return m.opts.ProgressScanStatus != nil || m.opts.ProgressScan != nil || m.opts.Scan != nil
}

func preserveDeviceIndex(previous []device.Device, previousIndex int, current []device.Device) int {
	if previousIndex < 0 || previousIndex >= len(previous) {
		return -1
	}
	identity := previous[previousIndex].Physical()
	for i, candidate := range current {
		p := candidate.Physical()
		if p.ID == identity.ID || identity.HardwareID != "" && p.HardwareID == identity.HardwareID {
			return i
		}
	}
	return -1
}

func deviceInList(target device.Device, devices []device.Device) bool {
	return preserveDeviceIndex([]device.Device{target}, 0, devices) >= 0
}

func (m *Model) mergeDeviceIntoTabs(observed device.Device) device.Device {
	mergedResult := observed
	for _, tb := range m.tabs {
		merged := device.MergeDiscoveredDevices([]device.Device{tb.dev}, []device.Device{observed})
		if len(merged) == 1 {
			tb.dev = merged[0]
			mergedResult = merged[0]
		}
	}
	return mergedResult
}

func (m *Model) deviceDiscoveryStatus(d device.Device) string {
	if m.scanning || m.deviceScanning {
		if deviceInList(d, m.scanResults) {
			return "visto en esta búsqueda"
		}
		return "comprobando"
	}
	if deviceInList(d, m.lastScanResults) {
		return "visto en esta sesión"
	}
	return "no visto; disponibilidad desconocida"
}

func (m *Model) deviceAvailabilityUnknown(d device.Device) bool {
	if m.scanning || m.deviceScanning {
		return !deviceInList(d, m.scanResults)
	}
	return !deviceInList(d, m.lastScanResults)
}

func (m *Model) deviceIdentitySeen(id string, inProgress bool) bool {
	devices := m.lastScanResults
	if inProgress {
		devices = m.scanResults
	}
	for _, d := range devices {
		if d.Physical().ID == id {
			return true
		}
	}
	return false
}

func (m *Model) scanCmd(source string) tea.Cmd {
	// Generation is captured now (scan start); a newer scan supersedes
	// this one and its late result is dropped in Update.
	m.scanGen++
	gen := m.scanGen
	m.scanStartedAt = m.clockNow()
	if m.scanCancel != nil {
		m.scanCancel()
		if m.scanSource == "device" {
			m.deviceScanning = false
		} else if m.scanSource != "" {
			m.scanning = false
		}
	}
	m.scanSource = source
	if source == "device" {
		m.deviceScanning = true
		m.deviceErr = ""
		m.remoteTargetErr = ""
	} else {
		m.scanning = true
		m.errLine = ""
	}
	m.scanResults = nil
	ctx, cancel := context.WithTimeout(m.ctx, deviceDiscoveryTimeout)
	m.scanCancel = cancel
	return func() tea.Msg {
		events := make(chan devicesMsg, 1)
		publish := func(devices []device.Device) {
			if len(devices) == 0 {
				return
			}
			select {
			case events <- devicesMsg{source: source, gen: gen, devices: devices}:
			case <-ctx.Done():
			}
		}
		go func() {
			var err error
			complete := false
			switch {
			case m.opts.ProgressScanStatus != nil:
				complete, err = m.opts.ProgressScanStatus(ctx, publish)
			case m.opts.ProgressScan != nil:
				err = m.opts.ProgressScan(ctx, publish)
			case m.opts.Scan != nil:
				var devices []device.Device
				devices, err = m.opts.Scan(ctx)
				publish(devices)
			default:
				err = errors.New("escaneo no disponible")
			}
			select {
			case events <- devicesMsg{source: source, gen: gen, err: err, done: true, complete: complete}:
			case <-ctx.Done():
			}
			close(events)
		}()
		return scanResultCmd(ctx, events, source, gen)()
	}
}

// refreshDiscoveredCapabilities updates only picker snapshots from the
// service registry after endpoint expiry. Streaming tabs retain their
// session-owned device snapshots and are never rebound by discovery cleanup.
func (m *Model) refreshDiscoveredCapabilities(list *[]device.Device) {
	if m.devicesSvc == nil || list == nil {
		return
	}
	for i := range *list {
		current := &(*list)[i]
		if physical, ok := m.devicesSvc.Device(current.PhysicalID()); ok {
			clone := physical.Clone()
			current.PhysicalDevice = &clone
		}
	}
}

func scanResultCmd(ctx context.Context, events <-chan devicesMsg, source string, gen int) tea.Cmd {
	return func() tea.Msg {
		select {
		case msg, ok := <-events:
			if !ok {
				return devicesMsg{source: source, gen: gen, done: true}
			}
			msg.ctx = ctx
			msg.events = events
			return msg
		case <-ctx.Done():
			select {
			case msg, ok := <-events:
				if ok {
					msg.ctx = ctx
					msg.events = events
					return msg
				}
			default:
			}
			return devicesMsg{source: source, gen: gen, err: ctx.Err(), done: true}
		}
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

func (m *Model) explicitStatusCmd(tb *tab) tea.Cmd {
	if tb == nil || tb.session == nil {
		return nil
	}
	if tb.statusRefreshPending && tb.statusRefreshLoadIntent == tb.nextLoadGeneration {
		return nil
	}
	tb.statusRefreshID++
	refreshID := tb.statusRefreshID
	tb.statusRefreshPending = true
	tb.statusRefreshLoadIntent = tb.nextLoadGeneration
	sess := tb.session
	id := tb.id
	tb.opGen++
	gen := tb.opGen
	return func() tea.Msg {
		ctx, cancel := m.timeoutCtx(tb, 3*time.Second)
		defer cancel()
		var st cast.State
		var err error
		if refresher, ok := sess.(ExplicitStatusRefresher); ok {
			st, err = refresher.RefreshStatus(ctx)
		} else {
			st, err = sess.Status(ctx)
		}
		return statusMsg{tabID: id, gen: gen, refreshID: refreshID, state: st, err: err}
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

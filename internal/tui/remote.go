package tui

// This file implements the physical-style remote: capability model,
// keyboard navigation and mouse hit-testing. Rendering lives in
// remote_view.go.
//
// Architecture (remediation of the final audit): the overlay is driven by
// an AUTONOMOUS remote session owned by devicesvc and keyed by stable
// physical device ID — never by the active streaming tab's session.
//   - Opening the remote calls devicesvc.OpenRemote for the device the
//     overlay targets (see remoteTarget). No streaming tab needs to exist.
//   - Every enabled button dispatches a universal remote.Command through
//     devicesvc.SendRemote, which routes only to that device's
//     remote.Session and rejects unsupported commands with ErrUnsupported.
//     Navigation commands are NEVER reinterpreted as seek/play/volume:
//     a D-pad direction stays a D-pad direction.
//   - Streaming-only operations (seek bar, queue prev/next wrap, stop of
//     media castui loaded) stay in the streaming subsystem (main screen
//     keys and queue); they are not remote commands and are not faked
//     through the remote path.
//
// Fallback: when devicesvc is nil (tests / older composition) there is no
// autonomous remote to open, so the overlay explains itself (notice +
// remoteErr) instead of silently riding the streaming session. Opening
// still succeeds as an informational overlay for devices without a remote
// capability (e.g. pure Cast targets): buttons render disabled with
// honest reasons and nothing is sent anywhere.
import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/rivo/uniseg"

	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
	"github.com/leonisauro/castui/internal/termimage"
)

type remoteAppIconEntry struct {
	data    []byte
	expires time.Time
	failed  bool
}

const remoteAppIconTTL = 10 * time.Minute
const remoteAppIconNegativeTTL = 30 * time.Second
const remoteAppIconCacheMax = 48
const remoteAppIconConcurrentMax = 4

func remoteAppIconKey(deviceID, protocol, endpoint, appID string, generation uint64) string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%d", deviceID, protocol, endpoint, appID, generation)
}

func remoteAppIconJobKey(cacheKey string, appGen int) string {
	return fmt.Sprintf("%s\x00%d", cacheKey, appGen)
}

func (m *Model) remoteAppEndpoint() string {
	if m.devicesSvc == nil || m.remoteDeviceID == "" || m.remoteProvider() == "" {
		return ""
	}
	dev, ok := m.devicesSvc.Device(m.remoteDeviceID)
	if !ok {
		return ""
	}
	ep, ok := dev.RemoteEndpointFor(m.remoteProvider())
	if !ok || !ep.Verified {
		return ""
	}
	return ep.Endpoint.Addr()
}

func containsRemoteAppID(apps []remote.App, id string) bool {
	if id == "" {
		return false
	}
	for _, app := range apps {
		if app.ID == id {
			return true
		}
	}
	return false
}

// remoteVisibleAppIndices derives the visible range from the current layout
// mode. Only this bounded range is ever scheduled for icon retrieval.
func (m *Model) remoteVisibleAppIndices() []int {
	if (!m.remoteAppMode && !m.workbenchAppsVisible()) || len(m.remoteAppList) == 0 {
		return nil
	}
	if m.modularWorkbenchEnabled() && m.workbenchAppsVisible() {
		selected := remoteAppIndexByID(m.remoteAppList, m.workbenchAppsID)
		start, end := m.workbenchAppsRange(m.workbench.Apps.W, m.workbench.Apps.H, len(m.remoteAppList), selected, m.workbenchAppsOffset)
		out := make([]int, 0, end-start)
		for i := start; i < end; i++ {
			out = append(out, i)
		}
		return out
	}
	chrome, compact := 0, m.width < 92 || m.height > 0 && m.height <= 20
	if tb := m.tab(); tb != nil && tb.workspace.mode == workspaceRemote {
		chrome = m.workspaceChromeLineCount(tb)
	}
	content := remoteAppsPageContentHeight(m.width, m.height, chrome, compact, len(m.remoteAppHeaderLines(m.width)))
	innerWidth := max(20, m.width-6)
	if compact && innerWidth > remoteBodyW {
		innerWidth = remoteBodyW
	}
	plan := m.remoteAppsGridGeometry(innerWidth, content, len(m.remoteAppList))
	if plan.endIndex <= plan.startIndex {
		return nil
	}
	out := make([]int, 0, plan.endIndex-plan.startIndex)
	for i := plan.startIndex; i < plan.endIndex; i++ {
		out = append(out, i)
	}
	return out
}

// remoteAppsPageContentHeight is shared by rendering and asynchronous icon
// scheduling. It budgets the complete title, count, panel border and footer.
func remoteAppsPageContentHeight(width, height, chrome int, compact bool, headerLines int) int {
	if width < 1 || height < 1 {
		if compact {
			return 10
		}
		return 17
	}
	if headerLines < 1 {
		headerLines = 1
	}
	available := height - chrome - headerLines - 4 // count, panel border, footer
	if available < 7 {                             // panel needs at least one app row
		return 0
	}
	limit := 32
	if compact {
		limit = 10
	}
	return min(limit, available)
}

func (m *Model) remoteVisibleAppIconCmds() []tea.Cmd {
	workbenchApps := m.modularWorkbenchEnabled() && m.workbenchAppsVisible() && m.workbenchAppsTargetCurrent()
	if m.devicesSvc == nil || m.remoteDeviceID == "" || (!m.remoteAppMode && !workbenchApps) {
		return nil
	}
	endpoint := m.remoteAppEndpoint()
	if endpoint == "" {
		return nil
	}
	if m.remoteAppIcons == nil {
		m.remoteAppIcons = make(map[string]remoteAppIconEntry)
	}
	if m.remoteAppIconJobs == nil {
		m.remoteAppIconJobs = make(map[string]bool)
	}
	var cmds []tea.Cmd
	now := time.Now()
	deviceID, proto, appGen, remoteGen, svc := m.remoteDeviceID, m.remoteProvider(), m.remoteAppGen, m.remoteGen, m.devicesSvc
	parent := m.remoteAppScope
	if parent == nil {
		parent = m.remoteParent()
	}
	if len(m.remoteAppIconJobs) >= remoteAppIconConcurrentMax {
		return nil
	}
	for _, idx := range m.remoteVisibleAppIndices() {
		if idx < 0 || idx >= len(m.remoteAppList) {
			continue
		}
		appID := m.remoteAppList[idx].ID
		key := remoteAppIconKey(deviceID, proto, endpoint, appID, remoteGen)
		if entry, ok := m.remoteAppIcons[key]; ok && now.Before(entry.expires) {
			continue
		}
		if m.remoteAppBackend() == termimage.BackendNone {
			continue
		}
		jobKey := remoteAppIconJobKey(key, appGen)
		if m.remoteAppIconJobs[jobKey] {
			continue
		}
		if len(m.remoteAppIconJobs) >= remoteAppIconConcurrentMax {
			break
		}
		m.remoteAppIconJobs[jobKey] = true
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(parent, 3*time.Second)
			defer cancel()
			data, err := svc.RemoteAppIconFor(ctx, deviceID, proto, appID)
			return remoteAppIconMsg{deviceID: deviceID, protocol: proto, endpoint: endpoint, appID: appID, appGen: appGen, remoteGen: remoteGen, data: data, err: err}
		})
	}
	return cmds
}

func (m *Model) appIconImageBackend() string {
	if m.devicesSvc != nil && m.remoteDeviceID != "" {
		if d, ok := m.devicesSvc.Device(m.remoteDeviceID); ok && !d.Provisional() {
			if pref := m.cfgDeviceAppearance[d.ID].ImageBackend; pref != "" {
				return config.NormalizeImageBackend(pref)
			}
		}
	}
	return m.currentImageBackend()
}

// remoteAppBackend keeps gallery icons out of Kitty and SIXEL. F1 owns a
// single artwork Display with explicit cleanup; app rows can move, disappear,
// share bytes, or redraw in another order. Kitty cleanup is image-ID-wide, so
// deleting one shared icon could delete another placement (or collide with
// F1). SIXEL has no portable selective delete. Preserve the configured
// preference for F1 while the gallery uses safe per-cell Unicode rendering.
func (m *Model) remoteAppBackend() termimage.Backend {
	backend := termimage.Resolve(m.appIconImageBackend(), m.graphicsCaps)
	if backend == termimage.BackendKitty || backend == termimage.BackendSixel {
		return termimage.BackendUnicode
	}
	return backend
}

func (m *Model) remoteAppUsesTextFallback() bool {
	backend := termimage.Resolve(m.appIconImageBackend(), m.graphicsCaps)
	return backend == termimage.BackendKitty || backend == termimage.BackendSixel
}

// remoteButton is one physical control on the remote body. cmd is the
// universal command it dispatches (empty for non-remote controls such as
// the seek bar, which is streaming-only and handled outside this path).
type remoteButton struct {
	id       string
	label    string // short face glyph
	name     string // accessible name / hint
	cmd      remote.Command
	row, col int
}

var remoteButtons = []remoteButton{
	{id: "back", label: "↩", name: "Atrás", cmd: remote.CmdBack, row: 0, col: 0},
	{id: "home", label: "⌂", name: "Inicio", cmd: remote.CmdHome, row: 0, col: 2},
	{id: "info", label: "*", name: "Opciones", cmd: remote.CmdInfo, row: 0, col: 4},

	{id: "up", label: "▲", name: "Up", cmd: remote.CmdUp, row: 1, col: 2},
	{id: "left", label: "◀", name: "Left", cmd: remote.CmdLeft, row: 2, col: 1},
	{id: "ok", label: "OK", name: "Select", cmd: remote.CmdOK, row: 2, col: 2},
	{id: "right", label: "▶", name: "Right", cmd: remote.CmdRight, row: 2, col: 3},
	{id: "down", label: "▼", name: "Down", cmd: remote.CmdDown, row: 3, col: 2},

	{id: "prev", label: "|◀◀", name: "Anterior", cmd: remote.CmdPrev, row: 4, col: 0},
	{id: "replay", label: "↶", name: "Repetir", cmd: remote.CmdReplay, row: 4, col: 0},
	{id: "rew", label: "◀◀", name: "Rebobinar", cmd: remote.CmdRewind, row: 4, col: 1},
	{id: "playpause", label: "▶❚❚", name: "Reproducir / Pausar", cmd: remote.CmdPlayPause, row: 4, col: 2},
	{id: "ff", label: "▶▶", name: "Avanzar", cmd: remote.CmdFastForward, row: 4, col: 3},
	{id: "next", label: "▶▶|", name: "Siguiente", cmd: remote.CmdNext, row: 4, col: 4},

	{id: "stop", label: "■", name: "Detener", cmd: remote.CmdStop, row: 5, col: 0},
	{id: "volminus", label: "−", name: "Bajar volumen", cmd: remote.CmdVolDown, row: 5, col: 1},
	{id: "mute", label: "✕", name: "Silencio", cmd: remote.CmdMute, row: 5, col: 2},
	{id: "volplus", label: "+", name: "Subir volumen", cmd: remote.CmdVolUp, row: 5, col: 3},
	{id: "unmute", label: "✓", name: "Activar sonido", cmd: remote.CmdUnmute, row: 5, col: 4},
}

func buttonByID(id string) (remoteButton, bool) {
	for _, b := range remoteButtons {
		if b.id == id {
			return b, true
		}
	}
	return remoteButton{}, false
}

func (m *Model) configuredRemoteButtonLabel(id string) string {
	if m.cfgRemoteLayouts == nil || id == "" {
		return ""
	}
	for _, key := range []string{m.remoteDeviceID, m.remoteProvider()} {
		if key == "" {
			continue
		}
		label := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, m.cfgRemoteLayouts[key][id])
		if label = strings.TrimSpace(label); label != "" {
			return label
		}
	}
	return ""
}

// remoteTarget resolves which physical device the overlay controls. It
// comes from the device/service registries (stable physical ID), never
// from the streaming tab's session object. An explicit remote selection
// takes precedence; the active tab is only the initial selection hint.
func (m *Model) remoteTarget() (deviceID string, dev *device.Device) {
	if m.devicesSvc != nil && m.remoteDeviceID != "" {
		if physical, ok := m.devicesSvc.Device(m.remoteDeviceID); ok {
			copy := cloneDeviceForRemote(*physical)
			return m.remoteDeviceID, &copy
		}
	}
	tb := m.tab()
	if tb != nil {
		d := tb.dev
		if m.devicesSvc != nil {
			// Register-on-demand: a device chosen in the picker may not
			// have been registered yet (e.g. selected via -d after the
			// initial registration, or a rescan race). Registration is
			// idempotent and never opens sessions.
			phys, err := m.devicesSvc.Register(d.Physical())
			if err == nil && phys != nil {
				cp := cloneDeviceForRemote(*phys)
				return phys.ID, &cp
			}
			m.debugf("REMOTE target register dev=%s failed: %v", d.String(), err)
			// Fall through with the legacy-derived ID so the error path
			// below can explain itself; do not guess.
		}
		// One ID for every capability: the stable physical ID. (A pure
		// Cast device has no remote endpoint; OpenRemote will explain.)
		return d.Physical().ID, &d
	}
	// With no media tab, require an explicitly chosen remote target; the
	// caller can open the target chooser instead of guessing a device.
	return "", nil
}

// cloneDeviceForRemote adapts a service copy back to the legacy Device
// shape used for display (name/host). It is display-only; routing uses
// the physical ID, never this value. The legacy Kind is set from the
// capability's protocol ONLY where the legacy tag vocabulary covers it
// ("roku-ecp" → KindRoku, "cast" → KindCast); a future protocol's remote
// endpoint must not be mislabelled as Roku — such a device keeps the
// zero Kind and displays its protocol via RemoteEndpoint().Protocol.
func cloneDeviceForRemote(p device.PhysicalDevice) device.Device {
	d := device.Device{Name: p.DisplayName, Model: p.Model}
	if c, ok := p.PrimaryEndpoint(); ok {
		d.Kind = device.KindForProtocol(c.Protocol)
		d.Host = c.Endpoint.Host
		d.Port = c.Endpoint.Port
	}
	return d
}

// remoteProvider identifies the protocol family of the autonomous remote
// session (from its registered endpoint/caps), for display only. It is
// never used to route commands. When no session/protocol is known it
// returns "" (rendered as "sin mando"), never a guessed manufacturer:
// the previous fallback claimed "cast" for targets that may have no
// remote at all.
func (m *Model) remoteProvider() string {
	if m.devicesSvc != nil && m.remoteDeviceID != "" {
		if m.remoteTransportProto != "" {
			if sess, ok := m.devicesSvc.RemoteSessionFor(m.remoteDeviceID, m.remoteTransportProto); ok && sess != nil {
				return sess.Protocol()
			}
			return m.remoteTransportProto
		}
		if sess, ok := m.devicesSvc.RemoteSession(m.remoteDeviceID); ok && sess != nil {
			return sess.Protocol()
		}
	}
	return ""
}

// refreshRemoteCaps revalidates the presentation cache against the
// live session and returns the live caps (nil when unusable). It is the
// one place that writes remoteCaps from a live session, so opening, the
// tick loop and enablement all agree. Tests may preset remoteCaps; every
// production enablement decision still goes through liveRemoteCaps.
func (m *Model) refreshRemoteCaps() *remote.Caps {
	caps := m.liveRemoteCaps()
	m.remoteCaps = caps
	if caps == nil && m.remoteDeviceID != "" {
		// The session died or was evicted: pointing the focus ring at a
		// disabled button would draw a live-looking cursor on dead UI.
		m.remoteFocus = ""
	} else if m.remoteOpen || m.showRemoteInline {
		// A reconnect or capability refresh may invalidate the focused
		// control. Keep focus on a control that is still enabled and shown.
		m.ensureRemoteFocus()
	}
	return caps
}

// liveRemoteCaps returns the caps of the *currently open* session for
// the targeted device, or nil when there is none usable. This is the
// single source of truth for remote enablement: the stored remoteCaps
// snapshot is a presentation cache only and is revalidated here against
// the service's live session (device match + non-terminal state), so a
// closed/replaced/removed session can never keep buttons enabled.
func (m *Model) liveRemoteCaps() *remote.Caps {
	if m.devicesSvc == nil || m.remoteDeviceID == "" || m.remoteStopped[remoteRoute{m.remoteDeviceID, m.remoteTransportProto}] {
		return nil
	}
	var sess remote.Session
	var ok bool
	if m.remoteTransportProto != "" {
		sess, ok = m.devicesSvc.RemoteSessionFor(m.remoteDeviceID, m.remoteTransportProto)
		if !ok || sess == nil {
			// The explicitly chosen transport is not open; never silently
			// fall back to another transport's capabilities.
			return nil
		}
	} else {
		sess, ok = m.devicesSvc.RemoteSession(m.remoteDeviceID)
	}
	if !ok || sess == nil || sess.DeviceID() != m.remoteDeviceID {
		return nil
	}
	if !sess.State().Usable() {
		return nil
	}
	caps := sess.Caps()
	return &caps
}

func (m *Model) liveRemoteCapabilityStatus(cmd remote.Command) remote.CapabilityStatus {
	if m.devicesSvc == nil || m.remoteDeviceID == "" {
		return remote.CapabilityStatus{State: remote.CapabilityUnavailable, Reason: "mando no conectado"}
	}
	var sess remote.Session
	var ok bool
	if m.remoteTransportProto != "" {
		sess, ok = m.devicesSvc.RemoteSessionFor(m.remoteDeviceID, m.remoteTransportProto)
	} else {
		sess, ok = m.devicesSvc.RemoteSession(m.remoteDeviceID)
	}
	if !ok || sess == nil || sess.DeviceID() != m.remoteDeviceID || !sess.State().Usable() {
		return remote.CapabilityStatus{State: remote.CapabilityUnavailable, Reason: "mando no conectado"}
	}
	if reporter, ok := sess.(remote.CapabilityReporter); ok {
		return reporter.CapabilityStatus(cmd)
	}
	if sess.Caps().Supported(cmd) {
		return remote.CapabilityStatus{State: remote.CapabilitySupported, Transport: sess.Protocol()}
	}
	return remote.CapabilityStatus{State: remote.CapabilityUnsupported, Transport: sess.Protocol()}
}

func (m *Model) remoteTextCaveat() string {
	status := m.liveRemoteCapabilityStatus(remote.CmdText)
	if status.State == remote.CapabilityPartial {
		return status.Reason
	}
	return ""
}

// buttonEnabled reports whether a button is genuinely honoured right now:
// a live autonomous remote session advertising its command. A disabled
// button must never flash as if pressed (see activateButton).
//
// It reads liveRemoteCaps (pure) rather than refreshRemoteCaps: this is
// called from View/render paths, which must not write model state
// (concurrent renders raced on remoteCaps/remoteFocus). The cache stays
// maintained from Update paths (open/tick) via refreshRemoteCaps.
func (m *Model) buttonEnabled(tb *tab, b remoteButton) bool {
	_ = tb // streaming tab state never gates remote buttons any more
	caps := m.liveRemoteCaps()
	if caps == nil {
		return false
	}
	if b.id == "playpause" {
		// Enabled only when the exact command this press would dispatch
		// (see playPauseCommand) is supported by the selected device.
		cmd, ok := m.playPauseCommand(tb)
		return ok && caps.Supported(cmd)
	}
	if b.cmd == "" {
		return false
	}
	return caps.Supported(b.cmd)
}

// buttonDisabledReason explains a disabled button (used in the hint line).
func (m *Model) buttonDisabledReason(tb *tab, b remoteButton) string {
	_ = tb
	if m.devicesSvc == nil {
		return "sin servicio de dispositivos (mando autónomo no disponible)"
	}
	if m.remoteDeviceID == "" {
		return "sin dispositivo seleccionado"
	}
	caps := m.liveRemoteCaps()
	if caps == nil {
		if m.remoteOpening {
			return "abriendo mando…"
		}
		return "mando no abierto para este dispositivo"
	}
	if b.id == "playpause" {
		if _, ok := m.playPauseCommand(tb); !ok {
			return "estado de reproducción desconocido: se necesita Play o Pause explícito"
		}
		return "comando play/pause no soportado por este dispositivo"
	}
	if b.cmd == "" {
		return "no existe un comando universal para este control"
	}
	if !caps.Supported(b.cmd) {
		return fmt.Sprintf("comando %s no soportado por este dispositivo", b.cmd)
	}
	return "no disponible en este receptor"
}

// focusableButtons returns enabled buttons in layout order; focus cycles over
// these so disabled controls are skipped (but still shown dimmed).
func (m *Model) focusableButtons(tb *tab) []remoteButton {
	layout, viewportKnown := m.remoteLayoutForInput(tb)
	out := make([]remoteButton, 0, len(remoteButtons))
	for _, b := range remoteButtons {
		if b.id == "prev" && m.liveRemoteCaps() != nil && m.liveRemoteCaps().Supported(remote.CmdReplay) {
			continue // this physical slot is the receiver's Replay key
		}
		if b.id == "replay" && (m.liveRemoteCaps() == nil || !m.liveRemoteCaps().Supported(remote.CmdReplay)) {
			continue
		}
		if viewportKnown && (layout == nil || !layout.hasButton(b.id)) {
			continue
		}
		if m.buttonEnabled(tb, b) {
			out = append(out, b)
		}
	}
	return out
}

// remoteLayoutForInput matches keyboard focus to the layout the user can
// currently see. Before the first WindowSizeMsg, unit callers have no known
// viewport and retain capability-only behavior; once dimensions are known,
// an undersized terminal exposes no focusable remote controls.
func (m *Model) remoteLayoutForInput(tb *tab) (*remoteLayout, bool) {
	if m.width <= 0 || m.height <= 0 {
		return nil, false
	}
	if current := m.layout(); current != nil && current.screenW == m.width && current.screenH == m.height {
		return current, true
	}
	chromeLines := 0
	if tb != nil && tb.workspace.mode == workspaceRemote {
		chromeLines = m.workspaceChromeLineCount(tb)
	}
	if m.height <= 20 || m.currentRemoteLayout() == "compact" {
		if m.height < chromeLines+2+compactBodyH+2+1 {
			return nil, true
		}
		w := min(remoteBodyW, max(remoteMinBodyW, m.width-6))
		l := m.beginRemoteLayoutForSize(tb, w, compactBodyH, true)
		l.placeAt(0, 2+chromeLines, m.width, m.height)
		return l, true
	}
	l := m.beginRemoteLayoutForWidth(tb, m.remoteFullBodyWidth())
	l.placeAt(0, 3+chromeLines, m.width, m.height)
	return l, true
}

func (l *remoteLayout) hasButton(id string) bool {
	if l == nil || id == "" {
		return false
	}
	for _, row := range l.rows {
		for _, cell := range row.items {
			if cell.id == id {
				return true
			}
		}
	}
	return false
}

func (m *Model) ensureRemoteFocus() {
	tb := m.tab()
	focus := m.focusableButtons(tb)
	if len(focus) == 0 {
		m.remoteFocus = ""
		return
	}
	for _, b := range focus {
		if b.id == m.remoteFocus {
			return
		}
	}
	m.remoteFocus = "playpause"
	if _, ok := indexOf(focus, m.remoteFocus); !ok {
		m.remoteFocus = focus[0].id
	}
}

func indexOf(bs []remoteButton, id string) (int, bool) {
	for i, b := range bs {
		if b.id == id {
			return i, true
		}
	}
	return 0, false
}

// --- activation -------------------------------------------------------------

type remoteResultMsg struct {
	gen       uint64
	tabID     int    // kept for compatibility; routing no longer uses it
	deviceID  string // physical device the command was routed to
	label     string
	err       error
	flash     string // button id acknowledged (for the pressed flash)
	sensitive bool   // text payloads are never logged or echoed from transport errors
}

type remoteTextAction struct {
	cmd remote.Command
	arg string
}

type remoteTextActionMsg struct {
	gen      uint64
	deviceID string
	err      error
}

// openRemoteForDevice is the shared opening path for the dedicated remote,
// inline remote and device-action entry points. It targets one physical
// device by stable ID and opens its autonomous device-service session; it
// never creates or connects a Cast session. The TUI owns the workspace tab.
// Switching devices clears prior capabilities immediately, and remoteOpenedMsg
// results are matched against remoteDeviceID so stale responses are dropped.
func (m *Model) openRemoteForDevice(deviceID string) (tea.Model, tea.Cmd) {
	if deviceID != m.remoteDeviceID {
		m.remoteTransportProto = ""
	}
	return m.openRemoteForDeviceWithProto(deviceID, m.remoteTransportProto)
}

func (m *Model) openRemoteForDeviceProto(deviceID, protocol string) (tea.Model, tea.Cmd) {
	m.remoteTransportProto = protocol
	return m.openRemoteForDeviceWithProto(deviceID, protocol)
}

func (m *Model) openRemoteForDeviceWithProto(deviceID, protocol string) (tea.Model, tea.Cmd) {
	m.setWorkbenchPanelFocus(workbenchFocusNone)
	// Geometry belongs to the device whose controls were last rendered. A
	// click queued by that old frame must not be reinterpreted for a newly
	// selected device before its first render.
	m.remoteLayout.Store(nil)
	m.cancelRemoteWork()
	m.resetPairing()
	m.remoteTargetOpen = false
	m.remoteTargetList = nil
	m.remoteTargetIdx = 0
	m.remoteTargetErr = ""
	m.remoteTransportProto = protocol
	m.remoteTransportOpen = false
	m.remoteTransportList = nil
	m.remoteTransportIdx = 0
	m.remoteTransportErr = ""
	m.remoteOpen = true
	m.remoteErr = ""
	m.remoteLast = ""
	m.remoteFlash = ""
	m.remoteFlashUntil = time.Time{}
	m.remoteFocus = ""
	// Clear previous-device capabilities/state before anything async:
	// from this moment the overlay describes only the newly selected
	// device (opening → connected/error are distinguishable states).
	m.remoteCaps = nil
	m.remoteOpening = false
	// Text/app modes belong to the previous device's surface: opening
	// (even for the same device) starts clean, and bumping the apps
	// generation invalidates any enumeration still in flight.
	m.cancelRemoteTextActions()
	m.remoteTextOpen = false
	m.remoteTextInput = ""
	m.remoteAppList = nil
	m.remoteAppLoaded = false
	m.remoteAppIdx = 0
	m.remoteAppErr = ""
	m.remoteAppDeviceID = ""
	m.remoteAppProtocol = ""
	m.remoteAppTargetEndpoint = ""
	m.remoteAppMode = false
	m.remoteAppManual = false
	m.remoteAppInput = ""
	m.remoteAppGen++
	m.remoteDeviceID = deviceID
	if m.devicesSvc == nil {
		m.setNotice("mando autónomo no disponible (sin servicio de dispositivos)", noticeWarn)
		return m, nil
	}
	if deviceID == "" {
		m.setNotice("sin dispositivo para el mando", noticeWarn)
		m.remoteErr = "sin dispositivo seleccionado"
		return m, nil
	}
	svc := m.devicesSvc
	if protocol == "" {
		var err error
		protocol, err = svc.PreferredRemoteProtocol(deviceID)
		if err != nil {
			m.remoteErr = remoteOpenError(err)
			return m, nil
		}
		m.remoteTransportProto = protocol
	}
	if m.remoteStopped[remoteRoute{deviceID, protocol}] {
		return m, nil
	}
	m.remoteScope, m.remoteCancel = context.WithCancel(m.remoteParent())
	gen := m.remoteGen
	m.remoteOpening = true
	m.remoteDeadline = time.Now().Add(remoteOpenTimeout)
	ctx, cancel := context.WithDeadline(m.remoteScope, m.remoteDeadline)
	return m, func() tea.Msg {
		defer cancel()
		_, err := svc.OpenRemoteTransport(ctx, deviceID, protocol)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return remoteOpenedMsg{gen: gen, deviceID: deviceID, protocol: protocol, err: err}
	}
}

// openRemote resolves the currently targeted device (active tab hint or
// first registered remote-capable device) and opens it through the shared
// device-ID path.
func (m *Model) openRemote(tb *tab) (tea.Model, tea.Cmd) {
	_ = tb
	deviceID, _ := m.remoteTarget()
	return m.openRemoteForDevice(deviceID)
}

// openInlineRemote is the 'g' inline-remote entry: same shared opening
// path as the dedicated remote, plus the inline presentation flag. Unlike
// opening the overlay, showing the inline remote also opens the session,
// so first use works with no prior 'k'. It does not set remoteOpen (that
// is the dedicated full-screen overlay), so inline and full-screen stay
// distinguishable presentations of the same session.
func (m *Model) openInlineRemote() (tea.Model, tea.Cmd) {
	m.showRemoteInline = true
	m.focusArea = focusRemote
	_, cmd := m.openRemoteForDevice(m.inlineRemoteTargetID())
	// The shared path marks the dedicated overlay open; inline entry only
	// needs the session, so undo that one flag and keep presentation
	// inline. Capabilities/state were already reset for the target.
	m.remoteOpen = false
	m.focusArea = focusRemote
	return m, cmd
}

// inlineRemoteTargetID picks the current remote target or the active tab's
// device; with neither, the user must choose a target explicitly.
func (m *Model) inlineRemoteTargetID() string {
	if tb := m.tab(); tb != nil && !m.picker {
		return tb.dev.Physical().ID
	}
	if m.remoteDeviceID != "" {
		return m.remoteDeviceID
	}
	if id, _ := m.remoteTarget(); id != "" {
		return id
	}
	return ""
}

// toggleRemoteFull flips the historical full-control toggle. In the
// universal model it changes nothing about routing (no command is ever
// reinterpreted); it only exists so the 'a' key keeps its muscle memory.
func (m *Model) toggleRemoteFull() {
	m.remoteFull = !m.remoteFull
	if m.remoteFull {
		m.ensureRemoteFocus()
	}
}

func (m *Model) activateButton(tb *tab, id string) tea.Cmd {
	b, ok := buttonByID(id)
	if !ok {
		return nil
	}
	if id == "fulltoggle" {
		m.toggleRemoteFull()
		m.flashRemote(id)
		return nil
	}
	if !m.buttonEnabled(tb, b) {
		// Never flash a disabled control: that would fake a press.
		m.remoteFlash = ""
		m.setNotice(fmt.Sprintf("%s: no disponible — %s", b.name, m.buttonDisabledReason(tb, b)), noticeWarn)
		return nil
	}
	m.flashRemote(b.id)
	return m.dispatchRemote(tb, b)
}

func (m *Model) flashRemote(id string) {
	m.remoteFlash = id
	m.remoteFlashUntil = time.Now().Add(180 * time.Millisecond)
}

// playPauseCommand decides the exact command a press of the combined
// play/pause button would dispatch, and reports whether that decision is
// safe. Roku ECP has distinct Play and Pause keypresses and no joint
// play_pause; adapters that do advertise CmdPlayPause get it directly.
// The exact command is then checked against the selected device's caps
// by buttonEnabled/dispatchRemote: Pause is never defaulted to when the
// player state is unknown, and nothing is inferred from streaming state
// — if the state cannot be determined, it returns ("", false) and the
// button stays disabled with its reason.
func (m *Model) playPauseCommand(tb *tab) (remote.Command, bool) {
	if caps := m.liveRemoteCaps(); caps != nil && caps.Supported(remote.CmdPlayPause) {
		return remote.CmdPlayPause, true
	}
	if tb == nil {
		return "", false
	}
	// The player state must belong to the device the remote targets:
	// another TV's tab state must never choose Play vs Pause here.
	if m.remoteDeviceID != "" && tb.dev.Physical().ID != m.remoteDeviceID {
		return "", false
	}
	switch tb.state.PlayerState {
	case "PAUSED":
		return remote.CmdPlay, true
	case "PLAYING", "BUFFERING":
		return remote.CmdPause, true
	}
	return "", false
}

// dispatchRemote sends the button's universal command through the device
// service, keyed by physical device ID. It never touches a streaming
// session and never reinterprets navigation as playback.
func (m *Model) dispatchRemote(tb *tab, b remoteButton) tea.Cmd {
	cmd := b.cmd
	if b.id == "playpause" {
		exact, ok := m.playPauseCommand(tb)
		caps := m.liveRemoteCaps()
		if !ok || caps == nil || !caps.Supported(exact) {
			// Never dispatch a guessed command (activateButton already
			// gates on the same exact check; this is defence in depth).
			return nil
		}
		cmd = exact
	}
	return m.dispatchRemoteCmd(cmd, "", b.name, b.id)
}

// dispatchRemoteCmd is the single generic dispatch used by buttons and by
// the text/app modes: the command is caps-checked against the LIVE
// session before anything is sent, then routed by physical device ID
// through devicesvc with its argument (digit/text/app id). No protocol
// name is ever consulted here.
func (m *Model) dispatchRemoteCmd(cmd remote.Command, arg, label, flash string) tea.Cmd {
	if m.devicesSvc == nil || m.remoteDeviceID == "" || cmd == "" {
		return nil
	}
	if caps := m.liveRemoteCaps(); caps == nil || !caps.Supported(cmd) {
		return nil
	}
	svc := m.devicesSvc
	gen := m.remoteGen
	deviceID := m.remoteDeviceID
	parent, proto := m.remoteParent(), m.remoteProvider()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		defer cancel()
		err := ctx.Err()
		if err == nil {
			err = svc.SendRemoteTransport(ctx, deviceID, proto, cmd, arg)
		}
		return remoteResultMsg{gen: gen, deviceID: deviceID, label: label, err: err, flash: flash, sensitive: cmd == remote.CmdText}
	}
}

// remoteTextInputActive reports whether the text-entry mode is open.
func (m *Model) remoteTextInputActive() bool { return m.remoteTextOpen }

// remoteTextStart opens text mode when the live session advertises
// CmdText. Unsupported devices answer honestly and nothing is typed.
func (m *Model) remoteTextStart() {
	caps := m.liveRemoteCaps()
	if caps == nil || !caps.Supported(remote.CmdText) {
		m.setNotice("texto: no disponible — "+m.remoteTextReason(), noticeWarn)
		return
	}
	m.remoteTextOpen = true
	m.remoteTextInput = ""
	m.remoteTextDirect = false
	m.remoteTextQueue = nil
	m.remoteTextBusy = false
	m.remoteTextGen++
	m.remoteTextDevice = m.remoteDeviceID
}

const maxRemoteTextBytes = 4096
const maxRemoteTextActions = 256

func (m *Model) remoteTextDirectSupported() bool {
	caps := m.liveRemoteCaps()
	return caps != nil && caps.Supported(remote.CmdText) && caps.Supported(remote.CmdTextBackspace) && caps.Supported(remote.CmdTextSubmit)
}

func (m *Model) queueRemoteTextAction(action remoteTextAction) tea.Cmd {
	if len(m.remoteTextQueue) >= maxRemoteTextActions {
		m.setNotice("texto directo: cola llena; espera o cancela", noticeWarn)
		return nil
	}
	m.remoteTextQueue = append(m.remoteTextQueue, action)
	return m.startRemoteTextAction()
}

func (m *Model) startRemoteTextAction() tea.Cmd {
	if m.remoteTextBusy || len(m.remoteTextQueue) == 0 || !m.remoteTextDirect || m.remoteDeviceID != m.remoteTextDevice {
		return nil
	}
	if !m.remoteTextDirectSupported() {
		m.remoteTextQueue = nil
		m.setNotice("texto directo: ya no está disponible para este mando", noticeWarn)
		return nil
	}
	svc, deviceID, proto := m.devicesSvc, m.remoteDeviceID, m.remoteProvider()
	gen, action := m.remoteTextGen, m.remoteTextQueue[0]
	parent, cancel := context.WithCancel(m.remoteParent())
	m.remoteTextCancel = cancel
	m.remoteTextBusy = true
	return func() tea.Msg {
		ctx, done := context.WithTimeout(parent, 5*time.Second)
		defer done()
		err := ctx.Err()
		if err == nil {
			err = svc.SendRemoteTransport(ctx, deviceID, proto, action.cmd, action.arg)
		}
		return remoteTextActionMsg{gen: gen, deviceID: deviceID, err: err}
	}
}

func (m *Model) cancelRemoteTextActions() {
	if m.remoteTextCancel != nil {
		m.remoteTextCancel()
		m.remoteTextCancel = nil
	}
	m.remoteTextGen++
	m.remoteTextBusy = false
	m.remoteTextQueue = nil
	m.remoteTextDirect = false
}

func (m *Model) remoteTextReason() string {
	if m.devicesSvc == nil {
		return "sin servicio de dispositivos (mando autónomo no disponible)"
	}
	if m.remoteDeviceID == "" {
		return "sin dispositivo seleccionado"
	}
	if caps := m.liveRemoteCaps(); caps == nil {
		if m.remoteOpening {
			return "abriendo mando…"
		}
		return "mando no abierto para este dispositivo"
	}
	return "comando text no soportado por este dispositivo"
}

// remoteAppsStart opens app mode and enumerates launchable apps through
// devicesvc.RemoteApps (capability-gated there). Re-pressing refreshes.
func (m *Model) remoteAppsStart() tea.Cmd {
	caps := m.liveRemoteCaps()
	if caps == nil || !caps.Supported(remote.CmdLaunchApp) {
		m.setNotice("apps: no disponible — comando launch_app no soportado por este dispositivo", noticeWarn)
		return nil
	}
	m.cancelRemoteAppWork()
	m.remoteAppScope, m.remoteAppCancel = context.WithCancel(m.remoteParent())
	m.remoteAppMode = true
	m.remoteAppManual = false
	m.remoteAppInput = ""
	m.remoteAppErr = ""
	m.remoteAppGen++
	gen := m.remoteAppGen
	svc := m.devicesSvc
	deviceID := m.remoteDeviceID
	parent, proto := m.remoteAppScope, m.remoteProvider()
	endpoint := m.remoteAppEndpoint()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		defer cancel()
		if ctx.Err() != nil {
			return nil
		}
		apps, err := svc.RemoteAppsFor(ctx, deviceID, proto)
		return remoteAppsMsg{deviceID: deviceID, protocol: proto, endpoint: endpoint, gen: gen, apps: apps, err: err}
	}
}

// remoteTextKey handles keys while a text/app mode captures the keyboard.
// It is consulted BEFORE remoteKey from handleKey, so printable runes
// type text instead of firing shortcuts. esc closes the mode (never the
// overlay); ctrl+c still quits (handled earlier in handleKey).
func (m *Model) remoteTextKey(k tuiKeyMsg, key string) (tea.Model, tea.Cmd) {
	if m.remoteTextInputActive() {
		switch key {
		case "esc":
			m.cancelRemoteTextActions()
			m.remoteTextOpen = false
			m.remoteTextInput = ""
			return m, nil
		case "enter":
			if m.remoteTextDirect {
				return m, m.queueRemoteTextAction(remoteTextAction{cmd: remote.CmdTextSubmit})
			}
			text := m.remoteTextInput
			m.remoteTextOpen = false
			m.remoteTextInput = ""
			if text == "" {
				m.setNotice("texto: vacío, nada enviado", noticeWarn)
				return m, nil
			}
			return m, m.dispatchRemoteCmd(remote.CmdText, text, "texto", "text")
		case "backspace":
			if m.remoteTextDirect {
				return m, m.queueRemoteTextAction(remoteTextAction{cmd: remote.CmdTextBackspace})
			}
			if len(m.remoteTextInput) > 0 {
				m.remoteTextInput = removeLastTextGrapheme(m.remoteTextInput)
			}
			return m, nil
		case "ctrl+u":
			if m.remoteTextDirect {
				m.setNotice("texto directo: borrar todo no está disponible", noticeWarn)
				return m, nil
			}
			m.remoteTextInput = ""
			return m, nil
		case "ctrl+d":
			if !m.remoteTextDirectSupported() {
				m.setNotice("texto directo no disponible; usa edición local y envío por lote", noticeWarn)
				return m, nil
			}
			if m.remoteTextInput != "" || m.remoteTextBusy || len(m.remoteTextQueue) != 0 {
				m.setNotice("activa texto directo antes de escribir", noticeWarn)
				return m, nil
			}
			m.remoteTextDirect = true
			return m, nil
		}
		// Ordinary printable runes append; named keys are ignored.
		// k.Runes carries exactly what the user typed (space included
		// as a rune in v1), independent of key.String() matching.
		for _, r := range k.Runes {
			if !unicode.IsPrint(r) {
				m.setNotice("texto: se rechazó la entrada de control o multilínea", noticeWarn)
				return m, nil
			}
		}
		addition := string(k.Runes)
		if m.remoteTextDirect {
			// Treat one terminal key event as one batch. Bubble Tea may
			// deliver a whole paste in a single Runes slice; enqueueing
			// rune-by-rune could silently send only the prefix that fits.
			if len(k.Runes) > maxRemoteTextActions-len(m.remoteTextQueue) {
				m.setNotice("texto directo: entrada demasiado grande para la cola; no se envió", noticeWarn)
				return m, nil
			}
			var cmds []tea.Cmd
			for _, r := range k.Runes {
				if cmd := m.queueRemoteTextAction(remoteTextAction{cmd: remote.CmdText, arg: string(r)}); cmd != nil {
					cmds = append(cmds, cmd)
				}
			}
			return m, tea.Batch(cmds...)
		}
		if len(m.remoteTextInput)+len(addition) > maxRemoteTextBytes {
			m.setNotice("texto: máximo 4096 bytes", noticeWarn)
			return m, nil
		}
		m.remoteTextInput += addition
		// Digit fast-path: a lone digit also mirrors to CmdDigit when
		// the session supports digits but NOT text (channel surfing
		// without a text surface). With text support the digit is
		// already part of the typed line above.
		if caps := m.liveRemoteCaps(); caps != nil && !caps.Supported(remote.CmdText) && caps.Supported(remote.CmdDigit) &&
			len(k.Runes) == 1 && k.Runes[0] >= '0' && k.Runes[0] <= '9' {
			return m, m.dispatchRemoteCmd(remote.CmdDigit, string(k.Runes[0]), "dígito "+string(k.Runes[0]), "digit")
		}
		return m, nil
	}
	// Manual app-link input: used when the transport advertises
	// launch_app but cannot enumerate installed apps (e.g. Android TV
	// Remote Protocol v2). Accepts a bare package/app id or a URI.
	if m.remoteAppManual {
		switch key {
		case "esc":
			m.remoteAppManual = false
			m.remoteAppInput = ""
			return m, nil
		case "enter":
			link := strings.TrimSpace(m.remoteAppInput)
			m.remoteAppManual = false
			m.remoteAppInput = ""
			if link == "" {
				m.setNotice("app: vacío, nada lanzado", noticeWarn)
				return m, nil
			}
			return m, m.dispatchRemoteCmd(remote.CmdLaunchApp, link, "app "+link, "apps")
		case "backspace":
			if len(m.remoteAppInput) > 0 {
				r := []rune(m.remoteAppInput)
				m.remoteAppInput = string(r[:len(r)-1])
			}
			return m, nil
		case "ctrl+u":
			m.remoteAppInput = ""
			return m, nil
		}
		for _, r := range k.Runes {
			if unicode.IsPrint(r) {
				m.remoteAppInput += string(r)
			}
		}
		return m, nil
	}
	// App mode.
	appStep := 1
	if m.width >= 36 && m.height >= 12 {
		innerWidth := max(20, m.width-6)
		if m.width < 92 && innerWidth > remoteBodyW {
			innerWidth = remoteBodyW
		}
		chrome := 0
		if tb := m.tab(); tb != nil && tb.workspace.mode == workspaceRemote {
			chrome = m.workspaceChromeLineCount(tb)
		}
		content := remoteAppsPageContentHeight(m.width, m.height, chrome, m.width < 92, len(m.remoteAppHeaderLines(m.width)))
		if plan := m.remoteAppsGridGeometry(innerWidth, content, len(m.remoteAppList)); plan.grid {
			appStep = plan.columns
		}
	}
	switch key {
	case "esc":
		m.cancelRemoteAppWork()
		m.remoteAppMode = false
		return m, nil
	case "up", "k":
		// 'k' moves up here (it does not close the overlay in app mode).
		if len(m.remoteAppList) > 0 && m.remoteAppIdx >= appStep {
			m.remoteAppIdx -= appStep
		}
		return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
	case "down", "j":
		if m.remoteAppIdx+appStep < len(m.remoteAppList) {
			m.remoteAppIdx += appStep
		} else if appStep > 1 && m.remoteAppIdx+1 < len(m.remoteAppList) {
			m.remoteAppIdx = len(m.remoteAppList) - 1
		}
		return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
	case "left":
		if appStep > 1 && m.remoteAppIdx > 0 {
			m.remoteAppIdx--
		}
		return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
	case "right":
		if appStep > 1 && m.remoteAppIdx < len(m.remoteAppList)-1 {
			m.remoteAppIdx++
		}
		return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
	case "enter":
		if len(m.remoteAppList) == 0 || m.remoteAppIdx >= len(m.remoteAppList) {
			m.setNotice("apps: lista vacía, nada lanzado", noticeWarn)
			return m, nil
		}
		app := m.remoteAppList[m.remoteAppIdx]
		m.cancelRemoteAppWork()
		m.remoteAppMode = false
		return m, m.dispatchRemoteCmd(remote.CmdLaunchApp, app.ID, "app "+appLabel(app), "apps")
	}
	return m, nil
}

// removeLastTextGrapheme implements local Backspace by the user-perceived
// character. Combining marks, flag pairs and joined emoji stay indivisible.
func removeLastTextGrapheme(value string) string {
	graphemes := uniseg.NewGraphemes(value)
	start := len(value)
	for graphemes.Next() {
		start, _ = graphemes.Positions()
	}
	return value[:start]
}

func appLabel(a remote.App) string {
	if a.Name != "" {
		return a.Name
	}
	return a.ID
}

// remoteDigitStart is the digit fast-path entry used outside text mode:
// keys 0-9 are handled in remoteKey.
func (m *Model) remoteDigitArg(d string) tea.Cmd {
	return m.dispatchRemoteCmd(remote.CmdDigit, d, "dígito "+d, "digit")
}

// closeRemoteModes clears the text/app modes (overlay close, device
// switch via openRemoteForDevice already resets them explicitly).
func (m *Model) closeRemoteModes() {
	m.cancelRemoteAppWork()
	m.cancelRemoteTextActions()
	m.remoteTextOpen = false
	m.remoteTextInput = ""
	m.remoteAppMode = false
	m.remoteAppManual = false
	m.remoteAppInput = ""
	m.remoteTargetOpen = false
	m.remoteTargetList = nil
	m.remoteTargetIdx = 0
	m.remoteTargetErr = ""
	m.remoteTransportOpen = false
	m.remoteTransportList = nil
	m.cancelRemoteWork()
	m.resetPairing()
}

func clampPos(dur, pos time.Duration) time.Duration {
	if pos < 0 {
		return 0
	}
	if dur > 0 && pos > dur {
		return dur
	}
	return pos
}

// seekToPercent seeks to a fraction of duration (remote seek bar clicks).
// Seeking is a streaming operation: it goes through the tab's streaming
// session, never through the remote contract.
func (m *Model) seekToPercent(tb *tab, pct int) tea.Cmd {
	if tb == nil || tb.session == nil {
		return nil
	}
	if !capabilitiesFor(tb).Seek {
		m.setNotice("búsqueda no disponible: el transporte no admite Seek", noticeWarn)
		return nil
	}
	dur := m.duration(tb)
	if dur <= 0 {
		m.setNotice("duración desconocida: no se puede buscar", noticeWarn)
		return nil
	}
	pos := time.Duration(float64(dur) * float64(clamp(pct, 0, 100)) / 100)
	m.requestSeek(tb, pos)
	m.flashSeek()
	return nil
}

// --- keyboard ---------------------------------------------------------------

// remoteKey handles keys while the remote overlay is open. Keys map to
// universal buttons (and thus to remote.Command via SendRemote); nothing
// here falls back to the streaming session. Focus moves with Tab/Shift+Tab
// and Ctrl+arrows; plain arrows are D-pad commands.
func (m *Model) remoteKey(key string) (tea.Model, tea.Cmd) {
	tb := m.tab()
	if key == "esc" || key == "k" {
		// In inline presentation 'k' must not close the overlay (there
		// is none): it only leaves remote focus back to transport, and
		// 'g' (handled in handleKey) hides the inline remote. esc in
		// inline likewise returns focus to transport instead of
		// pretending the full-screen overlay closed.
		if m.showRemoteInline && !m.remoteOpen {
			m.focusArea = focusTransport
			m.closeRemoteModes()
			return m, nil
		}
		m.remoteOpen = false
		m.remoteErr = ""
		m.remoteLast = ""
		m.remoteFlash = ""
		m.closeRemoteModes()
		return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
	}
	// Text/app entry points (generic, caps-gated). 't' is taken by the
	// help-key conflict rule only outside the overlay; inside, 't'
	// opens text mode and 'l' opens the app list. Digits dispatch
	// CmdDigit directly when advertised (channel surf without text).
	if key == "t" {
		m.remoteTextStart()
		return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
	}
	if key == "l" {
		return m, m.remoteAppsStart()
	}
	if key == "ctrl+d" {
		return m, m.disconnectRemote()
	}
	if key == "ctrl+r" {
		delete(m.remoteStopped, remoteRoute{m.remoteDeviceID, m.remoteTransportProto})
		return m.openRemoteTarget(m.remoteDeviceID)
	}
	if key == "b" {
		return m, m.beginPairing("")
	}
	if key == "v" {
		m.remoteTransportsStart()
		return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
	}
	if key == "d" {
		m.remoteTargetsStart()
		return m, tea.Batch(m.remoteVisibleAppIconCmds()...)
	}
	if len(key) == 1 && key[0] >= '0' && key[0] <= '9' {
		if caps := m.liveRemoteCaps(); caps != nil && caps.Supported(remote.CmdDigit) {
			return m, m.remoteDigitArg(key)
		}
		m.setNotice("dígito: no disponible — comando digit no soportado por este dispositivo", noticeWarn)
		return m, nil
	}
	switch key {
	case m.effectiveKey(config.KeyRemoteHome):
		return m, m.activateButton(tb, "home")
	case m.effectiveKey(config.KeyRemotePlay):
		return m, m.activateButton(tb, "playpause")
	case m.effectiveKey(config.KeyRemoteFF):
		return m, m.activateButton(tb, "ff")
	case m.effectiveKey(config.KeyRemoteRewind):
		return m, m.activateButton(tb, "rew")
	case m.effectiveKey(config.KeyRemoteVolUp):
		return m, m.activateButton(tb, "volplus")
	case m.effectiveKey(config.KeyRemoteVolDown):
		return m, m.activateButton(tb, "volminus")
	case m.effectiveKey(config.KeyRemoteMute):
		return m, m.activateButton(tb, "mute")
	case m.effectiveKey(config.KeyRemoteInfo):
		return m, m.activateButton(tb, "info")
	case m.effectiveKey(config.KeyRemoteNext):
		return m, m.activateButton(tb, "next")
	case m.effectiveKey(config.KeyRemoteStop):
		return m, m.activateButton(tb, "stop")
	case m.effectiveKey(config.KeyRemoteReplay):
		return m, m.activateButton(tb, "replay")
	case "=":
		if m.effectiveKey(config.KeyRemoteVolUp) == "+" {
			return m, m.activateButton(tb, "volplus")
		}
	}
	if tb == nil && m.devicesSvc == nil && !m.showRemoteInline {
		m.remoteOpen = false
		return m, nil
	}
	m.ensureRemoteFocus()
	switch key {
	case "a":
		m.toggleRemoteFull()
		mode := "control completo"
		if !m.remoteFull {
			mode = "modo película"
		}
		m.setNotice("mando: "+mode+" (a)", noticeInfo)
		return m, nil
	case "tab":
		m.moveFocus(tb, 1)
		return m, nil
	case "shift+tab":
		m.moveFocus(tb, -1)
		return m, nil
	case "ctrl+left", "ctrl+up", "ctrl+right", "ctrl+down":
		m.moveFocusDirectional(tb, key)
		return m, nil
	case "space", "enter":
		// Enter and Space activate the visibly focused control, matching
		// the on-screen help. Plain arrows remain direct D-pad commands;
		// Tab / Shift+Tab and Ctrl+arrows move focus, including to D-pad OK.
		return m, m.activateFocusedButton(tb)
	case "up":
		return m, m.activateButton(tb, "up")
	case "down":
		return m, m.activateButton(tb, "down")
	case "left":
		return m, m.activateButton(tb, "left")
	case "right":
		return m, m.activateButton(tb, "right")
	case "backspace":
		return m, m.activateButton(tb, "back")
	case "[", "]":
		amt := -60 * time.Second
		if key == "]" {
			amt = 60 * time.Second
		}
		if tb == nil || tb.session == nil {
			m.setNotice("sin sesión de streaming: buscar no disponible", noticeWarn)
			return m, nil
		}
		return m, m.seekCmd(tb, amt)
	}
	return m, nil
}

func (m *Model) moveFocus(tb *tab, delta int) {
	focus := m.focusableButtons(tb)
	if len(focus) == 0 {
		return
	}
	i, ok := indexOf(focus, m.remoteFocus)
	if !ok {
		m.remoteFocus = focus[0].id
		return
	}
	i = (i + delta + len(focus)) % len(focus)
	m.remoteFocus = focus[i].id
}

func (m *Model) moveFocusDirectional(tb *tab, key string) {
	cur, ok := buttonByID(m.remoteFocus)
	if !ok {
		return
	}
	var dr, dc int
	switch key {
	case "ctrl+left":
		dc = -1
	case "ctrl+right":
		dc = 1
	case "ctrl+up":
		dr = -1
	case "ctrl+down":
		dr = 1
	}
	best := remoteButton{}
	bestDist := 1 << 30
	for _, b := range m.focusableButtons(tb) {
		if b.id == cur.id {
			continue
		}
		r, c := b.row-cur.row, b.col-cur.col
		if dr != 0 {
			if (dr < 0 && r >= 0) || (dr > 0 && r <= 0) {
				continue
			}
			if c != 0 && abs(c) > 2 {
				continue
			}
		}
		if dc != 0 {
			if (dc < 0 && c >= 0) || (dc > 0 && c <= 0) {
				continue
			}
			if r != 0 && abs(r) > 2 {
				continue
			}
		}
		d := abs(r)*10 + abs(c)
		if d < bestDist {
			best, bestDist = b, d
		}
	}
	if best.id != "" {
		m.remoteFocus = best.id
	}
}

func (m *Model) activateFocusedButton(tb *tab) tea.Cmd {
	m.ensureRemoteFocus()
	if m.remoteFocus == "" {
		m.remoteFlash = ""
		m.setNotice("no hay controles del mando visibles y disponibles", noticeWarn)
		return nil
	}
	return m.activateButton(tb, m.remoteFocus)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// remoteMouse maps a click (runewise coordinates in the rendered overlay)
// to a button or the seek bar by checking a precomputed hit grid built
// during View. mouseMsg coordinates are cell coordinates.
type remoteHit struct {
	kind   string // "button" | "seek" | "app"
	id     string
	appID  string
	index  int
	x0, x1 int
	y      int
	pct    int
}

// remoteMouseHit is kept for compatibility with older tests/helpers; real
// hit-testing goes through (*remoteLayout).hitAt on the model's own layout.
func (m *Model) remoteMouseHit(x, y int) (remoteHit, bool) {
	l := m.layout()
	if l == nil {
		return remoteHit{}, false
	}
	return l.hitAt(x, y)
}

// handleRemoteMouse is called from Update when either remote is visible.
// Coordinates are resolved against THIS model's layout at its recorded
// origin, so full-screen and embedded remotes (different origins) both work
// and one model's render never overwrites another's geometry.
func (m *Model) handleRemoteMouse(msg tuiMouseMsg) (tea.Model, tea.Cmd) {
	if m.remoteTargetOpen {
		return m, nil
	}
	if msg.Action != tuiMousePress || msg.Button != tuiMouseLeft {
		return m, nil
	}
	tb := m.tab()
	l := m.layout()
	if l == nil {
		return m, nil
	}
	h, ok := l.hitAt(msg.X, msg.Y)
	if !ok {
		return m, nil
	}
	if h.kind == "app" {
		if !m.remoteAppMode || h.index < 0 || h.index >= len(m.remoteAppList) || m.remoteAppList[h.index].ID != h.appID {
			return m, nil
		}
		app := m.remoteAppList[h.index]
		m.remoteAppIdx = h.index
		m.cancelRemoteAppWork()
		m.remoteAppMode = false
		return m, m.dispatchRemoteCmd(remote.CmdLaunchApp, app.ID, "app "+appLabel(app), "apps")
	}
	if h.kind == "seek" {
		// Seeking is streaming-only; without a tab session it is honest
		// about being unavailable instead of pretending.
		if tb == nil || tb.session == nil {
			m.setNotice("sin sesión de streaming: buscar no disponible", noticeWarn)
			return m, nil
		}
		if !capabilitiesFor(tb).Seek {
			return m, nil
		}
		cmd := m.seekToPercent(tb, h.pct)
		if cmd != nil {
			m.flashSeek()
		}
		return m, cmd
	}
	m.remoteFocus = h.id
	if b, okb := buttonByID(h.id); okb && !m.buttonEnabled(tb, b) {
		// Disabled: explain, never fake a press.
		m.remoteFlash = ""
		m.setNotice(fmt.Sprintf("%s: no disponible — %s", b.name, m.buttonDisabledReason(tb, b)), noticeWarn)
		return m, nil
	}
	return m, m.activateButton(tb, h.id)
}

// flashSeek marks the seek control as the last pressed control.
func (m *Model) flashSeek() {
	m.remoteFlash = "seek"
	m.remoteFlashUntil = time.Now().Add(180 * time.Millisecond)
}

// flashExpired clears the pressed flash once its window passes (called on tick).
func (m *Model) flashExpired(now time.Time) {
	if m.remoteFlash != "" && !m.remoteFlashUntil.IsZero() && now.After(m.remoteFlashUntil) {
		m.remoteFlash = ""
	}
}

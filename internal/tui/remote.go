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
	"sync"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
)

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
	{id: "back", label: "↩", name: "Back", cmd: remote.CmdBack, row: 0, col: 0},
	{id: "home", label: "⌂", name: "Home", cmd: remote.CmdHome, row: 0, col: 2},
	{id: "info", label: "i", name: "Info", cmd: remote.CmdInfo, row: 0, col: 4},

	{id: "up", label: "▲", name: "Up", cmd: remote.CmdUp, row: 1, col: 2},
	{id: "left", label: "◀", name: "Left", cmd: remote.CmdLeft, row: 2, col: 1},
	{id: "ok", label: "OK", name: "Select", cmd: remote.CmdOK, row: 2, col: 2},
	{id: "right", label: "▶", name: "Right", cmd: remote.CmdRight, row: 2, col: 3},
	{id: "down", label: "▼", name: "Down", cmd: remote.CmdDown, row: 3, col: 2},

	{id: "prev", label: "|◀◀", name: "Previous", cmd: remote.CmdPrev, row: 4, col: 0},
	{id: "rew", label: "◀◀", name: "Rewind", cmd: remote.CmdRewind, row: 4, col: 1},
	{id: "playpause", label: "▶❚❚", name: "Play / Pause", cmd: remote.CmdPlayPause, row: 4, col: 2},
	{id: "ff", label: "▶▶", name: "Fast-forward", cmd: remote.CmdFastForward, row: 4, col: 3},
	{id: "next", label: "▶▶|", name: "Next", cmd: remote.CmdNext, row: 4, col: 4},

	{id: "stop", label: "■", name: "Stop", cmd: remote.CmdStop, row: 5, col: 0},
	{id: "volminus", label: "−", name: "Volume down", cmd: remote.CmdVolDown, row: 5, col: 1},
	{id: "mute", label: "✕", name: "Mute", cmd: remote.CmdMute, row: 5, col: 2},
	{id: "volplus", label: "+", name: "Volume up", cmd: remote.CmdVolUp, row: 5, col: 3},
	{id: "replay", label: "↺", name: "Replay", cmd: "", row: 5, col: 4}, // no universal command exists for this; stays disabled with its reason
}

func buttonByID(id string) (remoteButton, bool) {
	for _, b := range remoteButtons {
		if b.id == id {
			return b, true
		}
	}
	return remoteButton{}, false
}

// remoteTarget resolves which physical device the overlay controls. It
// comes from the device/service registries (stable physical ID), never
// from the streaming tab's session object. The active tab's device is used
// only as the *selection* hint when it exists and is registered; the
// routing itself keys by physical ID through devicesvc.
func (m *Model) remoteTarget() (deviceID string, dev *device.Device) {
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
	// No streaming tab at all: the overlay can still target a registered
	// device (e.g. opened from the picker). Use the first registered
	// device with a verified remote endpoint if the service has one.
	if m.devicesSvc != nil {
		if id := m.devicesSvc.FirstRemoteDeviceID(); id != "" {
			return id, nil
		}
	}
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
	if m.devicesSvc == nil || m.remoteDeviceID == "" {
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

// buttonEnabled reports whether a button is genuinely honoured right now:
// a live autonomous remote session advertising its command. A disabled
// button must never flash as if pressed (see activateButton).
func (m *Model) buttonEnabled(tb *tab, b remoteButton) bool {
	_ = tb // streaming tab state never gates remote buttons any more
	// Read the live session instead of writing remoteCaps from a render:
	// enablement is revalidated on every call (see liveRemoteCaps).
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
	caps := m.refreshRemoteCaps()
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
	out := make([]remoteButton, 0, len(remoteButtons))
	for _, b := range remoteButtons {
		if m.buttonEnabled(tb, b) {
			out = append(out, b)
		}
	}
	return out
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
	tabID    int    // kept for compatibility; routing no longer uses it
	deviceID string // physical device the command was routed to
	label    string
	err      error
	flash    string // button id acknowledged (for the pressed flash)
}

// openRemoteForDevice is the single shared opening path for every entry
// point (dedicated remote 'k', inline remote 'g', device picker action):
// it targets one physical device by stable ID and opens its autonomous
// remote session through devicesvc. No streaming tab is required or
// created. Switching devices clears the previous device's capabilities
// and connection state immediately, so no button can appear enabled from
// another device's caps and a failed open can never leave stale controls
// looking active; remoteOpenedMsg results are matched against
// remoteDeviceID, so a late response for a superseded device is dropped.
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
	m.resetPairing()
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
	m.remoteTextOpen = false
	m.remoteTextInput = ""
	m.remoteAppList = nil
	m.remoteAppLoaded = false
	m.remoteAppIdx = 0
	m.remoteAppErr = ""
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
	m.remoteOpening = true
	svc := m.devicesSvc
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		var err error
		if protocol != "" {
			_, err = svc.OpenRemoteTransport(ctx, deviceID, protocol)
		} else {
			_, err = svc.OpenRemote(ctx, deviceID)
		}
		return remoteOpenedMsg{deviceID: deviceID, protocol: protocol, err: err}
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

// inlineRemoteTargetID picks the device for the inline remote: the
// currently targeted remote if one is already selected, else the active
// tab's device, else the first registered remote-capable device.
func (m *Model) inlineRemoteTargetID() string {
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
	deviceID := m.remoteDeviceID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := svc.SendRemote(ctx, deviceID, cmd, arg)
		return remoteResultMsg{deviceID: deviceID, label: label, err: err, flash: flash}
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
	m.remoteAppMode = true
	m.remoteAppManual = false
	m.remoteAppInput = ""
	m.remoteAppErr = ""
	m.remoteAppGen++
	gen := m.remoteAppGen
	svc := m.devicesSvc
	deviceID := m.remoteDeviceID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		apps, err := svc.RemoteApps(ctx, deviceID)
		return remoteAppsMsg{deviceID: deviceID, gen: gen, apps: apps, err: err}
	}
}

// remoteTextKey handles keys while a text/app mode captures the keyboard.
// It is consulted BEFORE remoteKey from handleKey, so printable runes
// type text instead of firing shortcuts. esc closes the mode (never the
// overlay); ctrl+c still quits (handled earlier in handleKey).
func (m *Model) remoteTextKey(k tea.KeyMsg, key string) (tea.Model, tea.Cmd) {
	if m.remoteTextInputActive() {
		switch key {
		case "esc":
			m.remoteTextOpen = false
			m.remoteTextInput = ""
			// A held key must not stay logically down when text mode closes.
			if cmd := m.releaseRemoteLongPressNow(); cmd != nil {
				return m, cmd
			}
			return m, nil
		case "enter":
			text := m.remoteTextInput
			m.remoteTextOpen = false
			m.remoteTextInput = ""
			if text == "" {
				m.setNotice("texto: vacío, nada enviado", noticeWarn)
				return m, nil
			}
			return m, m.dispatchRemoteCmd(remote.CmdText, text, "texto", "text")
		case "backspace":
			if len(m.remoteTextInput) > 0 {
				r := []rune(m.remoteTextInput)
				m.remoteTextInput = string(r[:len(r)-1])
			}
			return m, nil
		case "ctrl+u":
			m.remoteTextInput = ""
			return m, nil
		}
		// Ordinary printable runes append; named keys are ignored.
		// k.Runes carries exactly what the user typed (space included
		// as a rune in v1), independent of key.String() matching.
		for _, r := range k.Runes {
			if unicode.IsPrint(r) {
				m.remoteTextInput += string(r)
			}
		}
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
			if cmd := m.releaseRemoteLongPressNow(); cmd != nil {
				return m, cmd
			}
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
	switch key {
	case "esc":
		m.remoteAppMode = false
		if cmd := m.releaseRemoteLongPressNow(); cmd != nil {
			return m, cmd
		}
		return m, nil
	case "up", "k":
		// 'k' moves up here (it does not close the overlay in app mode).
		if len(m.remoteAppList) > 0 && m.remoteAppIdx > 0 {
			m.remoteAppIdx--
		}
		return m, nil
	case "down", "j":
		if m.remoteAppIdx < len(m.remoteAppList)-1 {
			m.remoteAppIdx++
		}
		return m, nil
	case "enter":
		if len(m.remoteAppList) == 0 || m.remoteAppIdx >= len(m.remoteAppList) {
			m.setNotice("apps: lista vacía, nada lanzado", noticeWarn)
			return m, nil
		}
		app := m.remoteAppList[m.remoteAppIdx]
		m.remoteAppMode = false
		return m, m.dispatchRemoteCmd(remote.CmdLaunchApp, app.ID, "app "+appLabel(app), "apps")
	}
	return m, nil
}

func appLabel(a remote.App) string {
	if a.Name != "" {
		return a.Name
	}
	return a.ID
}

// remoteKeyHoldTime is how long a key stays logically pressed before the
// explicit long-press event is sent. It is a UI policy choice: the protocol
// carries only two directions (start/long and end/long) and no duration, so
// the clock decides WHEN the long press is sent. Tests shrink it through
// setRemoteKeyHoldTime.
var remoteKeyHoldTime = 700 * time.Millisecond

// remoteLongPress is the in-flight key lifecycle of the overlay. Only one
// key can be held at a time: starting a new hold releases the previous one
// first, because the protocol needs an end/long for every start/long and a
// stuck key must never survive a new interaction.
type remoteLongPress struct {
	id      string // remoteButton.id, also the stable key identity
	started bool   // start/long already sent
	timer   *time.Timer
}

// remoteLongPressState owns the lifecycle state: at most one held key and
// a generation that invalidates in-flight sends.
type remoteLongPressState struct {
	mu      sync.Mutex
	current *remoteLongPress
	gen     uint64
}

func (m *Model) remoteLongPressState() *remoteLongPressState {
	if m.lpState == nil {
		m.lpState = &remoteLongPressState{}
	}
	return m.lpState
}

// cancelRemoteLongPress drops the hold and stops its timer. It sends
// nothing: a hold that never reached the protocol has no release to send,
// and an interrupted hold is released by flushRemoteLongPress.
func (m *Model) cancelRemoteLongPress() {
	st := m.remoteLongPressState()
	st.mu.Lock()
	lp := st.current
	st.current = nil
	st.gen++
	if lp != nil && lp.timer != nil {
		lp.timer.Stop()
		lp.timer = nil
	}
	st.mu.Unlock()
}

// releaseRemoteLongPress sends end/long for the held key and clears the
// state. Safe to call when nothing is held: a stale finish never fabricates
// a release of a key that was not pressed in this UI session.
func (m *Model) releaseRemoteLongPress(gen uint64, id string) tea.Cmd {
	st := m.remoteLongPressState()
	st.mu.Lock()
	live := st.gen == gen && st.current != nil && st.current.id == id
	if live {
		st.current = nil
	}
	st.mu.Unlock()
	if !live {
		return nil
	}
	return m.sendKeyEventCmdByID(id, remote.KeyActionLongEnd)
}

// releaseRemoteLongPressNow releases whatever is currently held.
func (m *Model) releaseRemoteLongPressNow() tea.Cmd {
	st := m.remoteLongPressState()
	st.mu.Lock()
	lp := st.current
	st.current = nil
	st.gen++
	if lp != nil && lp.timer != nil {
		lp.timer.Stop()
		lp.timer = nil
	}
	st.mu.Unlock()
	if lp == nil {
		return nil
	}
	return m.sendKeyEventCmdByID(lp.id, remote.KeyActionLongEnd)
}

// releaseRemoteLongPressCmd releases one held key now and sends its
// end/long (a quick tap, a focus change or an overlay close). It returns
// nil when nothing was held or the target cannot send the event, so a
// caller never reports success for a release that did not go out.
func (m *Model) releaseRemoteLongPressCmd(id string, action remote.KeyAction) tea.Cmd {
	st := m.remoteLongPressState()
	st.mu.Lock()
	lp := st.current
	if lp != nil && lp.id == id {
		st.current = nil
		st.gen++
		if lp.timer != nil {
			lp.timer.Stop()
			lp.timer = nil
		}
	}
	st.mu.Unlock()
	if lp == nil {
		return nil
	}
	return m.sendKeyEventCmdByID(id, action)
}

// flushRemoteLongPressCmd releases the held key and returns the command
// that delivers its end/long (nil when nothing was held or unsendable).
func (m *Model) flushRemoteLongPressCmd() tea.Cmd {
	return m.releaseRemoteLongPressNow()
}

// beginRemoteLongPress starts holding key id. It is a no-op when the key is
// unavailable now and sends nothing immediately: start/long goes out after
// remoteKeyHoldTime, so a quick release still dispatches a plain tap.
func (m *Model) beginRemoteLongPress(id string) {
	b, ok := buttonByID(id)
	m.debugf("BEGIN id=%s ok=%v enabled=%v open=%v remoteID=%q", id, ok, m.buttonEnabled(m.tab(), b), m.remoteOpen, m.remoteDeviceID)
	if !ok || !m.buttonEnabled(m.tab(), b) {
		return
	}
	// A new hold replaces the previous one: release its key first so the
	// protocol never sees two presses without a release.
	if rel := m.releaseRemoteLongPressNow(); rel != nil {
		rel()
	}
	st := m.remoteLongPressState()
	st.mu.Lock()
	lp := &remoteLongPress{id: id}
	st.current = lp
	gen := st.gen
	st.mu.Unlock()
	lp.timer = time.AfterFunc(remoteKeyHoldTime, func() {
		m.remoteLongPressFire(gen, id)
	})
}

// sendKeyEventNow sends one key-event action directly (no async command),
// so the timer callback can deliver it without a pending command.
func (m *Model) sendKeyEventNow(id string, action remote.KeyAction) error {
	b, ok := buttonByID(id)
	if !ok || m.devicesSvc == nil || m.remoteDeviceID == "" {
		return remote.ErrNotConnected
	}
	cmd := b.cmd
	if b.id == "playpause" {
		exact, ok := m.playPauseCommand(m.tab())
		if !ok {
			return remote.ErrUnsupported
		}
		cmd = exact
	}
	if caps := m.liveRemoteCaps(); caps == nil || !caps.Supported(cmd) {
		return remote.ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return m.sendKeyEvent(ctx, m.remoteDeviceID, cmd, action)
}

// remoteLongPressFire sends start/long exactly once and marks it as sent so
// the matching end/long is only sent when it was really pressed.
func (m *Model) remoteLongPressFire(gen uint64, id string) {
	st := m.remoteLongPressState()
	st.mu.Lock()
	lp := st.current
	live := st.gen == gen && lp != nil && lp.id == id
	if live {
		lp.started = true
	}
	st.mu.Unlock()
	if !live {
		return
	}
	// Send synchronously here: the timer callback has no UI command to
	// batch, and the release path reads the same state, so a start that is
	// still pending never loses its key-up.
	if err := m.sendKeyEventNow(id, remote.KeyActionLongStart); err != nil {
		m.setNotice(fmt.Sprintf("mando: no se pudo enviar inicio largo: %v", err), noticeWarn)
	}
}

// remoteLongPressSent reports whether start/long went out for id.
func (m *Model) remoteLongPressSent(id string) bool {
	st := m.remoteLongPressState()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.current != nil && st.current.id == id && st.current.started
}

// sendKeyEventCmdByID sends one key-event action (short/long start/long
// end) for a button id through the device service, exactly like a normal
// button press but with an explicit press lifecycle. It returns nil when
// the target is not usable or the command is not advertised, so the caller
// drops the hold instead of releasing a key that was never pressed.
func (m *Model) sendKeyEventCmdByID(id string, action remote.KeyAction) tea.Cmd {
	b, ok := buttonByID(id)
	if !ok || m.devicesSvc == nil || m.remoteDeviceID == "" {
		return nil
	}
	cmd := b.cmd
	if b.id == "playpause" {
		// The lifecycle applies to one key identity: the combined
		// play/pause button is resolved exactly like a normal press.
		if exact, ok := m.playPauseCommand(m.tab()); ok {
			cmd = exact
		} else {
			return nil
		}
	}
	if caps := m.liveRemoteCaps(); caps == nil || !caps.Supported(cmd) {
		return nil
	}
	deviceID := m.remoteDeviceID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := m.sendKeyEvent(ctx, deviceID, cmd, action)
		return remoteResultMsg{deviceID: deviceID, label: b.name, err: err, flash: id}
	}
}

// sendKeyEvent routes one key event through the live remote session. The
// press lifecycle is a property of the session (KeyEventSession), not of
// the device service, so it is applied directly to the targeted session
// instead of being re-derived from its caps.
func (m *Model) sendKeyEvent(ctx context.Context, deviceID string, cmd remote.Command, action remote.KeyAction) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	sess := m.remoteSessionForRemoteTarget()
	if sess == nil {
		return &remote.KindError{Kind: "not_connected", Protocol: "",
			Err: fmt.Errorf("%w: sin sesión remota para %s", remote.ErrNotConnected, deviceID)}
	}
	if sess.DeviceID() != deviceID {
		return &remote.KindError{Kind: "invalid", Protocol: sess.Protocol(),
			Err: fmt.Errorf("%w: enrutado incorrecto (sesión %s para %s)", remote.ErrInvalid, sess.DeviceID(), deviceID)}
	}
	if !sess.State().Usable() {
		return &remote.KindError{Kind: "not_connected", Protocol: sess.Protocol(),
			Err: fmt.Errorf("%w: sesión %s en estado %s", remote.ErrNotConnected, deviceID, sess.State())}
	}
	if !sess.Caps().Supported(cmd) {
		return remote.Unsupported(sess.Protocol(), cmd)
	}
	if ks, ok := sess.(remote.KeyEventSession); ok {
		return ks.SendKeyEvent(ctx, cmd, action)
	}
	// A session that cannot express press/release must not be treated as
	// a long-press device: report unsupported rather than sending a short
	// tap in place of a long press.
	return remote.Unsupported(sess.Protocol(), cmd)
}

// remoteSessionForRemoteTarget returns the live remote session the overlay
// targets, if any.
func (m *Model) remoteSessionForRemoteTarget() remote.Session {
	if m.devicesSvc == nil || m.remoteDeviceID == "" {
		return nil
	}
	sess, ok := m.devicesSvc.RemoteSession(m.remoteDeviceID)
	if !ok || sess == nil {
		return nil
	}
	return sess
}

// flushRemoteLongPressCmd releases the held key and returns the command
// that delivers its end/long. Callers must run the returned command so the
// release is not lost. Called on every event that ends the interaction
// (overlay close, focus change, device switch, tab close, remote shutdown).
func (m *Model) flushRemoteLongPress() tea.Cmd {
	return m.releaseRemoteLongPressNow()
}

// remoteDigitArg is the digit fast-path entry used outside text mode:
// keys 0-9 are handled in remoteKey.
func (m *Model) remoteDigitArg(d string) tea.Cmd {
	return m.dispatchRemoteCmd(remote.CmdDigit, d, "dígito "+d, "digit")
}

// closeRemoteModes clears the text/app modes (overlay close, device
// switch via openRemoteForDevice already resets them explicitly).
func (m *Model) closeRemoteModes() {
	m.remoteTextOpen = false
	m.remoteTextInput = ""
	m.remoteAppMode = false
	m.remoteAppManual = false
	m.remoteAppInput = ""
	m.remoteTransportOpen = false
	m.remoteTransportList = nil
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
	dur := m.duration(tb)
	if dur <= 0 {
		m.setNotice("duración desconocida: no se puede buscar", noticeWarn)
		return nil
	}
	pos := time.Duration(float64(dur) * float64(clamp(pct, 0, 100)) / 100)
	tb.state.Position = pos
	sess := tb.session
	return m.opCmd(tb, "seek", func(ctx context.Context) error { return sess.Seek(ctx, pos) })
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
		release := m.flushRemoteLongPress()
		m.closeRemoteModes()
		if release != nil {
			return m, release
		}
		return m, nil
	}
	// Text/app entry points (generic, caps-gated). 't' is taken by the
	// help-key conflict rule only outside the overlay; inside, 't'
	// opens text mode and 'l' opens the app list. Digits dispatch
	// CmdDigit directly when advertised (channel surf without text).
	if key == "t" {
		m.remoteTextStart()
		return m, nil
	}
	if key == "l" {
		return m, m.remoteAppsStart()
	}
	if key == "b" {
		return m, m.beginPairing("")
	}
	if key == "v" {
		m.remoteTransportsStart()
		return m, nil
	}
	if len(key) == 1 && key[0] >= '0' && key[0] <= '9' {
		if caps := m.liveRemoteCaps(); caps != nil && caps.Supported(remote.CmdDigit) {
			return m, m.remoteDigitArg(key)
		}
		m.setNotice("dígito: no disponible — comando digit no soportado por este dispositivo", noticeWarn)
		return m, nil
	}
	if tb == nil && m.devicesSvc == nil && !m.showRemoteInline {
		m.remoteOpen = false
		return m, nil
	}
	m.ensureRemoteFocus()
	// Focus movement releases a held key first: a key that is still down
	// must not survive the focus change (the release command is returned
	// so the end/long is actually delivered).
	switch key {
	case "tab":
		return m, m.moveFocusAndRelease(tb, 1)
	case "shift+tab":
		return m, m.moveFocusAndRelease(tb, -1)
	case "ctrl+left", "ctrl+up", "ctrl+right", "ctrl+down":
		if cmd := m.moveFocusAndReleaseDirectional(tb, key); cmd != nil {
			return m, cmd
		}
		return m, nil
	}
	// Every activation goes through the long-press controller: a press
	// shorter than remoteKeyHoldTime releases as a short tap, a longer
	// one sends start/long and the key-up sends end/long. A key that is
	// not a real press (no session / command not advertised) reports its
	// unsupported reason and never fabricates a press.
	return m, m.pressButton(tb, key)
}

// pressButton maps a key to its button and runs the long-press lifecycle:
// the key press is armed and released as soon as it happens, so a held key
// sends start/long after remoteKeyHoldTime and key-up sends end/long, while
// a quick tap sends exactly one short event. An unsupported activation
// reports its reason and sends nothing.
func (m *Model) pressButton(tb *tab, key string) tea.Cmd {
	b, ok := buttonForKey(key)
	if !ok {
		return nil
	}
	if !m.buttonEnabled(tb, b) {
		m.remoteFlash = ""
		m.setNotice(fmt.Sprintf("%s: no disponible — %s", b.name, m.buttonDisabledReason(tb, b)), noticeWarn)
		return nil
	}
	if _, ok := m.remoteSessionForRemoteTarget().(remote.KeyEventSession); !ok {
		m.setNotice(fmt.Sprintf("%s: no disponible — el receptor no soporta eventos de tecla", b.name), noticeWarn)
		return nil
	}
	// Key-down: arm the hold for this key identity. Nothing is sent yet, so
	// a key that is released before the hold does not become a long press.
	m.beginRemoteLongPress(b.id)
	// Key-up: release, which turns a quick tap into a short press and
	// sends end/long for a key that is still logically down. The release
	// error is surfaced instead of being dropped.
	if cmd := m.releaseRemoteLongPressCmd(b.id, remote.KeyActionShort); cmd != nil {
		return cmd
	}
	m.flashRemote(b.id)
	return nil
}

// buttonForKey maps a remote key to its button; focus is not a command.
func buttonForKey(key string) (remoteButton, bool) {
	switch key {
	case " ":
		return remoteButtonsByID("playpause")
	case "enter":
		return remoteButtonsByID("ok")
	case "up":
		return remoteButtonsByID("up")
	case "down":
		return remoteButtonsByID("down")
	case "left":
		return remoteButtonsByID("left")
	case "right":
		return remoteButtonsByID("right")
	case "backspace":
		return remoteButtonsByID("back")
	case "h":
		return remoteButtonsByID("home")
	case "p":
		return remoteButtonsByID("playpause")
	case "f":
		return remoteButtonsByID("ff")
	case "r":
		return remoteButtonsByID("rew")
	case "+":
		return remoteButtonsByID("volplus")
	case "=":
		return remoteButtonsByID("volplus")
	case "-":
		return remoteButtonsByID("volminus")
	case "m":
		return remoteButtonsByID("mute")
	case "i":
		return remoteButtonsByID("info")
	case "n":
		return remoteButtonsByID("next")
	case "s":
		return remoteButtonsByID("stop")
	}
	return remoteButton{}, false
}

func remoteButtonsByID(id string) (remoteButton, bool) { return buttonByID(id) }

// moveFocusAndRelease moves focus and releases a held key in one step:
// a key that is still down must not survive a focus change. Returns the
// command that delivers the release (nil when nothing was held).
func (m *Model) moveFocusAndRelease(tb *tab, delta int) tea.Cmd {
	release := m.flushRemoteLongPress()
	m.moveFocus(tb, delta)
	return release
}

// moveFocusAndReleaseDirectional is the Ctrl+arrow variant.
func (m *Model) moveFocusAndReleaseDirectional(tb *tab, key string) tea.Cmd {
	release := m.flushRemoteLongPress()
	m.moveFocusDirectional(tb, key)
	return release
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
	for _, b := range remoteButtons {
		if b.id == cur.id || !m.buttonEnabled(tb, b) {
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
	kind   string // "button" | "seek"
	id     string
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
func (m *Model) handleRemoteMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if !(msg.Action == tea.MouseActionPress) {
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

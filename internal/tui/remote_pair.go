package tui

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/remote"
)

// Generic pairing sub-mode.
//
// Pairing is deliberately separate from Connect and from credentials:
//   - the adapter declares its own inputs via devicesvc.PairFields
//     (remote.PairField); this UI has no manufacturer conditionals;
//   - secret inputs (e.g. an ADB pairing code) are masked on screen, kept
//     only in transient model memory while the form is open, cleared after
//     submit/cancel/device switch, and never logged, persisted or placed in
//     an error string;
//   - submitting calls devicesvc.PairRemoteWithInput asynchronously; the
//     result is matched by device ID + generation so a cancelled or
//     superseded attempt cannot act on the current device;
//   - on success the normal OpenRemote path runs next (authentication
//     stays a separate step); on failure a new explicit attempt is required.

type remotePairedMsg struct {
	deviceID string
	gen      int
	err      error
}

type remotePairStartedMsg struct {
	deviceID   string
	gen        int
	protocol   string
	initialErr string
	fields     []remote.PairField
	session    remote.PairSession
	err        error
}

const remotePairTimeout = 30 * time.Second

// resetPairing cancels any in-flight pairing attempt and drops all
// transient inputs (including secret values) and form state.
func (m *Model) resetPairing() {
	if m.remotePairCancel != nil {
		m.remotePairCancel()
		m.remotePairCancel = nil
	}
	if m.remotePairLive != nil {
		_ = m.remotePairLive.Close()
		m.remotePairLive = nil
	}
	m.remotePairDeadline = time.Time{}
	m.remotePairEndpoint = device.Endpoint{}
	m.remotePairGen++
	m.remotePairOpen = false
	m.remotePairFields = nil
	m.remotePairValues = nil
	m.remotePairIdx = 0
	m.remotePairBusy = false
	m.remotePairErr = ""
	m.remotePairStarting = false
	m.remotePairProtocol = ""
}

// beginPairing asks devicesvc for the current target's pairing fields and
// opens the form. A protocol with no pairing capability yields an honest
// notice and no form. initialErr is shown above the form (e.g. the
// ErrAuthRequired reason that triggered it).
func (m *Model) beginPairing(initialErr string) tea.Cmd {
	if m.devicesSvc == nil || m.remoteDeviceID == "" {
		m.setNotice("emparejar: no disponible — sin dispositivo remoto seleccionado", noticeWarn)
		return nil
	}
	if m.remotePairStarting || m.remoteOpening {
		return nil
	}
	proto := m.remoteTransportProto
	if proto == "" {
		proto, _ = m.devicesSvc.PreferredRemoteProtocol(m.remoteDeviceID)
	}
	endpoint, ok := m.verifiedPairEndpoint(proto)
	if !ok {
		m.remoteErr = "Destino sin verificar. Ctrl+R para verificar antes de emparejar."
		return nil
	}
	m.resetPairing()
	m.remoteTransportProto = proto
	m.remotePairEndpoint = endpoint
	// Bump the generation after reset so a superseded asynchronous start
	// result can never open a stale pairing form.
	m.remotePairStarting = true
	m.remotePairProtocol = proto
	gen := m.remotePairGen
	svc := m.devicesSvc
	deviceID := m.remoteDeviceID
	parent := m.ctx
	if parent == nil {
		parent = context.Background()
	}
	m.remotePairDeadline = time.Now().Add(remotePairTimeout)
	ctx, cancel := context.WithDeadline(parent, m.remotePairDeadline)
	m.remotePairCancel = cancel
	m.setNotice("emparejar: iniciando solicitud…", noticeInfo)
	return func() tea.Msg {
		defer cancel()
		ps, fields, err := svc.StartPairSessionAt(ctx, deviceID, proto, endpoint)
		res := remotePairStartedMsg{
			deviceID: deviceID, gen: gen, protocol: proto,
			initialErr: initialErr, fields: fields, session: ps, err: err,
		}
		if err != nil && errors.Is(err, remote.ErrUnsupported) {
			// Connector uses the classic PairFields + PairRemoteWithInput
			// flow (no interactive start handshake).
			f, ferr := svc.PairFieldsFor(deviceID, proto)
			res.session = nil
			res.fields = f
			res.err = ferr
		}
		if ctx.Err() != nil {
			res.err = ctx.Err()
		}
		return res
	}
}

func (m *Model) handleRemotePairStarted(msg remotePairStartedMsg) (tea.Model, tea.Cmd) {
	if msg.deviceID != m.remoteDeviceID || msg.gen != m.remotePairGen || msg.protocol != m.remotePairProtocol || !m.remotePairStarting {
		if msg.session != nil {
			_ = msg.session.Close()
		}
		return m, nil
	}
	m.remotePairStarting = false
	m.remotePairDeadline = time.Time{}
	if msg.err != nil {
		if msg.session != nil {
			_ = msg.session.Close()
		}
		m.remotePairCancel = nil
		m.remotePairProtocol = ""
		m.remoteErr = pairError(msg.err)
		return m, nil
	}
	m.remotePairDeadline = time.Now().Add(2 * time.Minute)
	m.remotePairOpen = true
	m.remotePairFields = msg.fields
	m.remotePairValues = make([]string, len(msg.fields))
	for i, f := range msg.fields {
		if !f.Secret {
			m.remotePairValues[i] = f.Default
		}
	}
	m.remotePairIdx = 0
	m.remotePairErr = msg.initialErr
	m.remotePairLive = msg.session
	m.remotePairProtocol = msg.protocol
	return m, nil
}

func (m *Model) remotePairFieldLabel(f remote.PairField) string {
	if f.Label != "" {
		return f.Label
	}
	return f.ID
}

func (m *Model) submitPairing() tea.Cmd {
	if m.remotePairBusy || !m.remotePairOpen {
		return nil
	}
	endpoint, ok := m.verifiedPairEndpoint(m.remotePairProtocol)
	if !ok || endpoint != m.remotePairEndpoint {
		m.resetPairing()
		m.remoteErr = "Destino cambiado. Vuelve a verificarlo."
		return nil
	}
	input := make(map[string]string, len(m.remotePairFields))
	for i, f := range m.remotePairFields {
		v := m.remotePairValues[i]
		if f.Required && strings.TrimSpace(v) == "" {
			m.remotePairErr = "completa: " + m.remotePairFieldLabel(f)
			return nil
		}
		if v != "" {
			input[f.ID] = v
		}
	}
	// Secret fields are cleared as soon as the request is captured: a
	// failed attempt must re-enter the transient code, and it never sits
	// in model state waiting for the user to leave the form.
	for i, f := range m.remotePairFields {
		if f.Secret {
			m.remotePairValues[i] = ""
		}
	}
	m.remotePairBusy = true
	m.remotePairErr = ""
	svc := m.devicesSvc
	deviceID := m.remoteDeviceID
	gen := m.remotePairGen
	parent := m.ctx
	if parent == nil {
		parent = context.Background()
	}
	m.remotePairDeadline = time.Now().Add(remotePairTimeout)
	ctx, cancel := context.WithDeadline(parent, m.remotePairDeadline)
	m.remotePairCancel = cancel
	live := m.remotePairLive
	m.remotePairLive = nil // Finish/Close owns the session from here
	proto := m.remotePairProtocol
	return func() tea.Msg {
		defer cancel()
		var err error
		if ctx.Err() != nil {
			if live != nil {
				_ = live.Close()
			}
			err = ctx.Err()
		} else if live != nil {
			err = live.Finish(ctx, input)
		} else {
			err = svc.PairRemoteWithInputAt(ctx, deviceID, proto, endpoint, input)
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return remotePairedMsg{deviceID: deviceID, gen: gen, err: err}
	}
}

func (m *Model) remotePairKey(k tea.KeyMsg, key string) (tea.Model, tea.Cmd) {
	if m.remotePairBusy {
		if key == "esc" {
			m.resetPairing()
		}
		return m, nil
	}
	n := len(m.remotePairFields)
	switch key {
	case "esc":
		m.resetPairing()
		return m, nil
	case "tab", "down":
		if n > 0 {
			m.remotePairIdx = (m.remotePairIdx + 1) % n
		}
		return m, nil
	case "shift+tab", "up":
		if n > 0 {
			m.remotePairIdx = (m.remotePairIdx + n - 1) % n
		}
		return m, nil
	case "enter":
		return m, m.submitPairing()
	case "backspace":
		if n > 0 && m.remotePairIdx < n {
			r := []rune(m.remotePairValues[m.remotePairIdx])
			if len(r) > 0 {
				m.remotePairValues[m.remotePairIdx] = string(r[:len(r)-1])
			}
		}
		return m, nil
	case "ctrl+u":
		if n > 0 && m.remotePairIdx < n {
			m.remotePairValues[m.remotePairIdx] = ""
		}
		return m, nil
	}
	if n > 0 && m.remotePairIdx < n {
		for _, r := range k.Runes {
			if unicode.IsPrint(r) {
				m.remotePairValues[m.remotePairIdx] += string(r)
			}
		}
	}
	return m, nil
}

func (m *Model) handleRemotePaired(msg remotePairedMsg) (tea.Model, tea.Cmd) {
	if msg.deviceID != m.remoteDeviceID || msg.gen != m.remotePairGen || !m.remotePairOpen {
		return m, nil
	}
	m.remotePairBusy = false
	m.remotePairCancel = nil
	if msg.err != nil {
		m.resetPairing()
		m.remoteErr = pairError(msg.err)
		return m, nil
	}
	// Pairing succeeded: drop the transient form and reconnect through the
	// ordinary OpenRemote path for the transport that was paired.
	proto := m.remotePairProtocol
	endpoint, ok := m.verifiedPairEndpoint(proto)
	if !ok || endpoint != m.remotePairEndpoint {
		m.resetPairing()
		m.remoteErr = "Destino cambiado. Vuelve a verificarlo."
		return m, nil
	}
	delete(m.remoteStopped, remoteRoute{msg.deviceID, proto})
	m.resetPairing()
	if proto != "" {
		return m.openRemoteForDeviceProto(msg.deviceID, proto)
	}
	return m.openRemoteForDevice(msg.deviceID)
}

// remotePairView renders the pairing form above the remote shell. Secret
// values are always masked (fixed-width mask, no length leak) and the
// accent never reveals content.
func (m *Model) remotePairView() string {
	if !m.remotePairOpen {
		return ""
	}
	var b strings.Builder
	sep := " · "
	if m.isASCII() {
		sep = " - "
	}
	b.WriteString("\n" + infoStyle.Render("emparejar"))
	if m.remotePairErr != "" {
		b.WriteString(errorStyle.Render(" ! " + m.remotePairErr))
	}
	b.WriteString("\n")
	if len(m.remotePairFields) == 0 {
		if m.remotePairBusy {
			msg := "esperando aprobación en la TV…"
			if m.isASCII() {
				msg = "esperando aprobacion en la TV..."
			}
			b.WriteString(mutedStyle.Render(msg))
		} else {
			msg := "pulsa enter para iniciar el emparejamiento (acepta en la TV)"
			if m.isASCII() {
				msg = "pulsa enter para iniciar el emparejamiento (acepta en la TV)"
			}
			b.WriteString(mutedStyle.Render(msg) + "\n")
			b.WriteString(mutedStyle.Render("enter emparejar" + sep + "esc cancelar"))
		}
		return b.String()
	}
	for i, f := range m.remotePairFields {
		marker := "  "
		if i == m.remotePairIdx {
			marker = "> "
			if !m.isASCII() {
				marker = "▶ "
			}
		}
		val := m.remotePairValues[i]
		if f.Secret && val != "" {
			if m.isASCII() {
				val = "******"
			} else {
				val = "••••••"
			}
		}
		if val == "" {
			val = "_"
		}
		label := m.remotePairFieldLabel(f)
		if f.Required {
			label += " *"
		}
		line := marker + label + ": " + val
		if i == m.remotePairIdx && !m.remotePairBusy {
			line += "_"
		}
		if i == m.remotePairIdx {
			b.WriteString(btnFocus.Render(line))
		} else {
			b.WriteString(mutedStyle.Render(line))
		}
		b.WriteString("\n")
	}
	if m.remotePairBusy {
		msg := "emparejando… (esc cancelar)"
		if m.isASCII() {
			msg = "emparejando... (esc cancelar)"
		}
		b.WriteString(mutedStyle.Render(msg))
		return b.String()
	}
	hint := "tab/↑↓ campo" + sep + "enter emparejar" + sep + "esc cancelar"
	if m.isASCII() {
		hint = "tab/arriba-abajo campo" + sep + "enter emparejar" + sep + "esc cancelar"
	}
	b.WriteString(mutedStyle.Render(hint))
	return b.String()
}

func (m *Model) verifiedPairEndpoint(protocol string) (device.Endpoint, bool) {
	if m.devicesSvc != nil && protocol != "" {
		list, _ := m.devicesSvc.RemoteTransports(m.remoteDeviceID)
		for _, t := range list {
			if t.Protocol == protocol && t.Verified && t.Endpoint.Host != "" {
				return t.Endpoint, true
			}
		}
	}
	return device.Endpoint{}, false
}

// Pairing errors may include adapter input. Never echo their raw text.
func pairError(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "Tiempo de emparejamiento agotado. b reintentar."
	case errors.Is(err, remote.ErrUnsupported):
		return "Este transporte no admite emparejamiento."
	case errors.Is(err, remote.ErrInvalid):
		return "Destino o datos no válidos. Verifica el dispositivo."
	default:
		return "Emparejamiento fallido. Comprueba la autorización y pulsa b."
	}
}

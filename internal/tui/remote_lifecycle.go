package tui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leonisauro/castui/internal/remote"
)

const remoteOpenTimeout = 8 * time.Second

type remoteRoute struct{ deviceID, protocol string }

func (m *Model) remoteParent() context.Context {
	if m.remoteScope != nil {
		return m.remoteScope
	}
	if m.ctx != nil {
		return m.ctx
	}
	return context.Background()
}

// Invalidate even A → B → A results. Leaving the view cancels requests,
// never an already established session owned by the device service.
func (m *Model) cancelRemoteWork() {
	m.cancelRemoteAppWork()
	if m.remoteCancel != nil {
		m.remoteCancel()
	}
	m.remoteScope = nil
	m.remoteCancel = nil
	m.remoteGen++
	m.remoteAppGen++
	m.remoteOpening = false
	m.remoteDeadline = time.Time{}
}

func (m *Model) cancelRemoteAppWork() {
	if m.remoteAppCancel != nil {
		m.remoteAppCancel()
	}
	m.remoteAppCancel = nil
	m.remoteAppScope = nil
}

func (m *Model) disconnectRemote() tea.Cmd {
	id, proto := m.remoteDeviceID, m.remoteTransportProto
	m.closeRemoteModes()
	m.remoteCaps = nil
	m.remoteLast = ""
	m.remoteFocus = ""
	m.remoteErr = ""
	if m.devicesSvc == nil || id == "" || proto == "" {
		return nil
	}
	if m.remoteStopped == nil {
		m.remoteStopped = make(map[remoteRoute]bool)
	}
	m.remoteStopped[remoteRoute{id, proto}] = true
	sess := m.devicesSvc.DetachRemoteTransport(id, proto)
	if sess == nil {
		return nil
	}
	gen := m.remoteGen
	return func() tea.Msg {
		if err := sess.Close(); err != nil {
			return remoteResultMsg{deviceID: id, gen: gen, err: errors.New("error al cerrar el mando")}
		}
		return nil
	}
}

func (m *Model) expireRemoteWork(now time.Time) {
	if m.remoteOpening && !m.remoteDeadline.IsZero() && !now.Before(m.remoteDeadline) {
		m.cancelRemoteWork()
		m.remoteErr = "Tiempo de conexión agotado. Ctrl+R reintentar."
	}
	if !m.remotePairDeadline.IsZero() && !now.Before(m.remotePairDeadline) {
		m.resetPairing()
		m.remoteErr = "Tiempo de emparejamiento agotado. b reintentar."
	}
}

func (m *Model) remoteStatusLine() string {
	switch {
	case m.remotePairStarting || m.remotePairBusy:
		return "Emparejando - esc cancelar"
	case m.remotePairOpen:
		return "Emparejamiento - esc cancelar"
	case m.remoteErr != "" && m.liveRemoteCaps() == nil:
		return m.remoteErr
	case m.remoteOpening:
		return "Conectando - ctrl+d cancelar"
	case m.liveRemoteCaps() != nil:
		return "Conectado - ctrl+d desconectar"
	case m.remoteDeviceID == "":
		return "Sin destino - d elegir"
	default:
		return "Desconectado - ctrl+r reintentar - b emparejar"
	}
}

func remoteOpenError(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "Tiempo de conexión agotado. Ctrl+R reintentar."
	case errors.Is(err, context.Canceled):
		return "Conexión cancelada. Ctrl+R reintentar."
	case errors.Is(err, remote.ErrAuthRequired):
		return "Autorización requerida. Pulsa b para emparejar."
	case errors.Is(err, remote.ErrInvalid):
		return "Identidad o transporte no válido. Revisa el destino."
	case errors.Is(err, remote.ErrUnsupported):
		return "Mando no disponible en este transporte."
	default:
		return "No se pudo conectar el mando. Ctrl+R reintentar."
	}
}

package tui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/streaming"
)

// One unsent intent per tab. Keep it distinct from receiver observations.
// A new intent may replace one in flight but cannot run concurrently.
type seekPlan struct {
	target    time.Duration
	due, sent time.Time
	url       string
	mediaID   int
	drag      *mainSeekGeom
}
type seekReply struct {
	id    int
	plan  *seekPlan
	state streaming.State
	err   error
}

func (m *Model) clockNow() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

func (tb *tab) cancelSeek() {
	if tb.seekCancel != nil {
		tb.seekCancel()
	}
	tb.seekCancel = nil
	tb.seek = nil
	tb.seekEntry = false
	tb.seekText = ""
}

func (tb *tab) acceptSample(st streaming.State) bool {
	if tb.loadGeneration != 0 && st.LoadGeneration != tb.loadGeneration {
		return false
	}
	if !st.UpdatedAt.IsZero() && !tb.observed.UpdatedAt.IsZero() && st.UpdatedAt.Before(tb.observed.UpdatedAt) {
		return false
	}
	observed := st
	if st.PositionProjected {
		observed.Position = st.ObservedPosition
		observed.PositionProjected = false
		observed.Stale = false
	} else {
		observed.ObservedPosition = observed.Position
	}
	if st.MediaSessionID != 0 && tb.observed.MediaSessionID != 0 && st.MediaSessionID != tb.observed.MediaSessionID {
		tb.cancelSeek()
	}
	tb.observed = observed
	tb.state = st
	if st.PlayerState == "IDLE" {
		tb.cancelSeek()
	}
	return true
}

// observedState returns only receiver data. During model construction and in
// legacy fixtures the first raw snapshot may already be in state; never use a
// projected display value as that fallback.
func (tb *tab) observedState() streaming.State {
	if tb.observed.UpdatedAt.IsZero() && !tb.state.PositionProjected {
		tb.observed = tb.state
		tb.observed.ObservedPosition = tb.state.Position
	}
	return tb.observed
}

func (m *Model) requestSeek(tb *tab, pos time.Duration) {
	if tb == nil || tb.session == nil || tb.advancing || !capabilitiesFor(tb).Seek {
		m.setNotice("Búsqueda no disponible en este transporte", noticeWarn)
		return
	}
	if tb.mediaURL != "" || tb.dev.Kind == device.KindRoku {
		owner, ok := tb.session.(OwnershipReporter)
		if !ok || !owner.OwnsPlayback() {
			m.setNotice("El medio activo no pertenece a esta sesión", noticeWarn)
			return
		}
	}
	st := tb.observedState()
	if st.PlayerState != "PLAYING" && st.PlayerState != "PAUSED" && st.PlayerState != "BUFFERING" {
		m.setNotice("Sin reproducción activa", noticeWarn)
		return
	}
	if pos < 0 {
		pos = 0
	}
	if dur := m.duration(tb); dur > 0 {
		pos = min(pos, dur)
	}
	if tb.dev.Kind == device.KindRoku {
		if st.PositionUnknown || st.Stale {
			m.setNotice("Roku: esperando posición", noticeWarn)
			return
		}
		delta := pos - st.Position
		quantized := delta.Round(10 * time.Second)
		if delta != 0 && quantized == 0 {
			m.setNotice("Roku: el ajuste mínimo aproximado es 10 s", noticeInfo)
			return
		}
		pos = st.Position + quantized
		if pos < 0 {
			pos = 0
		}
		if dur := m.duration(tb); dur > 0 {
			pos = min(pos, dur)
		}
	}
	tb.seek = &seekPlan{target: pos, due: m.clockNow().Add(220 * time.Millisecond), url: tb.mediaURL, mediaID: tb.state.MediaSessionID}
}

func (m *Model) seekCmd(tb *tab, delta time.Duration) tea.Cmd {
	if tb == nil {
		return nil
	}
	pos := tb.observedState().Position
	if tb.seek != nil {
		pos = tb.seek.target
	} else if st := tb.observedState(); st.PositionUnknown || st.Stale {
		m.setNotice("Esperando posición del receptor", noticeWarn)
		return nil
	}
	m.requestSeek(tb, pos+delta)
	return nil
}

func (m *Model) advanceSeek(tb *tab, now time.Time) tea.Cmd {
	p := tb.seek
	if p == nil || p.drag != nil || tb.seekFlight != nil {
		return nil
	}
	st := tb.observedState()
	if tb.mediaURL != p.url || tb.advancing || tb.session == nil || !tb.connected || !capabilitiesFor(tb).Seek || (p.mediaID != 0 && st.MediaSessionID != p.mediaID) || !isActiveState(st.PlayerState) {
		tb.cancelSeek()
		return nil
	}
	if !p.sent.IsZero() {
		tolerance := 2 * time.Second
		if tb.dev.Kind == device.KindRoku {
			tolerance = 5 * time.Second
		}
		if !st.PositionUnknown && !tb.state.Stale && st.UpdatedAt.After(p.sent) && st.Position >= p.target-tolerance && st.Position <= p.target+tolerance {
			tb.seek = nil
		} else if now.Sub(p.sent) > 6*time.Second {
			tb.seek = nil
			if m.tabIsActive(tb) {
				m.setNotice("El receptor no confirmó la posición solicitada", noticeWarn)
			}
		}
		return nil
	}
	if now.Before(p.due) {
		return nil
	}
	p.sent = now
	tb.seekFlight = p
	timeout := 5 * time.Second
	if tb.dev.Kind == device.KindRoku {
		timeout = 50 * time.Second // adapter has its own 45s finite long-seek deadline
	}
	ctx, cancel := m.timeoutCtx(tb, timeout)
	tb.seekCancel = cancel
	sess, id := tb.session, tb.id
	return func() tea.Msg {
		defer cancel()
		result := seekReply{id: id, plan: p}
		if err := ctx.Err(); err != nil {
			result.err = err
			return result
		}
		if p.url != "" || tb.dev.Kind == device.KindRoku {
			owner, ok := sess.(OwnershipReporter)
			if !ok || !owner.OwnsPlayback() {
				result.err = errors.New("la sesión cambió")
				return result
			}
		}
		if caps, ok := sess.(CapabilityReporter); ok && !caps.Capabilities().Seek {
			result.err = errors.New("búsqueda no disponible")
			return result
		}
		if err := sess.Seek(ctx, p.target); err != nil {
			result.err = err
			return result
		}
		result.state, result.err = sess.Status(ctx)
		if result.err == nil && p.mediaID != 0 && result.state.MediaSessionID != 0 && result.state.MediaSessionID != p.mediaID {
			result.err = errors.New("la sesión de media cambió durante la búsqueda")
		}
		if result.err == nil && (p.url != "" || tb.dev.Kind == device.KindRoku) {
			if owner, ok := sess.(OwnershipReporter); !ok || !owner.OwnsPlayback() {
				result.err = errors.New("el receptor cambió de medio durante la búsqueda")
			}
		}
		return result
	}
}

func (m *Model) seekResult(msg seekReply) tea.Cmd {
	tb := m.tabByID(msg.id)
	if tb == nil || tb.seekFlight != msg.plan {
		return nil
	}
	tb.seekFlight = nil
	tb.seekCancel = nil
	if tb.seek == msg.plan {
		if msg.err != nil {
			tb.seek = nil
			if m.tabIsActive(tb) {
				text := "Búsqueda fallida: " + msg.err.Error()
				if tb.dev.Kind == device.KindRoku {
					text = "Roku: búsqueda incierta; pulsa r"
				}
				m.setNotice(text, noticeWarn)
			}
			return nil
		}
		if !msg.state.UpdatedAt.IsZero() && msg.state.UpdatedAt.After(msg.plan.sent) {
			tb.acceptSample(msg.state)
		}
	}
	return m.advanceSeek(tb, m.clockNow())
}

func (m *Model) dragSeek(tb *tab, g mainSeekGeom, x int, release bool) {
	pct, ok := g.percentAt(clamp(x, g.barX0, g.barX1))
	if !ok || m.duration(tb) <= 0 {
		return
	}
	tb.seek = nil
	m.requestSeek(tb, time.Duration(float64(m.duration(tb))*float64(pct)/100))
	if tb.seek != nil {
		if release {
			tb.seek.due = m.clockNow()
		} else {
			tb.seek.drag = &g
		}
	}
}

func parseSeekTime(s string, dur time.Duration) (time.Duration, bool) {
	if strings.HasSuffix(s, "%") {
		v, e := strconv.Atoi(strings.TrimSuffix(s, "%"))
		if e != nil || v < 0 || v > 100 || dur <= 0 {
			return 0, false
		}
		return time.Duration(float64(dur) * float64(v) / 100), true
	}
	parts := strings.Split(s, ":")
	if len(parts) > 3 {
		return 0, false
	}
	var total int64
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || n > 999999 || (i > 0 && n > 59) {
			return 0, false
		}
		if total > (int64(^uint64(0)>>1)/int64(time.Second)-int64(n))/60 {
			return 0, false
		}
		total = total*60 + int64(n)
	}
	v := time.Duration(total) * time.Second
	return v, dur <= 0 || v <= dur
}

func (m *Model) seekInput(tb *tab, key string) {
	switch key {
	case "esc":
		tb.seekEntry = false
	case "backspace":
		if len(tb.seekText) > 0 {
			tb.seekText = tb.seekText[:len(tb.seekText)-1]
		}
	case "enter":
		pos, ok := parseSeekTime(tb.seekText, m.duration(tb))
		if !ok {
			m.setNotice("Usa mm:ss, hh:mm:ss o 50%", noticeWarn)
			return
		}
		tb.seekEntry = false
		m.requestSeek(tb, pos)
	default:
		if len(key) == 1 && strings.Contains("0123456789:%", key) && len(tb.seekText) < 12 {
			tb.seekText += key
		}
	}
}

func (m *Model) progressLabel(tb *tab) string {
	if tb == nil {
		return ""
	}
	st := tb.observedState()
	age := progressSampleAge(st, m.clockNow())
	receiver := "TV ?"
	if !st.PositionUnknown {
		receiver = "TV " + formatDuration(st.Position)
	}
	if tb.seekEntry {
		return "Ir a (mm:ss o %) > " + tb.seekText + "_"
	}
	if tb.seek != nil {
		label := "Objetivo"
		if tb.seek.drag == nil {
			label = "Pendiente"
		}
		if tb.dev.Kind == device.KindRoku {
			label += " ~10s"
		}
		return fmt.Sprintf("%s %s · %s · %s", label, formatDuration(tb.seek.target), receiver, age)
	}
	if tb.state.SeekRecoveryUncertain {
		if m.width <= 40 {
			if tb.state.PositionUnknown {
				return "TV ? · incierto · r estado"
			}
			return "TV " + formatDuration(tb.state.Position) + " · incierto · r estado"
		}
		if tb.state.PositionUnknown {
			return "Posición desconocida · recuperación incierta · r consultar TV · " + age
		}
		return "TV " + formatDuration(tb.state.Position) + " · recuperación incierta · r consultar TV · " + age
	}
	if tb.state.PositionUnknown {
		return "Posición desconocida · " + age
	}
	if tb.state.Stale {
		return "Sin señal · " + receiver + " · " + age
	}
	if tb.state.PositionProjected {
		return "Estimado " + formatDuration(tb.state.Position) + " · " + receiver + " · " + age
	}
	return ""
}

func progressSampleAge(st streaming.State, now time.Time) string {
	if st.UpdatedAt.IsZero() {
		return "edad ?"
	}
	age := now.Sub(st.UpdatedAt)
	if age < 0 {
		age = 0
	}
	if age < time.Second {
		return "<1s"
	}
	if age < time.Minute {
		return fmt.Sprintf("%ds", int(age/time.Second))
	}
	return fmt.Sprintf("%dm", int(age/time.Minute))
}

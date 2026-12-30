package tui

import (
	"errors"
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/probe"
	"github.com/leonisauro/castui/internal/queue"
	"github.com/leonisauro/castui/internal/streaming"
)

// playItemCmd loads one queue item on tb: local files go through tb's media
// server (fresh URL token), URLs are handed to the receiver directly.
func (m *Model) playItemCmd(tb *tab, it queue.Item) tea.Cmd {
	if tb == nil {
		return nil
	}
	id := tb.id
	sess, msrv := tb.session, tb.media
	var info probe.Info
	if tb.probePath == it.Source.Path {
		info = tb.probeInfo
	}
	tb.opGen++
	gen := tb.opGen
	return func() tea.Msg {
		if sess == nil {
			return playResultMsg{tabID: id, gen: gen, item: it, err: errors.New("sin dispositivo conectado")}
		}
		url, mime := it.Source.URL, it.Source.MIME
		if it.Source.Path != "" {
			if msrv == nil {
				return playResultMsg{tabID: id, gen: gen, item: it, err: errors.New("media server no iniciado")}
			}
			var err error
			url, mime, err = msrv.SetFile(it.Source.Path)
			if err != nil {
				return playResultMsg{tabID: id, gen: gen, item: it, err: err}
			}
		}
		if url == "" {
			return playResultMsg{tabID: id, gen: gen, item: it, err: errors.New("la fuente no tiene URL")}
		}
		request := streaming.Media{URL: url, MIME: mime, Title: it.Title, Local: it.Source.Path != ""}
		if request.Local {
			if file, err := os.Stat(it.Source.Path); err == nil {
				request.Size = file.Size()
			}
			request.Duration = info.Duration
			request.Width, request.Height = info.Width, info.Height
			if request.Size > 0 && request.Duration > 0 {
				request.Bitrate = int64(float64(request.Size) / request.Duration.Seconds())
			}
		}
		ctx, cancel := m.timeoutCtx(tb, 20*time.Second)
		defer cancel()
		err := sess.Load(ctx, request)
		return playResultMsg{tabID: id, gen: gen, item: it, url: url, mime: mime, err: err}
	}
}

func (m *Model) playCurrentCmd(tb *tab) tea.Cmd {
	if tb == nil {
		return nil
	}
	it, ok := tb.q.Current()
	if !ok {
		return nil
	}
	return m.playItemCmd(tb, it)
}

// nextCmd plays the next queue item of tb (no wrap).
func (m *Model) nextCmd(tb *tab) tea.Cmd {
	if tb == nil || tb.q.Len() == 0 {
		m.setNotice("cola vacía", noticeInfo)
		return nil
	}
	if tb.session == nil {
		m.setNotice("sin dispositivo conectado", noticeWarn)
		return nil
	}
	it, ok := tb.q.Next()
	if !ok {
		m.setNotice("no hay siguiente", noticeInfo)
		return nil
	}
	tb.advanceBlocked = false
	tb.advancing = true
	return m.playItemCmd(tb, it)
}

func (m *Model) prevCmd(tb *tab) tea.Cmd {
	if tb == nil || tb.q.Len() == 0 {
		m.setNotice("cola vacía", noticeInfo)
		return nil
	}
	if tb.session == nil {
		m.setNotice("sin dispositivo conectado", noticeWarn)
		return nil
	}
	it, ok := tb.q.Prev()
	if !ok {
		m.setNotice("no hay anterior", noticeInfo)
		return nil
	}
	tb.advanceBlocked = false
	tb.advancing = true
	return m.playItemCmd(tb, it)
}

// maybeAutoAdvance moves tb to the next item only for a clean end of media
// (IDLE + FINISHED). Manual stops (CANCELLED), errors and interruptions never
// reach it. Duplicate FINISHED pushes for the same media session are ignored,
// and a failed load blocks further automatic advances until the user acts.
// It works for background tabs too: the load uses tb's own session/server.
func (m *Model) maybeAutoAdvance(tb *tab, ev cast.Event) tea.Cmd {
	if tb == nil || ev.State.PlayerState != "IDLE" || ev.State.IdleReason != "FINISHED" {
		return nil
	}
	if caps, ok := tb.session.(CapabilityReporter); ok && !caps.Capabilities().AutoAdvance {
		return nil
	}
	if tb.advancing || tb.advanceBlocked {
		return nil
	}
	if tb.mediaURL == "" {
		// External playback (e.g. a Roku mirroring another sender): the queue
		// is not ours to advance.
		m.setNotice("fin de reproducción externa", noticeInfo)
		return nil
	}
	if ev.State.MediaSessionID != 0 && ev.State.MediaSessionID == tb.lastFinishedMedia {
		return nil // duplicate event or GET_STATUS echo
	}
	tb.lastFinishedMedia = ev.State.MediaSessionID

	next, ok := tb.q.Next()
	if !ok {
		m.setNotice("fin de la cola", noticeInfo)
		return nil
	}
	tb.advancing = true
	m.debugf("QUEUE tab=%d auto-advance to %q (index %d/%d)", tb.id, next.Title, tb.q.Index()+1, tb.q.Len())
	return m.playItemCmd(tb, next)
}

func (m *Model) probeCmd(tb *tab, path string) tea.Cmd {
	if tb == nil {
		return nil
	}
	id := tb.id
	fn := m.opts.Probe
	tb.opGen++
	gen := tb.opGen
	return func() tea.Msg {
		ctx, cancel := m.timeoutCtx(tb, 3*time.Second)
		defer cancel()
		info, err := fn(ctx, path)
		return probeResultMsg{tabID: id, gen: gen, path: path, info: info, err: err}
	}
}

func (m *Model) openQueue(tb *tab) {
	if tb == nil {
		return
	}
	m.queueOpen = true
	m.queueIdx = tb.q.Index()
}

func (m *Model) queueKey(key string) (tea.Model, tea.Cmd) {
	tb := m.tab()
	if tb == nil {
		m.queueOpen = false
		return m, nil
	}
	switch key {
	case "esc", "c", "?":
		m.queueOpen = false
	case "up", "k":
		if m.queueIdx > 0 {
			m.queueIdx--
		}
	case "down", "j":
		if m.queueIdx < tb.q.Len()-1 {
			m.queueIdx++
		}
	case "enter":
		it, ok := tb.q.At(m.queueIdx)
		if !ok {
			return m, nil
		}
		tb.q.SetIndex(m.queueIdx)
		m.queueOpen = false
		tb.advanceBlocked = false
		tb.advancing = true
		return m, m.playItemCmd(tb, it)
	case "x", "d":
		it, ok := tb.q.At(m.queueIdx)
		if !ok {
			return m, nil
		}
		isCurrent := m.queueIdx == tb.q.Index()
		stop := tea.Cmd(nil)
		if isCurrent {
			stop = m.stopOwnMediaCmd(tb)
		}
		tb.q.Remove(m.queueIdx)
		if m.queueIdx >= tb.q.Len() {
			m.queueIdx = max(0, tb.q.Len()-1)
		}
		m.setNotice(fmt.Sprintf("eliminado: %s (%d en cola)", it.Title, tb.q.Len()), noticeInfo)
		if isCurrent {
			tb.mediaURL = ""
			tb.mediaTitle = ""
			tb.probeInfo = probe.Info{}
			tb.probePath = ""
			tb.state = cast.State{PlayerState: "IDLE"}
		}
		return m, stop
	}
	return m, nil
}

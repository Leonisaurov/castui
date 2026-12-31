package tui

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/probe"
	"github.com/leonisauro/castui/internal/queue"
	"github.com/leonisauro/castui/internal/streaming"
)

type repeatMode uint8

const (
	repeatOff repeatMode = iota
	repeatAll
	repeatOne
)

func (r repeatMode) String() string {
	switch r {
	case repeatAll:
		return "all"
	case repeatOne:
		return "one"
	default:
		return "off"
	}
}

// Playback intents are independent from status/volume/probe generations.
// Only the owning Update goroutine creates or cancels intents; commands use
// the captured context and per-tab gate, never mutable tab state.
func (tb *tab) cancelPlaybackIntent() {
	if tb.playbackCancel != nil {
		tb.playbackCancel()
		tb.playbackCancel = nil
	}
	tb.nextLoadGeneration++
	tb.loadPending = false
	tb.pendingLoadEvent = nil
	tb.advancing = false
}

func (tb *tab) ensurePlaybackGate() chan struct{} {
	if tb.playbackGate == nil {
		tb.playbackGate = make(chan struct{}, 1)
	}
	return tb.playbackGate
}

func (m *Model) beginPlaybackIntent(tb *tab) (context.Context, context.CancelFunc, uint64, chan struct{}) {
	tb.cancelPlaybackIntent()
	base := tb.subCtx
	if base == nil {
		base = m.ctx
	}
	ctx, cancel := context.WithCancel(base)
	tb.playbackCancel = cancel
	return ctx, cancel, tb.nextLoadGeneration, tb.ensurePlaybackGate()
}

func acquirePlayback(ctx context.Context, gate chan struct{}) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-gate
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// playItemCmd loads one queue item on tb: local files go through tb's media
// server (fresh URL token), URLs are handed to the receiver directly.
func (m *Model) playItemCmd(tb *tab, it queue.Item) tea.Cmd {
	return m.loadItem(tb, it, nil)
}

func (m *Model) loadItem(tb *tab, it queue.Item, bookmark *config.Bookmark) tea.Cmd {
	if tb == nil {
		return nil
	}
	tb.cancelSeek()
	if tb.session == nil {
		tb.autoplay = true
		tb.advanceBlocked = false
		if tb.connecting {
			return nil
		}
		tb.connecting = true
		return m.connectCmd(tb)
	}
	intent, cancelIntent, loadGeneration, gate := m.beginPlaybackIntent(tb)
	tb.loadPending = true
	tb.advancing = true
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
			return playResultMsg{tabID: id, gen: gen, loadGeneration: loadGeneration, item: it, err: errors.New("sin dispositivo conectado")}
		}
		defer cancelIntent()
		ctx, cancel := context.WithTimeout(intent, 20*time.Second)
		defer cancel()
		if err := acquirePlayback(ctx, gate); err != nil {
			return playResultMsg{tabID: id, gen: gen, loadGeneration: loadGeneration, item: it, err: err}
		}
		defer func() { <-gate }()
		if bookmark != nil {
			idle, ok := sess.(interface{ IdleForHistory(context.Context) bool })
			if !ok || !idle.IdleForHistory(ctx) {
				return playResultMsg{tabID: id, gen: gen, loadGeneration: loadGeneration, item: it, err: errors.New("no se confirmó un receptor libre")}
			}
		}
		if err := ctx.Err(); err != nil {
			return playResultMsg{tabID: id, gen: gen, loadGeneration: loadGeneration, item: it, err: err}
		}
		url, mime := it.Source.URL, it.Source.MIME
		staged, canStage := msrv.(interface {
			PrepareFile(string) (string, string, error)
			FinishFile(string, bool, bool)
			ClearFiles()
		})
		prepared, submitted, accepted := false, false, false
		defer func() {
			if prepared {
				staged.FinishFile(url, accepted, submitted && !accepted)
			}
		}()
		if it.Source.Path != "" {
			if msrv == nil {
				return playResultMsg{tabID: id, gen: gen, loadGeneration: loadGeneration, item: it, err: errors.New("media server no iniciado")}
			}
			var err error
			if canStage {
				url, mime, err = staged.PrepareFile(it.Source.Path)
				prepared = err == nil
			} else {
				url, mime, err = msrv.SetFile(it.Source.Path)
			}
			if err != nil {
				return playResultMsg{tabID: id, gen: gen, loadGeneration: loadGeneration, item: it, err: err}
			}
		}
		if url == "" {
			return playResultMsg{tabID: id, gen: gen, loadGeneration: loadGeneration, item: it, err: errors.New("la fuente no tiene URL")}
		}
		request := streaming.Media{URL: url, MIME: mime, Title: it.Title, Local: it.Source.Path != "", LoadGeneration: loadGeneration}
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
		if err := ctx.Err(); err != nil {
			return playResultMsg{tabID: id, gen: gen, loadGeneration: loadGeneration, item: it, err: err}
		}
		submitted = true
		err := sess.Load(ctx, request)
		accepted = err == nil
		if errors.Is(err, streaming.ErrLoadRejected) {
			submitted = false
		}
		if canStage && !prepared && accepted {
			staged.ClearFiles()
		}
		result := playResultMsg{tabID: id, gen: gen, loadGeneration: loadGeneration, item: it, url: url, mime: mime, err: err, fromHistory: bookmark != nil}
		if err == nil && ctx.Err() == nil && bookmark != nil && bookmark.Resumable() {
			result.resumeFailed = !resumeOwned(ctx, sess, url, bookmark.Position)
		}
		return result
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

// nextCmd plays the next item, wrapping only when repeat-all is active.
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
	if !ok && tb.repeat == repeatAll && tb.q.Len() > 0 {
		tb.q.SetIndex(0)
		it, ok = tb.q.Current()
	}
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
	if !m.autoAdvance {
		return nil
	}
	if ev.State.LoadGeneration == 0 || ev.State.LoadGeneration != tb.loadGeneration {
		return nil // finish belongs to no current, explicitly owned Load
	}
	if tb.advancing || tb.advanceBlocked {
		return nil
	}
	if reporter, ok := tb.session.(TerminalGenerationReporter); ok && !reporter.ConfirmsFinish(ev.State.LoadGeneration) {
		return nil // a newer receiver observation invalidated the queued finish
	}
	if tb.mediaURL == "" {
		// External playback (e.g. a Roku mirroring another sender): the queue
		// is not ours to advance.
		m.setNotice("fin de reproducción externa", noticeInfo)
		return nil
	}
	// Terminal adapters may release their live ownership flag before emitting
	// FINISHED. The immutable load generation is captured before release and
	// checked above; it is the proof for this terminal event.
	if ev.State.LoadGeneration == tb.lastFinishedGeneration {
		return nil
	}
	// The monotonically increasing load generation is the dedupe key. Receiver
	// mediaSessionId values may be reused by a reload of the same URL.
	tb.lastFinishedMedia = ev.State.MediaSessionID
	tb.lastFinishedGeneration = ev.State.LoadGeneration

	var next queue.Item
	var ok bool
	if tb.repeat == repeatOne {
		next, ok = tb.q.Current()
	} else {
		next, ok = tb.q.Next()
		if !ok && tb.repeat == repeatAll && tb.q.Len() > 0 {
			tb.q.SetIndex(0)
			next, ok = tb.q.Current()
		}
	}
	if !ok {
		m.setNotice("fin de la cola", noticeInfo)
		return nil
	}
	tb.advancing = true
	m.debugf("QUEUE tab=%d auto-advance (index %d/%d)", tb.id, tb.q.Index()+1, tb.q.Len())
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
	m.historyPanel = nil
	m.playlist = nil
	m.queueIdx = tb.q.Index()
}

func (m *Model) queuePlayNext(tb *tab) {
	if tb == nil || tb.q.Len() < 2 || m.queueIdx < 0 || m.queueIdx >= tb.q.Len() {
		m.setNotice("selecciona una pista pendiente", noticeInfo)
		return
	}
	current := tb.q.Index()
	if m.queueIdx == current {
		m.setNotice("la pista actual ya está seleccionada", noticeInfo)
		return
	}
	target := current + 1
	if m.queueIdx < current {
		target = current
	}
	if !tb.q.Move(m.queueIdx, target) {
		return
	}
	m.queueIdx = target
	m.setNotice("pista pendiente seleccionada como siguiente", noticeInfo)
}

func (m *Model) queueKey(key string) (tea.Model, tea.Cmd) {
	tb := m.tab()
	if tb == nil {
		m.queueOpen = false
		return m, nil
	}
	switch key {
	case "h":
		m.historyPanel = &historyPanel{}
	case "p":
		m.playlist = &playlistPanel{}
	case "esc", "c", "?":
		m.queueOpen = false
	case "r":
		tb.repeat = (tb.repeat + 1) % 3
		m.setNotice("repetición: "+tb.repeat.String(), noticeInfo)
	case "s":
		if tb.q.ShuffleUpcoming(rand.New(rand.NewSource(time.Now().UnixNano()))) {
			m.setNotice("orden aleatorio aplicado a las siguientes pistas", noticeInfo)
		} else {
			m.setNotice("se necesitan al menos dos pistas siguientes para mezclar", noticeInfo)
		}
	case "[":
		if m.queueIdx > 0 && tb.q.Move(m.queueIdx, m.queueIdx-1) {
			m.queueIdx--
			m.setNotice(fmt.Sprintf("movido a posición %d", m.queueIdx+1), noticeInfo)
		}
	case "]":
		if m.queueIdx < tb.q.Len()-1 && tb.q.Move(m.queueIdx, m.queueIdx+1) {
			m.queueIdx++
			m.setNotice(fmt.Sprintf("movido a posición %d", m.queueIdx+1), noticeInfo)
		}
	case "n":
		m.queuePlayNext(tb)
	case "ctrl+x":
		if tb.mediaURL != "" && isActiveState(tb.state.PlayerState) {
			removed := tb.q.KeepCurrent()
			m.queueIdx = tb.q.Index()
			m.setNotice(fmt.Sprintf("%d pistas pendientes quitadas; la reproducción continúa", removed), noticeInfo)
		} else {
			removed := tb.q.Len()
			stop := m.stopOwnMediaCmd(tb)
			tb.q.Clear()
			m.queueIdx = 0
			tb.advanceBlocked = true
			m.setNotice(fmt.Sprintf("%d pistas quitadas de la cola", removed), noticeInfo)
			return m, stop
		}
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
			tb.loadGeneration = 0
			tb.observed = cast.State{}
			tb.mediaTitle = ""
			tb.filePath = ""
			m.clearArtwork(tb)
			tb.probeInfo = probe.Info{}
			tb.probePath = ""
			tb.state = cast.State{PlayerState: "IDLE"}
		}
		return m, stop
	}
	return m, nil
}

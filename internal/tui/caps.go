package tui

import (
	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/streaming"
)

// Capabilities is the streaming-tab view used by the main screen (volume,
// seek, queue). Remote-control capabilities no longer come from here:
// they come from the autonomous remote session's remote.Caps via
// devicesvc (see remote.go), never from streaming-session type assertions.
type Capabilities struct {
	Provider      string // display protocol label of the streaming endpoint (device.Device.ProtocolLabel)
	AbsoluteVol   bool
	RelativeVol   bool
	AnyVolume     bool // absolute or relative volume/mute available
	DPad          bool // legacy field: kept for view code; remote D-pad support is read from remote.Caps now
	Seek          bool
	StopOwnedOnly bool // stop only ever applies to media castui loaded
	QueuePrev     bool // an earlier queue item exists
	QueueNext     bool // a later queue item exists
	HasQueue      bool
	Hint          string
	Play          bool
	Pause         bool
	Stop          bool
	Paused        bool
	Playing       bool
	Snapshot      cast.State
}

func playbackCapabilities(tb *tab) streaming.Capabilities {
	if tb == nil || tb.session == nil {
		return streaming.Capabilities{}
	}
	if reporter, ok := tb.session.(CapabilityReporter); ok {
		return reporter.Capabilities()
	}
	// Legacy injected sessions predate the optional report; their Session
	// contract includes these operations. Production transports report their
	// concrete protocol capabilities.
	return streaming.Capabilities{Play: true, Pause: true, Stop: true, Seek: true}
}

// volumeCap reports whether this tab can change/receive volume at all.
type volumeCap struct{ abs, rel bool }

func volumeCapability(tb *tab) volumeCap {
	if tb == nil {
		return volumeCap{}
	}
	return volumeCap{abs: tb.volumeCtl != nil, rel: tb.relVol != nil}
}

// remoteProviderForTab is a DISPLAY label for the streaming tab's device
// (main-screen status/rail), derived from the endpoint protocol the
// device actually exposes. It never routes remote commands; the remote
// overlay's provider comes from the autonomous session's protocol.
func remoteProviderForTab(tb *tab) string {
	if tb == nil {
		return "cast"
	}
	return tb.dev.ProtocolLabel()
}

func capabilitiesFor(tb *tab) Capabilities {
	c := Capabilities{Provider: remoteProviderForTab(tb)}
	if tb == nil {
		return c
	}
	vc := volumeCapability(tb)
	c.AbsoluteVol, c.RelativeVol = vc.abs, vc.rel
	c.AnyVolume = vc.abs || vc.rel
	playback := playbackCapabilities(tb)
	c.Play, c.Pause, c.Stop = playback.Play, playback.Pause, playback.Stop
	// DPad is no longer inferred from the streaming session type: the
	// autonomous remote session's Caps (via devicesvc) is authoritative.
	// The field is left false here; remote rendering reads remoteCaps.
	c.Seek = playback.Seek
	c.StopOwnedOnly = true
	if tb.q != nil {
		c.HasQueue = tb.q.Len() > 0
		c.QueuePrev = tb.q.Index() > 0
		c.QueueNext = tb.q.Index() < tb.q.Len()-1
	}
	if h, ok := tb.session.(Hinter); ok {
		c.Hint = h.Hint()
	}
	c.Paused = tb.state.PlayerState == "PAUSED"
	c.Playing = tb.state.PlayerState == "PLAYING" || tb.state.PlayerState == "BUFFERING"
	c.Snapshot = tb.state
	return c
}

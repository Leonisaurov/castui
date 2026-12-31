package tui

import (
	"context"
	"testing"
	"time"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
)

func benchModel(b *testing.B) *Model {
	b.Helper()
	b.Setenv("XDG_CONFIG_HOME", b.TempDir())
	m := New(context.Background(), Options{State: &config.State{}})
	r := newFakeRoku()
	tb := m.newTab(device.Device{Kind: device.KindRoku, Name: "BenchRoku", Host: "192.0.2.10", Port: 8060})
	tb.session = r
	tb.events = r.events
	tb.connected = true
	tb.connecting = false
	m.bindSessionCapabilities(tb)
	m.active = len(m.tabs) - 1
	m.picker = false
	m.width = 120
	m.tab().state = cast.State{PlayerState: "PLAYING", Position: 12 * time.Minute, Duration: 96 * time.Minute}
	m.tab().mediaTitle = "movie.mp4"
	m.tab().mediaURL = "http://x/movie.mp4"
	return m
}

func BenchmarkViewMain(b *testing.B) {
	m := benchModel(b)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = renderString(m)
	}
}

func BenchmarkViewRemote(b *testing.B) {
	m := benchModel(b)
	m.remoteOpen = true
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = renderString(m)
	}
}

func BenchmarkRemoteBody(b *testing.B) {
	m := benchModel(b)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = m.remoteBody(m.tab())
	}
}

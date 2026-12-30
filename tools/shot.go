//go:build ignore

// shot renders the castui TUI (simulated devices) to an HTML file for visual
// inspection, then chromium turns it into a PNG.
// Usage: go run tools/shot.go -out shot.html -kind cast|roku -w 120 -h 36 -state playing|paused|remote|picker
package main

import (
	"context"
	"flag"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/config"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/media"
	"github.com/leonisauro/castui/internal/probe"
	"github.com/leonisauro/castui/internal/tui"
)

type fakeSess struct {
	events chan cast.Event
	state  cast.State
	rok    bool
	keys   []string
}

func (f *fakeSess) Load(context.Context, cast.Media) error            { return nil }
func (f *fakeSess) Play(context.Context) error                        { return nil }
func (f *fakeSess) Pause(context.Context) error                       { return nil }
func (f *fakeSess) Stop(context.Context) error                        { return nil }
func (f *fakeSess) Seek(context.Context, time.Duration) error         { return nil }
func (f *fakeSess) Status(context.Context) (cast.State, error)        { return f.state, nil }
func (f *fakeSess) Snapshot(time.Time) cast.State                     { return f.state }
func (f *fakeSess) Events() <-chan cast.Event                         { return f.events }
func (f *fakeSess) Close() error                                      { return nil }
func (f *fakeSess) SetVolume(context.Context, int) error              { return nil }
func (f *fakeSess) SetMuted(context.Context, bool) error              { return nil }
func (f *fakeSess) ReceiverVolume(context.Context) (int, bool, error) { return 42, false, nil }

// rokuSess wraps fakeSess adding ECP/relative-volume surface.
type rokuSess struct{ *fakeSess }

func (r rokuSess) VolumeStep(context.Context, bool) error { return nil }
func (r rokuSess) ToggleMute(context.Context) error       { return nil }
func (r rokuSess) Key(_ context.Context, k string) error  { r.keys = append(r.keys, k); return nil }

func (f *fakeSess) OwnsPlayback() bool        { return true }
func (f *fakeSess) Hint() string              { return "" }
func (f *fakeSess) SetDuration(time.Duration) {}

type fakeMedia struct{}

func (fakeMedia) SetFile(string) (string, string, error) {
	return "http://127.0.0.1:4000/media.mp4?t=1", "video/mp4", nil
}
func (fakeMedia) URL() string        { return "http://127.0.0.1:4000" }
func (fakeMedia) Stats() media.Stats { return media.Stats{Requests: 3, BytesSent: 2 * 1024 * 1024} }
func (fakeMedia) Close() error       { return nil }

var outF, kindF, stateF string
var wF, hF int

func key(s string) tea.KeyMsg {
	switch s {
	case "k":
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// drive executes cmd chains but never blocks on tick/wait commands: it runs
// each command in a goroutine with a 700ms cap and ignores tickMsg/cast waits.
func drive(m *tui.Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	done := 0
	var queue []tea.Cmd
	queue = append(queue, cmd)
	for len(queue) > 0 && done < 12 {
		c := queue[0]
		queue = queue[1:]
		ch := make(chan tea.Msg, 1)
		go func() { ch <- c() }()
		var msg tea.Msg
		select {
		case msg = <-ch:
		case <-timeAfter():
			continue
		}
		done++
		if msg == nil {
			continue
		}
		if b, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, b...)
			continue
		}
		if tname(msg) == "tickMsg" {
			continue
		}
		_, cmd2 := m.Update(msg)
		if cmd2 != nil {
			queue = append(queue, cmd2)
		}
	}
}

func tname(msg tea.Msg) string {
	return fmt.Sprintf("%T", msg)
}

func timeAfter() <-chan time.Time { return time.After(700 * time.Millisecond) }

func main() {
	flag.StringVar(&outF, "out", "shot.html", "output html")
	flag.StringVar(&kindF, "kind", "cast", "cast|roku")
	flag.StringVar(&stateF, "state", "playing", "playing|paused|remote|remote-full|picker|picker-center|settings")
	flag.IntVar(&wF, "w", 120, "width")
	flag.IntVar(&hF, "h", 36, "height")
	flag.Parse()

	rok := kindF == "roku"
	dev := device.Device{Kind: device.KindCast, Name: "LivingRoomCast", Host: "192.0.2.10", Port: 8009, Model: "Chromecast"}
	if rok {
		dev = device.Device{Kind: device.KindRoku, Name: "LivingRoomRoku", Host: "192.0.2.11", Port: 8060, Model: "Roku Ultra"}
	}
	st := cast.State{PlayerState: "PLAYING", Position: 24 * time.Minute, Duration: 96 * time.Minute}
	if stateF == "paused" {
		st.PlayerState = "PAUSED"
	}
	sess := &fakeSess{events: make(chan cast.Event, 1), state: st, rok: rok}
	shotDir := os.Getenv("CASTUI_SHOT_DIR")
	if shotDir == "" {
		var err error
		shotDir, err = os.MkdirTemp("", "castui-shotmedia-")
		if err != nil {
			panic(err)
		}
		defer os.RemoveAll(shotDir)
		for name, size := range map[string]int{"pelicula.mp4": 2048, "song.flac": 8192, "foto.jpg": 500, "clip.webm": 1024, "notes.txt": 3, "pelicula2.mkv": 4096, "Podcast.mp3": 3000} {
			_ = os.WriteFile(filepath.Join(shotDir, name), make([]byte, size), 0o644)
		}
		_ = os.MkdirAll(filepath.Join(shotDir, "Series"), 0o755)
	}
	opts := tui.Options{
		State: &config.State{},
		Probe: func(context.Context, string) (probe.Info, error) {
			return probe.Info{Duration: 96 * time.Minute, VideoCodec: "h264", Width: 1920, Height: 1080}, nil
		},
		Connect: func(context.Context, device.Device) (tui.Target, error) {
			var se tui.Session = sess
			if rok {
				se = rokuSess{sess}
			}
			return tui.Target{Session: se, Media: fakeMedia{}, ServerURL: "http://127.0.0.1:4000"}, nil
		},
		Scan: func(context.Context) ([]device.Device, error) { return []device.Device{dev}, nil },
	}
	if stateF == "picker-center" {
		opts.State = &config.State{Alignment: "middle-center"}
		opts.Devices = []device.Device{dev, {Kind: device.KindRoku, Name: "BedroomRoku", Host: "192.0.2.12", Port: 8060, Model: "Roku Express"}}
	} else if stateF != "picker" {
		opts.Device = &dev
		opts.FilePath = filepath.Join(shotDir, "pelicula.mp4")
	} else {
		opts.Devices = []device.Device{dev, {Kind: device.KindRoku, Name: "BedroomRoku", Host: "192.0.2.12", Port: 8060, Model: "Roku Express"}}
	}
	m := tui.New(context.Background(), opts)
	m.Update(tea.WindowSizeMsg{Width: wF, Height: hF})
	drive(m, m.Init())
	// second pass: autoplay playResult lands via a probe cmd chain; drive again
	drive(m, m.Init())
	if stateF == "remote" || stateF == "remote-full" {
		m.Update(key("k"))
		if stateF == "remote-full" {
			m.Update(key("a"))
		}
	}
	if stateF == "settings" {
		m.Update(key("o"))
	}
	if stateF == "picker-center" {
		m.Update(key("down"))
	}
	if stateF == "browser" || stateF == "browser-search" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		if stateF == "browser-search" {
			for _, r := range "pel" {
				m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			}
		}
	}
	if stateF == "queue" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	}
	if stateF == "inline" {
		m.Update(key("g"))
	}
	if stateF == "picker" {
		m.Update(key("down"))
	}
	v := m.View()
	plain := stripANSI(v)
	_ = plain
	page := `<!doctype html><html><head><meta charset=utf-8><style>
body{background:#0b0e14;margin:24px;font-family:ui-monospace,Menlo,Consolas,monospace}
pre{color:#d6deeb;background:#111827;border:1px solid #374151;border-radius:10px;padding:18px 20px;font-size:14px;line-height:1.25;white-space:pre}
</style></head><body><pre>` + html.EscapeString(plain) + `</pre></body></html>`
	if err := os.WriteFile(outF, []byte(page), 0o644); err != nil {
		panic(err)
	}
	fmt.Println("wrote", outF)
}

// stripANSI removes ESC sequences (lipgloss may or may not emit them depending on TTY).
func stripANSI(s string) string {
	var b strings.Builder
	inEsc := false
	for _, r := range s {
		if r == '\x1b' {
			inEsc = true
			continue
		}
		if inEsc {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEsc = false
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Package termimage isolates terminal capability selection, local artwork
// loading and graphics output from device adapters and playback.
package termimage

import (
	"os"
	"strings"

	"github.com/mattn/go-isatty"
)

// Backend is a terminal graphics backend.
type Backend string

const (
	BackendNone    Backend = "none"    // no pixels: text/placeholder tiles
	BackendUnicode Backend = "unicode" // block/half-block true-color fallback
	BackendSixel   Backend = "sixel"   // DEC Sixel
	BackendKitty   Backend = "kitty"   // Kitty Graphics Protocol
	BackendITerm2  Backend = "iterm2"  // reserved; not selected or rendered
)

// Caps describes detected terminal capabilities.
type Caps struct {
	Backend     Backend
	TrueColor   bool
	Interactive bool
	Source      string // non-sensitive detection reason; no terminal query is sent
}

// Detect reports the best available backend using environment metadata and
// TTY status. It never writes a terminal query or reads user input.
func Detect() Caps {
	env := map[string]string{
		"TERM":            os.Getenv("TERM"),
		"TERM_PROGRAM":    os.Getenv("TERM_PROGRAM"),
		"KITTY_WINDOW_ID": os.Getenv("KITTY_WINDOW_ID"),
		"COLORTERM":       os.Getenv("COLORTERM"),
		"CASTUI_SIXEL":    os.Getenv("CASTUI_SIXEL"),
		"SSH_TTY":         os.Getenv("SSH_TTY"),
		"SSH_CONNECTION":  os.Getenv("SSH_CONNECTION"),
		"SSH_CLIENT":      os.Getenv("SSH_CLIENT"),
		"TMUX":            os.Getenv("TMUX"),
		"TMUX_PANE":       os.Getenv("TMUX_PANE"),
		"STY":             os.Getenv("STY"),
		"ZELLIJ":          os.Getenv("ZELLIJ"),
	}
	interactive := isatty.IsTerminal(os.Stdin.Fd()) && isatty.IsTerminal(os.Stdout.Fd())
	return DetectEnvironment(env, interactive)
}

// DetectEnvironment resolves known environment hints. SSH and terminal
// multiplexers intentionally suppress automatic protocol graphics because
// environment variables do not prove that the graphics sequence is passed
// through. SIXEL auto-selection requires the explicit CASTUI_SIXEL=1 hint.
func DetectEnvironment(env map[string]string, interactive bool) Caps {
	if !interactive {
		return Caps{Backend: BackendNone, Source: "not-a-tty"}
	}
	term := strings.ToLower(env["TERM"])
	if term == "dumb" {
		return Caps{Backend: BackendNone, Source: "env:TERM=dumb"}
	}
	if envSet(env, "SSH_TTY", "SSH_CONNECTION", "SSH_CLIENT") {
		return Caps{Backend: BackendUnicode, Interactive: true, Source: "env:ssh"}
	}
	if envSet(env, "TMUX", "TMUX_PANE", "STY", "ZELLIJ") {
		return Caps{Backend: BackendUnicode, Interactive: true, Source: "env:multiplexer"}
	}
	if strings.EqualFold(env["CASTUI_SIXEL"], "1") {
		return Caps{Backend: BackendSixel, Interactive: true, TrueColor: true, Source: "env:CASTUI_SIXEL"}
	}
	if strings.EqualFold(env["TERM_PROGRAM"], "kitty") || env["KITTY_WINDOW_ID"] != "" || term == "xterm-kitty" {
		return Caps{Backend: BackendKitty, Interactive: true, TrueColor: true, Source: "env:kitty"}
	}
	colorTerm := strings.ToLower(env["COLORTERM"])
	if colorTerm == "truecolor" || colorTerm == "24bit" {
		return Caps{Backend: BackendUnicode, Interactive: true, TrueColor: true, Source: "env:COLORTERM"}
	}
	return Caps{Backend: BackendUnicode, Interactive: true, Source: "default"}
}

func envSet(env map[string]string, keys ...string) bool {
	for _, key := range keys {
		if env[key] != "" {
			return true
		}
	}
	return false
}

// Resolve applies a saved preference. Explicit image protocols are honored
// only for an interactive terminal; redirected and headless output stays
// silent regardless of configuration.
func Resolve(preference string, caps Caps) Backend {
	if !caps.Interactive {
		return BackendNone
	}
	switch strings.ToLower(strings.TrimSpace(preference)) {
	case "kitty":
		return BackendKitty
	case "sixel":
		return BackendSixel
	case "unicode":
		return BackendUnicode
	case "none", "disabled":
		return BackendNone
	case "", "auto":
		if caps.Backend == BackendNone || caps.Backend == BackendKitty || caps.Backend == BackendSixel || caps.Backend == BackendUnicode {
			return caps.Backend
		}
	}
	if caps.Backend == BackendNone || caps.Backend == BackendKitty || caps.Backend == BackendSixel || caps.Backend == BackendUnicode {
		return caps.Backend
	}
	return BackendUnicode
}

// Renderer renders artwork bytes into a terminal string for a cell box.
// Implementations produce a bounded inline image for a cell rectangle.
type Renderer interface {
	Render(art []byte, widthCells, heightCells int) string
	Backend() Backend
}

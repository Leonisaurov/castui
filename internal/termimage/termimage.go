// Package termimage is the terminal media-art boundary. It detects the
// terminal's image capability independently from device adapters and
// playback. This phase establishes only the abstraction and detection;
// rendering (Kitty/Sixel extraction) is future work — see
// docs/MANUFACTURER_RESEARCH.md §6 and docs/architecture.md §6.
package termimage

import "os"

// Backend is a terminal graphics backend.
type Backend string

const (
	BackendNone    Backend = "none"    // no pixels: text/placeholder tiles
	BackendUnicode Backend = "unicode" // block/half-block true-color fallback
	BackendSixel   Backend = "sixel"   // DEC Sixel
	BackendKitty   Backend = "kitty"   // Kitty Graphics Protocol
	BackendITerm2  Backend = "iterm2"  // iTerm2 inline images (future)
)

// Caps describes detected terminal capabilities.
type Caps struct {
	Backend   Backend
	TrueColor bool
	Source    string // how detected: env, TERM_PROGRAM, query, ...
}

// Detect reports the best available backend from the environment. It is
// pure metadata: no queries are sent to the terminal in this phase (a
// future implementation may probe with APC/DA1 queries).
func Detect() Caps {
	if os.Getenv("TERM_PROGRAM") == "kitty" || os.Getenv("KITTY_WINDOW_ID") != "" || os.Getenv("TERM") == "xterm-kitty" {
		return Caps{Backend: BackendKitty, TrueColor: true, Source: "env:kitty"}
	}
	// Conservative default: true-color block art when COLORTERM asks for
	// it, plain unicode otherwise. Sixel is advertised by some TERM values
	// but is not safe to assume without a capability query.
	if os.Getenv("COLORTERM") == "truecolor" || os.Getenv("COLORTERM") == "24bit" {
		return Caps{Backend: BackendUnicode, TrueColor: true, Source: "env:COLORTERM"}
	}
	return Caps{Backend: BackendUnicode, Source: "default"}
}

// Renderer renders artwork bytes into a terminal string for a cell box.
// Implementations are future work; the interface is the boundary.
type Renderer interface {
	Render(art []byte, widthCells, heightCells int) string
	Backend() Backend
}

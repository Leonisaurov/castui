package tui

import (
	"os"
	"testing"
)

// TestMain makes the suite hermetic w.r.t. the host TERM: most tests assert
// the Unicode presentation, so force unicode unless a test opts into ASCII
// via SetASCIIOverride. Production still honours TERM/CASTUI_ASCII.
func TestMain(m *testing.M) {
	os.Unsetenv("CASTUI_ASCII")
	SetASCIIOverride(false)
	code := m.Run()
	ClearASCIIOverride()
	os.Exit(code)
}

package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/leonisauro/castui/internal/queue"
)

func TestIndependentTUIDebugDoesNotExposeMediaCapability(t *testing.T) {
	m, _ := newTestModel(t)
	var log strings.Builder
	m.debugf = func(format string, args ...any) { fmt.Fprintf(&log, format+"\n", args...) }
	item := queue.Item{ID: "synthetic", Title: "SYNTHETIC_PRIVATE_TITLE", Source: queue.Source{URL: "https://fixture.invalid/synthetic.mp4?t=SYNTHETIC_CAPABILITY_MARKER", MIME: "video/mp4"}}
	result := m.playItemCmd(m.tab(), item)()
	update(t, m, result)
	token := strings.Contains(log.String(), "SYNTHETIC_CAPABILITY_MARKER")
	title := strings.Contains(log.String(), "SYNTHETIC_PRIVATE_TITLE")
	t.Logf("TUI accepted=%v debug_capability=%v debug_title=%v", m.tab().mediaURL == item.Source.URL, token, title)
	if m.tab().mediaURL != item.Source.URL || token || title {
		t.Fatal("TUI capability or title exposed in debug trace")
	}
}

package cast

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestIndependentCastDebugDoesNotExposeMediaCapability(t *testing.T) {
	var mu sync.Mutex
	var trace strings.Builder
	SetDebug(func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(&trace, format+"\n", args...)
	})
	defer SetDebug(nil)
	addr, fixture := startCastReceiverFixture(t, defaultMediaAppID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := NewSessionAddr(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	syntheticURL := "http://127.0.0.1:8765/media.mp4?t=SYNTHETIC_CAPABILITY_MARKER"
	syntheticTitle := "SYNTHETIC_PRIVATE_TITLE"
	if err = s.Load(ctx, Media{URL: syntheticURL, MIME: "video/mp4", Title: syntheticTitle}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Status(ctx); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if fixture.loads.Load() != 1 {
		t.Fatal("receiver never received load")
	}
	mu.Lock()
	log := trace.String()
	mu.Unlock()
	token := strings.Contains(log, "SYNTHETIC_CAPABILITY_MARKER")
	title := strings.Contains(log, syntheticTitle)
	t.Logf("actual TLS fixture loads=%d debug_capability=%v debug_title=%v", fixture.loads.Load(), token, title)
	if token || title {
		t.Fatal("Cast debug trace exposed media capability or title")
	}
	if !strings.Contains(log, "LOAD") || !strings.Contains(log, "MEDIA_STATUS") {
		t.Fatal("missing useful message types")
	}
}

func TestIndependentCastDebugRedactsUnknownFrameMetadata(t *testing.T) {
	for _, input := range []string{
		`{"type":"SYNTHETIC_PRIVATE_TITLE","requestId":5,"customData":"SYNTHETIC_CAPABILITY_MARKER"}`,
		`{"type":"LOAD","contentId":"SYNTHETIC_CAPABILITY_MARKER"`,
	} {
		got := debugPayload([]byte(input))
		if strings.Contains(got, "SYNTHETIC_") {
			t.Fatal("unknown or invalid frame leaked content")
		}
	}
	if debugNamespace("SYNTHETIC_PRIVATE_TITLE") != "other" {
		t.Fatal("unknown namespace exposed")
	}
}

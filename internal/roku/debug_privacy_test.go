package roku

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestIndependentECPDebugDoesNotExposeMediaCapabilityOrLiteral(t *testing.T) {
	var mu sync.Mutex
	var trace strings.Builder
	SetDebug(func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(&trace, format+"\n", args...)
	})
	defer SetDebug(nil)
	var seenURL, seenTitle, seenLiteral bool
	capURL := "http://127.0.0.1:8765/media.mp4?t=SYNTHETIC_CAPABILITY_MARKER"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/input/782875":
			seenURL = r.URL.Query().Get("videoURL") == capURL
			seenTitle = r.URL.Query().Get("videoName") == "SYNTHETIC_PRIVATE_TITLE"
			w.WriteHeader(http.StatusForbidden)
		case "/keypress/Lit_X":
			seenLiteral = true
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer server.Close()
	c := NewClient("fixture.invalid", 8060)
	c.BaseURL = server.URL
	c.HTTP = server.Client()
	err := c.Input(context.Background(), "782875", url.Values{"videoURL": {capURL}, "videoName": {"SYNTHETIC_PRIVATE_TITLE"}})
	if err == nil {
		t.Fatal("expected HTTP403")
	}
	if err := c.KeypressLiteral(context.Background(), "X"); err != nil {
		t.Fatal(err)
	}
	if err := c.Keypress(context.Background(), "Fwd"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	log := trace.String()
	wire := seenURL && seenTitle && seenLiteral
	mu.Unlock()
	if !wire {
		t.Fatal("receiver did not get exact input")
	}
	token := strings.Contains(log, "SYNTHETIC_CAPABILITY_MARKER")
	title := strings.Contains(log, "SYNTHETIC_PRIVATE_TITLE")
	literal := strings.Contains(log, "Lit_X")
	errToken := strings.Contains(err.Error(), "SYNTHETIC_CAPABILITY_MARKER")
	t.Logf("actual HTTP request preserved=%v debug_capability=%v debug_title=%v debug_literal=%v error_capability=%v", wire, token, title, literal, errToken)
	if token || title || literal || errToken {
		t.Fatal("ECP debug/error exposed media or typed text")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	transportErr := c.Input(cancelled, "782875", url.Values{"videoURL": {capURL}})
	if !errors.Is(transportErr, context.Canceled) || strings.Contains(transportErr.Error(), "SYNTHETIC_CAPABILITY_MARKER") {
		t.Fatal("transport error did not preserve cancellation or exposed URL")
	}
	t.Log("cancelled transport: errors.Is(context.Canceled)=true, capability absent")
	if !strings.Contains(log, "Fwd") || !strings.Contains(err.Error(), "403") {
		t.Fatal("missing actionable protocol diagnosis")
	}
}

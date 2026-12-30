package cast

import (
	"context"
	"encoding/binary"
	"net"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"
)

// TestAndroidTVAVDReceiverPlayback is an opt-in, real receiver test. The
// workflow forwards the AVD's TCP 8009 to CAST_AVD_ENDPOINT and sets
// CAST_AVD_MEDIA_HOST to the emulator's host-side NAT alias. Ordinary Go test
// runs skip it; Cast state unit tests are not receiver evidence.
func TestAndroidTVAVDReceiverPlayback(t *testing.T) {
	endpoint := os.Getenv("CAST_AVD_ENDPOINT")
	if endpoint == "" {
		t.Skip("set CAST_AVD_ENDPOINT to opt in to an Android TV AVD receiver test")
	}

	mediaHost := os.Getenv("CAST_AVD_MEDIA_HOST")
	if mediaHost == "" {
		mediaHost = "10.0.2.2"
	}

	listener, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/synthetic.wav" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(syntheticWAV(12))
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	})

	port := listener.Addr().(*net.TCPAddr).Port
	mediaURL := "http://" + net.JoinHostPort(mediaHost, strconv.Itoa(port)) + "/synthetic.wav"
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	session, err := NewSessionAddr(ctx, endpoint)
	if err != nil {
		t.Fatalf("Cast v2 TLS/session/Default Media Receiver launch failed at %s: %v", endpoint, err)
	}
	t.Cleanup(func() { _ = session.Close() })

	if err := session.Load(ctx, Media{URL: mediaURL, MIME: "audio/wav", Title: "CastUI synthetic AVD qualification", Duration: 12 * time.Second}); err != nil {
		t.Fatalf("LOAD %s failed: %v", mediaURL, err)
	}
	waitAVDState(t, ctx, session, "PLAYING", 0)

	if err := session.Pause(ctx); err != nil {
		t.Fatalf("PAUSE failed: %v", err)
	}
	waitAVDState(t, ctx, session, "PAUSED", 0)

	if err := session.Play(ctx); err != nil {
		t.Fatalf("PLAY/resume failed: %v", err)
	}
	if err := session.Seek(ctx, 4*time.Second); err != nil {
		t.Fatalf("SEEK failed: %v", err)
	}
	waitAVDState(t, ctx, session, "PLAYING", 3*time.Second)

	if err := session.Stop(ctx); err != nil {
		t.Fatalf("STOP failed: %v", err)
	}
	waitAVDState(t, ctx, session, "IDLE", 0)
}

func waitAVDState(t *testing.T, ctx context.Context, s *Session, want string, minPosition time.Duration) {
	t.Helper()
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	var last State
	for {
		state, err := s.Status(ctx)
		if err == nil {
			last = state
			if state.PlayerState == want && state.Position >= minPosition {
				t.Logf("receiver state=%s position=%s duration=%s", state.PlayerState, state.Position, state.Duration)
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for state %s at position >= %s: last=%+v; context: %v", want, minPosition, last, ctx.Err())
		case <-ticker.C:
		}
	}
}

func syntheticWAV(seconds int) []byte {
	const sampleRate = 8000
	const channels = 1
	const bitsPerSample = 16
	dataSize := seconds * sampleRate * channels * (bitsPerSample / 8)
	data := make([]byte, 44+dataSize)
	copy(data[0:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], uint32(36+dataSize))
	copy(data[8:12], "WAVE")
	copy(data[12:16], "fmt ")
	binary.LittleEndian.PutUint32(data[16:20], 16)
	binary.LittleEndian.PutUint16(data[20:22], 1)
	binary.LittleEndian.PutUint16(data[22:24], channels)
	binary.LittleEndian.PutUint32(data[24:28], sampleRate)
	binary.LittleEndian.PutUint32(data[28:32], sampleRate*channels*(bitsPerSample/8))
	binary.LittleEndian.PutUint16(data[32:34], channels*(bitsPerSample/8))
	binary.LittleEndian.PutUint16(data[34:36], bitsPerSample)
	copy(data[36:40], "data")
	binary.LittleEndian.PutUint32(data[40:44], uint32(dataSize))
	for i := 0; i < dataSize/2; i++ {
		// Quiet deterministic sine-like waveform without external media.
		v := int16((i%80 - 40) * 256)
		binary.LittleEndian.PutUint16(data[44+i*2:46+i*2], uint16(v))
	}
	return data
}

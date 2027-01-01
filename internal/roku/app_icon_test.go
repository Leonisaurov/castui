package roku

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func pngFixture(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 220, G: 25, B: 60, A: 255})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestAppIconUsesFixedECPRouteAndRejectsUnsafeResponses(t *testing.T) {
	body := pngFixture(t, 32, 24)
	var gotPath string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(body)
	}))
	defer s.Close()
	c := NewClient("fixture", 0)
	c.BaseURL = s.URL
	got, err := c.AppIcon(context.Background(), "782875")
	if err != nil || !bytes.Equal(got, body) || gotPath != "/query/icon/782875" {
		t.Fatalf("icon route/data: path=%q bytes=%d err=%v", gotPath, len(got), err)
	}
	if safe := debugECPPath("/query/icon/782875?token=synthetic"); safe != "/query/icon/<app>" {
		t.Fatalf("icon path log was not redacted: %q", safe)
	}
	for _, bad := range []string{"../../other", "12?redirect=x", "", "1234567890123"} {
		if _, err := c.AppIcon(context.Background(), bad); err == nil {
			t.Errorf("accepted unsafe app id %q", bad)
		}
	}
	for name, handler := range map[string]http.HandlerFunc{
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://example.invalid/icon", http.StatusFound)
		},
		"corrupt": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("bad"))
		},
		"wrong-type": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write(body)
		},
		"oversize-body": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Length", fmt.Sprint(maxAppIconBytes+1))
			_, _ = w.Write(make([]byte, maxAppIconBytes+1))
		},
		"oversize-dimensions": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngFixture(t, 513, 2))
		},
	} {
		t.Run(name, func(t *testing.T) {
			badServer := httptest.NewServer(handler)
			defer badServer.Close()
			cc := NewClient("fixture", 0)
			cc.BaseURL = badServer.URL
			if _, err := cc.AppIcon(context.Background(), "12"); err == nil {
				t.Fatal("unsafe icon response accepted")
			}
		})
	}
}

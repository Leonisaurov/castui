//go:build android

package credential

import (
	"errors"
	"testing"
)

func TestPlatformBackendFailsClosedOnAndroid(t *testing.T) {
	backend, err := PlatformBackend()
	if backend != nil || !errors.Is(err, ErrBackendUnavailable) {
		t.Fatalf("PlatformBackend() = (%v, %v), want (nil, ErrBackendUnavailable)", backend, err)
	}
}

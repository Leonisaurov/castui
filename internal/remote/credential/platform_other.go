//go:build !linux && !android

package credential

// PlatformBackend returns ErrBackendUnavailable when no secure platform
// backend is implemented, without substituting Memory or a plaintext file.
func PlatformBackend() (Backend, error) {
	return nil, ErrBackendUnavailable
}

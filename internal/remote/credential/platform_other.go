//go:build !linux

package credential

// PlatformBackend returns the operating system's secure credential backend
// when one is implemented for the current platform. Only Linux Secret
// Service is implemented in this repository; other platforms fail closed
// with ErrBackendUnavailable rather than substituting Memory or a file.
func PlatformBackend() (Backend, error) {
	return nil, ErrBackendUnavailable
}

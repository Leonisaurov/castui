//go:build android

package credential

// PlatformBackend reports unavailable until CastUI has an Android/Termux
// secure credential backend. It never substitutes an unprotected file.
func PlatformBackend() (Backend, error) {
	return nil, ErrBackendUnavailable
}

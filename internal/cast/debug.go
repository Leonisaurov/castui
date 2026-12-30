package cast

import "sync"

// Debug logging is opt-in: main installs a function only when --debug is set,
// so the zero value (nil) keeps the protocol silent. A package-level hook is
// enough for a CLI with one session and keeps the logger out of every API.
var (
	debugMu sync.RWMutex
	debugf  func(format string, args ...any)
)

// SetDebug installs the debug logger (nil disables it).
func SetDebug(fn func(format string, args ...any)) {
	debugMu.Lock()
	debugf = fn
	debugMu.Unlock()
}

func logf(format string, args ...any) {
	debugMu.RLock()
	fn := debugf
	debugMu.RUnlock()
	if fn != nil {
		fn(format, args...)
	}
}

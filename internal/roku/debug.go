package roku

import "sync"

// Debug logging is opt-in (--debug in the CLI).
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

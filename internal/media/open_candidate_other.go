//go:build !aix && !darwin && !dragonfly && !freebsd && !illumos && !linux && !netbsd && !openbsd && !solaris

package media

import "os"

func openMediaCandidate(path string) (*os.File, error) { return os.Open(path) }

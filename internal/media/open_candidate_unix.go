//go:build aix || darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd || solaris

package media

import (
	"os"
	"syscall"
)

// openMediaCandidate uses nonblocking mode so a path swapped to a FIFO after
// the preliminary Stat cannot hang SetFile. SetFile then validates this exact
// descriptor and rejects it unless it is the same regular file observed by
// Stat.
func openMediaCandidate(path string) (*os.File, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	if f == nil {
		_ = syscall.Close(fd)
		return nil, os.ErrInvalid
	}
	return f, nil
}

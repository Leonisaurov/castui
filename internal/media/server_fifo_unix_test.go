//go:build aix || darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd || solaris

package media

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAuditSetFileRejectsFIFOWithoutWaitingForWriter(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "video.mp4")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("FIFO creation unavailable: %v", err)
	}
	symlink := filepath.Join(dir, "linked.mp4")
	if err := os.Symlink(fifo, symlink); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, path := range []string{fifo, symlink} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			type result struct{ err error }
			done := make(chan result, 1)
			go func() {
				_, _, err := (&Server{}).SetFile(path)
				done <- result{err: err}
			}()
			select {
			case got := <-done:
				if got.err == nil || !strings.Contains(got.err.Error(), "not a regular file") {
					t.Fatalf("SetFile error = %v, want non-regular rejection", got.err)
				}
			case <-time.After(250 * time.Millisecond):
				// A broken implementation using a blocking open is released before
				// the failure is reported, so this regression test leaves no stuck
				// goroutine behind.
				fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
				if err == nil {
					_ = syscall.Close(fd)
				}
				got := <-done
				t.Fatalf("SetFile waited for a FIFO writer before returning: %v", got.err)
			}
		})
	}
}

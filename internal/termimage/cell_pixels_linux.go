//go:build linux || android

package termimage

import "golang.org/x/sys/unix"

// DetectCellPixels reads the kernel's current terminal geometry without
// sending a query or consuming terminal input.
func DetectCellPixels(fd uintptr) CellPixels {
	winsize, err := unix.IoctlGetWinsize(int(fd), unix.TIOCGWINSZ)
	if err != nil {
		return DefaultCellPixels()
	}
	return CellPixelsFromTerminalSize(int(winsize.Col), int(winsize.Row), int(winsize.Xpixel), int(winsize.Ypixel))
}

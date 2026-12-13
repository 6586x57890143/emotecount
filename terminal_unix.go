//go:build !windows

package emotecount

import "golang.org/x/sys/unix"

func enableTerminal() {}
func terminalSize() (int, int) {
	if size, e := unix.IoctlGetWinsize(1, unix.TIOCGWINSZ); e == nil && size.Col > 0 && size.Row > 0 {
		return int(size.Col), int(size.Row)
	}
	return 100, 50
}

//go:build windows

package emotecount

import "golang.org/x/sys/windows"

func enableTerminal() {
	var mode uint32
	h := windows.Handle(windows.Stdout)
	if windows.GetConsoleMode(h, &mode) == nil {
		_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
}
func terminalSize() (int, int) {
	var info windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(windows.Stdout, &info) == nil {
		return int(info.Window.Right - info.Window.Left + 1), int(info.Window.Bottom - info.Window.Top + 1)
	}
	return 100, 50
}

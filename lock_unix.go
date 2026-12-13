//go:build !windows

package emotecount

import (
	"golang.org/x/sys/unix"
	"os"
)

func lockFile(f *os.File) error         { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
func replaceFile(from, to string) error { return os.Rename(from, to) }

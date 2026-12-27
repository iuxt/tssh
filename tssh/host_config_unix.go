//go:build !windows

package tssh

import (
	"os"

	"golang.org/x/sys/unix"
)

func tryConfigLock(file *os.File) error {
	for {
		err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		switch err {
		case unix.EINTR:
			continue
		case unix.EWOULDBLOCK:
			return errConfigBusy
		default:
			return err
		}
	}
}

func releaseConfigLock(file *os.File) {
	_ = file.Close()
}

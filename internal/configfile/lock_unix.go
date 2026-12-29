//go:build !windows

package configfile

import (
	"os"

	"golang.org/x/sys/unix"
)

func tryLock(file *os.File) error {
	for {
		err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		switch err {
		case unix.EINTR:
			continue
		case unix.EWOULDBLOCK:
			return errBusy
		default:
			return err
		}
	}
}

func releaseLock(file *os.File) {
	_ = file.Close()
}

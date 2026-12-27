package tssh

import (
	"os"

	"golang.org/x/sys/windows"
)

func tryConfigLock(file *os.File) error {
	const flags = windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY
	err := windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, 1, 0, &windows.Overlapped{})
	if err == windows.ERROR_LOCK_VIOLATION {
		return errConfigBusy
	}
	return err
}

func releaseConfigLock(file *os.File) {
	// Unlock synchronously so a subsequent save can acquire the range immediately.
	_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &windows.Overlapped{})
	_ = file.Close()
}

package server

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
)

// Lock one byte beyond any possible receipt. Windows byte-range locks are
// mandatory; this leaves the receipt itself readable by its owning handle.
func lockCapture(f *os.File) error {
	overlap := windows.Overlapped{Offset: 4096}
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &overlap)
}
func captureBusy(err error) bool { return errors.Is(err, windows.ERROR_LOCK_VIOLATION) }
func moveCapture(src, dst string) error {
	from, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	return windows.MoveFile(from, to)
}

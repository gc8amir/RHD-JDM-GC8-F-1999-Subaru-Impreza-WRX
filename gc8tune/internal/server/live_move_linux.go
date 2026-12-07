//go:build linux

package server

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
)

func moveCapture(src, dst string) error {
	err := unix.Renameat2(unix.AT_FDCWD, src, unix.AT_FDCWD, dst, unix.RENAME_NOREPLACE)
	if !errors.Is(err, unix.ENOSYS) && !errors.Is(err, unix.EOPNOTSUPP) && !errors.Is(err, unix.EINVAL) {
		return err
	}
	if err := os.Link(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}

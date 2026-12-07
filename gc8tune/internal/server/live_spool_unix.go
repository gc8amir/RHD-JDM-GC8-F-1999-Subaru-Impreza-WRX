//go:build !windows

package server

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
)

func lockCapture(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
func captureBusy(err error) bool   { return errors.Is(err, unix.EWOULDBLOCK) }

//go:build !linux && !darwin && !windows

package server

import "os"

func moveCapture(src, dst string) error {
	if err := os.Link(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}

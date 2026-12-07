package main

import "golang.org/x/sys/windows"

func documentsFolder(fallback string) string {
	path, err := windows.KnownFolderPath(windows.FOLDERID_Documents, windows.KF_FLAG_DONT_VERIFY)
	if err != nil || path == "" {
		return fallback
	}
	return path
}

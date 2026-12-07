//go:build !windows

package main

func documentsFolder(fallback string) string { return fallback }

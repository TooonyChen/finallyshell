//go:build !windows

package main

// rdpPasswordLine is empty where mstsc does not read the file: the
// clients of Linux and macOS take no password in it.
func rdpPasswordLine(string) string { return "" }

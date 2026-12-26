//go:build !windows

package main

import "os"

// inWindow is for Windows. The Mac app has its own window, in mac/main.swift.
func inWindow() bool { return false }

func settingsDir() (string, error) { return os.UserConfigDir() }

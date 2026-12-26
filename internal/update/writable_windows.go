package update

// Only the Mac app updates itself, so nothing on Windows is ever replaced.
func writable(string) bool { return false }

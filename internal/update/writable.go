//go:build !windows

package update

import "syscall"

func writable(dir string) bool { return syscall.Access(dir, 2) == nil } // 2 asks about writing

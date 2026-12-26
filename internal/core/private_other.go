//go:build !windows

package core

import "os"

// privateDir makes the folder if it is not there, for this account alone.
func privateDir(dir string) error { return os.MkdirAll(dir, 0o700) }

// openPrivate opens a file that only this account can use, making it if need be.
func openPrivate(path string, flag int) (*os.File, error) { return os.OpenFile(path, flag, 0o600) }

// privateCopy lets only this account use a file that something else has written.
func privateCopy(path string) error { return os.Chmod(path, 0o600) }

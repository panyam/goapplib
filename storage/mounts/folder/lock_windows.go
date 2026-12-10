//go:build windows

package folder

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockFile holds an exclusive lock on f until f is closed, as lock_unix.go's does.
func lockFile(f *os.File) error {
	ol := new(windows.Overlapped)
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, ol)
}

//go:build unix

package folder

import (
	"os"
	"syscall"
)

// lockFile holds an exclusive advisory lock on f until f is closed. Every process that writes the
// folder through a Driver takes the same lock, so an IfMatch check and its write can't interleave
// with another process's.
func lockFile(f *os.File) error {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if err != syscall.EINTR {
			return err
		}
	}
}

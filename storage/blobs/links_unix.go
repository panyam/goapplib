//go:build unix

package blobs

import (
	"io/fs"
	"os"
	"syscall"
)

// linkCount is how many hard links the file at p under root has, from fi, or 1 when the system
// doesn't say.
func linkCount(_ *os.Root, _ string, fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink)
	}
	return 1
}

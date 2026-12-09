//go:build unix

package blobs

import (
	"io/fs"
	"syscall"
)

// linkCount is how many hard links fi's file has, or 1 when the system doesn't say.
func linkCount(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink)
	}
	return 1
}

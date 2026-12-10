//go:build darwin || ios || freebsd || netbsd

package blobs

import (
	"io/fs"
	"syscall"
	"time"
)

const atimeKept = true

// accessTime is fi's atime, or its mtime when the system doesn't say.
func accessTime(fi fs.FileInfo) time.Time {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Atimespec.Unix())
	}
	return fi.ModTime()
}

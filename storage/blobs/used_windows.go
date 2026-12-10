//go:build windows

package blobs

import (
	"io/fs"
	"syscall"
	"time"
)

const atimeKept = true

// accessTime is fi's last access time, or its mtime when the system doesn't say.
func accessTime(fi fs.FileInfo) time.Time {
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, d.LastAccessTime.Nanoseconds())
	}
	return fi.ModTime()
}

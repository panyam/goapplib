//go:build !linux && !openbsd && !dragonfly && !solaris && !illumos && !android && !darwin && !ios && !freebsd && !netbsd && !windows

package blobs

import (
	"io/fs"
	"time"
)

// atimeKept is false where accessTime can't read an atime, so a use marks the mtime too.
const atimeKept = false

// accessTime is fi's mtime, since this system's atime isn't read here.
func accessTime(fi fs.FileInfo) time.Time { return fi.ModTime() }

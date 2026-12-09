//go:build !unix && !windows

package blobs

import (
	"io/fs"
	"os"
)

// linkCount is 1 where the system reports no hard links, so Trim may remove a copy a view still
// links. The view keeps its bytes, and only the space isn't freed.
func linkCount(*os.Root, string, fs.FileInfo) uint64 { return 1 }

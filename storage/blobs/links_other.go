//go:build !unix

package blobs

import "io/fs"

// linkCount is 1 where the system doesn't report hard links through fs.FileInfo, so Trim may remove
// a copy a view still links. The view keeps its bytes, and only the space isn't freed.
func linkCount(fs.FileInfo) uint64 { return 1 }

//go:build !unix && !windows

package folder

import "os"

// lockFile takes no lock where the OS offers none to Go, such as js/wasm, where one process is all
// there is. The Driver's own per-file lock still holds within it.
func lockFile(*os.File) error { return nil }

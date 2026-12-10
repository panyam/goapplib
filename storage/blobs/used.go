package blobs

import (
	"io/fs"
	"time"
)

// A copy's mtime is the time it was written, and nothing here moves it afterwards (agni#2327). A
// folder view hard-links the copy, so the view's file shares its mtime, and a reader that stamps a
// file by its mtime would see a read as an edit. A read, or a Put of bytes the Dir already holds,
// marks the copy used by its atime instead. Trim's order and Sweep's grace read lastUsed, the
// later of the two.

// lastUsed is when the copy fi describes was last written, read or put again.
func lastUsed(fi fs.FileInfo) time.Time {
	if a := accessTime(fi); a.After(fi.ModTime()) {
		return a
	}
	return fi.ModTime()
}

// markUsed marks the file at p used now, keeping its mtime where the system's atime can be read.
// chtimes is os.Chtimes or an os.Root's Chtimes.
func markUsed(chtimes func(string, time.Time, time.Time) error, stat func(string) (fs.FileInfo, error), p string) error {
	now := time.Now()
	if !atimeKept {
		return chtimes(p, now, now)
	}
	fi, err := stat(p)
	if err != nil {
		return err
	}
	return chtimes(p, now, fi.ModTime())
}

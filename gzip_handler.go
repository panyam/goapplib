package goapplib

import "net/http"

// GzipFileServer serves the files in root, and sends a precompressed .gz copy beside a file in its
// place when the request accepts gzip. It is PrecompressedFileServer(root, "gzip"), and the notes
// there apply: any file type can have a copy, and a copy older than its file is skipped.
//
// Deprecated: use PrecompressedFileServer, which also serves .br and .zst copies.
func GzipFileServer(root http.FileSystem) http.Handler {
	return PrecompressedFileServer(root, "gzip")
}

package goapplib

import (
	"net/http"

	"github.com/panyam/goapplib/static"
)

// PrecompressedFileServer serves the files in root, and sends a precompressed copy written beside a
// file in its place when the request accepts that copy's encoding (#279). Say a page asks for
// /app.wasm with "Accept-Encoding: gzip, br" and the folder holds app.wasm, app.wasm.br and
// app.wasm.gz. The browser gets app.wasm.br with Content-Encoding br.
//
// encodings lists the encodings to look for, in the server's order of preference, from "br" (.br),
// "zstd" (.zst) and "gzip" (.gz). With none it looks for all three, in that order. It panics on any
// other name, since that is a mistake in the caller's code. The request's Accept-Encoding limits the
// list, and a q=0 there refuses an encoding.
//
// A copy older than its file holds the file's old bytes, so it is skipped. Any file type can have a
// copy. Every answer carries Vary: Accept-Encoding, and the source file's Content-Type. A copy of a
// file whose type mime doesn't know goes out as application/octet-stream, rather than the type
// sniffed from the encoded bytes. Every answer has a strong ETag, a hash of the bytes sent, so a
// repeat request gets a 304. The hash is worked out once for each file name, size and modification
// time.
//
// It sets no Cache-Control. static.FileServer can set it from each file's name, and can also compress
// a file that has no copy. A directory or a missing file goes to
// http.FileServer, so a directory's index.html goes out plain.
func PrecompressedFileServer(root http.FileSystem, encodings ...string) http.Handler {
	return static.FileServer(root, static.Options{Copies: encodings})
}

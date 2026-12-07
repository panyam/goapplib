package goapplib

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"sync"
	"time"

	"github.com/panyam/goapplib/internal/acceptenc"
)

// precompressedExt maps each encoding PrecompressedFileServer knows to the suffix of its copy.
var precompressedExt = map[string]string{"br": ".br", "zstd": ".zst", "gzip": ".gz"}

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
// It sets no Cache-Control: an app with versioned asset URLs wants immutable, and one without wants
// no-cache. Set it in a handler around this one. A directory or a missing file goes to
// http.FileServer, so a directory's index.html goes out plain.
func PrecompressedFileServer(root http.FileSystem, encodings ...string) http.Handler {
	if len(encodings) == 0 {
		encodings = []string{"br", "zstd", "gzip"}
	}
	for _, e := range encodings {
		if _, ok := precompressedExt[e]; !ok {
			panic(fmt.Sprintf("goapplib: PrecompressedFileServer doesn't know the encoding %q", e))
		}
	}
	files := http.FileServer(root)
	tags := &etagCache{byKey: map[string]string{}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Clean("/" + r.URL.Path)
		f, err := root.Open(name)
		if err != nil {
			files.ServeHTTP(w, r)
			return
		}
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			f.Close()
			files.ServeHTTP(w, r)
			return
		}
		sent, sentStat, encoding := f, st, ""
		for _, enc := range acceptenc.Allowed(r.Header.Get("Accept-Encoding"), encodings) {
			c, err := root.Open(name + precompressedExt[enc])
			if err != nil {
				continue
			}
			cs, err := c.Stat()
			if err != nil || cs.IsDir() || cs.ModTime().Before(st.ModTime()) {
				c.Close()
				continue
			}
			f.Close()
			sent, sentStat, encoding = c, cs, enc
			break
		}
		defer sent.Close()
		h := w.Header()
		h.Add("Vary", "Accept-Encoding")
		ctype := mime.TypeByExtension(path.Ext(name))
		if ctype == "" && encoding != "" {
			ctype = "application/octet-stream"
		}
		if ctype != "" {
			h.Set("Content-Type", ctype)
		}
		if encoding != "" {
			h.Set("Content-Encoding", encoding)
		}
		if tag, err := tags.of(name+"\x00"+encoding, sentStat.Size(), sentStat.ModTime(), sent); err == nil {
			h.Set("ETag", tag)
		}
		http.ServeContent(w, r, name, st.ModTime(), sent)
	})
}

// etagCache keeps each file's ETag by its name, size and modification time, so a large file is
// hashed once rather than on every request. The tag hashes the bytes sent, so two servers sending
// the same file agree on it whatever their files' times.
type etagCache struct {
	mu    sync.Mutex
	byKey map[string]string
}

func (c *etagCache) of(name string, size int64, mod time.Time, f io.ReadSeeker) (string, error) {
	key := name + "\x00" + mod.UTC().Format(time.RFC3339Nano) + "\x00" + strconv.FormatInt(size, 10)
	c.mu.Lock()
	tag, ok := c.byKey[key]
	c.mu.Unlock()
	if ok {
		return tag, nil
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	tag = `"` + hex.EncodeToString(h.Sum(nil))[:32] + `"`
	c.mu.Lock()
	c.byKey[key] = tag
	c.mu.Unlock()
	return tag, nil
}

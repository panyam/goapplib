// Package static serves an app's static files: the copies a build compressed, an ETag on each
// answer, and a cache lifetime from the file's name (#279).
package static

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

// copyExt maps each encoding FileServer looks for to the suffix of its copy.
var copyExt = map[string]string{"br": ".br", "zstd": ".zst", "gzip": ".gz"}

// Options configures FileServer.
type Options struct {
	// Copies lists the encodings of the copies to look for beside a file, in the server's order of
	// preference, from "br" (.br), "zstd" (.zst) and "gzip" (.gz). Empty means all three, in that
	// order. A copy older than its file is skipped.
	Copies []string
}

// FileServer serves the files in root. Every file has a strong ETag, a hash of the bytes sent, so a
// repeat request gets a 304. It panics on a name in Copies that it doesn't know, since that is a
// mistake in the caller's code. A directory or a missing file goes to http.FileServer.
func FileServer(root http.FileSystem, opts Options) http.Handler {
	encodings := opts.Copies
	if len(encodings) == 0 {
		encodings = []string{"br", "zstd", "gzip"}
	}
	for _, e := range encodings {
		if _, ok := copyExt[e]; !ok {
			panic(fmt.Sprintf("static: FileServer doesn't know the encoding %q", e))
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
			c, err := root.Open(name + copyExt[enc])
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

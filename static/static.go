// Package static serves an app's static files: the copies a build compressed, an ETag on each
// answer, and a cache lifetime from the file's name (#279).
package static

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/panyam/goapplib/compress"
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
	// Encoders compress a text or wasm file that has no copy the request accepts, strongest first.
	// The first request that needs an encoding waits for it, and later ones get the same bytes from
	// memory. The server holds one compressed copy of each file for each encoder. Empty means such a
	// file goes out plain. Files embedded in the binary usually want this, since committing copies
	// beside them would double their size in the repo.
	Encoders []compress.Encoder
	// MaxCompress is the largest file Encoders compress, in bytes. 0 means 8 MB.
	MaxCompress int64
	// Hashed reports whether a file's name has a hash of its content, so new content always has a new
	// name. A browser keeps such a file for a year without asking again. It asks about every other
	// file each time, and gets a 304 when nothing changed. HashedName knows esbuild's names. nil sets
	// no Cache-Control.
	//
	// A wrong yes leaves browsers on an old file for a year. A wrong no costs one small request.
	Hashed func(name string) bool
}

const (
	keepForever = "public, max-age=31536000, immutable"
	askEachTime = "no-cache"
)

// esbuildHash is esbuild's "-" and eight base32 characters before the extension, as in
// chunk-I5SY67OQ.js. A source map has its script's name and hash.
var esbuildHash = regexp.MustCompile(`-[A-Z2-7]{8}(\.[a-z0-9]+)+$`)

// hexHash is a hash in hex after a "-" or a ".", as in app.3f2a9c1b.js.
var hexHash = regexp.MustCompile(`[-.]([0-9a-f]{8,64})(\.[a-z0-9]+)+$`)

// HashedName reports whether name looks like one esbuild gave a chunk, or has at least eight hex
// digits before its extension. Vite's and Rollup's default hashes mix cases and can look like a word,
// so it says no to those. For Vite, pass a func that checks for its assets/ folder.
func HashedName(name string) bool {
	if esbuildHash.MatchString(name) {
		return true
	}
	m := hexHash.FindStringSubmatch(name)
	return m != nil && strings.ContainsAny(m[1], "0123456789") && strings.ContainsAny(m[1], "abcdef")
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
	made := newMadeCopies(opts)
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
			if opts.Hashed != nil {
				w.Header().Set("Cache-Control", askEachTime)
			}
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
		var content io.ReadSeeker = sent
		size := sentStat.Size()
		if encoding == "" {
			if enc, b := made.of(name, st, f, r.Header.Get("Accept-Encoding")); enc != "" {
				content, encoding, size = bytes.NewReader(b), enc, int64(len(b))
			}
		}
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
		if tag, err := tags.of(name+"\x00"+encoding, size, sentStat.ModTime(), content); err == nil {
			h.Set("ETag", tag)
		}
		if opts.Hashed != nil {
			h.Set("Cache-Control", askEachTime)
			if opts.Hashed(name) {
				h.Set("Cache-Control", keepForever)
			}
		}
		http.ServeContent(w, r, name, st.ModTime(), content)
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

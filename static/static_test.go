package static

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/panyam/goapplib/compress"
)

var script = strings.Repeat("console.log('hello');\n", 200)

// counted is gzip under the given name, and counts the streams it makes.
func counted(name string, n *atomic.Int64) compress.Encoder {
	return compress.Encoder{Name: name, NewWriter: func(dst io.Writer) (compress.Writer, error) {
		return &countedWriter{gzip.NewWriter(dst), n}, nil
	}}
}

type countedWriter struct {
	*gzip.Writer
	n *atomic.Int64
}

func (w *countedWriter) Close() error { w.n.Add(1); return w.Writer.Close() }

func get(h http.Handler, path string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func unzip(t *testing.T, b []byte) string {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestFileWithNoCopyIsCompressedOnce(t *testing.T) {
	var n atomic.Int64
	files := fstest.MapFS{"app.js": {Data: []byte(script)}}
	h := FileServer(http.FS(files), Options{Encoders: []compress.Encoder{counted("br", &n), counted("gzip", &n)}})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			w := get(h, "/app.js", "Accept-Encoding", "gzip, br")
			if w.Header().Get("Content-Encoding") != "br" || unzip(t, w.Body.Bytes()) != script {
				t.Errorf("Content-Encoding %q, %d bytes", w.Header().Get("Content-Encoding"), w.Body.Len())
			}
		})
	}
	wg.Wait()
	if n.Load() != 1 {
		t.Errorf("compressed %d times for 8 requests, want 1", n.Load())
	}
	if w := get(h, "/app.js", "Accept-Encoding", "gzip"); w.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("a gzip-only client got Content-Encoding %q", w.Header().Get("Content-Encoding"))
	}
	if w := get(h, "/app.js"); w.Header().Get("Content-Encoding") != "" || w.Body.String() != script {
		t.Errorf("a client taking no encoding got %q", w.Header().Get("Content-Encoding"))
	}

	files["app.js"] = &fstest.MapFile{Data: []byte(script + "more()"), ModTime: time.Now()}
	if w := get(h, "/app.js", "Accept-Encoding", "gzip"); unzip(t, w.Body.Bytes()) != script+"more()" {
		t.Error("a changed file went out with its old copy")
	}
}

func TestCompressedFileHasItsOwnETag(t *testing.T) {
	h := FileServer(http.FS(fstest.MapFS{"app.js": {Data: []byte(script)}}), Options{Encoders: []compress.Encoder{compress.Gzip(9)}})
	plain, packed := get(h, "/app.js"), get(h, "/app.js", "Accept-Encoding", "gzip")
	tag := packed.Header().Get("ETag")
	if tag == "" || tag == plain.Header().Get("ETag") {
		t.Fatalf("ETags: plain %q, gzip %q", plain.Header().Get("ETag"), tag)
	}
	if w := get(h, "/app.js", "Accept-Encoding", "gzip", "If-None-Match", tag); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Errorf("a repeat got %d with %d bytes, want 304", w.Code, w.Body.Len())
	}
	if v := packed.Header().Get("Vary"); v != "Accept-Encoding" {
		t.Errorf("Vary = %q", v)
	}
}

func TestSomeFilesGoOutPlain(t *testing.T) {
	var n atomic.Int64
	h := FileServer(http.FS(fstest.MapFS{
		"logo.png": {Data: []byte(script)},
		"big.js":   {Data: []byte(strings.Repeat(script, 3))},
		"tiny.js":  {Data: []byte("x")},
	}), Options{Encoders: []compress.Encoder{counted("gzip", &n)}, MaxCompress: int64(len(script))})
	for _, p := range []string{"/logo.png", "/big.js", "/tiny.js"} {
		if w := get(h, p, "Accept-Encoding", "gzip"); w.Header().Get("Content-Encoding") != "" || w.Body.Len() == 0 {
			t.Errorf("%s: Content-Encoding %q, %d bytes", p, w.Header().Get("Content-Encoding"), w.Body.Len())
		}
	}
	if n.Load() != 1 {
		t.Errorf("compressed %d files, want only tiny.js", n.Load())
	}
}

func TestACopyOnDiskGoesFirst(t *testing.T) {
	var n atomic.Int64
	h := FileServer(http.FS(fstest.MapFS{"app.js": {Data: []byte(script)}, "app.js.br": {Data: []byte("from the build")}}),
		Options{Encoders: []compress.Encoder{counted("br", &n)}})
	if w := get(h, "/app.js", "Accept-Encoding", "br"); w.Body.String() != "from the build" || n.Load() != 0 {
		t.Errorf("got %q after %d compressions", w.Body.String(), n.Load())
	}
}

func TestCacheControlFollowsTheName(t *testing.T) {
	files := http.FS(fstest.MapFS{"app.js": {Data: []byte("a")}, "chunk-I5SY67OQ.js": {Data: []byte("b")}, "docs/index.html": {Data: []byte("c")}})
	h := FileServer(files, Options{Hashed: HashedName})
	for p, want := range map[string]string{"/app.js": askEachTime, "/chunk-I5SY67OQ.js": keepForever, "/docs/": askEachTime, "/gone-I5SY67OQ.js": ""} {
		if got := get(h, p).Header().Get("Cache-Control"); got != want {
			t.Errorf("%s: Cache-Control %q, want %q", p, got, want)
		}
	}
	if got := get(FileServer(files, Options{}), "/app.js").Header().Get("Cache-Control"); got != "" {
		t.Errorf("with no Hashed: Cache-Control %q, want none", got)
	}
}

func TestHashedName(t *testing.T) {
	for name, want := range map[string]bool{
		"/chunk-I5SY67OQ.js": true, "/blocks/chunk-RDHFDU2Q.js.map": true, "/app.3f2a9c1b.css": true, "/x-0123456789abcdef.js": true,
		"/app.js": false, "/DockviewWorkspace-overview.js": false, "/report-20261231.js": false, "/a-defaced.js": false, "/a-deadbeef.js": false,
		"/index-Bq3kXz_9.js": false, "/I5SY67OQ.js": false,
	} {
		if got := HashedName(name); got != want {
			t.Errorf("HashedName(%q) = %v", name, got)
		}
	}
}

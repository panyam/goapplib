package goapplib

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"
)

var (
	older = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newer = older.Add(time.Hour)
)

func precompressedFS() fstest.MapFS {
	return fstest.MapFS{
		"app.css":     {Data: []byte("plain css"), ModTime: older},
		"app.css.br":  {Data: []byte("br css"), ModTime: older},
		"app.css.zst": {Data: []byte("zstd css"), ModTime: older},
		"app.css.gz":  {Data: []byte("gzip css"), ModTime: older},
		// The .br was written before the file changed, so it holds the old bytes.
		"stale.js":    {Data: []byte("plain js"), ModTime: newer},
		"stale.js.br": {Data: []byte("old br js"), ModTime: older},
		"stale.js.gz": {Data: []byte("gzip js"), ModTime: newer},
		"data.xyzzy":    {Data: []byte("plain xyzzy"), ModTime: older},
		"data.xyzzy.gz": {Data: []byte("\x1f\x8b gzip xyzzy"), ModTime: older},
	}
}

func getEncoded(h http.Handler, path, accept string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if accept != "" {
		r.Header.Set("Accept-Encoding", accept)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestPrecompressedFileServerPicksTheServersFirstChoiceTheRequestAllows(t *testing.T) {
	h := PrecompressedFileServer(http.FS(precompressedFS()))
	for _, c := range []struct {
		accept, encoding, body string
	}{
		{"gzip, deflate, br, zstd", "br", "br css"},
		{"gzip, zstd", "zstd", "zstd css"},
		{"gzip, br;q=0, zstd;q=0", "gzip", "gzip css"},
		{"", "", "plain css"},
	} {
		w := getEncoded(h, "/app.css", c.accept)
		if w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != c.encoding || w.Body.String() != c.body {
			t.Errorf("Accept-Encoding %q: %d %q with Content-Encoding %q; want %q encoded %q", c.accept, w.Code, w.Body.String(), w.Header().Get("Content-Encoding"), c.body, c.encoding)
		}
		if got := w.Header().Get("Content-Type"); got != "text/css; charset=utf-8" {
			t.Errorf("Accept-Encoding %q: Content-Type %q, want the source file's text/css", c.accept, got)
		}
		if got := w.Header().Get("Vary"); got != "Accept-Encoding" {
			t.Errorf("Accept-Encoding %q: Vary %q, want Accept-Encoding", c.accept, got)
		}
	}
}

func TestPrecompressedFileServerSkipsACopyOlderThanItsFile(t *testing.T) {
	h := PrecompressedFileServer(http.FS(precompressedFS()))
	if w := getEncoded(h, "/stale.js", "br, gzip"); w.Header().Get("Content-Encoding") != "gzip" || w.Body.String() != "gzip js" {
		t.Errorf("GET /stale.js = %q with Content-Encoding %q; want the fresh .gz, not the stale .br", w.Body.String(), w.Header().Get("Content-Encoding"))
	}
	if w := getEncoded(h, "/stale.js", "br"); w.Header().Get("Content-Encoding") != "" || w.Body.String() != "plain js" {
		t.Errorf("GET /stale.js taking br alone = %q with Content-Encoding %q; want the plain file", w.Body.String(), w.Header().Get("Content-Encoding"))
	}
}

// An encoded copy of a file whose type the server doesn't know goes out as octet-stream. Sniffing the
// encoded bytes would name the type of the compression, not of the file.
func TestPrecompressedFileServerDoesNotSniffEncodedBytes(t *testing.T) {
	h := PrecompressedFileServer(http.FS(precompressedFS()))
	w := getEncoded(h, "/data.xyzzy", "gzip")
	if w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Content-Type") != "application/octet-stream" {
		t.Errorf("GET /data.xyzzy: Content-Encoding %q, Content-Type %q; want gzip, application/octet-stream", w.Header().Get("Content-Encoding"), w.Header().Get("Content-Type"))
	}
}

func TestPrecompressedFileServerAnswersARepeatWithNotModified(t *testing.T) {
	h := PrecompressedFileServer(http.FS(precompressedFS()))
	br := getEncoded(h, "/app.css", "br").Header().Get("ETag")
	plain := getEncoded(h, "/app.css", "").Header().Get("ETag")
	if br == "" || plain == "" || br == plain {
		t.Fatalf("ETags br %q and plain %q; want two different strong tags", br, plain)
	}
	if w := getEncoded(h, "/app.css", "br", "If-None-Match", br); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Errorf("GET /app.css with its br ETag = %d and %d bytes; want 304 and no body", w.Code, w.Body.Len())
	}
}

func TestPrecompressedFileServerServesOnlyTheEncodingsItWasGiven(t *testing.T) {
	h := PrecompressedFileServer(http.FS(precompressedFS()), "gzip")
	if w := getEncoded(h, "/app.css", "br, gzip"); w.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("a gzip-only server answered Content-Encoding %q, want gzip", w.Header().Get("Content-Encoding"))
	}
}

func TestPrecompressedFileServerHandsDirectoriesAndMissingFilesToFileServer(t *testing.T) {
	h := PrecompressedFileServer(http.FS(fstest.MapFS{"sub/index.html": {Data: []byte("<p>hi</p>")}}))
	if w := getEncoded(h, "/missing.js", "gzip"); w.Code != http.StatusNotFound {
		t.Errorf("GET /missing.js = %d, want 404", w.Code)
	}
	if w := getEncoded(h, "/sub/", "gzip"); w.Code != http.StatusOK || w.Body.String() != "<p>hi</p>" {
		t.Errorf("GET /sub/ = %d %q, want the index page", w.Code, w.Body.String())
	}
}

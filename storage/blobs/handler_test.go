package blobs_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/panyam/goapplib/storage/blobs"
)

// noFile hides Dir's OpenFile, so the handler streams the blob as it would from a bucket.
type noFile struct{ blobs.Store }

func newDir(t *testing.T) *blobs.Dir {
	t.Helper()
	d, err := blobs.NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func putBytes(t *testing.T, s blobs.Store, b []byte) blobs.Hash {
	t.Helper()
	h, err := s.Put(context.Background(), bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func serve(store blobs.Store, opts blobs.HandlerOptions) http.Handler {
	if opts.Allow == nil {
		opts.Allow = blobs.AllowAll
	}
	mux := http.NewServeMux()
	mux.Handle("/parts/", blobs.Handler(store, opts))
	return mux
}

func do(h http.Handler, method, target string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHandlerServesABlobFromAFileAndFromAStream(t *testing.T) {
	d := newDir(t)
	data := []byte("the bytes of one board layer")
	h := putBytes(t, d, data)
	for name, store := range map[string]blobs.Store{"file": d, "stream": noFile{d}} {
		t.Run(name, func(t *testing.T) {
			srv := serve(store, blobs.HandlerOptions{Type: func(blobs.Hash) string { return "application/x-layer" }})
			w := do(srv, http.MethodGet, "/parts/"+string(h))
			if w.Code != http.StatusOK || w.Body.String() != string(data) {
				t.Fatalf("GET = %d %q", w.Code, w.Body.String())
			}
			for k, want := range map[string]string{
				"Content-Length": "28",
				"ETag":           `"` + string(h) + `"`,
				"Cache-Control":  "private, max-age=31536000, immutable",
				"Content-Type":   "application/x-layer",
				"Vary":           "Accept-Encoding",
			} {
				if got := w.Header().Get(k); got != want {
					t.Errorf("%s = %q, want %q", k, got, want)
				}
			}

			head := do(srv, http.MethodHead, "/parts/"+string(h))
			if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Length") != "28" {
				t.Errorf("HEAD = %d, %d body bytes, Content-Length %q", head.Code, head.Body.Len(), head.Header().Get("Content-Length"))
			}
			if w := do(srv, http.MethodGet, "/parts/"+string(h), "If-None-Match", `"`+string(h)+`"`); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
				t.Errorf("If-None-Match = %d with %d body bytes, want 304 and none", w.Code, w.Body.Len())
			}
			if w := do(srv, http.MethodGet, "/parts/"+string(blobs.HashOf([]byte("never stored")))); w.Code != http.StatusNotFound {
				t.Errorf("a missing blob = %d, want 404", w.Code)
			}
			if w := do(srv, http.MethodGet, "/parts/sha256:not-hex"); w.Code != http.StatusBadRequest {
				t.Errorf("a bad hash = %d, want 400", w.Code)
			}
			if w := do(srv, http.MethodPost, "/parts/"+string(h)); w.Code != http.StatusMethodNotAllowed {
				t.Errorf("POST = %d, want 405", w.Code)
			}
		})
	}
}

func TestHandlerServesARangeFromAFile(t *testing.T) {
	d := newDir(t)
	h := putBytes(t, d, []byte("0123456789"))
	w := do(serve(d, blobs.HandlerOptions{}), http.MethodGet, "/parts/"+string(h), "Range", "bytes=2-5")
	if w.Code != http.StatusPartialContent || w.Body.String() != "2345" {
		t.Errorf("Range = %d %q, want 206 %q", w.Code, w.Body.String(), "2345")
	}
}

func TestHandlerSendsAnEncodedCopyOnlyToARequestThatAcceptsIt(t *testing.T) {
	ctx := context.Background()
	d := newDir(t)
	h := putBytes(t, d, []byte("identity"))
	if err := d.PutEncoded(ctx, h, "br", strings.NewReader("brotli!")); err != nil {
		t.Fatal(err)
	}
	srv := serve(d, blobs.HandlerOptions{})
	for _, c := range []struct {
		accept, body, enc string
	}{
		{"gzip, deflate, br", "brotli!", "br"},
		{"", "identity", ""},
		{"gzip", "identity", ""},
		{"br;q=0, gzip", "identity", ""},
	} {
		w := do(srv, http.MethodGet, "/parts/"+string(h), "Accept-Encoding", c.accept)
		if w.Code != http.StatusOK || w.Body.String() != c.body || w.Header().Get("Content-Encoding") != c.enc {
			t.Errorf("Accept-Encoding %q = %d %q encoding %q; want %q encoding %q", c.accept, w.Code, w.Body.String(), w.Header().Get("Content-Encoding"), c.body, c.enc)
		}
		if w.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("Accept-Encoding %q: Vary = %q", c.accept, w.Header().Get("Vary"))
		}
	}
	br := do(srv, http.MethodGet, "/parts/"+string(h), "Accept-Encoding", "br")
	if br.Header().Get("ETag") != `"`+string(h)+`.br"` || br.Header().Get("Content-Length") != "7" {
		t.Errorf("br copy ETag %q, Content-Length %q", br.Header().Get("ETag"), br.Header().Get("Content-Length"))
	}
	if w := do(srv, http.MethodGet, "/parts/"+string(h), "Accept-Encoding", "gzip", "If-None-Match", `"`+string(h)+`.br"`); w.Code != http.StatusOK {
		t.Errorf("a br ETag from a request that no longer takes br = %d, want 200", w.Code)
	}
}

// spy records every call the handler makes on its store.
type spy struct {
	blobs.Store
	calls []string
}

func (s *spy) Open(ctx context.Context, h blobs.Hash) (io.ReadCloser, error) {
	s.calls = append(s.calls, "Open")
	return s.Store.Open(ctx, h)
}

func (s *spy) Stat(ctx context.Context, h blobs.Hash) (int64, error) {
	s.calls = append(s.calls, "Stat")
	return s.Store.Stat(ctx, h)
}

func (s *spy) OpenEncoded(ctx context.Context, h blobs.Hash, enc string) (io.ReadCloser, int64, error) {
	s.calls = append(s.calls, "OpenEncoded")
	return s.Store.OpenEncoded(ctx, h, enc)
}

func TestHandlerRefusesBeforeTouchingTheStore(t *testing.T) {
	d := newDir(t)
	h := putBytes(t, d, []byte("secret layer"))
	s := &spy{Store: d}
	refuse := func(*http.Request, blobs.Hash) error { return errors.New("not yours") }
	for name, allow := range map[string]func(*http.Request, blobs.Hash) error{"nil Allow": nil, "refusing Allow": refuse} {
		mux := http.NewServeMux()
		mux.Handle("/parts/", blobs.Handler(s, blobs.HandlerOptions{Allow: allow}))
		if w := do(mux, http.MethodGet, "/parts/"+string(h), "Accept-Encoding", "br"); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "secret") {
			t.Errorf("%s = %d %q, want 403", name, w.Code, w.Body.String())
		}
	}
	if len(s.calls) != 0 {
		t.Errorf("a refused request called the store: %v", s.calls)
	}
}

// A 64 MB blob goes out through a real server and client. Serving it from a file or as a stream
// allocates a fixed amount, while a handler that reads the blob whole allocates all of it.
func TestHandlerServesA64MBBlobWithoutHoldingIt(t *testing.T) {
	const size = 64 << 20
	d := newDir(t)
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	h := putBytes(t, d, data)
	data = nil

	whole := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc, err := d.Open(r.Context(), h)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer rc.Close()
		b, _ := io.ReadAll(rc)
		w.Write(b)
	})
	allocated := func(t *testing.T, handler http.Handler) uint64 {
		t.Helper()
		srv := httptest.NewServer(handler)
		defer srv.Close()
		get := func() {
			resp, err := srv.Client().Get(srv.URL + "/parts/" + string(h))
			if err != nil {
				t.Fatal(err)
			}
			n, err := io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if err != nil || n != size {
				t.Fatalf("read %d bytes, %v", n, err)
			}
		}
		get() // warm the connection and the handler's lazy state
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		get()
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}

	n := allocated(t, whole)
	t.Logf("control: %d bytes allocated", n)
	if n < size {
		t.Fatalf("the control allocated %d bytes, under the blob's %d, so this test can't tell", n, size)
	}
	for name, store := range map[string]blobs.Store{"file": d, "stream": noFile{d}} {
		mux := http.NewServeMux()
		mux.Handle("/parts/", blobs.Handler(store, blobs.HandlerOptions{Allow: blobs.AllowAll}))
		n := allocated(t, mux)
		t.Logf("%s: %d bytes allocated", name, n)
		if n > 1<<20 {
			t.Errorf("%s: serving %d bytes allocated %d, want under 1 MB", name, size, n)
		}
	}
}

func TestTokensScopeAHashToASubjectUntilTheyExpire(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	h := blobs.HashOf([]byte("layer"))
	other := blobs.HashOf([]byte("another layer"))
	now := time.Unix(1_800_000_000, 0)
	tok, err := blobs.MintToken(key, h, "ada@example.com", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if sub, err := blobs.CheckToken(key, h, tok, now); err != nil || sub != "ada@example.com" {
		t.Errorf("a fresh token = %q, %v", sub, err)
	}
	flip := byte('A')
	if tok[len(tok)-1] == 'A' {
		flip = 'B'
	}
	tampered := tok[:len(tok)-1] + string(flip)
	for name, c := range map[string]struct {
		h   blobs.Hash
		tok string
		now time.Time
		key []byte
	}{
		"expired":    {h, tok, now.Add(2 * time.Hour), key},
		"other hash": {other, tok, now, key},
		"tampered":   {h, tampered, now, key},
		"other key":  {h, tok, now, []byte("fedcba9876543210fedcba9876543210")},
		"garbage":    {h, "not.a.token", now, key},
		"empty":      {h, "", now, key},
	} {
		if _, err := blobs.CheckToken(c.key, c.h, c.tok, c.now); !errors.Is(err, blobs.ErrInvalidToken) {
			t.Errorf("%s token = %v, want ErrInvalidToken", name, err)
		}
	}
	if _, err := blobs.MintToken([]byte("short"), h, "ada", now); err == nil {
		t.Error("MintToken took a 5-byte key")
	}

	d := newDir(t)
	h = putBytes(t, d, []byte("layer"))
	live, err := blobs.MintToken(key, h, "ada", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/parts/", blobs.Handler(d, blobs.HandlerOptions{Allow: blobs.AllowToken(key)}))
	if w := do(mux, http.MethodGet, "/parts/"+string(h)+"?t="+live); w.Code != http.StatusOK || w.Body.String() != "layer" {
		t.Errorf("with ?t= = %d %q", w.Code, w.Body.String())
	}
	if w := do(mux, http.MethodGet, "/parts/"+string(h)); w.Code != http.StatusForbidden {
		t.Errorf("without ?t= = %d, want 403", w.Code)
	}
}

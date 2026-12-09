package immutable

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
	"github.com/panyam/goapplib/compress"
)

const timingHeader = "X-Timing"

// counting answers its path's text and counts how often it ran. /fixed is marked immutable.
func counting(n *atomic.Int32) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if r.URL.Path == "/fixed" {
			w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		}
		w.Header().Set(timingHeader, "this request")
		_, _ = io.WriteString(w, r.URL.Path)
	})
}

func get(h http.Handler, method, path, auth string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func getWith(h http.Handler, path, accept string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Accept-Encoding", accept)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// An immutable GET answer is sent again from the cache, with its headers less the ones DropHeaders
// names. Ported from agni's TestAnImmutableAnswerIsSentAgainFromTheCache.
func TestAnImmutableAnswerIsSentAgainFromTheCache(t *testing.T) {
	var n atomic.Int32
	h := New(Options{MaxBytes: 1 << 20, DropHeaders: []string{timingHeader}}).Wrap(counting(&n))
	get(h, http.MethodGet, "/fixed?k=1", "")
	w := get(h, http.MethodGet, "/fixed?k=1", "")
	if n.Load() != 1 || w.Body.String() != "/fixed" || w.Header().Get("Cache-Control") == "" {
		t.Errorf("ran %d times, answered %q with Cache-Control %q, want once, the body and the header", n.Load(), w.Body.String(), w.Header().Get("Cache-Control"))
	}
	if got := w.Header().Get(timingHeader); got != "" {
		t.Errorf("the cached answer carried %s %q", timingHeader, got)
	}
}

// Only a GET marked immutable is kept, a caller with other credentials is answered afresh, and past
// its size the cache drops the oldest answer. Ported from agni's TestTheImmutableCacheKeepsOnlyWhatItMay.
func TestTheImmutableCacheKeepsOnlyWhatItMay(t *testing.T) {
	var n atomic.Int32
	h := New(Options{MaxBytes: 1 << 20}).Wrap(counting(&n))
	get(h, http.MethodGet, "/other", "")
	get(h, http.MethodGet, "/other", "")
	if n.Load() != 2 {
		t.Errorf("an answer not marked immutable ran %d times for two GETs, want 2", n.Load())
	}
	n.Store(0)
	get(h, http.MethodPost, "/fixed", "")
	get(h, http.MethodPost, "/fixed", "")
	if n.Load() != 2 {
		t.Errorf("a POST ran %d times for two, want 2", n.Load())
	}
	n.Store(0)
	get(h, http.MethodGet, "/fixed?k=2", "Bearer alice")
	get(h, http.MethodGet, "/fixed?k=2", "Bearer bob")
	get(h, http.MethodGet, "/fixed?k=2", "Bearer alice")
	if n.Load() != 2 {
		t.Errorf("alice, bob and alice again ran it %d times, want 2", n.Load())
	}
	n.Store(0)
	small := New(Options{MaxBytes: int64(len("/fixed"))}).Wrap(counting(&n))
	get(small, http.MethodGet, "/fixed?k=a", "")
	get(small, http.MethodGet, "/fixed?k=b", "")
	get(small, http.MethodGet, "/fixed?k=a", "")
	if n.Load() != 3 {
		t.Errorf("a cache holding one answer ran it %d times for a, b, a, want 3", n.Load())
	}
}

// layersLike answers an immutable body the way a Connect handler does: gzip when the request accepts
// it, and plain otherwise. It counts its runs, and the runs the cache made for itself.
func layersLike(body string, runs, background *atomic.Int32) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		runs.Add(1)
		if IsBackground(r.Context()) && r.Header.Get("Accept-Encoding") == "" {
			background.Add(1)
		}
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		w.Header().Set(timingHeader, "this request")
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			gw, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
			_, _ = io.WriteString(gw, body)
			_ = gw.Close()
			return
		}
		_, _ = io.WriteString(w, body)
	})
}

const browser = "gzip, deflate, br, zstd"

var layersBody = strings.Repeat("a pour with a clearance hole around every via ", 2000)

// A browser that accepts brotli gets the first answer as the handler's gzip at once, and every later
// one as brotli, compressed once in the background from a plain answer. A client that takes gzip
// alone, or refuses br, never gets brotli. Ported from agni's
// TestAnImmutableAnswerGoesOutAsBrotliOnceCompressed (agni issue 2159).
func TestAnImmutableAnswerGoesOutAsBrotliOnceCompressed(t *testing.T) {
	var runs, background atomic.Int32
	c := New(Options{MaxBytes: 1 << 24, Encoders: []Encoder{Brotli(5, 0), Gzip(gzip.BestCompression)}, DropHeaders: []string{timingHeader}})
	h := c.Wrap(layersLike(layersBody, &runs, &background))

	first := getWith(h, "/layers?k=1", browser)
	if enc := first.Header().Get("Content-Encoding"); enc != "gzip" {
		t.Fatalf("the first answer went out as %q, want gzip, so the first caller waits on no brotli", enc)
	}
	c.Wait()
	second := getWith(h, "/layers?k=1", browser)
	if enc := second.Header().Get("Content-Encoding"); enc != "br" {
		t.Fatalf("the second answer went out as %q, want br", enc)
	}
	got, err := io.ReadAll(brotli.NewReader(bytes.NewReader(second.Body.Bytes())))
	if err != nil || string(got) != layersBody {
		t.Errorf("the brotli answer decodes to %d bytes (%v), want the %d-byte body", len(got), err, len(layersBody))
	}
	if second.Body.Len() >= first.Body.Len() {
		t.Errorf("brotli sent %d bytes against gzip's %d, want fewer", second.Body.Len(), first.Body.Len())
	}
	if !strings.Contains(strings.Join(second.Header().Values("Vary"), ","), "Accept-Encoding") || second.Header().Get(timingHeader) != "" || second.Header().Get("Cache-Control") == "" || second.Header().Get("Content-Length") != "" {
		t.Errorf("the brotli answer's headers are %v, want Vary: Accept-Encoding, the Cache-Control, no timing and no stale Content-Length", second.Header())
	}
	getWith(h, "/layers?k=1", browser)
	c.Wait()
	if runs.Load() != 2 || background.Load() != 1 {
		t.Errorf("the handler ran %d times, %d of them for the cache, for three asks; want the first ask and one plain ask to compress", runs.Load(), background.Load())
	}

	for _, accept := range []string{"gzip", "gzip, br;q=0"} {
		getWith(h, "/layers?k=2", accept)
		c.Wait()
		w := getWith(h, "/layers?k=2", accept)
		if enc := w.Header().Get("Content-Encoding"); enc != "gzip" {
			t.Errorf("Accept-Encoding %q got %q on its second ask, want gzip", accept, enc)
		}
		if w.Body.Len() >= first.Body.Len() {
			t.Errorf("Accept-Encoding %q got %d bytes on its second ask, want fewer than the handler's fast gzip at %d", accept, w.Body.Len(), first.Body.Len())
		}
	}
}

// The first encoder in Options.Encoders that a request accepts wins, so a cache listing zstd first
// sends zstd to a browser that also takes brotli.
func TestTheCacheCompressesWithTheFirstEncoderTheRequestAccepts(t *testing.T) {
	var runs, background atomic.Int32
	c := New(Options{MaxBytes: 1 << 24, Encoders: []Encoder{Zstd(19), Brotli(5, 0)}})
	h := c.Wrap(layersLike(layersBody, &runs, &background))
	getWith(h, "/layers", browser)
	c.Wait()
	w := getWith(h, "/layers", browser)
	if enc := w.Header().Get("Content-Encoding"); enc != "zstd" {
		t.Fatalf("the second answer went out as %q, want zstd", enc)
	}
	d, err := zstd.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	got, err := io.ReadAll(d)
	if err != nil || string(got) != layersBody {
		t.Errorf("the zstd answer decodes to %d bytes (%v), want the %d-byte body", len(got), err, len(layersBody))
	}
}

func TestNewRefusesACacheWithNoRoom(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("New with MaxBytes 0 didn't panic")
		}
	}()
	New(Options{})
}

// Held counts what the cache keeps, and drops what it evicts. Each answer here is "/fixed", 6 bytes,
// so a 10 byte cache keeps one.
func TestHeldCountsWhatTheCacheKeeps(t *testing.T) {
	var n atomic.Int32
	c := New(Options{MaxBytes: 10})
	h := c.Wrap(counting(&n))
	if b, e := c.Held(); b != 0 || e != 0 {
		t.Errorf("an empty cache holds %d bytes in %d answers", b, e)
	}
	get(h, http.MethodGet, "/fixed?k=1", "")
	if b, e := c.Held(); b != 6 || e != 1 {
		t.Errorf("after one answer the cache holds %d bytes in %d answers, want 6 in 1", b, e)
	}
	get(h, http.MethodGet, "/fixed?k=2", "")
	if b, e := c.Held(); b != 6 || e != 1 {
		t.Errorf("after a second answer evicts the first the cache holds %d bytes in %d answers, want 6 in 1", b, e)
	}
	get(h, http.MethodGet, "/plain", "")
	if b, e := c.Held(); b != 6 || e != 1 {
		t.Errorf("an answer not marked immutable changed the cache to %d bytes in %d answers", b, e)
	}
}

// countingBrotli counts the encoders the cache sets up.
func countingBrotli(made *atomic.Int32) Encoder {
	br := Brotli(5, 0)
	return Encoder{Name: "br", NewWriter: func(dst io.Writer) (compress.Writer, error) {
		made.Add(1)
		return br.NewWriter(dst)
	}}
}

// Twenty answers kept at once share the cache's one-worker stage, so their brotli copies set up one
// encoder between them rather than one each (#314).
func TestTheCacheCompressesItsCopiesThroughOneReusedEncoder(t *testing.T) {
	var runs, background, made atomic.Int32
	c := New(Options{MaxBytes: 1 << 26, Encoders: []Encoder{countingBrotli(&made)}})
	h := c.Wrap(layersLike(layersBody, &runs, &background))
	var asks sync.WaitGroup
	for i := range 20 {
		asks.Go(func() { getWith(h, "/layers?k="+strconv.Itoa(i), browser) })
	}
	asks.Wait()
	c.Wait()
	if made.Load() != 1 {
		t.Errorf("20 kept answers set up %d brotli encoders, want 1", made.Load())
	}
	for i := range 20 {
		if enc := getWith(h, "/layers?k="+strconv.Itoa(i), browser).Header().Get("Content-Encoding"); enc != "br" {
			t.Errorf("answer %d went out as %q on its second ask, want br", i, enc)
		}
	}
}

// A cache given a Stage compresses with the stage's encoders, and its copies count in the stage's
// encoders made.
func TestTheCacheCompressesOnAStageItIsGiven(t *testing.T) {
	var runs, background atomic.Int32
	stage := compress.NewStage(compress.StageOptions{Workers: 1, Encoders: []Encoder{Zstd(3)}})
	c := New(Options{MaxBytes: 1 << 24, Stage: stage})
	h := c.Wrap(layersLike(layersBody, &runs, &background))
	getWith(h, "/layers", browser)
	c.Wait()
	if enc := getWith(h, "/layers", browser).Header().Get("Content-Encoding"); enc != "zstd" {
		t.Errorf("the second answer went out as %q, want the stage's zstd", enc)
	}
	if st := stage.Stats(); st.Made != 1 {
		t.Errorf("the stage made %d encoders for the cache's one copy, want 1", st.Made)
	}
	defer func() {
		if recover() == nil {
			t.Error("New with both Encoders and a Stage didn't panic")
		}
	}()
	New(Options{MaxBytes: 1 << 20, Stage: stage, Encoders: []Encoder{Gzip(1)}})
}

// A cache given a Stage and Encodings offers only the encodings it names, so a host can keep its own
// encoders on the stage, such as a slower brotli for another kind of copy, without the cache sending
// them. A name the stage lacks panics.
func TestTheCacheOffersOnlyTheStageEncodingsItNames(t *testing.T) {
	var runs, background atomic.Int32
	other := Brotli(1, 0)
	other.Name = "br-other"
	stage := compress.NewStage(compress.StageOptions{Workers: 1, Encoders: []Encoder{other, Brotli(5, 0)}})
	c := New(Options{MaxBytes: 1 << 24, Stage: stage, Encodings: []string{"br"}})
	h := c.Wrap(layersLike(layersBody, &runs, &background))
	getWith(h, "/layers", "br-other, br, gzip")
	c.Wait()
	if enc := getWith(h, "/layers", "br-other, br, gzip").Header().Get("Content-Encoding"); enc != "br" {
		t.Errorf("the second answer went out as %q, want br, the one encoding the cache names", enc)
	}
	if enc := getWith(h, "/layers", "br-other").Header().Get("Content-Encoding"); enc == "br-other" {
		t.Error("a caller taking only br-other got it, though the cache doesn't name it")
	}
	defer func() {
		if recover() == nil {
			t.Error("New with an encoding the stage lacks didn't panic")
		}
	}()
	New(Options{MaxBytes: 1 << 20, Stage: stage, Encodings: []string{"zstd"}})
}

// Encodings names a Stage's encoders, so New panics on it without one.
func TestNewPanicsOnEncodingsWithoutAStage(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("New with Encodings and no Stage didn't panic")
		}
	}()
	New(Options{MaxBytes: 1 << 20, Encodings: []string{"br"}})
}

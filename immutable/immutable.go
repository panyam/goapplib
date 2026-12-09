// Package immutable keeps the bytes of GET answers that their handler marked immutable, and sends
// them again with no work (#280). Say a Connect handler answers GET /layers?key=abc in 7.6 MB, the
// URL names the answer's content, and the handler sets "Cache-Control: max-age=31536000, immutable".
// The next caller asking for the same URL gets the bytes from memory.
//
// A kept answer is compressed once more in the background, with the first of the cache's encoders
// that the request accepts. That compression runs once per answer, so it can afford brotli or zstd
// at a high level. It runs on a compress.Stage, so the cache holds at most the stage's workers'
// encoders however many answers it keeps at once. The first caller still gets the handler's own answer at once, so it never waits on the
// strong encoder. An answer the handler doesn't mark immutable passes through untouched, on the
// handler's own compression.
package immutable

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"

	"github.com/panyam/goapplib/compress"
	"github.com/panyam/goapplib/internal/acceptenc"
)

// An Encoder compresses a kept answer for one Content-Encoding. Its Name is also the name the
// request's Accept-Encoding must allow.
type Encoder = compress.Encoder

// Brotli is compress.Brotli: quality from 0 to 11, and a window of 2^lgwin bytes, 0 for brotli's own
// pick.
func Brotli(quality, lgwin int) Encoder { return compress.Brotli(quality, lgwin) }

// Zstd is compress.Zstd.
func Zstd(level int) Encoder { return compress.Zstd(level) }

// Gzip is compress.Gzip. It suits a cache whose handler sends gzip at its fastest level, so a client
// taking only gzip gets a smaller copy from the second ask on.
func Gzip(level int) Encoder { return compress.Gzip(level) }

// Options configures a Cache.
type Options struct {
	// MaxBytes caps the bytes of answer bodies the cache holds. Past it, the least recently used
	// answer goes first. An answer bigger than MaxBytes is never kept. New panics when it is 0 or
	// below.
	MaxBytes int64
	// Encoders lists the encodings to compress kept answers with, strongest first. A request gets the
	// first one its Accept-Encoding allows. New compresses them on a Stage of one worker. With none,
	// and no Stage, the cache keeps only the handler's own bytes.
	Encoders []Encoder
	// Stage compresses kept answers with its own encoders, strongest first, in place of Encoders. A
	// host passes one to share its workers, and so its memory bound, with its other copies. New
	// panics when both Stage and Encoders are set.
	Stage *compress.Stage
	// Encodings names which of Stage's encoders the cache offers, strongest first. A request gets
	// the first its Accept-Encoding allows, and the name goes out as the Content-Encoding. Empty
	// offers all of Stage's, in the stage's order. A host names them when it keeps other encoders on
	// the same stage for its own copies, such as a slower brotli under a name of its own, so the
	// cache shares the stage's bound and never sends those. A worker that takes jobs naming two
	// encoders in turn drops one and sets up the other each time, so the bound holds, and the setup
	// is paid again per swap. New panics when Encodings is set without Stage, or names an encoder
	// Stage lacks.
	Encodings []string
	// DropHeaders names response headers that describe one request alone, such as a timing
	// breakdown. The cache keeps an answer without them.
	DropHeaders []string
}

// A Cache holds immutable answers for the handlers it wraps. One Cache may wrap several handlers,
// since the key holds the whole request URI. It is safe for concurrent use.
//
// An answer is kept under its request URI, the encoding it was sent in, and a hash of the caller's
// Authorization and Cookie headers. One person's answer then never reaches a caller that the handler
// would answer differently, or refuse. Only a GET answered 200 with "immutable" in its
// Cache-Control is kept.
type Cache struct {
	opts     Options
	stage    *compress.Stage
	encoders []Encoder

	mu    sync.Mutex
	idle  *sync.Cond
	held  int64
	order *list.List
	byKey map[string]*list.Element
	// compressing holds the keys a background compression is writing.
	compressing map[string]bool
}

type entry struct {
	key    string
	header http.Header
	body   []byte
}

// New returns an empty Cache.
func New(opts Options) *Cache {
	if opts.MaxBytes <= 0 {
		panic("immutable: New needs MaxBytes above 0")
	}
	c := &Cache{opts: opts, order: list.New(), byKey: map[string]*list.Element{}, compressing: map[string]bool{}}
	c.idle = sync.NewCond(&c.mu)
	switch {
	case opts.Stage != nil && len(opts.Encoders) > 0:
		panic("immutable: New takes Encoders or a Stage, not both")
	case len(opts.Encodings) > 0 && opts.Stage == nil:
		panic("immutable: New takes Encodings only with a Stage")
	case opts.Stage != nil:
		c.stage = opts.Stage
	case len(opts.Encoders) > 0:
		c.stage = compress.NewStage(compress.StageOptions{Workers: 1, Encoders: opts.Encoders})
	}
	if c.stage != nil {
		c.encoders = c.stage.Encoders()
	}
	if len(opts.Encodings) > 0 {
		c.encoders = pickEncoders(c.encoders, opts.Encodings)
	}
	return c
}

// pickEncoders returns the encoders names names, in that order, and panics on a name have lacks.
func pickEncoders(have []Encoder, names []string) []Encoder {
	out := make([]Encoder, 0, len(names))
	for _, n := range names {
		i := slices.IndexFunc(have, func(e Encoder) bool { return e.Name == n })
		if i < 0 {
			panic("immutable: New's Encodings names " + n + ", which the Stage lacks")
		}
		out = append(out, have[i])
	}
	return out
}

// backgroundKey marks a request the cache makes for itself.
type backgroundKey struct{}

// IsBackground reports whether ctx belongs to a request the cache made for itself, to get a plain
// answer to compress. No client asked for it, so a handler or interceptor may skip work it does for
// clients, such as timing or rate limits. The context keeps the first caller's values, less its
// cancellation, so an access check sees the same caller.
func IsBackground(ctx context.Context) bool {
	return ctx.Value(backgroundKey{}) != nil
}

// Wrap answers a GET from the cache, or asks next and keeps its answer when next marked it
// immutable. The first caller that accepts one of the cache's encoders gets next's own answer, and its
// encoded copy is compressed in the background for the callers after it.
//
// The background compression asks next again, with the caller's request less its Accept-Encoding,
// so next answers plain. It is kept only if next answers 200, plain and immutable again.
func (c *Cache) Wrap(next http.Handler) http.Handler {
	names := make([]string, len(c.encoders))
	for i, e := range c.encoders {
		names[i] = e.Name
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		who := callerOf(r)
		var enc *Encoder
		encKey := ""
		if allowed := acceptenc.Allowed(r.Header.Get("Accept-Encoding"), names); len(allowed) > 0 {
			for i := range c.encoders {
				if c.encoders[i].Name == allowed[0] {
					enc = &c.encoders[i]
					break
				}
			}
			encKey = r.URL.RequestURI() + "\x00enc:" + enc.Name + "\x00" + who
			if e := c.get(encKey); e != nil {
				serve(w, e)
				return
			}
		}
		key := r.URL.RequestURI() + "\x00as-sent:" + r.Header.Get("Accept-Encoding") + "\x00" + who
		if e := c.get(key); e != nil {
			serve(w, e)
			c.compressLater(enc, encKey, r, next)
			return
		}
		rec := &teeWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if rec.status == http.StatusOK && isImmutable(w.Header()) {
			c.put(&entry{key: key, header: c.keptHeader(w.Header()), body: rec.body.Bytes()})
			c.compressLater(enc, encKey, r, next)
		}
	})
}

// Wait blocks until no background compression runs, for a test or a shutdown.
func (c *Cache) Wait() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(c.compressing) > 0 {
		c.idle.Wait()
	}
}

// Held reports the bytes the cache holds and how many answers it keeps, each encoding of an answer
// counted on its own, so a host can say what the cache costs in memory. An answer a background
// compression is still writing counts once it is kept.
func (c *Cache) Held() (bytes int64, entries int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.held, len(c.byKey)
}

func isImmutable(h http.Header) bool {
	return strings.Contains(h.Get("Cache-Control"), "immutable")
}

func callerOf(r *http.Request) string {
	who := sha256.Sum256([]byte(r.Header.Get("Authorization") + "\x00" + r.Header.Get("Cookie")))
	return hex.EncodeToString(who[:8])
}

func (c *Cache) keptHeader(h http.Header) http.Header {
	h = h.Clone()
	for _, d := range c.opts.DropHeaders {
		h.Del(d)
	}
	return h
}

func serve(w http.ResponseWriter, e *entry) {
	for k, vs := range e.header {
		w.Header()[k] = vs
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(e.body)
}

// compressLater compresses r's answer with enc on the cache's stage in the background, and keeps it
// under encKey. The handler's plain answer waits in memory until a worker is free. It does
// nothing when enc is nil, when the copy is kept already, or when another request is compressing it.
func (c *Cache) compressLater(enc *Encoder, encKey string, r *http.Request, next http.Handler) {
	if enc == nil || c.get(encKey) != nil || !c.start(encKey) {
		return
	}
	plain := r.Clone(context.WithValue(context.WithoutCancel(r.Context()), backgroundKey{}, true))
	plain.Header.Del("Accept-Encoding")
	go func() {
		defer c.finish(encKey)
		rec := httptest.NewRecorder()
		next.ServeHTTP(rec, plain)
		res := rec.Result()
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Encoding") != "" || !isImmutable(res.Header) {
			return
		}
		body, err := c.stage.Compress(context.Background(), enc.Name, rec.Body.Bytes())
		if err != nil {
			return
		}
		h := c.keptHeader(res.Header)
		h.Del("Content-Length")
		h.Set("Content-Encoding", enc.Name)
		if !strings.Contains(strings.Join(h.Values("Vary"), ","), "Accept-Encoding") {
			h.Add("Vary", "Accept-Encoding")
		}
		c.put(&entry{key: encKey, header: h, body: body})
	}()
}

// start claims key for one background compression, and reports false when another holds it.
func (c *Cache) start(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.compressing[key] {
		return false
	}
	c.compressing[key] = true
	return true
}

func (c *Cache) finish(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.compressing, key)
	c.idle.Broadcast()
}

func (c *Cache) get(key string) *entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.byKey[key]
	if !ok {
		return nil
	}
	c.order.MoveToFront(el)
	return el.Value.(*entry)
}

func (c *Cache) put(e *entry) {
	n := int64(len(e.body))
	if n > c.opts.MaxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.byKey[e.key]; ok {
		return
	}
	c.byKey[e.key] = c.order.PushFront(e)
	c.held += n
	for c.held > c.opts.MaxBytes {
		last := c.order.Back()
		old := last.Value.(*entry)
		c.order.Remove(last)
		delete(c.byKey, old.key)
		c.held -= int64(len(old.body))
	}
}

// teeWriter sends a response on and keeps a copy of its body.
type teeWriter struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (t *teeWriter) WriteHeader(status int) {
	t.status = status
	t.ResponseWriter.WriteHeader(status)
}

func (t *teeWriter) Write(b []byte) (int, error) {
	t.body.Write(b)
	return t.ResponseWriter.Write(b)
}

func (t *teeWriter) Flush() {
	if f, ok := t.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the writer underneath.
func (t *teeWriter) Unwrap() http.ResponseWriter { return t.ResponseWriter }

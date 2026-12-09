package blobs

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/panyam/goapplib/storage/internal/acceptenc"
)

// HandlerOptions configures Handler.
type HandlerOptions struct {
	// Allow decides whether r may read h. It runs before the store is touched, and an error
	// answers 403. A nil Allow refuses every request, since a hash that leaks into a log
	// otherwise lets anyone read the blob. Pass AllowAll to serve blobs to anyone who has the
	// hash, or AllowToken to require a token from MintToken.
	Allow func(r *http.Request, h Hash) error

	// Type returns the Content-Type to send for h, since a hash names bytes and not their
	// type. Nil, or an empty answer, sends application/octet-stream.
	Type func(h Hash) string

	// Redirect decides whether r gets a 302 to a URL from Store.SignURL, so the store sends the
	// bytes and this server doesn't. FromNetworks builds one from address ranges, for clients
	// that can reach the store, such as browsers on a VPN to a private storage account. Nil
	// streams every request.
	Redirect func(r *http.Request, h Hash) bool

	// SignWindow is SignOptions.Window for a redirect's URL. Zero means DefaultSignWindow.
	SignWindow time.Duration

	// Encodings lists the encoded copies to look for, most preferred first. A request gets the
	// first one it accepts that the store has, and the identity bytes otherwise. Nil means
	// "br", "zstd", "gzip".
	Encodings []string
}

// AllowAll is an Allow that lets any request read any blob it names.
func AllowAll(*http.Request, Hash) error { return nil }

var defaultEncodings = []string{"br", "zstd", "gzip"}

// Handler serves GET and HEAD for a blob in store, at any path whose last segment is its hash,
// such as "/parts/sha256:ab12...". It never holds a blob in memory.
//
// Every answer is cached for a year as immutable, with the hash as its ETag, and a matching
// If-None-Match answers 304. An encoded copy (Store.PutEncoded) goes to a request whose
// Accept-Encoding takes it, with Content-Encoding set and the ETag "<hash>.<enc>". Otherwise a
// Filer's blob goes out through http.ServeContent, which sends the file and answers Range
// requests, and any other store's blob streams through a fixed buffer, with its size from Stat
// and no Range support.
//
// When Redirect says yes, the handler signs a URL for the first accepted encoding the store has a
// copy in, or else for the blob itself, and answers 302 with Cache-Control "private, no-store".
// The answer depends on who asks, so a shared cache must not keep it. A store that returns
// ErrUnsupported gets the request streamed as if Redirect had said no.
//
// A malformed hash answers 400, a refusal from Allow 403, and a missing blob 404. If the bytes
// turn out not to match the hash after the headers have gone, the handler aborts the response,
// so the client sees a failed read rather than accepting wrong bytes.
func Handler(store Store, opts HandlerOptions) http.Handler {
	encs := opts.Encodings
	if encs == nil {
		encs = defaultEncodings
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h, err := ParseHash(path.Base(r.URL.Path))
		if err != nil {
			http.Error(w, "bad blob hash", http.StatusBadRequest)
			return
		}
		if opts.Allow == nil || opts.Allow(r, h) != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		ctx := r.Context()
		hdr := w.Header()
		hdr.Set("Cache-Control", SignedCacheControl)
		hdr.Set("Vary", "Accept-Encoding")
		hdr.Set("X-Content-Type-Options", "nosniff")
		ctype := "application/octet-stream"
		if opts.Type != nil {
			if t := opts.Type(h); t != "" {
				ctype = t
			}
		}
		hdr.Set("Content-Type", ctype)

		accepted := acceptenc.Allowed(r.Header.Get("Accept-Encoding"), encs)
		if tag, ok := notModified(r, h, accepted); ok {
			hdr.Set("ETag", tag)
			w.WriteHeader(http.StatusNotModified)
			return
		}

		if opts.Redirect != nil && opts.Redirect(r, h) {
			sopts := SignOptions{Type: ctype, Window: opts.SignWindow}
			if url, err := signFirst(ctx, store, h, accepted, sopts); err == nil {
				hdr.Del("Vary")
				hdr.Del("Content-Type")
				hdr.Set("Cache-Control", "private, no-store")
				hdr.Set("Location", url)
				w.WriteHeader(http.StatusFound)
				return
			} else if !errors.Is(err, ErrUnsupported) {
				fail(w, err)
				return
			}
		}

		for _, enc := range accepted {
			rc, n, err := store.OpenEncoded(ctx, h, enc)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				fail(w, err)
				return
			}
			defer rc.Close()
			hdr.Set("ETag", etag(h, enc))
			hdr.Set("Content-Encoding", enc)
			send(w, r, rc, n)
			return
		}

		hdr.Set("ETag", etag(h, ""))
		if f, ok := store.(Filer); ok {
			file, err := f.OpenFile(ctx, h)
			if err != nil {
				fail(w, err)
				return
			}
			defer file.Close()
			http.ServeContent(w, r, "", time.Time{}, file)
			return
		}
		n, err := store.Stat(ctx, h)
		if err != nil {
			fail(w, err)
			return
		}
		hdr.Set("Accept-Ranges", "none")
		if r.Method == http.MethodHead {
			send(w, r, nil, n)
			return
		}
		rc, err := store.Open(ctx, h)
		if err != nil {
			fail(w, err)
			return
		}
		defer rc.Close()
		send(w, r, rc, n)
	})
}

// signFirst signs a URL for the first of encs that h has a copy in, or for h's own bytes.
func signFirst(ctx context.Context, store Store, h Hash, encs []string, opts SignOptions) (string, error) {
	for _, enc := range encs {
		url, err := store.SignURL(ctx, h, enc, opts)
		if !errors.Is(err, ErrNotFound) {
			return url, err
		}
	}
	return store.SignURL(ctx, h, "", opts)
}

func etag(h Hash, enc string) string {
	if enc == "" {
		return `"` + string(h) + `"`
	}
	return `"` + string(h) + "." + enc + `"`
}

// notModified reports whether If-None-Match names a representation of h this request could get:
// the identity bytes, or a copy in an encoding it accepts. A blob never changes, so the store
// needn't be asked.
func notModified(r *http.Request, h Hash, accepted []string) (string, bool) {
	for _, t := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		t = strings.TrimPrefix(strings.TrimSpace(t), "W/")
		if t == etag(h, "") {
			return t, true
		}
		for _, enc := range accepted {
			if t == etag(h, enc) {
				return t, true
			}
		}
	}
	return "", false
}

// send writes n bytes from rc as the body, or headers alone for HEAD.
func send(w http.ResponseWriter, r *http.Request, rc io.Reader, n int64) {
	w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead || rc == nil {
		return
	}
	buf := make([]byte, 32<<10)
	if _, err := io.CopyBuffer(w, rc, buf); err != nil {
		// The status has gone. Aborting stops the client from taking a short or corrupt body.
		panic(http.ErrAbortHandler)
	}
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		http.Error(w, "no such blob", http.StatusNotFound)
	default:
		http.Error(w, "blob store error", http.StatusInternalServerError)
	}
}

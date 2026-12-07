package wasmhost

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"sync"
)

// A seed is a worker's Cache built ahead of a visit, on the server (#281). Say a page opens a
// design for the first time. Its worker would fetch the design and parse it, then Put the parsed
// result in its BrowserCache. With a seed, the server runs the same code natively over a
// SeedRecorder, sends the recorded entries to the page, and the page posts them to the worker. The
// worker restores them into its cache, and its first request finds a warm cache.
//
// A seed carries the version it was built under, and a worker takes it only under the same version.
// Another build could store a different layout under the same keys. Stamp both builds with one id
// (the buildid package) and put it in the version.

// seedMagic opens every seed, so bytes from elsewhere are refused as a format error.
const seedMagic = "wasmhost-seed/1\n"

// ErrSeedVersion matches a *SeedVersionError with errors.Is.
var ErrSeedVersion = errors.New("wasmhost: seed version mismatch")

// SeedVersionError is what ApplySeed returns for a seed built under another version than the
// worker's, or when either version is empty. An empty version names no build, so two such builds
// could read the same input differently.
type SeedVersionError struct {
	Got  string // the version the seed was built under
	Want string // the version the worker runs
}

func (e *SeedVersionError) Error() string {
	if e.Want == "" {
		return fmt.Sprintf("wasmhost: seed built under %q, and this worker has no version, so it takes no seed", e.Got)
	}
	if e.Got == "" {
		return fmt.Sprintf("wasmhost: seed has no version, and this worker is %q", e.Want)
	}
	return fmt.Sprintf("wasmhost: seed built under %q, and this worker is %q", e.Got, e.Want)
}

// Is reports whether target is ErrSeedVersion.
func (e *SeedVersionError) Is(target error) bool { return target == ErrSeedVersion }

// SeedRecorder is a Cache in memory that keeps everything Put into it, to send as a seed. Run the
// worker's code natively over it, then call Seed. Get answers from what was Put, so code that reads
// back its own entries works as it does in the worker. It is safe for concurrent use.
type SeedRecorder struct {
	mu      sync.Mutex
	entries map[string][]byte
}

// NewSeedRecorder returns an empty SeedRecorder.
func NewSeedRecorder() *SeedRecorder {
	return &SeedRecorder{entries: map[string][]byte{}}
}

// Get implements Cache.
func (s *SeedRecorder) Get(_ context.Context, key string) ([]byte, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.entries[key]
	if !ok {
		return nil, ErrMiss
	}
	return bytes.Clone(b), nil
}

// Put implements Cache.
func (s *SeedRecorder) Put(_ context.Context, key string, b []byte) error {
	if err := checkKey(key); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[key] = bytes.Clone(b)
	return nil
}

// Seed encodes what was Put, under version. Entries go in key order, so the same entries and
// version always encode to the same bytes.
func (s *SeedRecorder) Seed(version string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.entries))
	for k := range s.entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []byte(seedMagic)
	out = appendField(out, []byte(version))
	for _, k := range keys {
		out = appendField(out, []byte(k))
		out = appendField(out, s.entries[k])
	}
	return out
}

func appendField(out, b []byte) []byte {
	out = binary.AppendUvarint(out, uint64(len(b)))
	return append(out, b...)
}

// ApplySeed puts a seed's entries into c and reports how many it put. It returns a
// *SeedVersionError, and puts nothing, when the seed was built under another version than want or
// either version is empty. It returns a format error, and puts nothing, for bytes that aren't a
// whole seed.
func ApplySeed(ctx context.Context, c Cache, seed []byte, want string) (int, error) {
	version, entries, err := decodeSeed(seed)
	if err != nil {
		return 0, err
	}
	if version == "" || want == "" || version != want {
		return 0, &SeedVersionError{Got: version, Want: want}
	}
	for i := 0; i+1 < len(entries); i += 2 {
		if err := c.Put(ctx, string(entries[i]), entries[i+1]); err != nil {
			return i / 2, err
		}
	}
	return len(entries) / 2, nil
}

// decodeSeed returns the seed's version and its keys and values, alternating.
func decodeSeed(b []byte) (string, [][]byte, error) {
	if !bytes.HasPrefix(b, []byte(seedMagic)) {
		return "", nil, errors.New("wasmhost: not a seed")
	}
	b = b[len(seedMagic):]
	next := func() ([]byte, error) {
		n, k := binary.Uvarint(b)
		if k <= 0 || uint64(len(b)-k) < n {
			return nil, errors.New("wasmhost: seed is cut short")
		}
		v := b[k : k+int(n)] // #nosec G115 -- n <= len(b)-k, checked just above
		b = b[k+int(n):]     // #nosec G115 -- as above
		return v, nil
	}
	version, err := next()
	if err != nil {
		return "", nil, err
	}
	var fields [][]byte
	for len(b) > 0 {
		f, err := next()
		if err != nil {
			return "", nil, err
		}
		fields = append(fields, f)
	}
	if len(fields)%2 != 0 {
		return "", nil, errors.New("wasmhost: seed is cut short")
	}
	return string(version), fields, nil
}

// SeedHandler restores a seed POSTed to it into c, for a worker running under version want. Mount
// it at a path of the app's choosing, in front of the app's own handler. It answers:
//
//   - 200 {"put": n} after putting n entries
//   - 409 {"refused": "<reason>"} for a seed from another version, or when either version is empty
//   - 400 {"refused": "<reason>"} for bytes that aren't a seed, or a Put that failed
//   - 405 for any method but POST
//
// A refusal is also logged to the worker's console. tsappkit's restoreSeed posts a seed here and
// warns in the page's console on a refusal, so a first visit that runs cold says why.
func SeedHandler(c Cache, want string) Handler {
	return HandlerFunc(func(ctx context.Context, w ResponseWriter, req *Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.Method != "POST" {
			w.WriteHeader(405)
			_, _ = w.Write([]byte(`{"refused":"POST a seed"}` + "\n"))
			return
		}
		n, err := ApplySeed(ctx, c, req.Body, want)
		if err != nil {
			status := 400
			if errors.Is(err, ErrSeedVersion) {
				status = 409
			}
			log.Printf("wasmhost: refused a seed: %v", err)
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"refused": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]int{"put": n})
	})
}

// CachedSeed returns the seed under key in store, or builds it once and keeps it there. build runs
// the worker's code natively over a SeedRecorder. Make key with CacheKey from the version and the
// inputs the seed reads, so a new build or a changed input misses. On a server, store is a DirCache.
//
// A seed that can't be kept is still returned: a failed Put means the next call builds it again.
// An empty version is an ErrSeedVersion, since no worker would take the seed.
func CachedSeed(ctx context.Context, store Cache, key, version string, build func(ctx context.Context, rec Cache) error) ([]byte, error) {
	if version == "" {
		return nil, &SeedVersionError{}
	}
	if b, err := store.Get(ctx, key); err == nil {
		return b, nil
	}
	rec := NewSeedRecorder()
	if err := build(ctx, rec); err != nil {
		return nil, err
	}
	seed := rec.Seed(version)
	_ = store.Put(ctx, key, seed)
	return seed, nil
}

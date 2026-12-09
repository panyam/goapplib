package blobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

// Memory is a Store that keeps every blob in memory. It suits a test, or a host with no disk whose
// blobs are few. A Store may not lose a blob, so Memory holds each one until a Sweep removes it.
// A long-lived host with many blobs hands in a Dir instead, or puts a MemoryCache in front of one.
//
// Open and OpenEncoded share the kept bytes rather than copying them. SignURL returns
// ErrUnsupported, so Handler streams a blob from Memory and never redirects.
type Memory struct {
	mu    sync.Mutex
	blobs map[Hash]*memBlob
	held  int64
	// shift moves the store's clock forward, so a test can age what it holds.
	shift time.Duration
}

type memBlob struct {
	b       []byte
	encoded map[string][]byte
	written time.Time
}

// NewMemory returns an empty Memory.
func NewMemory() *Memory {
	return &Memory{blobs: map[Hash]*memBlob{}}
}

var _ Store = (*Memory)(nil)

func (m *Memory) now() time.Time { return time.Now().Add(m.shift) }

// Later ages every blob the store holds by d, as if d had passed since each was written. Blobs put
// after the call count from the moved clock, so they are new. It serves a test of Sweep's grace
// period, as blobstest.Fixture.Later.
func (m *Memory) Later(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.shift += d
}

// Put reads r whole and keeps its bytes under their hash. Putting a held blob again keeps the one
// copy and counts as a fresh write for Sweep.
func (m *Memory) Put(ctx context.Context, r io.Reader) (Hash, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	h := HashOf(b)
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.blobs[h]; ok {
		p.written = m.now()
		return h, nil
	}
	m.blobs[h] = &memBlob{b: b, written: m.now()}
	m.held += int64(len(b))
	return h, nil
}

func (m *Memory) blob(h Hash) (*memBlob, error) {
	if _, err := ParseHash(string(h)); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.blobs[h]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, h)
	}
	return p, nil
}

// Open answers the blob's bytes, checked against h as they are read.
func (m *Memory) Open(ctx context.Context, h Hash) (io.ReadCloser, error) {
	p, err := m.blob(h)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	b := p.b
	m.mu.Unlock()
	return Verify(io.NopCloser(bytes.NewReader(b)), h), nil
}

// Has reports whether the store holds h.
func (m *Memory) Has(ctx context.Context, h Hash) (bool, error) {
	_, err := m.blob(h)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return false, err
}

// Stat answers the blob's size.
func (m *Memory) Stat(ctx context.Context, h Hash) (int64, error) {
	p, err := m.blob(h)
	if err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return int64(len(p.b)), nil
}

// SignURL returns ErrUnsupported, since no bucket holds a blob kept in memory.
func (m *Memory) SignURL(context.Context, Hash, string, SignOptions) (string, error) {
	return "", ErrUnsupported
}

// PutEncoded keeps r's bytes as h's copy in enc, replacing any copy in enc already there. It
// returns ErrNotFound when the store does not hold h.
func (m *Memory) PutEncoded(ctx context.Context, h Hash, enc string, r io.Reader) error {
	if err := CheckEncoding(enc); err != nil {
		return err
	}
	p, err := m.blob(h)
	if err != nil {
		return err
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if p.encoded == nil {
		p.encoded = map[string][]byte{}
	}
	m.held += int64(len(b) - len(p.encoded[enc]))
	p.encoded[enc] = b
	return nil
}

// OpenEncoded answers h's copy in enc and its size. It returns ErrNotFound when the store holds no
// such copy.
func (m *Memory) OpenEncoded(ctx context.Context, h Hash, enc string) (io.ReadCloser, int64, error) {
	if err := CheckEncoding(enc); err != nil {
		return nil, 0, err
	}
	p, err := m.blob(h)
	if err != nil {
		return nil, 0, err
	}
	m.mu.Lock()
	b, ok := p.encoded[enc]
	m.mu.Unlock()
	if !ok {
		return nil, 0, fmt.Errorf("%w: no %s copy of %s", ErrNotFound, enc, h)
	}
	return io.NopCloser(bytes.NewReader(b)), int64(len(b)), nil
}

// Sweep removes each blob no referrer names that was written more than grace ago, with its copies.
func (m *Memory) Sweep(ctx context.Context, grace time.Duration, refs ...Referrer) (int, error) {
	keep := map[Hash]bool{}
	for _, ref := range refs {
		if err := ref(ctx, func(h Hash) { keep[h] = true }); err != nil {
			return 0, err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cutoff := m.now().Add(-grace)
	n := 0
	for h, p := range m.blobs {
		if keep[h] || p.written.After(cutoff) {
			continue
		}
		m.held -= int64(len(p.b))
		for _, c := range p.encoded {
			m.held -= int64(len(c))
		}
		delete(m.blobs, h)
		n++
	}
	return n, nil
}

// Corrupt replaces h's bytes behind the store's back, for a test that a reader checks them.
func (m *Memory) Corrupt(h Hash, b []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.blobs[h]; ok {
		p.b = b
	}
}

// Count is how many blobs the store holds.
func (m *Memory) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.blobs)
}

// Held is how many bytes of blobs and their encoded copies the store holds.
func (m *Memory) Held() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.held
}

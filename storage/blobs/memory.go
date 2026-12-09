package blobs

import (
	"bytes"
	"container/list"
	"context"
	"io"
	"sync"
	"time"
)

// MemoryCache keeps the blobs it opened most recently in memory, up to a total of maxBytes, in
// front of another Store that holds them all. It is for many reads of a few small blobs, such as
// the parts of a board a viewer shows.
//
// Losing a cached copy costs only a fetch from the store behind it, so MemoryCache may evict, as
// a Store may not lose a blob. Put, PutEncoded and OpenEncoded go straight to the store behind,
// and a blob larger than maxBytes is never kept in memory.
type MemoryCache struct {
	remote Store
	max    int64

	mu    sync.Mutex
	size  int64
	order *list.List // of *memEntry, most recently used first
	byKey map[Hash]*list.Element
}

type memEntry struct {
	h Hash
	b []byte
}

// NewMemoryCache returns a MemoryCache over remote that keeps at most maxBytes of blobs in memory.
func NewMemoryCache(remote Store, maxBytes int64) *MemoryCache {
	return &MemoryCache{remote: remote, max: maxBytes, order: list.New(), byKey: map[Hash]*list.Element{}}
}

var _ Store = (*MemoryCache)(nil)

func (m *MemoryCache) get(h Hash) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.byKey[h]
	if !ok {
		return nil, false
	}
	m.order.MoveToFront(e)
	return e.Value.(*memEntry).b, true
}

func (m *MemoryCache) keep(h Hash, b []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.byKey[h]; ok {
		return
	}
	m.byKey[h] = m.order.PushFront(&memEntry{h, b})
	m.size += int64(len(b))
	for m.size > m.max {
		m.drop(m.order.Back())
	}
}

func (m *MemoryCache) drop(e *list.Element) {
	me := e.Value.(*memEntry)
	m.order.Remove(e)
	delete(m.byKey, me.h)
	m.size -= int64(len(me.b))
}

// Put implements Store. It writes to the store behind and keeps nothing in memory.
func (m *MemoryCache) Put(ctx context.Context, r io.Reader) (Hash, error) {
	return m.remote.Put(ctx, r)
}

// Open implements Store. A cached blob comes from memory, checked when it was read in. Otherwise
// one up to maxBytes is read whole from the store behind, and kept only if its bytes match h.
func (m *MemoryCache) Open(ctx context.Context, h Hash) (io.ReadCloser, error) {
	if _, err := hexOf(h); err != nil {
		return nil, err
	}
	if b, ok := m.get(h); ok {
		return io.NopCloser(bytes.NewReader(b)), nil
	}
	n, err := m.remote.Stat(ctx, h)
	if err != nil {
		return nil, err
	}
	rc, err := m.remote.Open(ctx, h)
	if err != nil || n > m.max {
		return rc, err
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	m.keep(h, b)
	return io.NopCloser(bytes.NewReader(b)), nil
}

// Has implements Store.
func (m *MemoryCache) Has(ctx context.Context, h Hash) (bool, error) {
	if _, ok := m.get(h); ok {
		return true, nil
	}
	return m.remote.Has(ctx, h)
}

// Stat implements Store.
func (m *MemoryCache) Stat(ctx context.Context, h Hash) (int64, error) {
	if b, ok := m.get(h); ok {
		return int64(len(b)), nil
	}
	return m.remote.Stat(ctx, h)
}

// PutEncoded implements Store, in the store behind.
func (m *MemoryCache) PutEncoded(ctx context.Context, h Hash, enc string, r io.Reader) error {
	return m.remote.PutEncoded(ctx, h, enc, r)
}

// OpenEncoded implements Store, from the store behind.
func (m *MemoryCache) OpenEncoded(ctx context.Context, h Hash, enc string) (io.ReadCloser, int64, error) {
	return m.remote.OpenEncoded(ctx, h, enc)
}

// Sweep implements Store. It sweeps the store behind, then drops from memory every blob the
// referrers didn't name, since the sweep may have removed it.
func (m *MemoryCache) Sweep(ctx context.Context, grace time.Duration, refs ...Referrer) (int, error) {
	keep := map[Hash]bool{}
	for _, ref := range refs {
		if err := ref(ctx, func(h Hash) { keep[h] = true }); err != nil {
			return 0, err
		}
	}
	n, err := m.remote.Sweep(ctx, grace, func(_ context.Context, k func(Hash)) error {
		for h := range keep {
			k(h)
		}
		return nil
	})
	m.mu.Lock()
	for e := m.order.Front(); e != nil; {
		next := e.Next()
		if !keep[e.Value.(*memEntry).h] {
			m.drop(e)
		}
		e = next
	}
	m.mu.Unlock()
	return n, err
}

// SignURL implements Store, by the store behind.
func (m *MemoryCache) SignURL(ctx context.Context, h Hash, enc string, opts SignOptions) (string, error) {
	return m.remote.SignURL(ctx, h, enc, opts)
}

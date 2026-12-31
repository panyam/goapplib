package static

import (
	"context"
	"io"
	"io/fs"
	"mime"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/panyam/goapplib/compress"
	"github.com/panyam/goapplib/internal/acceptenc"
)

const defaultMaxCompress = 8 << 20

// madeCopies holds the compressed copies that the server made itself.
type madeCopies struct {
	stage *compress.Stage
	names []string
	max   int64

	mu    sync.Mutex
	byKey map[string]*madeCopy
}

// madeCopy is one version of a file in one encoding. body is nil when compressing failed, or saved
// nothing.
type madeCopy struct {
	size int64
	mod  time.Time
	once sync.Once
	body []byte
}

func newMadeCopies(opts Options) *madeCopies {
	m := &madeCopies{max: opts.MaxCompress, byKey: map[string]*madeCopy{}}
	if m.max == 0 {
		m.max = defaultMaxCompress
	}
	if len(opts.Encoders) > 0 {
		m.stage = compress.NewStage(compress.StageOptions{Workers: 2, Encoders: opts.Encoders})
		for _, e := range opts.Encoders {
			m.names = append(m.names, e.Name)
		}
	}
	return m
}

// of returns the file compressed with the first encoder accept allows, and that encoder's name. The
// name is "" when the file should go out plain. f is at its start again afterwards.
func (m *madeCopies) of(name string, st fs.FileInfo, f io.ReadSeeker, accept string) (string, []byte) {
	if m.stage == nil || st.Size() > m.max || !compressible(name) {
		return "", nil
	}
	allowed := acceptenc.Allowed(accept, m.names)
	if len(allowed) == 0 {
		return "", nil
	}
	enc := allowed[0]
	c := m.entry(name+"\x00"+enc, st)
	c.once.Do(func() {
		plain, err := io.ReadAll(f)
		if err != nil {
			return
		}
		// Other requests wait on this copy, so it doesn't stop when this one's caller leaves.
		if body, err := m.stage.Compress(context.Background(), enc, plain); err == nil && len(body) < len(plain) {
			c.body = body
		}
	})
	if _, err := f.Seek(0, io.SeekStart); err != nil || c.body == nil {
		return "", nil
	}
	return enc, c.body
}

// entry returns the copy under key. A changed file gets a new copy in place of the old one.
func (m *madeCopies) entry(key string, st fs.FileInfo) *madeCopy {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.byKey[key]
	if c == nil || c.size != st.Size() || !c.mod.Equal(st.ModTime()) {
		c = &madeCopy{size: st.Size(), mod: st.ModTime()}
		m.byKey[key] = c
	}
	return c
}

// compressible reports whether a file of this type gets smaller. Images, fonts and video are
// compressed already.
func compressible(name string) bool {
	switch path.Ext(name) {
	case ".js", ".mjs", ".map", ".json", ".svg", ".wasm", ".css", ".html", ".txt", ".md", ".xml", ".webmanifest":
		return true
	}
	return strings.HasPrefix(mime.TypeByExtension(path.Ext(name)), "text/")
}

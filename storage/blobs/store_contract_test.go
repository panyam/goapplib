package blobs_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/panyam/goapplib/storage/blobs"
	"github.com/panyam/goapplib/storage/blobs/blobstest"
)

func dirFixture(t *testing.T) blobstest.Fixture {
	root := t.TempDir()
	d, err := blobs.NewDir(root)
	if err != nil {
		t.Fatal(err)
	}
	return blobstest.Fixture{
		Store: d,
		Later: func(t *testing.T, by time.Duration) { blobstest.AgeDir(t, root, by) },
		Corrupt: func(t *testing.T, h blobs.Hash, b []byte) {
			p, err := d.Path(h)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, b, 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
}

func TestDirKeepsTheStoreContract(t *testing.T) {
	blobstest.RunStore(t, dirFixture)
}

func TestDirKeepsTheLinkerContract(t *testing.T) {
	blobstest.RunLinker(t, dirFixture)
}

func TestCachedOverADir(t *testing.T) {
	blobstest.RunCached(t, dirFixture)
}

// A copy whose blob went some other way, such as by hand, waits out the grace period and then goes.
func TestDirSweepsAnOrphanedCopyAfterTheGracePeriod(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	d, err := blobs.NewDir(root)
	if err != nil {
		t.Fatal(err)
	}
	h, err := d.Put(ctx, strings.NewReader("blob"))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.PutEncoded(ctx, h, "br", strings.NewReader("copy")); err != nil {
		t.Fatal(err)
	}
	p, _ := d.Path(h)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Sweep(ctx, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".br"); err != nil {
		t.Fatalf("a recent orphaned copy went before the grace period: %v", err)
	}
	blobstest.AgeDir(t, root, time.Hour)
	if _, err := d.Sweep(ctx, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".br"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("an old orphaned copy is still there: %v", err)
	}
}

func TestMemoryCacheKeepsTheStoreContract(t *testing.T) {
	blobstest.RunStore(t, func(t *testing.T) blobstest.Fixture {
		f := dirFixture(t)
		f.Store = blobs.NewMemoryCache(f.Store, 4<<20)
		return f
	})
}

// counting counts the blobs a MemoryCache reads from the store behind it.
type counting struct {
	blobs.Store
	opens int
}

func (c *counting) Open(ctx context.Context, h blobs.Hash) (io.ReadCloser, error) {
	c.opens++
	return c.Store.Open(ctx, h)
}

func TestMemoryCacheServesHitsFromMemoryAndEvictsTheOldest(t *testing.T) {
	ctx := context.Background()
	remote := &counting{Store: dirFixture(t).Store}
	m := blobs.NewMemoryCache(remote, 10)
	a, _ := m.Put(ctx, strings.NewReader("aaaaaa"))
	b, _ := m.Put(ctx, strings.NewReader("bbbbbb"))
	big, _ := m.Put(ctx, strings.NewReader("a blob over the cap"))
	readAll := func(h blobs.Hash) string {
		rc, err := m.Open(ctx, h)
		if err != nil {
			t.Fatal(err)
		}
		defer rc.Close()
		got, _ := io.ReadAll(rc)
		return string(got)
	}
	readAll(a)
	readAll(a)
	if remote.opens != 1 {
		t.Errorf("two reads of a cached blob opened the store behind %d times, want 1", remote.opens)
	}
	readAll(b) // a and b are 12 bytes together, over the 10-byte cap, so a goes
	if got := readAll(a); got != "aaaaaa" || remote.opens != 3 {
		t.Errorf("after eviction, a = %q with %d opens behind, want it fetched again (3)", got, remote.opens)
	}
	readAll(big)
	readAll(big)
	if remote.opens != 5 {
		t.Errorf("a blob over the cap was kept in memory: %d opens behind, want 5", remote.opens)
	}
}

package blobs

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Trim drops the least recently read local copies until the folder is under its limit, keeps a
// copy a view links, and a trimmed blob opens again from the remote (goapplib#319).
func TestTrimDropsTheLeastRecentlyReadCopies(t *testing.T) {
	ctx := context.Background()
	local, err := NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := NewCached(NewMemory(), local)
	put := func(b byte) Hash {
		t.Helper()
		h, err := c.Put(ctx, bytes.NewReader(bytes.Repeat([]byte{b}, 1000)))
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	old, linked, read, fresh := put('a'), put('b'), put('c'), put('d')
	// Put times can share a clock tick, so set them apart, oldest first.
	start := time.Now().Add(-time.Hour)
	for i, h := range []Hash{old, linked, read, fresh} {
		p, _ := local.Path(h)
		at := start.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.PutEncoded(ctx, old, "br", bytes.NewReader([]byte("small"))); err != nil {
		t.Fatal(err)
	}
	if err := c.Link(linked, filepath.Join(t.TempDir(), "view")); err != nil {
		t.Fatal(err)
	}
	// Link marks the copy as read, so make it the oldest again: only its link count keeps it.
	if p, _ := local.Path(linked); os.Chtimes(p, start.Add(-time.Minute), start.Add(-time.Minute)) != nil {
		t.Fatal("can't set the linked copy's time")
	}
	// Reading the third makes it the most recently read, ahead of the fourth.
	rc, err := c.Open(ctx, read)
	if err != nil {
		t.Fatal(err)
	}
	rc.Close()

	removed, held, err := c.Trim(ctx, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 2 || held > 2000 {
		t.Errorf("Trim removed %d blobs and holds %d bytes; want 2 removed and at most 2000 held", removed, held)
	}
	for h, want := range map[Hash]bool{old: false, linked: true, read: true, fresh: false} {
		if got, _ := local.Has(ctx, h); got != want {
			t.Errorf("after Trim the local Dir holds %s: %v; want %v", h, got, want)
		}
	}
	if p, _ := local.Path(old); fileExists(p + ".br") {
		t.Error("the trimmed blob's encoded copy is still there")
	}
	rc, err = c.Open(ctx, old)
	if err != nil {
		t.Fatalf("a trimmed blob doesn't open again from the remote: %v", err)
	}
	if b, _ := io.ReadAll(rc); len(b) != 1000 {
		t.Errorf("the refilled blob has %d bytes, want 1000", len(b))
	}
	rc.Close()

	if removed, _, err := c.Trim(ctx, 0); removed != 0 || err != nil {
		t.Errorf("Trim(0) removed %d, %v; want nothing removed", removed, err)
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

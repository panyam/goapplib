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

// A view's file is a hard link to its copy, so it shares the copy's mtime. Reading the copy through
// Open or Link, or putting the same bytes again, must leave that mtime alone, or a reader that
// stamps the view's file by its mtime sees an edit nobody made (agni#2327).
func TestReadingACopyKeepsItsViewsMtime(t *testing.T) {
	ctx := context.Background()
	local, err := NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := NewCached(NewMemory(), local)
	body := bytes.Repeat([]byte{'v'}, 1000)
	h, err := c.Put(ctx, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	view := filepath.Join(t.TempDir(), "view")
	if err := c.Link(h, view); err != nil {
		t.Fatal(err)
	}
	written := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(view, written, written); err != nil {
		t.Fatal(err)
	}
	reads := map[string]func() error{
		"Open": func() error {
			rc, err := c.Open(ctx, h)
			if err == nil {
				rc.Close()
			}
			return err
		},
		"Link": func() error { return c.Link(h, filepath.Join(t.TempDir(), "again")) },
		"Put":  func() error { _, err := c.Put(ctx, bytes.NewReader(body)); return err },
	}
	for name, read := range reads {
		if err := read(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		fi, err := os.Stat(view)
		if err != nil {
			t.Fatal(err)
		}
		if !fi.ModTime().Equal(written) {
			t.Errorf("after %s the view's file has mtime %v, want %v", name, fi.ModTime(), written)
		}
	}
}

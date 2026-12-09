package blobs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

// Trim removes local copies, least recently read first, until the local Dir holds at most maxBytes,
// and returns how many blobs it removed and the bytes the Dir holds after (goapplib#319). The remote
// keeps every blob, so a trimmed copy refills on its next Open or Link. A copy with more than one
// hard link is kept, since a folder view links it and removing it would free nothing. A blob's
// encoded copies go with it, and temp files are left to Sweep. It may end above maxBytes when the
// copies it may remove don't cover the difference. maxBytes <= 0 removes nothing.
func (c *Cached) Trim(ctx context.Context, maxBytes int64) (removed int, held int64, err error) {
	type blob struct {
		files []string
		size  int64
		read  time.Time
		keep  bool
	}
	root, err := os.OpenRoot(c.local.root)
	if err != nil {
		return 0, 0, err
	}
	defer root.Close()
	byHash := map[string]*blob{}
	err = fs.WalkDir(root.FS(), ".", func(p string, de fs.DirEntry, err error) error {
		if err != nil || de.IsDir() {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		fi, err := de.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		held += fi.Size()
		if strings.HasPrefix(de.Name(), ".") {
			return nil
		}
		base, enc, encoded := strings.Cut(p, ".")
		b := byHash[base]
		if b == nil {
			b = &blob{}
			byHash[base] = b
		}
		b.files = append(b.files, p)
		b.size += fi.Size()
		if !encoded || enc == "" {
			b.read = fi.ModTime()
			b.keep = b.keep || linkCount(root, p, fi) > 1
		}
		return nil
	})
	if err != nil || maxBytes <= 0 || held <= maxBytes {
		return 0, held, err
	}
	var order []*blob
	for _, b := range byHash {
		if !b.keep {
			order = append(order, b)
		}
	}
	sort.Slice(order, func(i, j int) bool { return order[i].read.Before(order[j].read) })
	for _, b := range order {
		if held <= maxBytes {
			break
		}
		for _, f := range b.files {
			if err := root.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return removed, held, fmt.Errorf("trimming %s: %w", path.Join("sha256", f), err)
			}
		}
		held -= b.size
		removed++
	}
	return removed, held, nil
}

// touch marks h's local copy as read now, for Trim's order. A copy that can't be touched keeps its
// old time, which only makes it an earlier candidate.
// It goes through os.Root, as every Dir access does, since h may come from a request (#300).
func (c *Cached) touch(h Hash) {
	r, err := rel(h)
	if err != nil {
		return
	}
	root, err := os.OpenRoot(c.local.root)
	if err != nil {
		return
	}
	defer root.Close()
	now := time.Now()
	_ = root.Chtimes(r, now, now)
}

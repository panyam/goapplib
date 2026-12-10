package folder_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/panyam/goapplib/storage/mounts"
	"github.com/panyam/goapplib/storage/mounts/folder"
)

// Two Drivers over one folder stand in for two processes: neither sees the other's in-process lock,
// so only WithLocks' OS lock keeps them apart.
// Each writer increments a counter file through IfMatch and retries on a conflict, as S3's ETag
// precondition lets a writer do. Every increment must land, so the count ends at writers x rounds.
// Without a lock both Drivers honour, two writers pass the same IfMatch and one increment is lost.
func TestIfMatchHoldsAcrossTwoDrivers(t *testing.T) {
	root := t.TempDir()
	m := mounts.Mount{Name: "n", Kind: mounts.KindFolder, Source: root, Mode: mounts.ModeLive}
	ctx := context.Background()
	drivers := []*folder.Driver{folder.New(folder.WithLocks()), folder.New(folder.WithLocks())}
	if _, err := drivers[0].Put(ctx, m, nil, mounts.PutRequest{Path: "count", Data: []byte("0")}); err != nil {
		t.Fatal(err)
	}
	const writers, rounds = 8, 40
	var wg sync.WaitGroup
	for w := range writers {
		wg.Add(1)
		go func(d *folder.Driver) {
			defer wg.Done()
			for range rounds {
				for {
					v, err := d.Stat(ctx, m, nil, "count")
					if err != nil {
						t.Error(err)
						return
					}
					b, err := os.ReadFile(filepath.Join(root, "count"))
					if err != nil {
						t.Error(err)
						return
					}
					n, _ := strconv.Atoi(string(b))
					// The file may have moved between Stat and the read. Its bytes must still be
					// the version Stat named, or this writer would write from a stale count.
					if folderVersion(b) != v {
						continue
					}
					_, err = d.Put(ctx, m, nil, mounts.PutRequest{Path: "count", Data: []byte(strconv.Itoa(n + 1)), IfMatch: v})
					if errors.Is(err, mounts.ErrConflict) {
						continue
					}
					if err != nil {
						t.Error(err)
						return
					}
					break
				}
			}
		}(drivers[w%2])
	}
	wg.Wait()
	b, err := os.ReadFile(filepath.Join(root, "count"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), strconv.Itoa(writers*rounds); got != want {
		t.Errorf("the counter ends at %s after %s increments through IfMatch; each lost one is two writers passing the same version", got, want)
	}
}

// folderVersion is the folder driver's version of b, "sha256:" and the hex SHA-256 of its bytes.
func folderVersion(b []byte) mounts.FileVersion {
	s := sha256.Sum256(b)
	return mounts.FileVersion("sha256:" + hex.EncodeToString(s[:]))
}

// WithLocks keeps its lock files under LockDir, which no listing, open or write reaches, so the
// folder's own files read as they did before any write.
func TestTheLockFolderStaysOutOfTheMount(t *testing.T) {
	root := t.TempDir()
	m := mounts.Mount{Name: "n", Kind: mounts.KindFolder, Source: root, Mode: mounts.ModeLive}
	ctx := context.Background()
	d := folder.New(folder.WithLocks())
	if _, err := d.Put(ctx, m, nil, mounts.PutRequest{Path: "a.txt", Data: []byte("a")}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, folder.LockDir)); err != nil {
		t.Fatalf("the write left no %s, so nothing below was checked: %v", folder.LockDir, err)
	}
	fsys, err := d.Open(ctx, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "a.txt" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("the root lists %v; want only a.txt", names)
	}
	if _, err := fsys.Open(folder.LockDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Open(%s) = %v; want ErrNotExist", folder.LockDir, err)
	}
	if _, err := d.Put(ctx, m, nil, mounts.PutRequest{Path: folder.LockDir + "/x", Data: []byte("x"), IfMatch: mounts.AnyVersion}); !errors.Is(err, mounts.ErrInvalidPath) {
		t.Errorf("a Put under %s = %v; want ErrInvalidPath", folder.LockDir, err)
	}
	if _, err := os.Stat(filepath.Join(root, folder.LockDir, "x")); err == nil {
		t.Error("the refused Put wrote its file anyway")
	}
}

// Without WithLocks, a Driver writes no lock files, so a person's own folder gains nothing.
func TestAFolderWithoutLocksGainsNoLockFolder(t *testing.T) {
	root := t.TempDir()
	m := mounts.Mount{Name: "n", Kind: mounts.KindFolder, Source: root, Mode: mounts.ModeLive}
	if _, err := folder.New().Put(context.Background(), m, nil, mounts.PutRequest{Path: "a.txt", Data: []byte("a")}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, folder.LockDir)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a write without WithLocks left %s: %v", folder.LockDir, err)
	}
}

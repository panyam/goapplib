package bucket_test

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	"github.com/panyam/goapplib/storage/blobs"
	"github.com/panyam/goapplib/storage/mounts"
	"github.com/panyam/goapplib/storage/mounts/bucket"
	"github.com/panyam/goapplib/storage/mounts/bucket/buckettest"
)

// A live mount over a writable bucket can be written through mounts.Writer, each write guarded by
// the object's ETag, as publishing a board into a container needs (agni issue 1910). A snapshot
// is read-only.
func TestALiveBucketMountWritesGuardedByETag(t *testing.T) {
	ctx := context.Background()
	b := buckettest.New(false)
	store, err := blobs.NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := bucket.New(mounts.KindS3, "s3", b.Connector("designs"), store)
	live := mounts.Mount{Kind: mounts.KindS3, Source: "s3://designs/boards", Mode: mounts.ModeLive}

	res, err := d.Put(ctx, live, nil, mounts.PutRequest{Path: "gw/design.yaml", Data: []byte("a")})
	if err != nil || res.File == "" {
		t.Fatalf("creating gw/design.yaml gave %v, %v", res, err)
	}
	if _, err := d.Put(ctx, live, nil, mounts.PutRequest{Path: "gw/design.yaml", Data: []byte("b")}); !errors.Is(err, mounts.ErrConflict) {
		t.Errorf("creating it again with no IfMatch gave %v; want ErrConflict", err)
	}
	ver, err := d.Stat(ctx, live, nil, "gw/design.yaml")
	if err != nil || ver != res.File {
		t.Fatalf("Stat gave %q, %v; want %q", ver, err, res.File)
	}
	if _, err := d.Put(ctx, live, nil, mounts.PutRequest{Path: "gw/design.yaml", Data: []byte("c"), IfMatch: "\"stale\""}); !errors.Is(err, mounts.ErrConflict) {
		t.Errorf("a write against a stale ETag gave %v; want ErrConflict", err)
	}
	if _, err := d.Put(ctx, live, nil, mounts.PutRequest{Path: "gw/design.yaml", Data: []byte("c"), IfMatch: ver}); err != nil {
		t.Fatalf("a write against the current ETag gave %v", err)
	}
	f, err := d.Open(ctx, live, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := fs.ReadFile(f, "gw/design.yaml"); err != nil || string(got) != "c" {
		t.Errorf("the mount reads %q, %v; want c", got, err)
	}
	if _, err := d.Delete(ctx, live, nil, mounts.DeleteRequest{Path: "gw/design.yaml", IfMatch: mounts.AnyVersion}); err != nil {
		t.Fatalf("deleting gave %v", err)
	}
	if _, err := d.Stat(ctx, live, nil, "gw/design.yaml"); !errors.Is(err, mounts.ErrNotFound) {
		t.Errorf("after the delete Stat gave %v; want ErrNotFound", err)
	}

	snap := live
	snap.Mode = mounts.ModeSnapshot
	if _, err := d.Put(ctx, snap, nil, mounts.PutRequest{Path: "x", Data: []byte("x")}); !errors.Is(err, mounts.ErrReadOnly) {
		t.Errorf("a write to a snapshot gave %v; want ErrReadOnly", err)
	}
	if _, err := d.Put(ctx, live, nil, mounts.PutRequest{Path: "../x", Data: []byte("x")}); !errors.Is(err, mounts.ErrInvalidArgument) {
		t.Errorf("a write that climbs out gave %v; want ErrInvalidArgument", err)
	}
}

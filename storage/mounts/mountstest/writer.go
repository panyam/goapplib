package mountstest

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"testing"

	"github.com/panyam/goapplib/storage/mounts"
)

// RunWriter runs the mounts.Writer contract against w on live, a live mount over an empty source
// that creds may write. A write with IfMatch "" creates a file and refuses to replace one, a stale
// version is mounts.ErrConflict, Stat answers the version a later write passes, the mount then reads
// the new contents, and a deleted or missing file is mounts.ErrNotFound. Every driver that writes
// runs it, so a caller can rely on one meaning of IfMatch whatever the storage.
func RunWriter(t *testing.T, w mounts.Writer, live mounts.Mount, creds mounts.Credentials) {
	t.Helper()
	ctx := context.Background()
	const p = "gw/design.yaml"
	res, err := w.Put(ctx, live, creds, mounts.PutRequest{Path: p, Data: []byte("entry: gw.kicad_sch\n")})
	if err != nil || res.File == "" {
		t.Fatalf("creating %s gave %v, %v", p, res, err)
	}
	if _, err := w.Put(ctx, live, creds, mounts.PutRequest{Path: p, Data: []byte("x")}); !errors.Is(err, mounts.ErrConflict) {
		t.Errorf("creating it again gave %v; want ErrConflict", err)
	}
	if _, err := w.Put(ctx, live, creds, mounts.PutRequest{Path: p, Data: []byte("x"), IfMatch: `"0x1"`}); !errors.Is(err, mounts.ErrConflict) {
		t.Errorf("a write against a stale version gave %v; want ErrConflict", err)
	}
	ver, err := w.Stat(ctx, live, creds, p)
	if err != nil || ver != res.File {
		t.Fatalf("Stat gave %q, %v; want %q, the version the write returned", ver, err, res.File)
	}
	next, err := w.Put(ctx, live, creds, mounts.PutRequest{Path: p, Data: []byte("entry: gw.edn\n"), IfMatch: ver})
	if err != nil {
		t.Fatalf("a write against the current version gave %v", err)
	}
	if _, err := w.Put(ctx, live, creds, mounts.PutRequest{Path: "gw/other.txt", Data: []byte("y"), IfMatch: mounts.AnyVersion}); err != nil {
		t.Errorf("a write with AnyVersion where nothing is gave %v", err)
	}
	f, err := w.Open(ctx, live, creds)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := fs.ReadFile(f, p); err != nil || !bytes.Equal(got, []byte("entry: gw.edn\n")) {
		t.Errorf("the mount reads %q, %v; want the second write", got, err)
	}
	if _, err := w.Delete(ctx, live, creds, mounts.DeleteRequest{Path: p, IfMatch: ver}); !errors.Is(err, mounts.ErrConflict) {
		t.Errorf("a delete against a stale version gave %v; want ErrConflict", err)
	}
	if _, err := w.Delete(ctx, live, creds, mounts.DeleteRequest{Path: p, IfMatch: next.File}); err != nil {
		t.Fatalf("a delete against the current version gave %v", err)
	}
	if _, err := w.Stat(ctx, live, creds, p); !errors.Is(err, mounts.ErrNotFound) {
		t.Errorf("after the delete Stat gave %v; want ErrNotFound", err)
	}
	if _, err := w.Delete(ctx, live, creds, mounts.DeleteRequest{Path: p, IfMatch: mounts.AnyVersion}); !errors.Is(err, mounts.ErrNotFound) {
		t.Errorf("deleting a missing file gave %v; want ErrNotFound", err)
	}
	if _, err := w.Delete(ctx, live, creds, mounts.DeleteRequest{Path: "gw/other.txt", IfMatch: mounts.AnyVersion}); err != nil {
		t.Errorf("a delete with AnyVersion gave %v", err)
	}
	snap := live
	snap.Mode = mounts.ModeSnapshot
	if _, err := w.Put(ctx, snap, creds, mounts.PutRequest{Path: p, Data: []byte("x"), IfMatch: mounts.AnyVersion}); !errors.Is(err, mounts.ErrReadOnly) {
		t.Errorf("a write to a snapshot mount gave %v; want ErrReadOnly", err)
	}
}

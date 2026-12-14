package bucket_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/panyam/goapplib/storage/blobs"
	"github.com/panyam/goapplib/storage/mounts"
	"github.com/panyam/goapplib/storage/mounts/bucket"
	"github.com/panyam/goapplib/storage/mounts/bucket/buckettest"
	"github.com/panyam/goapplib/storage/mounts/fsstore"
	"github.com/panyam/goapplib/storage/mounts/mountstest"
)

func newDriver(t *testing.T, versions bool, files map[string]string, opts ...bucket.Option) (*bucket.Driver, *buckettest.Bucket, *blobs.Dir) {
	t.Helper()
	b := buckettest.New(versions)
	for p, data := range files {
		b.Put("boards/jetson/"+p, []byte(data))
	}
	store, err := blobs.NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return bucket.New(mounts.KindS3, "s3", b.Connector("designs"), store, opts...), b, store
}

func TestDriverContract(t *testing.T) {
	for _, versions := range []bool{true, false} {
		name := "unversioned"
		if versions {
			name = "versioned"
		}
		t.Run(name, func(t *testing.T) {
			mountstest.RunDriver(t, func(t *testing.T, files map[string]string) mountstest.DriverFixture {
				d, b, _ := newDriver(t, versions, files)
				return mountstest.DriverFixture{
					Driver:                d,
					Source:                "s3://designs/boards/jetson",
					Missing:               "s3://nope/boards",
					Change:                func(t *testing.T, p, data string) { b.Put("boards/jetson/"+p, []byte(data)) },
					SnapshotFailsOnChange: !versions,
				}
			})
		})
		t.Run(name+"/views", func(t *testing.T) {
			mountstest.RunDriver(t, func(t *testing.T, files map[string]string) mountstest.DriverFixture {
				views := t.TempDir()
				d, b, _ := newDriver(t, versions, files, bucket.WithViews(views))
				return mountstest.DriverFixture{
					Driver:    d,
					Source:    "s3://designs/boards/jetson",
					Missing:   "s3://nope/boards",
					Change:    func(t *testing.T, p, data string) { b.Put("boards/jetson/"+p, []byte(data)) },
					HostPaths: []mounts.Mode{mounts.ModeSnapshot},
					Views:     views,
					Offline:   func(*testing.T) { b.Offline() },
				}
			})
		})
	}
}

func TestParseSource(t *testing.T) {
	for in, want := range map[string]bucket.Source{
		"s3://designs":                {Bucket: "designs"},
		"s3://designs/":               {Bucket: "designs"},
		"s3://designs/boards/jetson/": {Bucket: "designs", Prefix: "boards/jetson"},
		"s3://designs/boards/jetson":  {Bucket: "designs", Prefix: "boards/jetson"},
	} {
		got, err := bucket.ParseSource("s3", in)
		if err != nil || got != want {
			t.Errorf("ParseSource(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"gs://designs", "s3://", "s3:///boards", "s3://designs/../x", "s3://designs/a//b"} {
		if _, err := bucket.ParseSource("s3", in); !errors.Is(err, mounts.ErrInvalidArgument) {
			t.Errorf("ParseSource(%q) = %v, want ErrInvalidArgument", in, err)
		}
	}
}

func TestEmptyPrefixIsNotFound(t *testing.T) {
	d, _, _ := newDriver(t, true, mountstest.DriverFiles)
	if _, err := d.Resolve(context.Background(), "s3://designs/boards/nope", "", nil); !errors.Is(err, mounts.ErrNotFound) {
		t.Fatalf("Resolve(empty prefix) = %v, want ErrNotFound", err)
	}
}

func TestVersionMovesWithAChange(t *testing.T) {
	ctx := context.Background()
	d, b, _ := newDriver(t, false, mountstest.DriverFiles)
	src := "s3://designs/boards/jetson"
	v1, err := d.Resolve(ctx, src, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := d.Resolve(ctx, src, "", nil); again != v1 {
		t.Fatalf("Resolve twice = %s, %s; want the same version with no change", v1, again)
	}
	b.Put("boards/jetson/README.md", []byte("changed"))
	if v2, _ := d.Resolve(ctx, src, "", nil); v2 == v1 {
		t.Fatalf("Resolve after a change = %s, want a new version", v2)
	}
}

func TestSnapshotThroughTheRegistry(t *testing.T) {
	ctx := context.Background()
	d, b, store := newDriver(t, true, mountstest.DriverFiles)
	recs, err := fsstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := mounts.NewRegistry(recs, []mounts.Driver{d})
	m, err := reg.Create(ctx, mounts.Mount{Name: "jetson", Kind: mounts.KindS3, Source: "s3://designs/boards/jetson", Mode: mounts.ModeSnapshot})
	if err != nil {
		t.Fatal(err)
	}
	b.Put("boards/jetson/README.md", []byte("changed"))
	if got, err := fs.ReadFile(reg.FS(ctx), m.Name+"/README.md"); err != nil || string(got) != mountstest.DriverFiles["README.md"] {
		t.Fatalf("ReadFile = %q, %v; want the pinned bytes", got, err)
	}
	kept := map[blobs.Hash]bool{}
	if err := reg.BlobRefs(store)(ctx, func(h blobs.Hash) { kept[h] = true }); err != nil {
		t.Fatal(err)
	}
	if !kept[blobs.Hash(m.Version)] {
		t.Errorf("BlobRefs keeps %v, want the listing %s kept through a sweep", kept, m.Version)
	}

	files, err := reg.ListAt(ctx, m.Name, m.Version, "board")
	if err != nil || len(files) != 2 {
		t.Fatalf("ListAt(board) = %v, %v; want the two board files", files, err)
	}
	h, _, err := reg.FetchAt(ctx, m.Name, m.Version, files[0])
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := store.Has(ctx, h); !ok {
		t.Errorf("FetchAt returned %s, which the store doesn't hold", h)
	}
}

func TestBearerOnlyConnectorRefusesAWS(t *testing.T) {
	d := bucket.New(mounts.KindGCS, "gs", func(_ context.Context, _ string, c mounts.Credentials) (bucket.Bucket, error) {
		_, err := mounts.TokenSourceOf(c)
		return nil, err
	}, nil)
	if _, err := d.Resolve(context.Background(), "gs://designs", "", mounts.AWSCredentials{DefaultChain: true}); !errors.Is(err, mounts.ErrInvalidArgument) {
		t.Fatalf("Resolve = %v, want ErrInvalidArgument", err)
	}
}

// Check lists one level under a source and takes what Resolve takes: a prefix with objects under
// it, or the whole bucket. A missing bucket, or a prefix with nothing under it, is not found
// (goapplib#317).
func TestCheckTakesWhatResolveTakes(t *testing.T) {
	ctx := context.Background()
	d, _, _ := newDriver(t, true, mountstest.DriverFiles)
	for _, ok := range []string{"s3://designs", "s3://designs/boards", "s3://designs/boards/jetson"} {
		if err := d.Check(ctx, ok, nil); err != nil {
			t.Errorf("Check(%s) = %v; want nil", ok, err)
		}
	}
	for _, missing := range []string{"s3://nope", "s3://designs/boards/nope"} {
		if err := d.Check(ctx, missing, nil); !errors.Is(err, mounts.ErrNotFound) {
			t.Errorf("Check(%s) = %v; want ErrNotFound", missing, err)
		}
	}
}

// rooted is a fake bucket whose first key segment is a root that exists on its own, as an Azure
// container does, and whose listing of a root it doesn't hold fails.
type rooted struct {
	*buckettest.Bucket
	roots map[string]bool
}

func (r rooted) IsRoot(prefix string) bool { return !strings.Contains(prefix, "/") }

func (r rooted) List(ctx context.Context, prefix string) ([]bucket.Object, error) {
	if root, _, _ := strings.Cut(prefix, "/"); !r.roots[root] {
		return nil, fmt.Errorf("%w: no such root %s", mounts.ErrNotFound, root)
	}
	return r.Bucket.List(ctx, prefix)
}

func (r rooted) ListDir(ctx context.Context, dir string) ([]bucket.Object, []string, error) {
	if root, _, _ := strings.Cut(dir, "/"); !r.roots[root] {
		return nil, nil, fmt.Errorf("%w: no such root %s", mounts.ErrNotFound, root)
	}
	return r.Bucket.ListDir(ctx, dir)
}

// A Rooted bucket's empty root resolves and checks as an empty source. A root it doesn't hold, and
// an empty prefix under a root, are still not found (goapplib#317).
func TestAnEmptyRootResolvesAndAnEmptyPrefixUnderItDoesNot(t *testing.T) {
	ctx := context.Background()
	b := buckettest.New(false)
	b.Put("full/a.txt", []byte("a"))
	r := rooted{Bucket: b, roots: map[string]bool{"empty": true, "full": true}}
	connect := func(context.Context, string, mounts.Credentials) (bucket.Bucket, error) { return r, nil }
	store, err := blobs.NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := bucket.New(mounts.KindS3, "s3", connect, store)
	for _, ok := range []string{"s3://acct/empty", "s3://acct/full"} {
		if _, err := d.Resolve(ctx, ok, "", nil); err != nil {
			t.Errorf("Resolve(%s) = %v; want it resolved", ok, err)
		}
		if err := d.Check(ctx, ok, nil); err != nil {
			t.Errorf("Check(%s) = %v; want nil", ok, err)
		}
	}
	for _, missing := range []string{"s3://acct/gone", "s3://acct/empty/boards", "s3://acct/full/nope"} {
		if _, err := d.Resolve(ctx, missing, "", nil); !errors.Is(err, mounts.ErrNotFound) {
			t.Errorf("Resolve(%s) = %v; want ErrNotFound", missing, err)
		}
		if err := d.Check(ctx, missing, nil); !errors.Is(err, mounts.ErrNotFound) {
			t.Errorf("Check(%s) = %v; want ErrNotFound", missing, err)
		}
	}
}

// The snapshot side of TestALiveMountReadsAFolderAStoreKeepsAsAnEmptyObject. A snapshot reads its
// pinned listing, which keeps the folder's empty object, so the mount, ListAt and a view all skip
// it, whether the files stay in the bucket or Prepare fetched them.
func TestASnapshotMountReadsAFolderAStoreKeepsAsAnEmptyObject(t *testing.T) {
	files := map[string]string{"corpus.index.json": `{"generation": 2}`, "drafts": "", "drafts/A.draft.json": `{"mpn": "A"}`, "empty.txt": ""}
	for name, opts := range map[string][]bucket.Option{"in the bucket": nil, "fetched": {bucket.WithViews(t.TempDir())}} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			d, _, _ := newDriver(t, false, files, opts...)
			m := mounts.Mount{Name: "jetson", Kind: mounts.KindS3, Source: "s3://designs/boards/jetson", Mode: mounts.ModeSnapshot}
			v, err := d.Resolve(ctx, m.Source, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			m.Version = v
			if m, err = d.Prepare(ctx, m, nil); err != nil {
				t.Fatal(err)
			}
			fsys, err := d.Open(ctx, m, nil)
			if err != nil {
				t.Fatal(err)
			}
			ents, err := fs.ReadDir(fsys, "drafts")
			if err != nil || len(ents) != 1 || ents[0].Name() != "A.draft.json" {
				t.Errorf("ReadDir(drafts) = %v, %v; want A.draft.json", ents, err)
			}
			root, err := fs.ReadDir(fsys, ".")
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, e := range root {
				names = append(names, fmt.Sprintf("%s:%v", e.Name(), e.IsDir()))
			}
			if want := []string{"corpus.index.json:false", "drafts:true", "empty.txt:false"}; !slices.Equal(names, want) {
				t.Errorf("ReadDir(.) = %v; want %v, drafts once and as a folder", names, want)
			}
			if b, err := fs.ReadFile(fsys, "empty.txt"); err != nil || len(b) != 0 {
				t.Errorf("ReadFile(empty.txt) = %q, %v; want an empty file", b, err)
			}
			listed, err := d.ListAt(ctx, m, nil, m.Version, "")
			if err != nil {
				t.Fatal(err)
			}
			var paths []string
			for _, f := range listed {
				paths = append(paths, f.Path)
			}
			if want := []string{"corpus.index.json", "drafts/A.draft.json", "empty.txt"}; !slices.Equal(paths, want) {
				t.Errorf("ListAt = %v; want %v", paths, want)
			}
			if opts == nil {
				return
			}
			hp, err := d.HostPath(m, "drafts/A.draft.json")
			if err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(hp); err != nil || string(got) != files["drafts/A.draft.json"] {
				t.Errorf("the host file read %q, %v", got, err)
			}
		})
	}
}

// A snapshot an older build prepared with views has a blob for the folder's empty object in its
// manifest. Its view still builds, with the folder where that blob would go.
func TestAnOlderSnapshotsFolderObjectBlobStaysOutOfItsView(t *testing.T) {
	ctx := context.Background()
	d, _, store := newDriver(t, false, map[string]string{"drafts": "", "drafts/A.draft.json": `{"mpn": "A"}`}, bucket.WithViews(t.TempDir()))
	m := mounts.Mount{Name: "jetson", Kind: mounts.KindS3, Source: "s3://designs/boards/jetson", Mode: mounts.ModeSnapshot}
	v, err := d.Resolve(ctx, m.Source, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	m.Version = v
	if m, err = d.Prepare(ctx, m, nil); err != nil {
		t.Fatal(err)
	}
	man, err := blobs.GetManifest(ctx, store, blobs.Hash(m.Manifest))
	if err != nil {
		t.Fatal(err)
	}
	empty, err := store.Put(ctx, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	h, err := blobs.PutManifest(ctx, store, append(man, blobs.ManifestEntry{Path: "files/drafts", Hash: empty}))
	if err != nil {
		t.Fatal(err)
	}
	m.Manifest = string(h)
	hp, err := d.HostPath(m, "drafts/A.draft.json")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(hp); err != nil || string(got) != `{"mpn": "A"}` {
		t.Errorf("the host file read %q, %v", got, err)
	}
}

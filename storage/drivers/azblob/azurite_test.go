package azblob_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"testing"

	sdk "github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/container"
	"github.com/panyam/goapplib/storage/blobs"
	"github.com/panyam/goapplib/storage/drivers/azblob"
	"github.com/panyam/goapplib/storage/mounts"
	"github.com/panyam/goapplib/storage/mounts/mountstest"
)

// Azurite's well-known account and key.
const (
	azuriteAccount = "devstoreaccount1"
	azuriteKey     = "Eby8vdM02xNOcqFlqUwJPLlmEtlCDXJ1OUzFT50uSRZ6IFsuFq2UVErCz4I6tq/K1SZFPTOtr/KBHBeksoGMGw=="
)

// azurite returns the endpoint template of the Azurite the test runs against, from
// AZURITE_BLOB_URL, such as "http://127.0.0.1:10000/{account}". `make test-azurite` starts one and
// sets it, and CI runs that target. Without it the test is skipped.
func azurite(t *testing.T) (string, azblob.SharedKey) {
	t.Helper()
	url := os.Getenv("AZURITE_BLOB_URL")
	if url == "" {
		t.Skip("AZURITE_BLOB_URL is unset; run make test-azurite")
	}
	return url, azblob.SharedKey{Account: azuriteAccount, Key: azuriteKey}
}

// newContainer makes a container with a fresh name, holding files under prefix, and returns its
// name and an SDK client for changing it.
func newContainer(t *testing.T, endpoint string, key azblob.SharedKey, access *container.PublicAccessType, prefix string, files map[string]string) (string, *sdk.Client) {
	t.Helper()
	c, err := azblob.NewClient(azuriteAccount, key, azblob.WithEndpoint(endpoint))
	if err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	name := "c" + hex.EncodeToString(raw)
	if _, err := c.CreateContainer(context.Background(), name, &sdk.CreateContainerOptions{Access: access}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = c.DeleteContainer(context.Background(), name, nil) })
	for p, data := range files {
		put(t, c, name, prefix+p, data)
	}
	return name, c
}

func put(t *testing.T, c *sdk.Client, containerName, blobName, data string) {
	t.Helper()
	if _, err := c.UploadBuffer(context.Background(), containerName, blobName, []byte(data), nil); err != nil {
		t.Fatal(err)
	}
}

func newStore(t *testing.T) blobs.Store {
	t.Helper()
	s, err := blobs.NewDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The azblob driver keeps the contract every mount driver keeps, against Azurite. Azurite keeps no
// blob versions, so a snapshot pins ETags and fails once a file changes.
func TestDriverContractOnAzurite(t *testing.T) {
	endpoint, key := azurite(t)
	mountstest.RunDriver(t, func(t *testing.T, files map[string]string) mountstest.DriverFixture {
		name, c := newContainer(t, endpoint, key, nil, "boards/gw/", files)
		return mountstest.DriverFixture{
			Driver:                azblob.New(newStore(t), azblob.WithEndpoint(endpoint)),
			Source:                "azblob://" + azuriteAccount + "/" + name + "/boards/gw",
			Missing:               "azblob://" + azuriteAccount + "/nosuchcontainer/boards",
			Creds:                 key,
			Change:                func(t *testing.T, p, data string) { put(t, c, name, "boards/gw/"+p, data) },
			SnapshotFailsOnChange: true,
		}
	})
}

// A live mount over a container is written through mounts.Writer, each write guarded by the blob's
// ETag (agni issue 1910).
func TestALiveMountWritesToAzurite(t *testing.T) {
	endpoint, key := azurite(t)
	name, _ := newContainer(t, endpoint, key, nil, "", nil)
	d := azblob.New(newStore(t), azblob.WithEndpoint(endpoint))
	mountstest.RunWriter(t, d, mounts.Mount{Kind: mounts.KindAzBlob, Source: "azblob://" + azuriteAccount + "/" + name + "/boards", Mode: mounts.ModeLive}, key)
}

// A container with public access reads with no credentials, and one without refuses them. The
// account's root lists its containers as folders.
func TestPublicAccessAndTheAccountRoot(t *testing.T) {
	endpoint, key := azurite(t)
	ctx := context.Background()
	public := container.PublicAccessTypeContainer
	open, _ := newContainer(t, endpoint, key, &public, "", map[string]string{"a.txt": "a"})
	closed, _ := newContainer(t, endpoint, key, nil, "", map[string]string{"a.txt": "a"})
	d := azblob.New(newStore(t), azblob.WithEndpoint(endpoint))

	if _, err := d.Resolve(ctx, "azblob://"+azuriteAccount+"/"+open, "", nil); err != nil {
		t.Errorf("a public container with no credentials gave %v", err)
	}
	if _, err := d.Resolve(ctx, "azblob://"+azuriteAccount+"/"+closed, "", nil); !errors.Is(err, mounts.ErrPermissionDenied) && !errors.Is(err, mounts.ErrNotFound) {
		t.Errorf("a private container with no credentials gave %v; want it refused", err)
	}

	root := mounts.Mount{Kind: mounts.KindAzBlob, Source: "azblob://" + azuriteAccount, Mode: mounts.ModeLive}
	f, err := d.Open(ctx, root, key)
	if err != nil {
		t.Fatal(err)
	}
	des, err := fs.ReadDir(f, ".")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, de := range des {
		seen[de.Name()] = de.IsDir()
	}
	if !seen[open] || !seen[closed] {
		t.Errorf("the account's root lists %v; want both containers as folders", seen)
	}
}

// An empty container resolves and checks as an empty source, since a container exists on its own,
// and mounts as a snapshot. A missing container, or a prefix with nothing under it, is not found
// (goapplib#317).
func TestAnEmptyContainerMountsAndAMissingOneDoesNot(t *testing.T) {
	endpoint, key := azurite(t)
	ctx := context.Background()
	empty, _ := newContainer(t, endpoint, key, nil, "", nil)
	full, _ := newContainer(t, endpoint, key, nil, "boards/", map[string]string{"a.txt": "a"})
	d := azblob.New(newStore(t), azblob.WithEndpoint(endpoint))
	src := func(rest string) string { return "azblob://" + azuriteAccount + "/" + rest }

	for _, ok := range []string{src(empty), src(full), src(full + "/boards")} {
		if _, err := d.Resolve(ctx, ok, "", key); err != nil {
			t.Errorf("Resolve(%s) = %v; want it resolved", ok, err)
		}
		if err := d.Check(ctx, ok, key); err != nil {
			t.Errorf("Check(%s) = %v; want nil", ok, err)
		}
	}
	for _, missing := range []string{src("nosuchcontainer"), src(empty + "/boards"), src(full + "/nope")} {
		if _, err := d.Resolve(ctx, missing, "", key); !errors.Is(err, mounts.ErrNotFound) {
			t.Errorf("Resolve(%s) = %v; want ErrNotFound", missing, err)
		}
		if err := d.Check(ctx, missing, key); !errors.Is(err, mounts.ErrNotFound) {
			t.Errorf("Check(%s) = %v; want ErrNotFound", missing, err)
		}
	}

	v, err := d.Resolve(ctx, src(empty), "", key)
	if err != nil {
		t.Fatal(err)
	}
	m, err := d.Prepare(ctx, mounts.Mount{Name: "drop", Kind: mounts.KindAzBlob, Source: src(empty), Mode: mounts.ModeSnapshot, Version: v}, key)
	if err != nil {
		t.Fatalf("a snapshot mount over an empty container: %v", err)
	}
	f, err := d.Open(ctx, m, key)
	if err != nil {
		t.Fatalf("opening the empty snapshot: %v", err)
	}
	if des, err := fs.ReadDir(f, "."); err != nil || len(des) != 0 {
		t.Errorf("the empty snapshot lists %v, %v; want nothing", des, err)
	}
}

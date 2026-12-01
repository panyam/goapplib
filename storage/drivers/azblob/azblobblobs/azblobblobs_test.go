package azblobblobs_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"sync"
	"testing"
	"time"

	sdk "github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/panyam/goapplib/storage/blobs"
	"github.com/panyam/goapplib/storage/blobs/blobstest"
	"github.com/panyam/goapplib/storage/drivers/azblob"
	"github.com/panyam/goapplib/storage/drivers/azblob/azblobblobs"
)

const (
	account = "devstoreaccount1"
	key     = "Eby8vdM02xNOcqFlqUwJPLlmEtlCDXJ1OUzFT50uSRZ6IFsuFq2UVErCz4I6tq/K1SZFPTOtr/KBHBeksoGMGw=="
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// storeFixture returns a fresh store over prefix in a new container on Azurite, from
// AZURITE_BLOB_URL. `make test-azurite` starts Azurite and sets it.
func storeFixture(prefix string) blobstest.Factory {
	return func(t *testing.T) blobstest.Fixture {
		endpoint := os.Getenv("AZURITE_BLOB_URL")
		if endpoint == "" {
			t.Skip("AZURITE_BLOB_URL is unset; run make test-azurite")
		}
		creds := azblob.SharedKey{Account: account, Key: key}
		c, err := azblob.NewClient(account, creds, azblob.WithEndpoint(endpoint))
		if err != nil {
			t.Fatal(err)
		}
		raw := make([]byte, 6)
		_, _ = rand.Read(raw)
		name := "b" + hex.EncodeToString(raw)
		if _, err := c.CreateContainer(context.Background(), name, nil); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = c.DeleteContainer(context.Background(), name, nil) })
		clk := &clock{t: time.Now()}
		source := "azblob://" + account + "/" + name
		if prefix != "" {
			source += "/" + prefix
		}
		s, err := azblobblobs.New(context.Background(), source, creds, azblobblobs.WithAzBlobOptions(azblob.WithEndpoint(endpoint)), azblobblobs.WithClock(clk.now), azblobblobs.WithTempDir(t.TempDir()))
		if err != nil {
			t.Fatal(err)
		}
		pre := ""
		if prefix != "" {
			pre = prefix + "/"
		}
		return blobstest.Fixture{
			Store: s,
			Later: func(t *testing.T, by time.Duration) { clk.add(by) },
			Corrupt: func(t *testing.T, h blobs.Hash, b []byte) {
				k, _ := blobs.Key(h)
				if _, err := c.UploadBuffer(context.Background(), name, pre+k, b, &sdk.UploadBufferOptions{}); err != nil {
					t.Fatal(err)
				}
			},
		}
	}
}

// The store keeps the blobs.Store contract on Azurite, under a prefix and at a container's root,
// so `--uploads azblob://...` holds uploaded files across a restart (agni issue 1910).
func TestStoreKeepsTheStoreContract(t *testing.T) {
	for _, prefix := range []string{"agni/uploads", ""} {
		t.Run("prefix="+prefix, func(t *testing.T) { blobstest.RunStore(t, storeFixture(prefix)) })
	}
}

func TestCachedOverTheStore(t *testing.T) {
	blobstest.RunCached(t, storeFixture("agni/uploads"))
}

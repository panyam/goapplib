package azblobblobs_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/panyam/goapplib/storage/blobs"
	"github.com/panyam/goapplib/storage/blobs/blobstest"
	"github.com/panyam/goapplib/storage/drivers/azblob"
	"github.com/panyam/goapplib/storage/drivers/azblob/azblobblobs"
	"github.com/panyam/goapplib/storage/mounts"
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

// azurite returns a store over prefix in a new container on Azurite, from AZURITE_BLOB_URL, on
// clk, with a client for reaching behind it and the container's name. `make test-azurite` starts
// Azurite and sets AZURITE_BLOB_URL.
func azurite(t *testing.T, prefix string, creds mounts.Credentials, clk *clock) (*azblobblobs.Store, *sdk.Client, string) {
	t.Helper()
	endpoint := os.Getenv("AZURITE_BLOB_URL")
	if endpoint == "" {
		t.Skip("AZURITE_BLOB_URL is unset; run make test-azurite")
	}
	c, err := azblob.NewClient(account, azblob.SharedKey{Account: account, Key: key}, azblob.WithEndpoint(endpoint))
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
	source := "azblob://" + account + "/" + name
	if prefix != "" {
		source += "/" + prefix
	}
	s, err := azblobblobs.New(context.Background(), source, creds, azblobblobs.WithAzBlobOptions(azblob.WithEndpoint(endpoint)), azblobblobs.WithClock(clk.now), azblobblobs.WithTempDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	return s, c, name
}

// storeFixture returns a fresh store over prefix in a new container on Azurite.
func storeFixture(prefix string) blobstest.Factory {
	return func(t *testing.T) blobstest.Fixture {
		clk := &clock{t: time.Now()}
		s, c, name := azurite(t, prefix, azblob.SharedKey{Account: account, Key: key}, clk)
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

func get(t *testing.T, u string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestSignURLSetsTheResponseHeadersAndHoldsForAWindow(t *testing.T) {
	clk := &clock{t: time.Now().UTC().Truncate(time.Hour).Add(10 * time.Minute)}
	s, _, _ := azurite(t, "p", azblob.SharedKey{Account: account, Key: key}, clk)
	ctx := context.Background()
	h, err := s.Put(ctx, strings.NewReader("layer"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutEncoded(ctx, h, "br", strings.NewReader("brotli")); err != nil {
		t.Fatal(err)
	}
	opts := blobs.SignOptions{Type: "image/png"}
	u, err := s.SignURL(ctx, h, "br", opts)
	if err != nil {
		t.Fatal(err)
	}
	resp, body := get(t, u)
	if resp.StatusCode != http.StatusOK || body != "brotli" {
		t.Fatalf("GET = %d %q, want the br copy", resp.StatusCode, body)
	}
	for k, want := range map[string]string{"Content-Type": "image/png", "Content-Encoding": "br", "Cache-Control": blobs.SignedCacheControl} {
		if got := resp.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	clk.add(40 * time.Minute)
	if again, _ := s.SignURL(ctx, h, "br", opts); again != u {
		t.Errorf("the same window gave a new URL:\n%s\n%s", u, again)
	}
	clk.add(20 * time.Minute)
	if next, _ := s.SignURL(ctx, h, "br", opts); next == u {
		t.Error("the next window gave the same URL")
	}
}

func TestSignURLExpires(t *testing.T) {
	clk := &clock{t: time.Now().Add(-3 * time.Hour)}
	s, _, _ := azurite(t, "", azblob.SharedKey{Account: account, Key: key}, clk)
	h, err := s.Put(context.Background(), strings.NewReader("layer"))
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.SignURL(context.Background(), h, "", blobs.SignOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if resp, _ := get(t, u); resp.StatusCode != http.StatusForbidden {
		t.Errorf("a URL signed three hours ago = %d, want 403", resp.StatusCode)
	}
}

func TestSignURLNeedsCredentials(t *testing.T) {
	s, err := azblobblobs.New(context.Background(), "azblob://acct/c", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignURL(context.Background(), blobs.HashOf(nil), "", blobs.SignOptions{}); !errors.Is(err, blobs.ErrUnsupported) {
		t.Errorf("SignURL with nil creds = %v, want ErrUnsupported", err)
	}
}

// TestLiveAzBlobSign signs a user-delegation SAS on a real account, the one path Azurite can't
// check, since it issues no real delegation keys. It skips unless STORAGE_LIVE_AZBLOB is
// "azblob://<account>/<container>/<prefix>", and signs with azidentity's default chain, such as
// `az login`. The identity needs "Storage Blob Data Contributor" and "Storage Blob Delegator".
func TestLiveAzBlobSign(t *testing.T) {
	source := os.Getenv("STORAGE_LIVE_AZBLOB")
	if source == "" {
		t.Skip("set STORAGE_LIVE_AZBLOB=azblob://<account>/<container>/<prefix> to run against Azure")
	}
	ctx := context.Background()
	acct := strings.SplitN(strings.TrimPrefix(source, "azblob://"), "/", 2)[0]
	creds, err := azblob.DefaultCredentials(acct)
	if err != nil {
		t.Fatal(err)
	}
	s, err := azblobblobs.New(ctx, source+"/azblobblobs-live", creds)
	if err != nil {
		t.Fatal(err)
	}
	data := "goapplib azblobblobs live test " + time.Now().Format(time.RFC3339Nano)
	h, err := s.Put(ctx, strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.SignURL(ctx, h, "", blobs.SignOptions{Type: "text/plain"})
	if err != nil {
		t.Fatal(err)
	}
	resp, body := get(t, u)
	if resp.StatusCode != http.StatusOK || body != data || resp.Header.Get("Content-Type") != "text/plain" {
		t.Errorf("GET of the signed URL = %d %s %q, want the blob as text/plain", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	if n, err := s.Sweep(ctx, 0); err != nil || n < 1 {
		t.Errorf("Sweep with no referrers = %d, %v; want the test blob removed", n, err)
	}
}

func TestStoreKeepsTheStoreContract(t *testing.T) {
	for _, prefix := range []string{"agni/uploads", ""} {
		t.Run("prefix="+prefix, func(t *testing.T) { blobstest.RunStore(t, storeFixture(prefix)) })
	}
}

func TestCachedOverTheStore(t *testing.T) {
	blobstest.RunCached(t, storeFixture("agni/uploads"))
}

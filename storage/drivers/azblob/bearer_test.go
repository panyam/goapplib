package azblob_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/panyam/goapplib/storage/drivers/azblob"
	"github.com/panyam/goapplib/storage/mounts"
	"golang.org/x/oauth2"
)

// The driver signs with a token for Blob Storage that it asks bearer credentials for, so an Entra
// connection's workload identity reads a container (agni issue 1910). The Graph token the
// credentials carry is never sent to storage.
func TestTheDriverSignsWithAStorageToken(t *testing.T) {
	var mu sync.Mutex
	var auth []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = append(auth, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/xml")
		w.Header().Set("x-ms-version", "2025-01-05")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><EnumerationResults ContainerName="designs"><Blobs>` +
			`<Blob><Name>boards/gw/design.yaml</Name><Properties><Etag>"0x1"</Etag><Content-Length>3</Content-Length></Properties></Blob>` +
			`</Blobs><NextMarker/></EnumerationResults>`))
	}))
	defer srv.Close()
	var asked []string
	creds := mounts.BearerCredentials{
		Source: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "graph-token"}),
		For: func(resource string) (oauth2.TokenSource, error) {
			asked = append(asked, resource)
			return oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "storage-token"}), nil
		},
	}
	d := azblob.New(newStore(t), azblob.WithEndpoint(srv.URL+"/{account}"), azblob.WithHTTPClient(srv.Client()))
	if _, err := d.Resolve(context.Background(), "azblob://acct/designs/boards/gw", "", creds); err != nil {
		t.Fatal(err)
	}
	if len(asked) == 0 || asked[0] != azblob.Resource {
		t.Errorf("the driver asked for tokens for %v; want %s", asked, azblob.Resource)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(auth) == 0 {
		t.Fatal("the fake saw no request")
	}
	for _, a := range auth {
		if a != "Bearer storage-token" {
			t.Errorf("a request carried Authorization %q; want the storage token", a)
		}
	}
}

// Credentials the driver can't sign with are refused by name.
func TestTheDriverRefusesAWSCredentials(t *testing.T) {
	d := azblob.New(newStore(t))
	_, err := d.Resolve(context.Background(), "azblob://acct/designs", "", mounts.AWSCredentials{AccessKeyID: "a", SecretAccessKey: "b"})
	if err == nil {
		t.Fatal("AWS credentials were accepted")
	}
}

// A server signs as itself with DefaultCredentials. AZURE_STORAGE_KEY names an account key, as
// Azurite needs, and otherwise the Azure SDK's default chain signs.
func TestDefaultCredentials(t *testing.T) {
	t.Setenv("AZURE_STORAGE_KEY", "a2V5")
	c, err := azblob.DefaultCredentials("acct")
	if k, ok := c.(azblob.SharedKey); err != nil || !ok || k.Account != "acct" || k.Key != "a2V5" {
		t.Errorf("with AZURE_STORAGE_KEY, DefaultCredentials = %#v, %v; want the account's shared key", c, err)
	}
	t.Setenv("AZURE_STORAGE_KEY", "")
	if c, err := azblob.DefaultCredentials("acct"); err == nil {
		if _, ok := c.(azblob.Credential); !ok {
			t.Errorf("without a key, DefaultCredentials = %#v; want the SDK's default chain", c)
		}
	}
}

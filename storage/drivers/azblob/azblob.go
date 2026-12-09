// Package azblob serves mounts over prefixes in Azure Blob Storage containers,
// "azblob://<account>/<container>/<prefix>", through the Azure SDK for Go. It is its own module so an
// app that doesn't mount Azure never downloads the SDK. The listing, pinning and fs.FS logic is in
// storage/mounts/bucket, and this package adapts Blob Storage to its Bucket interface.
//
// The bucket layer names one bucket per source, and a Blob source names two: the storage account
// and the container. So a Bucket here is a storage account, and every key starts with its
// container: "designs/boards/gw/design.yaml" is the blob "boards/gw/design.yaml" in the container
// "designs". A listing of the account's root lists its containers as folders.
//
// A snapshot pins each blob's version id where the account keeps blob versions, and its ETag
// otherwise, read with If-Match. Such a read fails with mounts.ErrConflict once the blob changes.
// A live mount can be written (bucket.Writable), each write guarded by the blob's ETag.
//
// The driver signs with mounts.BearerCredentials, asking them for a token for Resource, which an
// Entra ID connection gives for any of its sign-ins, workload and managed identities included. It
// also signs with SharedKey, for Azurite and for a team that holds an account key, and with
// Credential, any Azure SDK credential, for a process that signs as itself (DefaultCredentials). Nil credentials
// read a container with public access. Any other kind returns mounts.ErrInvalidArgument.
package azblob

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/streaming"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	sdk "github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/bloberror"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blockblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/container"
	"github.com/panyam/goapplib/storage/blobs"
	"github.com/panyam/goapplib/storage/mounts"
	"github.com/panyam/goapplib/storage/mounts/bucket"
	"golang.org/x/oauth2"
)

// Resource is the Azure resource a Blob Storage token is for. An Entra ID connection mints a token
// for it through mounts.BearerCredentials.For.
const Resource = "https://storage.azure.com"

// DefaultEndpoint is the Blob service URL of a storage account in Azure's public cloud. {account}
// is replaced by the account's name.
const DefaultEndpoint = "https://{account}.blob.core.windows.net"

// SharedKey signs requests with a storage account's key, as Azurite and an account-key connection
// need. The value holds a secret and must not be logged or stored.
type SharedKey struct {
	Account string
	Key     string
}

// CredentialKind returns "azure-shared-key".
func (SharedKey) CredentialKind() string { return "azure-shared-key" }

// Credential signs with any Azure SDK credential, such as azidentity's DefaultAzureCredential, for a
// process that signs as itself rather than through a connection.
type Credential struct {
	Cred azcore.TokenCredential
}

// CredentialKind returns "azure".
func (Credential) CredentialKind() string { return "azure" }

// DefaultCredentials are how a server signs as itself, for a store it writes to, such as uploads in
// a container (agni issue 1910). AZURE_STORAGE_KEY, when set, is the account's key, as Azurite needs.
// Otherwise azidentity's DefaultAzureCredential signs: a workload identity on AKS, a managed
// identity, or the AZURE_* environment variables.
func DefaultCredentials(account string) (mounts.Credentials, error) {
	if key := os.Getenv("AZURE_STORAGE_KEY"); key != "" {
		return SharedKey{Account: account, Key: key}, nil
	}
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return nil, fmt.Errorf("%w: no Azure credentials: %v", mounts.ErrPermissionDenied, err)
	}
	return Credential{Cred: cred}, nil
}

type options struct {
	endpoint string
	client   *http.Client
	limits   mounts.Limits
	views    string
}

// Option configures the driver.
type Option func(*options)

// WithEndpoint sets the Blob service URL, with {account} standing for the storage account, such as
// "http://127.0.0.1:10000/{account}" for Azurite or "https://{account}.blob.core.chinacloudapi.cn"
// for a sovereign cloud. The default is DefaultEndpoint.
func WithEndpoint(url string) Option { return func(o *options) { o.endpoint = url } }

// WithHTTPClient sets the HTTP client for Blob requests.
func WithHTTPClient(c *http.Client) Option { return func(o *options) { o.client = c } }

// WithLimits caps a source's objects and bytes, as bucket.WithLimits does.
func WithLimits(l mounts.Limits) Option { return func(o *options) { o.limits = l } }

// WithViews sets the folder where HostPath builds snapshot views, as bucket.WithViews does.
func WithViews(dir string) Option { return func(o *options) { o.views = dir } }

// New returns a driver for mounts.KindAzBlob. store keeps each Resolve's listing, as bucket.New
// describes.
func New(store blobs.Store, opts ...Option) *bucket.Driver {
	o := options{endpoint: DefaultEndpoint}
	for _, f := range opts {
		f(&o)
	}
	return bucket.New(mounts.KindAzBlob, "azblob", o.connect, store, bucket.WithLimits(o.limits), bucket.WithViews(o.views))
}

// NewClient returns a Blob service client for account, signed with creds as the driver signs, for
// other code in this module, such as azblobblobs.
func NewClient(account string, creds mounts.Credentials, opts ...Option) (*sdk.Client, error) {
	o := options{endpoint: DefaultEndpoint}
	for _, f := range opts {
		f(&o)
	}
	return o.newClient(account, creds)
}

// serviceURL is the Blob service URL of account.
func (o options) serviceURL(account string) string {
	return strings.TrimSuffix(strings.ReplaceAll(o.endpoint, "{account}", account), "/") + "/"
}

func (o options) connect(_ context.Context, account string, creds mounts.Credentials) (bucket.Bucket, error) {
	c, err := o.newClient(account, creds)
	if err != nil {
		return nil, err
	}
	return &storageAccount{c: c, name: account}, nil
}

func (o options) newClient(account string, creds mounts.Credentials) (*sdk.Client, error) {
	url := o.serviceURL(account)
	co := &sdk.ClientOptions{}
	if o.client != nil {
		co.Transport = o.client
	}
	var c *sdk.Client
	var err error
	switch cr := creds.(type) {
	case nil:
		c, err = sdk.NewClientWithNoCredential(url, co)
	case SharedKey:
		var k *sdk.SharedKeyCredential
		if k, err = sdk.NewSharedKeyCredential(cr.Account, cr.Key); err == nil {
			c, err = sdk.NewClientWithSharedKeyCredential(url, k, co)
		}
	case *SharedKey:
		return o.newClient(account, *cr)
	case Credential:
		c, err = sdk.NewClient(url, cr.Cred, co)
	default:
		ts, terr := mounts.TokenSourceFor(creds, Resource)
		if terr != nil {
			return nil, terr
		}
		c, err = sdk.NewClient(url, tokenCredential{ts}, co)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: azblob://%s: %v", mounts.ErrInvalidArgument, account, err)
	}
	return c, nil
}

// tokenCredential adapts an oauth2.TokenSource to the SDK's credential, so a token from a
// connection signs Blob requests.
type tokenCredential struct{ ts oauth2.TokenSource }

func (t tokenCredential) GetToken(context.Context, policy.TokenRequestOptions) (azcore.AccessToken, error) {
	tok, err := t.ts.Token()
	if err != nil {
		return azcore.AccessToken{}, err
	}
	return azcore.AccessToken{Token: tok.AccessToken, ExpiresOn: tok.Expiry}, nil
}

// storageAccount is one storage account as a bucket.Bucket. Its keys start with the container.
type storageAccount struct {
	c    *sdk.Client
	name string
}

// split turns a key into its container and the blob name in it.
func split(key string) (string, string) {
	c, rest, _ := strings.Cut(key, "/")
	return c, rest
}

func (a *storageAccount) where(key string) string { return "azblob://" + a.name + "/" + key }

// IsRoot reports whether prefix is a bare container, which exists or not on its own, so an empty
// container mounts as an empty source and a missing one fails its listing (goapplib#317).
func (a *storageAccount) IsRoot(prefix string) bool {
	return prefix != "" && !strings.Contains(prefix, "/")
}

var _ bucket.Rooted = (*storageAccount)(nil)

func object(containerName string, b *container.BlobItem) bucket.Object {
	o := bucket.Object{Key: containerName + "/" + deref(b.Name)}
	if b.VersionID != nil {
		o.Version = *b.VersionID
	}
	if b.Properties != nil {
		if b.Properties.ETag != nil {
			o.ETag = string(*b.Properties.ETag)
		}
		if b.Properties.ContentLength != nil {
			o.Size = *b.Properties.ContentLength
		}
	}
	return o
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// containers lists the account's containers, for a listing of its root.
func (a *storageAccount) containers(ctx context.Context) ([]string, error) {
	var out []string
	p := a.c.NewListContainersPager(nil)
	for p.More() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, a.err("", err, false)
		}
		for _, c := range page.ContainerItems {
			out = append(out, deref(c.Name))
		}
	}
	sort.Strings(out)
	return out, nil
}

// List lists every blob under prefix, in key order. An empty prefix lists every container's blobs.
func (a *storageAccount) List(ctx context.Context, prefix string) ([]bucket.Object, error) {
	cname, rest := split(prefix)
	if cname == "" {
		names, err := a.containers(ctx)
		if err != nil {
			return nil, err
		}
		var out []bucket.Object
		for _, n := range names {
			objs, err := a.List(ctx, n+"/")
			if err != nil {
				return nil, err
			}
			out = append(out, objs...)
		}
		return out, nil
	}
	var out []bucket.Object
	p := a.c.ServiceClient().NewContainerClient(cname).NewListBlobsFlatPager(&container.ListBlobsFlatOptions{Prefix: &rest})
	for p.More() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, a.err(prefix, err, false)
		}
		for _, b := range page.Segment.BlobItems {
			out = append(out, object(cname, b))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// ListDir lists one folder level with "/" as the delimiter. The account's root lists its
// containers as folders.
func (a *storageAccount) ListDir(ctx context.Context, dir string) ([]bucket.Object, []string, error) {
	cname, rest := split(dir)
	if cname == "" {
		names, err := a.containers(ctx)
		return nil, names, err
	}
	var files []bucket.Object
	var folders []string
	p := a.c.ServiceClient().NewContainerClient(cname).NewListBlobsHierarchyPager("/", &container.ListBlobsHierarchyOptions{Prefix: &rest})
	for p.More() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, nil, a.err(dir, err, false)
		}
		for _, pre := range page.Segment.BlobPrefixes {
			folders = append(folders, strings.TrimSuffix(strings.TrimPrefix(deref(pre.Name), rest), "/"))
		}
		for _, b := range page.Segment.BlobItems {
			files = append(files, object(cname, b))
		}
	}
	return files, folders, nil
}

// blobClient is the client for key, at version when it is set.
func (a *storageAccount) blobClient(key, version string) (*blob.Client, error) {
	cname, name := split(key)
	if cname == "" || name == "" {
		return nil, fmt.Errorf("%w: %s names no blob", mounts.ErrInvalidArgument, a.where(key))
	}
	if strings.Contains(key, `\`) {
		// Blob Storage reads a backslash as a slash, so `a\b` would open `a/b`. No listed key holds
		// one, so such a name is a file that isn't there.
		return nil, fmt.Errorf("%w: %s", mounts.ErrNotFound, a.where(key))
	}
	b := a.c.ServiceClient().NewContainerClient(cname).NewBlobClient(name)
	if version == "" {
		return b, nil
	}
	return b.WithVersionID(version)
}

// Get reads key, at pin's version id, or at its latest version only while its ETag is pin.ETag.
func (a *storageAccount) Get(ctx context.Context, key string, pin *bucket.Object) (io.ReadCloser, int64, error) {
	version := ""
	opts := &blob.DownloadStreamOptions{}
	if pin != nil {
		version = pin.Version
		if version == "" && pin.ETag != "" {
			etag := azcore.ETag(pin.ETag)
			opts.AccessConditions = &blob.AccessConditions{ModifiedAccessConditions: &blob.ModifiedAccessConditions{IfMatch: &etag}}
		}
	}
	b, err := a.blobClient(key, version)
	if err != nil {
		return nil, 0, err
	}
	resp, err := b.DownloadStream(ctx, opts)
	if err != nil {
		return nil, 0, a.err(key, err, pin != nil)
	}
	size := int64(-1)
	if resp.ContentLength != nil {
		size = *resp.ContentLength
	}
	return resp.Body, size, nil
}

// HeadObject returns key's current ETag and size.
func (a *storageAccount) HeadObject(ctx context.Context, key string) (bucket.Object, error) {
	b, err := a.blobClient(key, "")
	if err != nil {
		return bucket.Object{}, err
	}
	p, err := b.GetProperties(ctx, nil)
	if err != nil {
		return bucket.Object{}, a.err(key, err, false)
	}
	o := bucket.Object{Key: key}
	if p.ETag != nil {
		o.ETag = string(*p.ETag)
	}
	if p.ContentLength != nil {
		o.Size = *p.ContentLength
	}
	if p.VersionID != nil {
		o.Version = *p.VersionID
	}
	return o, nil
}

// conditions turns an ifMatch, as bucket.Writable describes it, into access conditions: "" means
// the blob must not exist, "*" means any, and anything else is an ETag.
func conditions(ifMatch string) *blob.AccessConditions {
	m := &blob.ModifiedAccessConditions{}
	switch ifMatch {
	case "*":
		return nil
	case "":
		anyTag := azcore.ETagAny
		m.IfNoneMatch = &anyTag
	default:
		etag := azcore.ETag(ifMatch)
		m.IfMatch = &etag
	}
	return &blob.AccessConditions{ModifiedAccessConditions: m}
}

// PutObject writes data as a block blob at key, guarded by ifMatch.
func (a *storageAccount) PutObject(ctx context.Context, key string, data []byte, ifMatch string) (bucket.Object, error) {
	cname, name := split(key)
	if cname == "" || name == "" || strings.Contains(key, `\`) {
		return bucket.Object{}, fmt.Errorf("%w: %s names no blob", mounts.ErrInvalidArgument, a.where(key))
	}
	bb := a.c.ServiceClient().NewContainerClient(cname).NewBlockBlobClient(name)
	resp, err := bb.Upload(ctx, streaming.NopCloser(bytes.NewReader(data)), &blockblob.UploadOptions{AccessConditions: conditions(ifMatch)})
	if err != nil {
		return bucket.Object{}, a.err(key, err, false)
	}
	o := bucket.Object{Key: key, Size: int64(len(data))}
	if resp.ETag != nil {
		o.ETag = string(*resp.ETag)
	}
	if resp.VersionID != nil {
		o.Version = *resp.VersionID
	}
	return o, nil
}

// DeleteObject removes the blob at key, guarded by ifMatch.
func (a *storageAccount) DeleteObject(ctx context.Context, key string, ifMatch string) error {
	b, err := a.blobClient(key, "")
	if err != nil {
		return err
	}
	if _, err := b.Delete(ctx, &blob.DeleteOptions{AccessConditions: conditions(ifMatch)}); err != nil {
		return a.err(key, err, false)
	}
	return nil
}

// err maps a Blob error onto the mounts sentinels. With pinned set, a missing blob or an ETag that
// no longer matches means the snapshot's version is gone, which is mounts.ErrConflict.
func (a *storageAccount) err(what string, err error, pinned bool) error {
	where := a.where(what)
	status := 0
	var re *azcore.ResponseError
	if errors.As(err, &re) {
		status = re.StatusCode
	}
	switch {
	case bloberror.HasCode(err, bloberror.ConditionNotMet, bloberror.BlobAlreadyExists, bloberror.TargetConditionNotMet) || status == http.StatusPreconditionFailed:
		return fmt.Errorf("%w: %s changed", mounts.ErrConflict, where)
	case bloberror.HasCode(err, bloberror.ContainerNotFound):
		return fmt.Errorf("%w: %s: no such container", mounts.ErrNotFound, where)
	case bloberror.HasCode(err, bloberror.BlobNotFound) || status == http.StatusNotFound:
		if pinned {
			return fmt.Errorf("%w: %s: the snapshot's version is gone", mounts.ErrConflict, where)
		}
		return fmt.Errorf("%w: %s", mounts.ErrNotFound, where)
	case status == http.StatusForbidden || status == http.StatusUnauthorized ||
		bloberror.HasCode(err, bloberror.AuthorizationFailure, bloberror.AuthorizationPermissionMismatch, bloberror.NoAuthenticationInformation):
		return fmt.Errorf("%w: %s: %v", mounts.ErrPermissionDenied, where, err)
	}
	return fmt.Errorf("%w: %s: %v", mounts.ErrUnavailable, where, err)
}

var (
	_ bucket.Writable    = (*storageAccount)(nil)
	_ mounts.Credentials = SharedKey{}
	_ mounts.Credentials = Credential{}
)

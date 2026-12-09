// Package azblobblobs is a blobs.Store in an Azure Blob Storage container, under
// "azblob://<account>/<container>/<prefix>", so a server on Azure without a persistent disk keeps its
// blobs in Blob Storage. Each blob is the blob <prefix>/sha256/ab/cdef..., the layout blobs.Dir uses
// on disk.
//
// Put spools its input to a local temp file to learn the hash, then uploads once with
// If-None-Match: *, so two servers putting the same bytes never overwrite each other. A blob that is
// there already gets its written time moved forward in its metadata, so Sweep's grace period starts
// again as Store.Put promises.
//
// A container can't hard-link, so Store isn't a blobs.Linker. An app that needs blobs as files keeps
// a local cache in front of it.
package azblobblobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	sdk "github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/bloberror"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blockblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/container"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/sas"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/service"
	"github.com/panyam/goapplib/storage/blobs"
	azdrv "github.com/panyam/goapplib/storage/drivers/azblob"
	"github.com/panyam/goapplib/storage/mounts"
	"github.com/panyam/goapplib/storage/mounts/bucket"
)

// writtenKey is the blob metadata that records when a blob was last put, in Unix seconds. Sweep
// ages a blob by it. Azure metadata names must be identifiers, so it has no hyphen.
const writtenKey = "goapplibwritten"

// Store keeps blobs in one container prefix. It is safe for concurrent use, and several servers may
// share one prefix.
type Store struct {
	c         *container.Client
	account   string
	container string
	prefix    string // "" or ending in "/"
	tmp       string
	now       func() time.Time

	// SignURL signs with shared when the store signs with an account key, and otherwise with a
	// user-delegation key from svc. Neither is set for nil creds.
	shared *sas.SharedKeyCredential
	svc    *service.Client

	mu        sync.Mutex
	delegated *service.UserDelegationCredential
	keyExpiry time.Time
}

type options struct {
	az  []azdrv.Option
	tmp string
	now func() time.Time
}

// Option configures a Store.
type Option func(*options)

// WithAzBlobOptions passes options to the Blob client, such as azblob.WithEndpoint for Azurite.
func WithAzBlobOptions(opts ...azdrv.Option) Option {
	return func(o *options) { o.az = append(o.az, opts...) }
}

// WithTempDir sets where Put spools its input. The default is os.TempDir(). It needs room for the
// largest blob a caller puts.
func WithTempDir(dir string) Option { return func(o *options) { o.tmp = dir } }

// WithClock sets the clock Put records and Sweep ages blobs by. The default is time.Now.
func WithClock(now func() time.Time) Option { return func(o *options) { o.now = now } }

// New returns a Store over source, "azblob://<account>/<container>/<prefix>", signed with creds as
// the azblob driver signs: an Entra connection's bearer credentials, or azblob.SharedKey. It makes
// no request, so a missing container shows up on the first call.
func New(_ context.Context, source string, creds mounts.Credentials, opts ...Option) (*Store, error) {
	src, err := bucket.ParseSource("azblob", source)
	if err != nil {
		return nil, err
	}
	cname, prefix, _ := strings.Cut(src.Prefix, "/")
	if cname == "" {
		return nil, fmt.Errorf("%w: %q names no container", mounts.ErrInvalidArgument, source)
	}
	o := options{now: time.Now}
	for _, f := range opts {
		f(&o)
	}
	c, err := azdrv.NewClient(src.Bucket, creds, o.az...)
	if err != nil {
		return nil, err
	}
	s := &Store{c: c.ServiceClient().NewContainerClient(cname), account: src.Bucket, container: cname, tmp: o.tmp, now: o.now}
	switch k := creds.(type) {
	case nil:
	case azdrv.SharedKey:
		s.shared, err = sdk.NewSharedKeyCredential(k.Account, k.Key)
	case *azdrv.SharedKey:
		s.shared, err = sdk.NewSharedKeyCredential(k.Account, k.Key)
	default:
		s.svc = c.ServiceClient()
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %v", mounts.ErrInvalidArgument, source, err)
	}
	if prefix != "" {
		s.prefix = prefix + "/"
	}
	return s, nil
}

func (s *Store) key(h blobs.Hash) (string, error) {
	k, err := blobs.Key(h)
	if err != nil {
		return "", err
	}
	return s.prefix + k, nil
}

func (s *Store) written() map[string]*string {
	v := strconv.FormatInt(s.now().Unix(), 10)
	return map[string]*string{writtenKey: &v}
}

// Put implements blobs.Store.
func (s *Store) Put(ctx context.Context, r io.Reader) (blobs.Hash, error) {
	f, h, _, err := blobs.Spool(r, s.tmp)
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	k, _ := s.key(h)
	anyTag := azcore.ETagAny
	_, err = s.c.NewBlockBlobClient(k).Upload(ctx, f, &blockblob.UploadOptions{
		Metadata:         s.written(),
		AccessConditions: &blob.AccessConditions{ModifiedAccessConditions: &blob.ModifiedAccessConditions{IfNoneMatch: &anyTag}},
	})
	if err == nil {
		return h, nil
	}
	if !bloberror.HasCode(err, bloberror.BlobAlreadyExists, bloberror.ConditionNotMet) && statusOf(err) != http.StatusConflict && statusOf(err) != http.StatusPreconditionFailed {
		return "", s.err(k, err)
	}
	if _, err := s.c.NewBlobClient(k).SetMetadata(ctx, s.written(), nil); err != nil {
		return "", s.err(k, err)
	}
	return h, nil
}

// Open implements blobs.Store.
func (s *Store) Open(ctx context.Context, h blobs.Hash) (io.ReadCloser, error) {
	k, err := s.key(h)
	if err != nil {
		return nil, err
	}
	resp, err := s.c.NewBlobClient(k).DownloadStream(ctx, nil)
	if err != nil {
		return nil, s.err(k, err)
	}
	return blobs.Verify(resp.Body, h), nil
}

// Has implements blobs.Store.
func (s *Store) Has(ctx context.Context, h blobs.Hash) (bool, error) {
	k, err := s.key(h)
	if err != nil {
		return false, err
	}
	_, err = s.c.NewBlobClient(k).GetProperties(ctx, nil)
	if err == nil {
		return true, nil
	}
	if err = s.err(k, err); errors.Is(err, blobs.ErrNotFound) {
		return false, nil
	}
	return false, err
}

// Stat implements blobs.Store, from the blob's properties.
func (s *Store) Stat(ctx context.Context, h blobs.Hash) (int64, error) {
	k, err := s.key(h)
	if err != nil {
		return 0, err
	}
	p, err := s.c.NewBlobClient(k).GetProperties(ctx, nil)
	if err != nil {
		return 0, s.err(k, err)
	}
	if p.ContentLength == nil {
		return 0, nil
	}
	return *p.ContentLength, nil
}

// PutEncoded implements blobs.Store. The copy is the blob <blob key>.<enc>. It spools r first,
// as Put does.
func (s *Store) PutEncoded(ctx context.Context, h blobs.Hash, enc string, r io.Reader) error {
	ek, err := blobs.EncodedKey(h, enc)
	if err != nil {
		return err
	}
	if ok, err := s.Has(ctx, h); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("%w: %s", blobs.ErrNotFound, h)
	}
	f, _, _, err := blobs.Spool(r, s.tmp)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	k := s.prefix + ek
	if _, err := s.c.NewBlockBlobClient(k).Upload(ctx, f, nil); err != nil {
		return s.err(k, err)
	}
	return nil
}

// OpenEncoded implements blobs.Store.
func (s *Store) OpenEncoded(ctx context.Context, h blobs.Hash, enc string) (io.ReadCloser, int64, error) {
	ek, err := blobs.EncodedKey(h, enc)
	if err != nil {
		return nil, 0, err
	}
	k := s.prefix + ek
	resp, err := s.c.NewBlobClient(k).DownloadStream(ctx, nil)
	if err != nil {
		return nil, 0, s.err(k, err)
	}
	var n int64
	if resp.ContentLength != nil {
		n = *resp.ContentLength
	}
	return resp.Body, n, nil
}

// SignURL implements blobs.Store with a read-only SAS for the blob, after a GetProperties that
// checks the blob is there. The SAS asks Azure to answer with opts.Type, enc and
// blobs.SignedCacheControl, and it expires as SignOptions.SignTimes says, so one blob gets one URL
// per window.
//
// With an account key the store signs a service SAS. With an Entra credential, from a connection
// or azblob.Credential, it signs a user-delegation SAS. That needs the "Storage Blob Delegator"
// role on the account, or a role that includes it, as well as read access to the blob. The
// delegation key is fetched once and reused until it would expire before a new URL, so a URL can
// change mid-window when the key does. Nil creds return blobs.ErrUnsupported.
func (s *Store) SignURL(ctx context.Context, h blobs.Hash, enc string, opts blobs.SignOptions) (string, error) {
	k, err := s.key(h)
	if err != nil {
		return "", err
	}
	if enc != "" {
		ek, err := blobs.EncodedKey(h, enc)
		if err != nil {
			return "", err
		}
		k = s.prefix + ek
	}
	if s.shared == nil && s.svc == nil {
		return "", blobs.ErrUnsupported
	}
	bc := s.c.NewBlobClient(k)
	if _, err := bc.GetProperties(ctx, nil); err != nil {
		return "", s.err(k, err)
	}
	_, expires := opts.SignTimes(s.now())
	v := sas.BlobSignatureValues{
		Protocol:        sas.ProtocolHTTPS,
		ExpiryTime:      expires,
		Permissions:     (&sas.BlobPermissions{Read: true}).String(),
		ContainerName:   s.container,
		BlobName:        k,
		CacheControl:    blobs.SignedCacheControl,
		ContentEncoding: enc,
		ContentType:     opts.Type,
	}
	if strings.HasPrefix(bc.URL(), "http://") {
		v.Protocol = sas.ProtocolHTTPSandHTTP
	}
	var q sas.QueryParameters
	if s.shared != nil {
		q, err = v.SignWithSharedKey(s.shared)
	} else {
		var udc *service.UserDelegationCredential
		if udc, err = s.delegation(ctx, expires); err == nil {
			q, err = v.SignWithUserDelegation(udc)
		}
	}
	if err != nil {
		return "", s.err(k, err)
	}
	return bc.URL() + "?" + q.Encode(), nil
}

// maxDelegation is the longest a user-delegation key may live, by Azure's rules.
const maxDelegation = 7 * 24 * time.Hour

// delegation returns a user-delegation key valid until at least until. It asks Azure for one only
// when the last one would expire first, and asks for a day past until, so one key covers many
// windows.
func (s *Store) delegation(ctx context.Context, until time.Time) (*service.UserDelegationCredential, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.delegated != nil && !s.keyExpiry.Before(until) {
		return s.delegated, nil
	}
	now := s.now().UTC()
	exp := until.Add(24 * time.Hour)
	if exp.After(now.Add(maxDelegation)) {
		exp = now.Add(maxDelegation)
	}
	if exp.Before(until) {
		return nil, fmt.Errorf("%w: a URL until %s outlives a user-delegation key", mounts.ErrInvalidArgument, until.Format(time.RFC3339))
	}
	udc, err := s.svc.GetUserDelegationCredential(ctx, service.KeyInfo{
		Start:  to.Ptr(now.Add(-5 * time.Minute).Format(sas.TimeFormat)),
		Expiry: to.Ptr(exp.Format(sas.TimeFormat)),
	}, nil)
	if err != nil {
		return nil, err
	}
	s.delegated, s.keyExpiry = udc, exp
	return udc, nil
}

// Sweep implements blobs.Store. It lists the prefix once with each blob's metadata, so it learns
// when each was last put without a request per blob. Blobs under the prefix that aren't blobs of
// this store are left alone.
func (s *Store) Sweep(ctx context.Context, grace time.Duration, refs ...blobs.Referrer) (int, error) {
	keep := map[blobs.Hash]bool{}
	for _, ref := range refs {
		if err := ref(ctx, func(h blobs.Hash) { keep[h] = true }); err != nil {
			return 0, err
		}
	}
	cutoff := s.now().Add(-grace)
	removed := 0
	copies := blobs.NewCopySweep(cutoff)
	pre := s.prefix + "sha256/"
	p := s.c.NewListBlobsFlatPager(&container.ListBlobsFlatOptions{Prefix: &pre, Include: container.ListBlobsInclude{Metadata: true}})
	for p.More() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return removed, s.err(pre, err)
		}
		for _, b := range page.Segment.BlobItems {
			k := ""
			if b.Name != nil {
				k = *b.Name
			}
			var modified time.Time
			if b.Properties != nil && b.Properties.LastModified != nil {
				modified = *b.Properties.LastModified
			}
			if copies.Copy(k, k[len(s.prefix):], modified) {
				continue
			}
			h, ok := blobs.HashOfKey(k[len(s.prefix):])
			if !ok {
				continue
			}
			copies.Present(h)
			if keep[h] {
				continue
			}
			if writtenAt(b.Metadata, modified).After(cutoff) {
				continue
			}
			if _, err := s.c.NewBlobClient(k).Delete(ctx, nil); err != nil {
				if errors.Is(s.err(k, err), blobs.ErrNotFound) {
					continue
				}
				return removed, s.err(k, err)
			}
			copies.Removed(h)
			removed++
		}
	}
	for _, k := range copies.Doomed() {
		if _, err := s.c.NewBlobClient(k).Delete(ctx, nil); err != nil && !errors.Is(s.err(k, err), blobs.ErrNotFound) {
			return removed, s.err(k, err)
		}
	}
	return removed, nil
}

// writtenAt is when a blob was last put: its metadata where a Store wrote it, else the blob's own
// time, for a blob copied in some other way. Azure may hand metadata names back in another case.
func writtenAt(meta map[string]*string, modified time.Time) time.Time {
	for k, v := range meta {
		if v != nil && strings.EqualFold(k, writtenKey) {
			if sec, err := strconv.ParseInt(*v, 10, 64); err == nil {
				return time.Unix(sec, 0)
			}
		}
	}
	return modified
}

func statusOf(err error) int {
	var re *azcore.ResponseError
	if errors.As(err, &re) {
		return re.StatusCode
	}
	return 0
}

// err maps a Blob error onto the blobs and mounts sentinels: a missing blob is blobs.ErrNotFound, a
// missing container mounts.ErrNotFound, a refusal mounts.ErrPermissionDenied, and anything else
// mounts.ErrUnavailable.
func (s *Store) err(key string, err error) error {
	where := "azblob://" + s.account + "/" + s.container + "/" + key
	status := statusOf(err)
	switch {
	case bloberror.HasCode(err, bloberror.ContainerNotFound):
		return fmt.Errorf("%w: %s: no such container", mounts.ErrNotFound, where)
	case bloberror.HasCode(err, bloberror.BlobNotFound) || status == http.StatusNotFound:
		return fmt.Errorf("%w: %s", blobs.ErrNotFound, where)
	case status == http.StatusForbidden || status == http.StatusUnauthorized:
		return fmt.Errorf("%w: %s: %v", mounts.ErrPermissionDenied, where, err)
	}
	return fmt.Errorf("%w: %s: %v", mounts.ErrUnavailable, where, err)
}

var _ blobs.Store = (*Store)(nil)

package bucket

import (
	"context"
	"fmt"

	"github.com/panyam/goapplib/storage/mounts"
)

// Writable is a Bucket that can change its objects, so a live mount over it can be written through
// mounts.Writer. An object's version for a write is its ETag. Errors wrap the mounts sentinels as
// Bucket's do, and a write whose ifMatch doesn't hold returns mounts.ErrConflict.
type Writable interface {
	Bucket

	// HeadObject returns key's object as it is now, or mounts.ErrNotFound.
	HeadObject(ctx context.Context, key string) (Object, error)

	// PutObject writes data to key and returns the new object. ifMatch "" means key must not exist yet,
	// "*" means write regardless, and anything else must equal key's current ETag.
	PutObject(ctx context.Context, key string, data []byte, ifMatch string) (Object, error)

	// DeleteObject removes key. ifMatch "*" means whatever is there, and anything else must equal key's
	// current ETag. A missing key returns mounts.ErrNotFound.
	DeleteObject(ctx context.Context, key string, ifMatch string) error
}

// writable opens m's bucket for a write, and the key p names in it. A bucket that can't write
// answers mounts.ErrReadOnly.
func (d *Driver) writable(ctx context.Context, m mounts.Mount, creds mounts.Credentials, p string) (Writable, string, error) {
	if m.Mode != mounts.ModeLive {
		return nil, "", fmt.Errorf("%w: %s is a snapshot", mounts.ErrReadOnly, m.Source)
	}
	clean, err := mounts.CleanPath(p)
	if err != nil || clean == "" || clean != p {
		return nil, "", fmt.Errorf("%w: %q isn't a clean file path", mounts.ErrInvalidArgument, p)
	}
	src, b, err := d.open(ctx, m.Source, creds)
	if err != nil {
		return nil, "", err
	}
	w, ok := b.(Writable)
	if !ok {
		return nil, "", fmt.Errorf("%w: this build can't write to %s:// sources", mounts.ErrReadOnly, d.scheme)
	}
	return w, src.keyPrefix() + clean, nil
}

// Stat returns the ETag of the object at p in a live mount, which a later Put or Delete passes as
// IfMatch.
func (d *Driver) Stat(ctx context.Context, m mounts.Mount, creds mounts.Credentials, p string) (mounts.FileVersion, error) {
	w, key, err := d.writable(ctx, m, creds, p)
	if err != nil {
		return "", err
	}
	o, err := w.HeadObject(ctx, key)
	if err != nil {
		return "", err
	}
	return mounts.FileVersion(o.ETag), nil
}

// Put creates or replaces the object at req.Path in a live mount, guarded by req.IfMatch. The
// result's File is the new ETag. A bucket has no version across objects, so Mount is empty.
func (d *Driver) Put(ctx context.Context, m mounts.Mount, creds mounts.Credentials, req mounts.PutRequest) (*mounts.WriteResult, error) {
	w, key, err := d.writable(ctx, m, creds, req.Path)
	if err != nil {
		return nil, err
	}
	o, err := w.PutObject(ctx, key, req.Data, string(req.IfMatch))
	if err != nil {
		return nil, err
	}
	return &mounts.WriteResult{File: mounts.FileVersion(o.ETag)}, nil
}

// Delete removes the object at req.Path in a live mount, guarded by req.IfMatch.
func (d *Driver) Delete(ctx context.Context, m mounts.Mount, creds mounts.Credentials, req mounts.DeleteRequest) (*mounts.WriteResult, error) {
	w, key, err := d.writable(ctx, m, creds, req.Path)
	if err != nil {
		return nil, err
	}
	if req.IfMatch == "" {
		return nil, fmt.Errorf("%w: a delete names the version it removes, or %q", mounts.ErrInvalidArgument, mounts.AnyVersion)
	}
	if err := w.DeleteObject(ctx, key, string(req.IfMatch)); err != nil {
		return nil, err
	}
	return &mounts.WriteResult{}, nil
}

var _ mounts.Writer = (*Driver)(nil)

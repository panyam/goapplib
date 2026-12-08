package blobs

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strings"
	"time"
)

// Key returns where a store keeps h, relative to its root: "sha256/ab/cdef...", split after the
// first two hex digits. Dir uses this layout on disk, and a bucket store uses it under its prefix,
// so a tree of blobs copies between them unchanged. It returns ErrInvalidHash for a malformed h.
func Key(h Hash) (string, error) {
	r, err := rel(h)
	if err != nil {
		return "", err
	}
	return "sha256/" + r, nil
}

// HashOfKey is the inverse of Key. It reports false for a key that names no blob, such as a stray
// object a person put under the store's prefix.
func HashOfKey(key string) (Hash, bool) {
	rest, ok := strings.CutPrefix(key, "sha256/")
	if !ok || len(rest) != 65 || rest[2] != '/' {
		return "", false
	}
	h := Hash("sha256:" + rest[:2] + rest[3:])
	if _, err := hexOf(h); err != nil {
		return "", false
	}
	return h, true
}

// EncodedKey returns where a store keeps h's copy in encoding enc, relative to its root: Key(h),
// a dot, and enc. It returns ErrInvalidHash or ErrInvalidEncoding.
func EncodedKey(h Hash, enc string) (string, error) {
	k, err := Key(h)
	if err != nil {
		return "", err
	}
	if err := CheckEncoding(enc); err != nil {
		return "", err
	}
	return k + "." + enc, nil
}

// HashOfEncodedKey is the inverse of EncodedKey. It reports false for any key that isn't an
// encoded copy, blobs included.
func HashOfEncodedKey(key string) (Hash, string, bool) {
	base, enc, ok := strings.Cut(key, ".")
	if !ok || CheckEncoding(enc) != nil {
		return "", "", false
	}
	h, ok := HashOfKey(base)
	return h, enc, ok
}

// CopySweep decides which encoded copies a Sweep removes. A store's Sweep lists its keys in some
// order, so a copy may come before its blob. It calls Copy for each key, Present for each blob it
// keeps, and Removed for each it deletes, and then deletes what Doomed returns: the copies of
// blobs it removed, and the copies of blobs that are missing and that are older than the cutoff.
type CopySweep struct {
	cutoff  time.Time
	copies  []sweptCopy
	present map[Hash]bool
}

type sweptCopy struct {
	name string
	of   Hash
	old  bool
}

// NewCopySweep returns a CopySweep for a Sweep whose grace period ends at cutoff.
func NewCopySweep(cutoff time.Time) *CopySweep {
	return &CopySweep{cutoff: cutoff, present: map[Hash]bool{}}
}

// Copy records name, whose key relative to the store's root is key, if key is an encoded copy,
// and reports whether it was. modified is when the copy was written.
func (c *CopySweep) Copy(name, key string, modified time.Time) bool {
	h, _, ok := HashOfEncodedKey(key)
	if ok {
		c.copies = append(c.copies, sweptCopy{name, h, !modified.After(c.cutoff)})
	}
	return ok
}

// Present records that the store holds h.
func (c *CopySweep) Present(h Hash) {
	if _, seen := c.present[h]; !seen {
		c.present[h] = true
	}
}

// Removed records that the sweep deleted h.
func (c *CopySweep) Removed(h Hash) { c.present[h] = false }

// Doomed returns the names of the copies to delete.
func (c *CopySweep) Doomed() []string {
	var out []string
	for _, cp := range c.copies {
		here, seen := c.present[cp.of]
		if here || (!seen && !cp.old) {
			continue
		}
		out = append(out, cp.name)
	}
	return out
}

// Spool copies r into a new temp file in dir (os.TempDir when empty), hashing as it goes, and
// returns the file rewound to its start with its hash and size. A store whose backend needs the
// key before the upload, such as a bucket, spools first. The caller closes and removes the file.
func Spool(r io.Reader, dir string) (*os.File, Hash, int64, error) {
	f, err := os.CreateTemp(dir, "blob-spool-*")
	if err != nil {
		return nil, "", 0, err
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, sum), r)
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		f.Close()
		os.Remove(f.Name())
		return nil, "", 0, err
	}
	return f, Hash("sha256:" + hex.EncodeToString(sum.Sum(nil))), n, nil
}

package blobs

import "time"

// DefaultSignWindow is the SignOptions.Window a zero value means.
const DefaultSignWindow = time.Hour

// SignOptions shapes a URL from Store.SignURL.
type SignOptions struct {
	// Type is the Content-Type the store sends with the bytes. Empty leaves the store's own,
	// which is application/octet-stream for every store in this module.
	Type string

	// Window sets how long a URL lives. Every URL signed within one window of the clock expires
	// at the end of the next window, so it lives between one and two windows. One blob then
	// gets the same URL for a whole window, and a browser's cache can answer a second request
	// for it. Zero means DefaultSignWindow. A shorter window limits how long a leaked URL works.
	Window time.Duration
}

// window returns o.Window, or DefaultSignWindow when it is zero or negative.
func (o SignOptions) window() time.Duration {
	if o.Window <= 0 {
		return DefaultSignWindow
	}
	return o.Window
}

// SignTimes returns when a URL signed at now should say it was signed, and when it expires:
// the start of now's window, and two windows after that. A store signs with these, not with now,
// so every URL for one blob in one window comes out the same.
func (o SignOptions) SignTimes(now time.Time) (signed, expires time.Time) {
	w := o.window()
	signed = now.UTC().Truncate(w)
	return signed, signed.Add(2 * w)
}

// SignedCacheControl is the Cache-Control a store asks for on a signed URL's response, the same
// as Handler sends. A blob's bytes never change, so a browser may keep them after the URL expires.
const SignedCacheControl = "private, max-age=31536000, immutable"

package blobs_test

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/panyam/goapplib/storage/blobs"
)

// signer signs URLs for a Dir's blobs as a bucket would, naming the hash, encoding and type.
type signer struct {
	*blobs.Dir
	err   error
	calls int
}

func (s *signer) SignURL(ctx context.Context, h blobs.Hash, enc string, opts blobs.SignOptions) (string, error) {
	s.calls++
	if s.err != nil {
		return "", s.err
	}
	if enc == "" {
		if _, err := s.Stat(ctx, h); err != nil {
			return "", err
		}
	} else if rc, _, err := s.OpenEncoded(ctx, h, enc); err != nil {
		return "", err
	} else {
		rc.Close()
	}
	q := url.Values{"enc": {enc}, "type": {opts.Type}}
	return "https://store.example/" + string(h) + "?" + q.Encode(), nil
}

func always(*http.Request, blobs.Hash) bool { return true }

func TestHandlerRedirectsToASignedURL(t *testing.T) {
	d := newDir(t)
	h := putBytes(t, d, []byte("layer bytes"))
	if err := d.PutEncoded(context.Background(), h, "br", strings.NewReader("brotli")); err != nil {
		t.Fatal(err)
	}
	s := &signer{Dir: d}
	srv := serve(s, blobs.HandlerOptions{Redirect: always, Type: func(blobs.Hash) string { return "image/png" }})

	w := do(srv, http.MethodGet, "/parts/"+string(h), "Accept-Encoding", "br")
	if w.Code != http.StatusFound {
		t.Fatalf("redirect = %d, want 302", w.Code)
	}
	loc, _ := url.Parse(w.Header().Get("Location"))
	if loc.Host != "store.example" || loc.Query().Get("enc") != "br" || loc.Query().Get("type") != "image/png" {
		t.Errorf("Location = %s, want the br copy signed as image/png", loc)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Errorf("Cache-Control = %q, want private, no-store, so no cache hands the redirect on", cc)
	}
	if w.Body.Len() != 0 {
		t.Errorf("a redirect sent %d body bytes", w.Body.Len())
	}

	w = do(srv, http.MethodGet, "/parts/"+string(h), "Accept-Encoding", "gzip")
	if loc, _ := url.Parse(w.Header().Get("Location")); w.Code != http.StatusFound || loc.Query().Get("enc") != "" {
		t.Errorf("without a gzip copy = %d %s, want the blob itself", w.Code, w.Header().Get("Location"))
	}
}

func TestHandlerStreamsWhenRedirectSaysNoOrTheStoreCantSign(t *testing.T) {
	d := newDir(t)
	h := putBytes(t, d, []byte("layer bytes"))
	never := func(*http.Request, blobs.Hash) bool { return false }
	for name, c := range map[string]struct {
		s        *signer
		redirect func(*http.Request, blobs.Hash) bool
		signs    int
	}{
		"Redirect says no": {&signer{Dir: d}, never, 0},
		"nil Redirect":     {&signer{Dir: d}, nil, 0},
		"ErrUnsupported":   {&signer{Dir: d, err: blobs.ErrUnsupported}, always, 1},
	} {
		w := do(serve(c.s, blobs.HandlerOptions{Redirect: c.redirect}), http.MethodGet, "/parts/"+string(h))
		if w.Code != http.StatusOK || w.Body.String() != "layer bytes" {
			t.Errorf("%s = %d %q, want the bytes", name, w.Code, w.Body.String())
		}
		if c.s.calls != c.signs {
			t.Errorf("%s signed %d times, want %d", name, c.s.calls, c.signs)
		}
	}
}

func TestHandlerRedirectFailures(t *testing.T) {
	d := newDir(t)
	h := putBytes(t, d, []byte("layer bytes"))
	missing := blobs.HashOf([]byte("never stored"))
	if w := do(serve(&signer{Dir: d}, blobs.HandlerOptions{Redirect: always}), http.MethodGet, "/parts/"+string(missing)); w.Code != http.StatusNotFound {
		t.Errorf("a missing blob = %d, want 404", w.Code)
	}
	broken := &signer{Dir: d, err: errors.New("no delegation key")}
	if w := do(serve(broken, blobs.HandlerOptions{Redirect: always}), http.MethodGet, "/parts/"+string(h)); w.Code != http.StatusInternalServerError {
		t.Errorf("a signing failure = %d, want 500 rather than a quiet stream", w.Code)
	}
	s := &signer{Dir: d}
	mux := http.NewServeMux()
	mux.Handle("/parts/", blobs.Handler(s, blobs.HandlerOptions{Redirect: always}))
	if w := do(mux, http.MethodGet, "/parts/"+string(h)); w.Code != http.StatusForbidden || s.calls != 0 {
		t.Errorf("no Allow = %d after %d signs, want 403 before signing", w.Code, s.calls)
	}
}

func TestFromNetworks(t *testing.T) {
	vpn := []netip.Prefix{netip.MustParsePrefix("10.8.0.0/16"), netip.MustParsePrefix("fd00:8::/32")}
	proxies := []netip.Prefix{netip.MustParsePrefix("147.243.0.0/16")}
	redirect := blobs.FromNetworks(vpn, proxies)
	for _, c := range []struct {
		name, peer, xff string
		want            bool
	}{
		{"a VPN client", "10.8.3.4:5123", "", true},
		{"a client outside", "203.0.113.9:5123", "", false},
		{"an IPv6 VPN client", "[fd00:8::7]:5123", "", true},
		{"an IPv4-mapped VPN client", "[::ffff:10.8.3.4]:5123", "", true},
		{"a VPN client through the proxy", "147.243.1.1:443", "10.8.3.4", true},
		{"an outside client through the proxy", "147.243.1.1:443", "203.0.113.9", false},
		{"a spoofed hop left of the real client", "147.243.1.1:443", "10.8.3.4, 203.0.113.9", false},
		{"two proxy hops", "147.243.1.1:443", "10.8.3.4, 147.243.2.2", true},
		{"a header from a peer that isn't a proxy", "203.0.113.9:5123", "10.8.3.4", false},
		{"a malformed hop", "147.243.1.1:443", "10.8.3.4, junk", false},
		{"a malformed peer", "pipe", "", false},
	} {
		r, _ := http.NewRequest(http.MethodGet, "/parts/x", nil)
		r.RemoteAddr = c.peer
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := redirect(r, ""); got != c.want {
			t.Errorf("%s = %v, want %v", c.name, got, c.want)
		}
	}
}

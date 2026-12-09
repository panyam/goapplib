package blobs

import (
	"net/http"
	"net/netip"
	"strings"
)

// FromNetworks returns a HandlerOptions.Redirect that says yes when the request's client address
// falls in one of clients, such as a VPN's address pool or an office's egress range.
//
// The client is the connection's peer, unless the peer is in proxies, such as Front Door's or a
// load balancer's ranges. Then the client is the rightmost X-Forwarded-For address that isn't
// in proxies. A peer outside proxies can't spoof its address through the header, since the header
// is read only from a proxy. A request whose address doesn't parse gets no redirect.
func FromNetworks(clients, proxies []netip.Prefix) func(r *http.Request, h Hash) bool {
	return func(r *http.Request, _ Hash) bool {
		a, ok := clientAddr(r, proxies)
		return ok && within(a, clients)
	}
}

func clientAddr(r *http.Request, proxies []netip.Prefix) (netip.Addr, bool) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	a := ap.Addr().Unmap()
	if !within(a, proxies) {
		return a, true
	}
	var hops []string
	for _, v := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(v, ",")...)
	}
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return netip.Addr{}, false
		}
		a = hop.Unmap()
		if !within(a, proxies) {
			return a, true
		}
	}
	return a, true
}

func within(a netip.Addr, nets []netip.Prefix) bool {
	for _, n := range nets {
		if n.Contains(a) {
			return true
		}
	}
	return false
}

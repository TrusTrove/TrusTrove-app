// Package netguard validates outbound URLs before the indexer sends data to
// them. It is shared by webhook subscription creation (which validates once)
// and webhook delivery (which must re-validate every request and redirect,
// because DNS can change after the subscription was created).
package netguard

import (
	"net"
	"net/url"
	"reflect"
)

// defaultLookupIP is the production resolver. It is kept as the sentinel used
// to detect whether a test (or other caller) has replaced the injectable
// resolver below.
var defaultLookupIP = net.LookupIP

// LookupIP is the injectable resolver used by IsSafeURL. Tests (including
// those in other packages, such as the API tests) replace this variable to
// stay hermetic. It defaults to net.LookupIP.
var LookupIP = net.LookupIP

// lookupIP mirrors LookupIP for callers inside this package (notably the
// netguard tests) that use the lowercase name suggested by the issue. It is
// kept in sync with LookupIP through currentLookupIP.
var lookupIP = net.LookupIP

// currentLookupIP returns whichever resolver a caller has replaced, preferring
// an explicitly replaced exported resolver. This lets both the in-package
// (lowercase) and cross-package (exported) override styles work.
func currentLookupIP() func(string) ([]net.IP, error) {
	if LookupIP != nil && funcPtr(LookupIP) != funcPtr(defaultLookupIP) {
		return LookupIP
	}
	if lookupIP != nil && funcPtr(lookupIP) != funcPtr(defaultLookupIP) {
		return lookupIP
	}
	if LookupIP != nil {
		return LookupIP
	}
	if lookupIP != nil {
		return lookupIP
	}
	return defaultLookupIP
}

func funcPtr(fn func(string) ([]net.IP, error)) uintptr {
	if fn == nil {
		return 0
	}
	return reflect.ValueOf(fn).Pointer()
}

// SetLookupIP replaces the resolver used by IsSafeURL. It updates both the
// exported and in-package variables so callers using either name observe the
// change.
func SetLookupIP(fn func(string) ([]net.IP, error)) {
	LookupIP = fn
	lookupIP = fn
}

// IsSafeURL reports whether rawURL is an http(s) URL whose host resolves only
// to public addresses.
//
// Loopback, private, link-local, unspecified and multicast destinations are
// rejected so a subscriber cannot make the indexer reach services on its own
// network or the cloud metadata endpoint.
func IsSafeURL(rawURL string) bool {
	u, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return false
	}

	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}

	host := u.Hostname()
	if host == "" {
		return false
	}

	ips, err := currentLookupIP()(host)
	if err != nil {
		ip := net.ParseIP(host)
		if ip == nil {
			return false
		}
		ips = []net.IP{ip}
	}
	if len(ips) == 0 {
		return false
	}

	for _, ip := range ips {
		if !isPublicIP(ip) {
			return false
		}
	}

	return true
}

func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return !(ip.IsPrivate() ||
		ip.IsLoopback() ||
		ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast())
}

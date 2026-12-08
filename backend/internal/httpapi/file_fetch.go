package httpapi

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

// errSSRFBlocked is returned by the upload-url dial guard when the resolved
// address is not a public Internet address. The HTTP layer maps every dial
// failure to the generic "fetch failed" message, so the error text stays
// server-side only.
var errSSRFBlocked = errors.New("upload-url: refusing to dial non-public address")

// isPublicIP reports whether the address is a routable public Internet
// address. Loopback, private (RFC 1918 / ULA), link-local (incl. the cloud
// metadata service at 169.254.0.0/16), unspecified, multicast and CGNAT
// ranges are all refused. IPv4-mapped IPv6 forms resolve to their IPv4
// counterpart via net.IP's predicates.
func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	// 100.64.0.0/10 carrier-grade NAT sits between tenants and the Internet
	// on many clouds; treat it as internal like the private ranges.
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
		return false
	}
	return true
}

// ssrfSafeClient returns the client used by the upload-url fetch path. It
// keeps the 10s deadline and single-redirect policy the handler documented and
// adds a dial-time guard that validates the *resolved* IP: hostname URLs and
// redirect targets get the same check as literal IPs, and checking inside
// Control closes the DNS-rebinding window between resolution and connection.
func ssrfSafeClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_ string, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(strings.TrimSpace(host))
			if !isPublicIP(ip) {
				return errSSRFBlocked
			}
			return nil
		},
	}
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext:     dialer.DialContext,
			IdleConnTimeout: 30 * time.Second,
		},
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 2 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
}

// inlineUnsafeMime reports mime types a browser executes or renders in the
// origin of the content endpoint. Such files must never be served inline from
// /api/system/files/:id/content — the proxy path forces them into a download
// and skips the CDN redirect, which cannot be trusted to set headers.
func inlineUnsafeMime(mimeType string) bool {
	base := strings.ToLower(strings.TrimSpace(mimeType))
	if idx := strings.Index(base, ";"); idx >= 0 {
		base = strings.TrimSpace(base[:idx])
	}
	switch base {
	case "text/html", "application/xhtml+xml", "image/svg+xml",
		"application/javascript", "text/javascript", "application/x-javascript",
		"text/css", "application/xml", "text/xml", "application/xslt+xml",
		"application/rss+xml", "application/atom+xml":
		return true
	}
	return false
}

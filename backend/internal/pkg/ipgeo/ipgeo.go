// Package ipgeo resolves a coarse IP “归属地” label for admin lists.
//
// There is no GeoIP database in-tree yet: private / loopback / link-local
// addresses get a stable message-id label, and public addresses return empty
// so a later MaxMind (or similar) lookup can fill them without an API change.
package ipgeo

import (
	"net"
	"strings"
)

// Message IDs localized by the HTTP layer (zh/en packs under pkg/i18n/locale).
const (
	LabelPrivate     = "ipgeo.private"
	LabelLoopback    = "ipgeo.loopback"
	LabelLinkLocal   = "ipgeo.link_local"
	LabelUnspecified = "ipgeo.unspecified"
)

// Lookup returns a stored message ID for well-known non-routable ranges, or
// "" when the address is public / unknown (ready for a future GeoIP backend).
func Lookup(raw string) string {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return ""
	}
	if ip.IsUnspecified() {
		return LabelUnspecified
	}
	if ip.IsLoopback() {
		return LabelLoopback
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return LabelLinkLocal
	}
	if ip.IsPrivate() {
		return LabelPrivate
	}
	return ""
}

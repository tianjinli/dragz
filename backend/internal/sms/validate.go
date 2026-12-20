package sms

import "regexp"

// mainlandPhone matches an 11-digit mainland mobile number; e164Phone matches
// the international form. These are the two shapes gateways accept, so the
// handler layer validates against them before any provider round-trip.
var (
	mainlandPhone = regexp.MustCompile(`^1[3-9]\d{9}$`)
	e164Phone     = regexp.MustCompile(`^\+[1-9]\d{7,14}$`)
)

// ValidatePhone reports whether phone is a sendable SMS destination: either a
// mainland 11-digit mobile or an E.164 number.
func ValidatePhone(phone string) bool {
	return mainlandPhone.MatchString(phone) || e164Phone.MatchString(phone)
}

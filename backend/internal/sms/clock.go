package sms

import "time"

// Clock indirections live behind vars so signature tests can pin a fixed
// timestamp instead of sleeping or racing real time.
var (
	timeNowUnixNano   = func() int64 { return time.Now().UnixNano() }
	timeNowUTCFormat  = func() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }
	timeNowForSigning = time.Now
)

// Package safeurl renders request URLs safe for logs.
//
// A URL can carry a credential: Marginalia puts its API key in the path, other
// engines in the query, and userinfo can hold a password. Logs keep only the
// scheme and host so a key never reaches a log line.
package safeurl

import "net/url"

// unparseable is logged in place of a URL that does not parse or has no host,
// so the raw value (which may still hold a key) is never written out.
const unparseable = "<unparseable>"

// ForLog returns scheme://host[:port] of raw, with path, query, fragment and
// userinfo removed.
func ForLog(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return unparseable
	}
	return u.Scheme + "://" + u.Host
}

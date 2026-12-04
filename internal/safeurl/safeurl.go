// Package safeurl renders request URLs, and errors that quote them, safe for logs.
//
// A URL can carry a credential: Marginalia puts its API key in the path, other
// engines in the query, and userinfo can hold a password. Logs keep only the
// scheme and host so a key never reaches a log line. net/http's *url.Error
// embeds the full request URL in its text, so an error is logged through
// RedactErr, never raw.
package safeurl

import (
	"net/url"
	"regexp"
)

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

// urlToken matches an absolute URL inside free text, including the %q-quoted
// one in *url.Error ("Get \"https://host/path\": dial tcp ..."). It stops at
// whitespace, quotes and angle brackets only: a URL may legally hold ')' or
// ']', and a token cut short there would leave the rest of the path in the log.
var urlToken = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>\\` + "`" + `]+`)

// redactedError carries the log-safe text of an error and keeps the original
// reachable through Unwrap, so errors.Is and errors.As see the real chain.
type redactedError struct {
	err error
	msg string
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.err }

// RedactErr returns err with every URL in its text reduced by ForLog. The
// result unwraps to err, so errors.Is and errors.As behave as before; return it
// to loggers only, the caller keeps handling the original. nil stays nil, and
// an error whose text holds no URL is returned unchanged (idempotent).
func RedactErr(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	safe := urlToken.ReplaceAllStringFunc(msg, ForLog)
	if safe == msg {
		return err
	}
	return &redactedError{err: err, msg: safe}
}

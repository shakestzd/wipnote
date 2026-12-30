package config

import (
	"regexp"
	"strings"
)

var (
	urlPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"<>]+`)
	urlHost    = regexp.MustCompile(`^(?:\[[0-9A-Fa-f:]+\]|[\w.*-]+)(?::[\d*]+)?$`)
	urlTail    = regexp.MustCompile("[)\\]}'`.,;*]+$")
	urlEnd     = regexp.MustCompile(`(?i)[?#;]|%3[fb]|%23`)
	urlToken   = regexp.MustCompile(`/[A-Za-z0-9_=%-]{20,}`)
)

// cutURL drops the user, the query, the fragment and a path part that looks
// like a token, and leaves urlMark in their place.
func cutURL(raw string) string {
	tail := urlTail.FindString(raw)
	scheme, rest, _ := strings.Cut(strings.TrimSuffix(raw, tail), "://")
	if rest == "" {
		return raw // only punctuation: there is nothing to hide
	}
	keep := rest
	if at := urlEnd.FindStringIndex(keep); at != nil {
		// An @ after the cut can end a password that holds the cut character,
		// and then what looks like the host is the user and part of the password.
		if strings.Contains(keep[at[0]:], "@") {
			return scheme + "://" + urlMark + tail
		}
		keep = keep[:at[0]]
	}
	host, path := keep, ""
	if i := strings.IndexByte(keep, '/'); i >= 0 {
		host, path = keep[:i], keep[i:]
	}
	host = host[strings.LastIndex(host, "@")+1:]
	if !urlHost.MatchString(host) || looseAt.MatchString(path) {
		return scheme + "://" + urlMark + tail
	}
	for _, at := range urlToken.FindAllStringIndex(path, -1) {
		if part := path[at[0]:at[1]]; strings.ContainsAny(part, "0123456789") && letters.MatchString(part) {
			path = path[:at[0]]
			break
		}
	}
	if out := host + path; out != rest {
		return scheme + "://" + out + urlMark + tail
	}
	return raw
}

var (
	letters = regexp.MustCompile(`[A-Za-z]`)
	// An @ inside a path part can end a password that holds a slash.
	looseAt = regexp.MustCompile(`[^/]@`)
)

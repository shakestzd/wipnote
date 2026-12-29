package gitwatch

import (
	"regexp"
	"strings"

	"github.com/shakestzd/wipnote/core/secretscan"
)

// urlLogin is the user and password part of a URL. "git" is no secret, and
// neither is the user of an ssh URL.
var urlLogin = regexp.MustCompile(`((?:\bssh)?://)([^/@\s]+)@`)

// Mask hides credentials, the login in a URL too. Call it before any cut: half
// a credential matches no pattern.
func Mask(s string) string {
	s = urlLogin.ReplaceAllStringFunc(s, func(m string) string {
		scheme, login, _ := strings.Cut(m, "://")
		if login == "git@" || scheme == "ssh" && !strings.Contains(login, ":") {
			return m
		}
		return scheme + "://" + secretscan.Mask + "@"
	})
	return secretscan.Redact(s)
}

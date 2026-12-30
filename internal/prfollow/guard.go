package prfollow

import (
	"slices"
	"strconv"
	"strings"
)

// noPush is where a worker's git sends every push. Git knows no such protocol,
// so the push fails before it opens a connection.
const noPush = "url.wipnote-no-push://only-wipnote-pushes/"

// LoginVars hand a GitHub login to gh or git.
var LoginVars = []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GIT_ASKPASS", "SSH_ASKPASS"}

// WorkerEnv is environ without a GitHub login, and with git settings that make
// each push fail. noLogin is a folder that does not exist, where gh then looks
// for its login. This guards against a
// worker's mistake and is no security boundary: a process can change its own
// environment.
func WorkerEnv(environ []string, remotes RemoteURLs, noLogin string) []string {
	settings := [][2]string{
		{"credential.helper", ""},       // an empty value clears the helpers set before it
		{noPush + ".pushInsteadOf", ""}, // the empty prefix matches every URL
	}
	// A longer prefix wins over the empty one, and a pushurl ignores
	// pushInsteadOf. So a fetch from a URL that is some remote's pushurl fails too.
	for _, u := range remotes.Fetch {
		settings = append(settings, [2]string{noPush + ".pushInsteadOf", u})
	}
	for _, u := range remotes.Push {
		settings = append(settings, [2]string{noPush + ".insteadOf", u})
	}
	var out []string
	count := 0
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		switch {
		case name == "GIT_CONFIG_COUNT":
			count, _ = strconv.Atoi(value)
		case !slices.Contains(LoginVars, name) && name != "GH_CONFIG_DIR" && name != "GIT_TERMINAL_PROMPT":
			out = append(out, kv)
		}
	}
	for _, s := range settings {
		n := strconv.Itoa(count)
		out = append(out, "GIT_CONFIG_KEY_"+n+"="+s[0], "GIT_CONFIG_VALUE_"+n+"="+s[1])
		count++
	}
	return append(out, "GIT_CONFIG_COUNT="+strconv.Itoa(count), "GH_CONFIG_DIR="+noLogin, "GIT_TERMINAL_PROMPT=0")
}

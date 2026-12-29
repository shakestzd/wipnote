package gitwatch

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/shakestzd/wipnote/core/secretscan"
)

// The end of a failed check's log that a Finding carries.
const (
	maxLogLines = 100
	maxLogBytes = 8 << 10
	// logWindow is how much of the log's end is held in memory, cleaned and
	// searched for secrets. It is far more than is kept.
	logWindow = 1 << 20
)

// checkLog returns the end of the log of the failed steps behind link, with
// secrets hidden, or a "log not read: <reason>" note.
func checkLog(ctx context.Context, r Runner, repo repoRef, link string) string {
	text, err := readCheckLog(ctx, r, repo, link)
	if err != nil {
		return "log not read: " + secretscan.Redact(err.Error())
	}
	return text
}

func readCheckLog(ctx context.Context, r Runner, repo repoRef, link string) (string, error) {
	job, ok := jobID(repo, link)
	if !ok {
		return "", errors.New("not a GitHub Actions job of this repository")
	}
	stdout, stderr, code, err := runTail(ctx, r, logWindow, "gh", "run", "view", "--job", job, "--log-failed")
	if err != nil {
		return "", err
	}
	if code != 0 {
		if why := firstLine(stderr); why != "" {
			return "", errors.New(why)
		}
		return "", fmt.Errorf("gh exited %d", code)
	}
	text := logEnd(string(stdout))
	if text == "" {
		return "", errors.New("GitHub has no log of a failed step")
	}
	return text, nil
}

// jobID reads the job number from a check link of the form
// https://<host>/<owner>/<repo>/actions/runs/<run>/job/<job>. Any service can
// set a check's link, so the link must name repo and the job must be digits.
func jobID(repo repoRef, link string) (string, bool) {
	u, err := url.Parse(link)
	if err != nil || u.Host != repo.Host {
		return "", false
	}
	p := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(p) != 7 || p[0] != repo.Owner || p[1] != repo.Name || p[2] != "actions" || p[3] != "runs" || p[5] != "job" {
		return "", false
	}
	return p[6], isDigits(p[6])
}

// logEnd cleans log and keeps its last lines within both limits. Escapes go
// first, because a colour code beside a secret hides it from the patterns,
// and the cut comes last, because half a secret matches no pattern.
func logEnd(log string) string {
	if len(log) > logWindow {
		log = log[len(log)-logWindow:]
	}
	log = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(ansi.Strip(strings.ToValidUTF8(log, "")))
	log = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, log)
	return tail(strings.TrimSpace(secretscan.Redact(log)))
}

// tail keeps the last lines of s within both limits. The byte limit may cut
// into a line, so that one huge line does not push out all that is before it.
func tail(s string) string {
	lines := strings.Split(s, "\n")
	s = strings.Join(lines[max(0, len(lines)-maxLogLines):], "\n")
	if len(s) <= maxLogBytes {
		return s
	}
	cut := len(s) - maxLogBytes
	for !utf8.RuneStart(s[cut]) {
		cut++
	}
	return s[cut:]
}

package gitwatch

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	jobLink = "https://github.com/acme/widgets/actions/runs/900/job/77"
	logArgv = "gh run view --job 77 --log-failed"
)

func logText(t *testing.T, link string, res FakeResult) string {
	t.Helper()
	f := &FakeRunner{Results: map[string]FakeResult{logArgv: res}}
	return checkLog(context.Background(), f, ghRepo, link)
}

func TestCheckLog_KeepsTheEnd(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 250; i++ {
		fmt.Fprintf(&b, "unit\tRun tests\tline %d\n", i)
	}
	lines := strings.Split(logText(t, jobLink, FakeResult{Stdout: b.String()}), "\n")
	if len(lines) != 100 || !strings.HasSuffix(lines[0], "line 151") || !strings.HasSuffix(lines[99], "line 250") {
		t.Errorf("%d lines, %q to %q", len(lines), lines[0], lines[len(lines)-1])
	}
}

func TestCheckLog_CapsBytes(t *testing.T) {
	got := logText(t, jobLink, FakeResult{Stdout: strings.Repeat("é", maxLogBytes) + "\nFAIL"})
	if len(got) > maxLogBytes || len(got) < maxLogBytes-utf8.UTFMax || !utf8.ValidString(got) || !strings.HasSuffix(got, "é\nFAIL") {
		t.Errorf("want the last %d bytes, got %d, valid %v", maxLogBytes, len(got), utf8.ValidString(got))
	}
}

func TestCheckLog_HidesSecrets(t *testing.T) {
	token := "ghp_" + strings.Repeat("a1", 15)
	cases := map[string]string{
		"plain":                 "login with " + token,
		"bearer header":         "Authorization: Bearer " + strings.Repeat("a1", 15),
		"basic header":          "> Authorization: Basic a1a1",
		"after a colour code":   "login with \x1b[1m" + token + "\x1b[0m",
		"split by a control":    "login with ghp_\x00" + strings.Repeat("a1", 15),
		"cut by the byte limit": token + strings.Repeat(" x", maxLogBytes/2-10),
	}
	for name, log := range cases {
		got := logText(t, jobLink, FakeResult{Stdout: log})
		if strings.Contains(got, "a1a1") || strings.Contains(got, "\x1b") {
			t.Errorf("%s: secret or escape left in %.80q", name, got)
		}
	}
}

// The byte limit can fall into the login of a URL, and half of one looks like text.
func TestCheckLog_HidesALoginBeforeItCuts(t *testing.T) {
	part := strings.Repeat("a1", 15)
	for n := maxLogBytes - 60; n < maxLogBytes+20; n += 5 {
		if got := logText(t, jobLink, FakeResult{Stdout: "https://me:" + part + "@example.test/o " + strings.Repeat("x", n)}); strings.Contains(got, "a1") {
			t.Fatalf("%d bytes after it: %.60q", n, got)
		}
	}
}

func TestCheckLog_NotReadIsANote(t *testing.T) {
	cases := map[string]struct {
		link string
		res  FakeResult
		want string
	}{
		"gh fails":          {jobLink, FakeResult{Stderr: "HTTP 410: Gone\nmore", Exit: 1}, "log not read: HTTP 410: Gone"},
		"gh says nothing":   {jobLink, FakeResult{Exit: 1}, "log not read: gh exited 1"},
		"gh does not run":   {jobLink, FakeResult{Err: ErrNotAvailable}, "log not read: not available"},
		"empty log":         {jobLink, FakeResult{}, "log not read: GitHub has no log of a failed step"},
		"another service":   {"https://ci.example.test/1", FakeResult{}, "log not read: not a GitHub Actions job"},
		"another project":   {"https://github.com/evil/repo/actions/runs/900/job/77", FakeResult{}, "log not read: not a GitHub Actions job"},
		"an id like a flag": {"https://github.com/acme/widgets/actions/runs/900/job/--web", FakeResult{}, "log not read: not a GitHub Actions job"},
	}
	for name, c := range cases {
		if got := logText(t, c.link, c.res); !strings.HasPrefix(got, c.want) || strings.Contains(got, "more") {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

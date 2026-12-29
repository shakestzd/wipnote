package secretscan

import (
	"strings"
	"testing"
	"time"
)

func TestRedact_MasksEachPatternKind(t *testing.T) {
	cases := map[string]string{
		"token=abc123SECRET":                          "abc123SECRET",
		`"password": "hunter2hunter2"`:                "hunter2hunter2",
		"Bearer abcdefgh12345678":                     "abcdefgh12345678",
		"sk-ant-api03-ABCDEFGHIJKLMNOPQRST":           "ABCDEFGHIJKLMNOPQRST",
		"ghp_abcdefghijklmnopqrstuvwxyz0123":          "abcdefghijklmnopqrstuvwxyz0123",
		"github_pat_abcdefghijklmnopqrstuvwxyz":       "abcdefghijklmnopqrstuvwxyz",
		"AKIAABCDEFGHIJKLMNOP":                        "AKIAABCDEFGHIJKLMNOP",
		"xoxb-1234567890-abcdef":                      "1234567890-abcdef",
		"eyJhbGciOiJI.eyJzdWIiOiIx.SflKxwRJSMeKKF2Q":  "eyJzdWIiOiIx",
		"export DB_PASSWORD=hunter2":                  "hunter2",
		"TOKEN='hunter2'":                             "hunter2",
		"password = \"two hunter2\"":                  "hunter2",
		`{\"password\": \"hunter2\"}`:                 "hunter2",
		"SECRET_VALUE=hunter2":                        "hunter2",
		"curl -b hunter2 host":                        "hunter2",
		"curl -sb hunter2 host":                       "hunter2",
		"curl \\\n  -b hunter2 host":                  "hunter2",
		"curl -H 'X-Thing: hunter2' host":             "hunter2",
		"curl //bob:hunter2@host":                     "hunter2",
		"mysql -u root -phunter2":                     "hunter2",
		"aws_secret_access_key hunter2":               "hunter2",
		"accessToken: hunter2":                        "hunter2",
		"run --token hunter2 now":                     "hunter2",
		"run --db-password 'hunter2 two'":             "hunter2 two",
		"curl -u bob:hunter2 host":                    "hunter2",
		"curl --user=bob:hunter2 host":                "hunter2",
		"git clone https://bob:hunter2@example.org/x": "hunter2",
		"Authorization: Bearer abcdefgh12345678":      "abcdefgh12345678",
		"https://hooks.slack.com/services/T1/B2/c3d4": "c3d4",
		"-----BEGIN RSA PRIVATE KEY-----\nMIIabc\n":   "MIIabc",
	}
	for in, secret := range cases {
		got := Redact(in)
		if strings.Contains(got, secret) {
			t.Errorf("Redact(%q) = %q: secret kept", in, got)
		}
		if !strings.Contains(got, Mask) {
			t.Errorf("Redact(%q) = %q: no mask", in, got)
		}
		if !Match([]byte(in)) {
			t.Errorf("Match(%q) = false, want true", in)
		}
	}
}

func TestMatch_PlainTextIsClean(t *testing.T) {
	for _, in := range []string{"", "# Draft\n\nA plain paragraph about the plan.\n", "the keys are on the table", "monkey: banana", "https://example.org:8080/a@b", "input_tokens: 500", "go test -update ./...", "sort -u names", "MAX_OUTPUT_TOKENS=4096", "git checkout -b topic", "curl -H 'Accept: text/html' host", "mkdir -p a"} {
		if Match([]byte(in)) {
			t.Errorf("Match(%q) = true, want false", in)
		}
		if got := Redact(in); got != in {
			t.Errorf("Redact(%q) = %q, want it unchanged", in, got)
		}
	}
}

// The patterns run on RE2, so a large adversarial input stays linear. The test
// times a small input and one four times larger, best of three each, and
// compares them. A wall-clock limit failed whenever the machine was busy; a
// ratio scales with load. Linear growth gives about 4x and quadratic 16x.
func TestMatch_LinearOnLargeInput(t *testing.T) {
	best := func(in []byte) time.Duration {
		min := time.Duration(1<<63 - 1)
		for i := 0; i < 3; i++ {
			start := time.Now()
			_ = Match(in)
			if d := time.Since(start); d < min {
				min = d
			}
		}
		return min
	}
	small := best([]byte(strings.Repeat("tokenx a ", 1<<15)))
	large := best([]byte(strings.Repeat("tokenx a ", 1<<17)))
	if large > 10*small {
		t.Errorf("Match took %v on the small input and %v on one 4x larger, want under 10x", small, large)
	}
}

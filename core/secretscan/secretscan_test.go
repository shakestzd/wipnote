package secretscan

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRedact_MasksEachPatternKind(t *testing.T) {
	cases := map[string]string{
		"token=abc123SECRET":                         "abc123SECRET",
		`"password": "hunter2hunter2"`:               "hunter2hunter2",
		"Bearer abcdefgh12345678":                    "abcdefgh12345678",
		"sk-ant-api03-ABCDEFGHIJKLMNOPQRST":          "ABCDEFGHIJKLMNOPQRST",
		"ghp_abcdefghijklmnopqrstuvwxyz0123":         "abcdefghijklmnopqrstuvwxyz0123",
		"github_pat_abcdefghijklmnopqrstuvwxyz":      "abcdefghijklmnopqrstuvwxyz",
		"AKIAABCDEFGHIJKLMNOP":                       "AKIAABCDEFGHIJKLMNOP",
		"xoxb-1234567890-abcdef":                     "1234567890-abcdef",
		"eyJhbGciOiJI.eyJzdWIiOiIx.SflKxwRJSMeKKF2Q": "eyJzdWIiOiIx",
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

// The scheme word of an authorization header is not the credential.
func TestRedact_AuthorizationHeader(t *testing.T) {
	cases := map[string]string{
		"Authorization: Bearer abcdefgh12345678":             "abcdefgh12345678",
		"authorization: basic dTpw":                          "dTpw",
		"Proxy-Authorization: Basic dXNlcjpwYXNz":            "dXNlcjpwYXNz",
		`{"Authorization": "Bearer abcdefgh12345678"}`:       "abcdefgh12345678",
		`{\"Authorization\":\"Bearer short\"}`:               "short",
		`curl -H 'Authorization: Bearer short' example.test`: "short",
		"Authorization=Bearer\tabcdefgh12345678":             "abcdefgh12345678",
	}
	for in, secret := range cases {
		if got := Redact(in); strings.Contains(got, secret) || !strings.Contains(got, Mask) {
			t.Errorf("Redact(%q) = %q: secret kept", in, got)
		}
	}
}

// Built from parts, so that this file holds no private key.
const keyHead = "-----BEGIN RSA PRIVATE" + " KEY-----"

// A matched value is a credential for certain when a provider's token format
// or a private key with a body says so. Any other match only looks like one.
func TestCertain(t *testing.T) {
	body := strings.Repeat("MIIEpAIBAAKCAQEA", 4)
	a36 := strings.Repeat("a", 36)
	for _, in := range []string{
		"ghp_" + a36, "ghs_" + a36, "github_pat_" + a36, "AKIA" + "ABCDEFGHIJKLMNOP", "ASIA" + "ABCDEFGHIJKLMNOP",
		"xoxb-1234567890-abcdefghij", "sk-ant-api03-" + a36, "sk-proj-" + a36, "sk-" + a36,
		"sk_live_" + a36, "AIza" + a36[1:], "glpat-" + a36, "npm_" + a36,
		keyHead + "\n" + body, keyHead + "\r\n  " + body, keyHead + `\n` + body, keyHead + `\n" +` + "\n\t\"" + body,
		keyHead + "\nProc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC,00\n\n" + body,
		"-----BEGIN PGP PRIVATE" + " KEY BLOCK-----\n\n" + body,
	} {
		if !Certain(in) || !Certain("https://x.test/?a="+in) {
			t.Errorf("Certain(%q) = false, want true", in)
		}
	}
	for _, in := range []string{
		"", Mask, "abc123SECRET", "it", "abcdefgh12345678", "sk-learn-contrib", "xoxb-your-token-here",
		"github_pat_put_your_own_token_here", `\bgh[pousr]_[A-Za-z0-9]{20,}`, "eyJhbGciOiJI.eyJzdWIiOiIx.SflKxwRJSMeKKF2Q",
		keyHead, keyHead + "\n...\n", keyHead + "\nMIIE", "the header " + keyHead + " starts a key",
	} {
		if Certain(in) {
			t.Errorf("Certain(%q) = true, want false", in)
		}
	}
}

func TestJoinKeys(t *testing.T) {
	body := strings.Repeat("MIIEpAIBAAKCAQEA", 4)
	lines := []string{"a", keyHead, body, "b", "x " + keyHead, "", body, body}
	want := []string{"a", keyHead + "\n" + body, "", "b", "x " + keyHead + "\n\n" + body, "", "", body}
	if got := JoinKeys(lines); !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if lines[2] != body {
		t.Error("the input changed")
	}
	plain := []string{"a", keyHead, "b"}
	if got := JoinKeys(plain); !slices.Equal(got, plain) {
		t.Errorf("got %q, want %q", got, plain)
	}
}

func TestMatch_PlainTextIsClean(t *testing.T) {
	for _, in := range []string{"", "# Draft\n\nA plain paragraph about the plan.\n", "the keys are on the table"} {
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

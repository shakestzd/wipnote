package config

import (
	"bytes"
	"strings"
	"testing"
)

func testLens() lens {
	return newLens(folder{given: "/h/zoe"}, folder{given: "/h/zoe/work/acme"}, true)
}

func TestSafeKeepsKnownKeysAndIsStable(t *testing.T) {
	const input = `{"model":"opus","permissions":{"deny":["Bash(git push *)","Bash(curl -u a:CANARY)"]},
		"env":{"A":"CANARY","B":1},"cleanupPeriodDays":9007199254740993,"theme":["CANARY"],"odd":{"a":1,"b":2},
		"statusLine":{"type":"command","command":"/h/zoe/.claude/line.sh https://example.org/a?b=CANARY"}}`
	src, _ := sourceFor(userScope, ".claude/settings.json")
	out, err := testLens().safe(src, []byte(input))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"opus"`, `"Bash(git push *)"`, `"Bash(<hidden: rule arguments>)"`, `"A": "<hidden: string>"`, `"B": "<hidden: number>"`, "9007199254740993", `"<hidden: array, 1 items>"`, `"odd": "<hidden: object, 2 keys>"`, `"command": "<hidden: string>"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %s in\n%s", want, out)
		}
	}
	if strings.Contains(string(out), "CANARY") {
		t.Errorf("secret in\n%s", out)
	}
	if again, err := testLens().safe(src, out); err != nil || !bytes.Equal(again, out) {
		t.Errorf("not stable: %v\n%s", err, again)
	}
}

// The Config page needs the switches of the skills. Any other text stays hidden.
func TestSkillSwitchesAreShown(t *testing.T) {
	c := newConfig(t)
	path := fixture(t, c.home.given, ".claude/settings.json", `{"skillOverrides":{"deploy":"off","odd":"a b/c"}}`)
	out := shown(c, path)
	if !strings.Contains(out, `"deploy": "off"`) || strings.Contains(out, "a b/c") {
		t.Error(out)
	}
}

func TestUnsafeText(t *testing.T) {
	l := testLens()
	l.free = 1
	for _, s := range []string{
		"/h/zoe/work/other/x", "~/work/other", "$HOME/other", "/Users/bob/x", "/home/bob", "see ~/.claude/projects/-Users-bob-app",
		"../acme/../../other/x", "a/../../../other/x", "/h/zoe/work/acme/../other", "~bob/x", "%USERPROFILE%\\\\work", "$env:HOME/work", `"$HOME"/work`, `~/"work"`, "%HOMEPATH%\\work", "ask zoe first", "x=%2FUsers%2Fzoe%2Fx", "../../other/x",
	} {
		if _, why := l.text(s); why == "" {
			t.Errorf("passed %q", s)
		}
	}
	for _, s := range []string{
		"/h/zoe/work/acme/run.sh", "~/.claude/hooks/x.sh", "/usr/bin/env bash", "../docs/a.md", "../../.rules/a.md", "ls ../../*", `"$HOME"/.claude/x`, "curl -H 'Accept: text/html'",
		"https://example.org/@scope/pkg", "Use the token budget.", "grep -H x", "bozoe",
	} {
		out, why := l.text(s)
		if why != "" {
			t.Errorf("%q %s", s, why)
		}
		if l.expand(out) != s {
			t.Errorf("%q does not come back from %q", s, out)
		}
	}
}

func TestCutURL(t *testing.T) {
	const cut = urlMark
	for raw, want := range map[string]string{
		"https://example.org/a":                        "https://example.org/a",
		"https://example.org:8080/a#frag).":            "https://example.org:8080/a" + cut + ").",
		"https://example.org/a;v=1":                    "https://example.org/a" + cut,
		"https://example.org/a%3Fq=1":                  "https://example.org/a" + cut,
		"https://u:p@example.org/a":                    "https://example.org/a" + cut,
		"https://u:p/w@example.org/a":                  "https://" + cut,
		"https://u:p?w@example.org/a":                  "https://" + cut,
		"https://u:12345;w@example.org/a":              "https://" + cut,
		"https://u:12345?w@example.org/a":              "https://" + cut,
		"https://u:12345/6#w@example.org/a":            "https://" + cut,
		"https://example.org/s/abcdefghij0123456789/m": "https://example.org/s" + cut,
		"https://example.org/?q=a)b'c":                 "https://example.org/" + cut,
	} {
		if got := cutURL(raw); got != want {
			t.Errorf("cutURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestReservedMarksAreRefused(t *testing.T) {
	src, _ := sourceFor(userScope, ".claude/settings.json")
	for _, body := range []string{`{"env":{"A":"\u003chidden: string>"}}`, `{"model":"<wipnote:home>"}`} {
		if _, err := testLens().live(src, []byte(body)); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func TestRuleArguments(t *testing.T) {
	l := testLens()
	for rule, want := range map[string]string{
		"Bash(git push *)": "", "Bash(npm run test:*)": "", "Read(./tokens/**)": "", "WebFetch(domain:docs.example.org)": "",
		"mcp__a__list_tokens": "", "Read": "", "Bash(python3 *)": "",
		"mcp__15bba731-386e-4742-9447-7b21c6178070__get_values": "", "mcp__15bba731-386e-4742-9447-7b21c6178070": "",
		"15bba731-386e-4742-9447-7b21c6178070":                    "<hidden: string>",
		"mcp__15bba731-386e-4742-9447-7b21c6178070__aB3dE6gH1jK4": "<hidden: string>",
		"mcp__15bba731-386e-4742-9447-7b21c6178070aB3dE6gH1jK4":   "<hidden: string>",
		"Read(/h/zoe/work/acme/src/**)":                           "Read(<wipnote:project>/src/**)",
		"Bash(x aB3dE)":                                           "Bash(<hidden: rule arguments>)",
		"Bash(x 0123456789ab)":                                    "Bash(<hidden: rule arguments>)",
		"Bash(curl -b abc h)":                                     "Bash(<hidden: rule arguments>)",
		"Bash(x abc":                                              "<hidden: string>",
		"token=abc (x)":                                           "<hidden: string>",
	} {
		if want == "" {
			want = rule
		}
		if got := l.permission(rule); got != want || l.permission(got) != got {
			t.Errorf("%s: %s", rule, got)
		}
	}
}

func TestSettingsInText(t *testing.T) {
	src, _ := sourceFor(projectScope, "CLAUDE.md")
	for _, s := range []string{
		"a\nexport SERVICE_URL=CANARY\n", "a\nexport SERVICE_URL=\" CANARY\"\n", "a\nexport SERVICE_URL=$'CANARY'\n",
		"a\nexport SERVICE_URL=\"${SERVICE_URL:-CANARY}\"\n", "a\nexport A=${B} C=$D/${E-CANARY}\n",
		"a\nx 'headers': {'A': 'CANARY'}\n", "---\nmcpServers: {a: CANARY}\n---\n",
	} {
		if _, err := testLens().safe(src, []byte(s)); err == nil || !strings.Contains(err.Error(), "line 2") {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{
		"[link](x)", "[1] a note", "export PATH=\"$HOME/.x:$PATH\"", "export A=${B}", "export A=\"${B}/$C\"", "export A=\"\" B=''", "---\nname: a\n---\nhooks: see below\n", "Set `\"env\"` in the settings.", "",
	} {
		if _, err := testLens().safe(src, []byte(s)); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
}

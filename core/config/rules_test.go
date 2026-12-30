package config

import (
	"strings"
	"testing"
)

func TestQueryWithAFolderIsCutWhole(t *testing.T) {
	out, _ := testLens().text("see https://example.org/open?dir=/h/zoe/work/acme/a&sig=CANARY end")
	if strings.Contains(out, "CANARY") || out != "see https://example.org/open"+urlMark+" end" {
		t.Error(out)
	}
}

const randomID = "f47ac10b-58cc-4372-a567-0e02b2c3d479"

func TestRuleArgumentsArePlainWords(t *testing.T) {
	l := testLens()
	for _, r := range []string{
		"git push *", "npm run test:*", "git log *", "go test ./...", "make build", "ls", "*", "git:*", "/h/zoe/work/acme/run.sh *", "docker-compose up", "python3 *",
	} {
		if got := l.permission("Bash(" + r + ")"); strings.Contains(got, hiddenStart) {
			t.Errorf("hid %q", r)
		}
	}
	for _, r := range []string{
		"curl -su alice:canary *", "x -v", "x a:b", "x a:b *", "x a=b", "x a@b", "x 'a'", `x "a"`, "x $A", "x ${A}", "x `a`", "x --", "x a- b", "x  y", "a b c d e f g h", "x " + randomID,
		"x QWxhZGRpbjpvcGVu", "x aB3dE9kLm2", "x 1234567890", "x abcdefghijklmnopqrstuvwxyz", "x sk_live_abcdefgh12345678", "x * y", "x\ty", "x;y", "x|y", "x a1b-c2d-e3f", "x é",
	} {
		if got := l.permission("Bash(" + r + ")"); got != "Bash("+rulesMark+")" {
			t.Errorf("showed %q as %s", r, got)
		}
	}
	for rule, shown := range map[string]bool{
		"Read(./tokens/**)": true, "Read(//etc/*.conf)": true, "Edit(~/.claude/{a,b}.md)": true, "WebFetch(domain:docs.example.org)": true, "WebFetch(domain:*.example.org)": true,
		"Read(a b)": false, "Read(canary@h)": false, "Read(a,canary)": false, "Read(-pcanary)": false, "WebFetch(domain:-pcanary)": false, "WebFetch(https://-pcanary/)": false, "Read(node_modules/@scope/[id]/!x.ts)": true, "Read(key=canary)": false, "Edit(alice:canary)": false, "WebFetch(alice:canary)": false, "WebFetch(domain:a:b)": false, "Read(./" + randomID + ")": false,
		"mcp__a__b": true, "mcp__a-b__*": true, "alice:canary": false, "x=y": false, "-su": false, randomID: false,
	} {
		if got := l.permission(rule); strings.Contains(got, hiddenStart) == shown {
			t.Errorf("%s: %s", rule, got)
		}
	}
}

func TestStructuredFreeText(t *testing.T) {
	l := testLens()
	settings := func(body string) string {
		src, _ := sourceFor(userScope, ".claude/settings.json")
		out, err := l.safe(src, []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	for _, v := range []string{"alice:canary", randomID, "a@canary", "canary+x", "a/b:canary", "aB3dE9kcanary"} {
		for _, body := range []string{`{"model":"V"}`, `{"enabledMcpjsonServers":["V"]}`, `{"extraKnownMarketplaces":{"a":{"source":{"repo":"V","ref":"V"}}}}`,
			`{"hooks":{"Stop":[{"matcher":"V"}]}}`, `{"$schema":"https://e.org/V"}`, `{"env":{"-V":""}}`} {
			if out := settings(strings.ReplaceAll(body, "V", v)); strings.Contains(out, v) {
				t.Errorf("%s holds %s", out, v)
			}
		}
	}
	out := settings(`{"model":"claude-sonnet-4-5-20250929","skipDangerousModePermissionPrompt":true,"enabledPlugins":{"name@market":true},"permissions":{"defaultMode":"bypassPermissions"},
		"hooks":{"Stop":[{"matcher":"Bash|mcp__a__.*"},{"matcher":""},{"matcher":"*"}]},"$schema":"https://json.schemastore.org/claude-code-settings.json","extraKnownMarketplaces":{"m":{"lastUpdated":"2026-12-29T20:15:22.123Z"}}}`)
	if strings.Count(out, hiddenStart) != 1 { // the unknown key
		t.Error("hid a plain value", out)
	}
	if out := settings(`{"model":"opus[1m]"}`); !strings.Contains(out, "opus[1m]") {
		t.Error(out)
	}
}

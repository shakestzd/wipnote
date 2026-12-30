package config

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"
)

func projectRollback(t *testing.T, old, live func(project string) string) (got, saved string, err error) {
	t.Helper()
	c, _ := newHistory(t)
	saved = old(c.project.given)
	path := fixture(t, c.project.given, "CLAUDE.md", saved)
	if skipped, err := c.Save(); err != nil || len(skipped.Skipped) > 0 {
		t.Fatal(skipped, err)
	}
	now := live(c.project.given)
	fixture(t, c.project.given, "CLAUDE.md", now)
	_, err = c.Rollback("HEAD", path, Act{})
	if got = readFile(t, path); err != nil && got != now {
		t.Error("a refused rollback changed the file")
	}
	return got, saved, err
}

func TestTextRollbackNeverMerges(t *testing.T) {
	text := func(s string) func(string) string {
		return func(project string) string { return strings.ReplaceAll(s, "PROJECT", project) }
	}
	for _, c := range []struct{ old, live, refusal string }{
		{"https://example.org/open?dir=PROJECT/old\n", "https://example.org/open?id=42\n", "line 1"},
		{"a\nhttps://h.org/?q=1\nb\nhttps://h.org/?q=1\n", "x\n", "lines 2, 4"},
		{"a\n", "x\nhttps://h.org/?q=1\ny\nhttps://h.org/?q=2\n", "lines 2, 4"},
		{"a\nhttps://h.org/?q=1\n", "a b\nhttps://h.org/?q=1\n", "line 2"},
		{"run PROJECT/x.sh, not PROJECT.old\n", "x PROJECT\n", ""},
	} {
		got, saved, err := projectRollback(t, text(c.old), text(c.live))
		if c.refusal == "" && (err != nil || got != saved) {
			t.Errorf("%q: got %q %v", saved, got, err)
		}
		if c.refusal != "" && (err == nil || !strings.Contains(err.Error(), c.refusal)) {
			t.Errorf("%q: got %q %v", c.old, got, err)
		}
	}
}

// Whatever the two texts are, the result is the saved text or a refusal.
func TestTextRollbackOfRandomPairs(t *testing.T) {
	l := testLens()
	src, _ := sourceFor(projectScope, "CLAUDE.md")
	parts := []string{
		"/h/zoe/work/acme", "/h/zoe/work/acme/a", "/h/zoe", "~/.claude/x", "https://e.org/a", "https://e.org/a?q=1", "https://e.org/a?q=2", "?q=3", "#f", "http://u:p@e.org",
		"file://", "https://", "*", ")", ".", "/old", " ", "\n", "\r\n", "word", "<", ">", "\"", "https://e.org", ";", "é", "&b=",
	}
	r := rand.New(rand.NewPCG(3, 4))
	random := func() string {
		var out strings.Builder
		for range r.IntN(7) {
			out.WriteString(parts[r.IntN(len(parts))])
		}
		return out.String()
	}
	restored := 0
	for range 20000 {
		saved, live := random(), random()
		stored, err := l.live(src, []byte(saved))
		if err != nil {
			continue
		}
		if again, err := l.safe(src, stored); err != nil || string(again) != string(stored) {
			t.Fatalf("the history would refuse %q, saved from %q", stored, saved)
		}
		got, err := l.restoreText(string(stored), live)
		if err == nil && string(got) != saved {
			t.Fatalf("saved %q, live %q, got %q", saved, live, got)
		}
		if shown, _ := l.text(live); err == nil && containsAny(shown, hiddenStart, homeMark) {
			t.Fatalf("saved %q, lost a hidden part of %q", saved, live)
		}
		if err == nil {
			restored++
		}
	}
	if restored < 200 {
		t.Errorf("only %d of the pairs were restored", restored)
	}
}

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

func TestUndoOfADeletionRestoresTheMode(t *testing.T) {
	c, _ := newHistory(t)
	path := fixture(t, c.project.given, ".claude/rules/a.md", "text")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	done, err := c.Write(Edit{Verb: "delete", Path: path})
	for range 3 { // undo, undo the undo, and undo that
		if err != nil {
			t.Fatal(err)
		}
		done, err = c.Undo(done.Undo)
	}
	info, statErr := os.Stat(path)
	if err != nil || statErr != nil || info.Mode().Perm() != 0o644 {
		t.Error(info, err, statErr)
	}
}

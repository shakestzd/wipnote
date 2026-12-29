package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewSecrets(t *testing.T) {
	for _, tc := range []struct{ key, old, live string }{
		{"url", `{"url":"https://old.example","headers":{"Authorization":"<redacted>"}}`, `{"url":"https://new.example","headers":{"Authorization":"Bearer FRESH"}}`},
		{"command", `{"command":"old","env":{"TOKEN":"<redacted>"}}`, `{"command":"new","env":{"TOKEN":"fresh"}}`},
		{"TOKEN", `{}`, `{"env":{"TOKEN":"fresh"}}`},
		{"args", `{"args":["--token","<redacted>","--mode","fast"]}`, `{"args":["--mode","slow","--token","fresh"]}`},
		{"args", `{"args":["--token","<redacted>"]}`, `{"args":["--token","fresh","extra"]}`},
		{"args", `{"args":["old.js"],"env":{"TOKEN":"<redacted>"}}`, `{"args":["new.js"],"env":{"TOKEN":"fresh"}}`},
	} {
		wrap := func(s string) []byte { return []byte(`{"mcpServers":{"a":` + s + `}}`) }
		if _, err := restoreJSON(wrap(tc.old), wrap(tc.live), false); err == nil || !strings.Contains(err.Error(), tc.key) {
			t.Errorf("expected refusal naming %s, got %v", tc.key, err)
		}
	}
}
func TestReviewFilter(t *testing.T) {
	for _, line := range []string{"curl -H 'Authorization: Bearer CANARY'", "echo ok && export TOKEN=CANARY", "env PASSWORD=CANARY", "echo;TOKEN=CANARY", "curl https://u:CANARY@example.org", "curl --secret CANARY", "Bearer CANARY", "Authorization: Basic CANARY"} {
		b, _ := (Entry{Format: "script"}).filtered([]byte(line))
		if strings.Contains(string(b), "CANARY") {
			t.Error(line)
		}
	}
	b, _ := Filter([]byte(`{"Args":["--ToKeN","CANARY","--url=https://u:CANARY@example.org"]}`))
	if strings.Contains(string(b), "CANARY") {
		t.Error(string(b))
	}
}
func TestReviewEscape(t *testing.T) {
	w := testWriter(t)
	outside := t.TempDir()
	path := fixture(t, outside, "settings.json", `{"x":1}`)
	if err := os.Symlink(outside, filepath.Join(w.Project, ".claude")); err != nil {
		t.Fatal(err)
	}
	entries, err := List(w.Home, w.Project)
	if err != nil || len(entries) == 0 || !strings.Contains(entries[0].Error, "symlink") {
		t.Error(entries, err)
	}
	if _, err := w.Snapshot("base"); err != nil {
		t.Fatal(err)
	}
	fixture(t, outside, "settings.json", `{"x":2}`)
	if _, err := w.Rollback("HEAD", ".claude/settings.json"); err == nil {
		t.Error("rollback escaped")
	}
	if _, err := w.Set(".claude/settings.json", "x", "3"); err == nil {
		t.Error("set escaped")
	}
	if _, err := w.Create(".claude/rules/a.md", "text"); err == nil {
		t.Error("create escaped")
	}
	expectFile(t, path, `{"x":2}`)
}
func TestReviewTracking(t *testing.T) {
	w := testWriter(t)
	p := fixture(t, w.Home, ".claude/settings.json", `{"x":1}`)
	fixtureGit(t, w.Home, "init", "-q")
	fixtureGit(t, w.Home, "update-index", "--add", ".claude/settings.json")
	if _, err := w.Set(p, "x", "2"); err == nil || !strings.Contains(err.Error(), "tracked") {
		t.Error("tracked", err)
	}
	fixture(t, w.Home, ".git/index", "broken")
	if _, err := w.Set(p, "x", "3"); err == nil || !strings.Contains(err.Error(), "git") {
		t.Error("git error", err)
	}
	expectFile(t, p, `{"x":1}`)
}
func TestReviewInvalid(t *testing.T) {
	w := testWriter(t)
	p := fixture(t, w.Project, ".mcp.json", "{}")
	for _, s := range []string{"\"\xff\"", "1 2"} {
		if _, err := w.Set(p, "x", s); err == nil {
			t.Error("invalid input accepted")
		}
		expectFile(t, p, "{}")
	}
}
func TestReviewDeny(t *testing.T) {
	h, p, plugin := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", h)
	fixture(t, h, ".claude/settings.json", `{"enabledPlugins":{"test@local":true},"permissions":{"deny":["Bash(*)","mcp__github__get_*"]}}`)
	fixture(t, h, ".claude/plugins/installed_plugins.json", fmt.Sprintf(`{"plugins":{"test@local":[{"installPath":%q}]}}`, plugin))
	fixture(t, plugin, "commands/run.md", "---\nallowed-tools: Bash\n---\n")
	if got, err := Needed(h, p); err != nil || len(got) != 1 || !got[0].Denied {
		t.Error(got, err)
	}
	if got, err := Why(h, p, "mcp__github__get_issue"); err != nil || !got.Denied {
		t.Error(got, err)
	}
}

type racingRoot struct{ *os.Root }

func (r racingRoot) Rename(from, to string) error {
	if err := r.Root.Rename(from, to); err != nil {
		return err
	}
	return r.WriteFile(to, []byte("concurrent"), 0600)
}

func TestReviewPostRename(t *testing.T) {
	dir := t.TempDir()
	fixture(t, dir, "settings", "live")
	fixture(t, dir, "tmp", "restore")
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	err = checkedRename(racingRoot{root}, "tmp", "settings", []byte("live"), []byte("restore"))
	if err == nil || !strings.Contains(err.Error(), "after") {
		t.Fatal("missed post-rename edit", err)
	}
	expectFile(t, filepath.Join(dir, "settings"), "concurrent")
}

func TestReviewInlineDestination(t *testing.T) {
	old, err := Filter([]byte(`{"mcpServers":{"a":{"Args":["--url=https://u:old@old.example"],"headers":{"Authorization":"old"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = restoreJSON(old, []byte(`{"mcpServers":{"a":{"Args":["--url=https://u:fresh@new.example"],"headers":{"Authorization":"fresh"}}}}`), false); err == nil {
		t.Fatal("changed inline destination")
	}
}
func TestReviewNewAssignment(t *testing.T) {
	if _, err := restoreText([]byte("echo ok"), []byte("echo ok\nTOKEN=fresh")); err == nil {
		t.Fatal("lost new assignment")
	}
}
func TestReviewMissingFlagValue(t *testing.T) {
	if _, err := restoreJSON([]byte(`{"args":["--token","<redacted>"]}`), []byte(`{"args":["--token","--mode"]}`), false); err == nil {
		t.Fatal("used flag as secret")
	}
}

func TestReviewFlagLayout(t *testing.T) {
	old := []byte(`{"args":["--mode","fast","--log","quiet"]}`)
	for _, live := range []string{`{"args":["--log","quiet","--mode","fast"]}`, `{"args":["--mode","fast"]}`} {
		if _, err := restoreJSON(old, []byte(live), false); err == nil {
			t.Error("accepted changed flag layout")
		}
	}
	if _, err := restoreJSON(old, []byte(`{"args":["--mode","slow","--log","quiet"]}`), false); err != nil {
		t.Error(err)
	}
}
func TestReviewTreeReason(t *testing.T) {
	h, p := t.TempDir(), t.TempDir()
	fixture(t, h, ".claude/settings.json", "{}")
	if err := os.Symlink(t.TempDir(), filepath.Join(h, ".claude/hooks")); err != nil {
		t.Fatal(err)
	}
	entries, err := List(h, p)
	if err != nil || len(entries) != 2 || !strings.Contains(entries[0].Error, "symlink") {
		t.Error(entries, err)
	}
}

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
)

// The command shows the rules that hold here, then what the branch breaks.
func TestPRCheck(t *testing.T) {
	p := newPRProject(t)
	out, err := p.run("check")
	if err != nil || !strings.Contains(out, "a push publishes at most 10 commits") || !strings.Contains(out, "Checks passed: 1 commits against origin/main") {
		t.Fatalf("a clean branch: err %v\n%s", err, out)
	}
	if out, err := p.run("check", "--title", "Read /Us"+"ers/someone/x"); err == nil || !strings.Contains(out, "[home-path]") {
		t.Errorf("the title was not checked: err %v\n%s", err, out)
	}
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte("no sections"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := p.run("check", "--body-file", body); err == nil || !strings.Contains(out, "[description]") {
		t.Errorf("the description was not checked: err %v\n%s", err, out)
	}

	p.write("b.go", "package a\n\nvar one = 2\n")
	p.git("commit", "-q", "-m", "feat: change one")
	if out, err := p.run("check"); err == nil || !strings.Contains(out, "[file-twice]") || !strings.Contains(err.Error(), "findings") {
		t.Errorf("err %v\n%s", err, out)
	}

	// A new branch shows the rules before the first commit.
	p.git("switch", "-q", "-c", "fresh", "main")
	if out, err := p.run("check"); err != nil || !strings.Contains(out, "commit-count ") || !strings.Contains(out, "no change to check") {
		t.Errorf("an empty branch: err %v\n%s", err, out)
	}
	// One whose files end as they began has commits to judge.
	p.git("commit", "-q", "--allow-empty", "-m", "read /Us"+"ers/someone/x")
	if out, err := p.run("check"); err == nil || !strings.Contains(out, "[home-path]") {
		t.Errorf("a branch with commits and no change: err %v\n%s", err, out)
	}
	if calls := p.file("calls"); calls != "" {
		t.Errorf("the check called gh:\n%s", calls)
	}
}

// The guide names commands that exist, and leaves the limits to pr check.
func TestPRGuide(t *testing.T) {
	cmd := prCmd()
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"guide"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	guide := out.String()
	for _, sub := range prCmd().Commands() {
		if name := "wipnote pr " + sub.Name(); sub.Name() != "guide" && !strings.Contains(guide, name) {
			t.Errorf("the guide does not name %s", name)
		}
	}
	for _, word := range []string{"three passes", "principal review", "git show --remerge-diff", hooksAck} {
		if !strings.Contains(strings.ToLower(guide), strings.ToLower(word)) {
			t.Errorf("the guide does not have %q", word)
		}
	}
	if strings.Contains(guide, "10 commits") {
		t.Error("the guide restates a limit")
	}
}

const hooksAck = "PR_READY_ACK"

// The real hook command judges a commit, in a project with a store and, when
// the person's settings say so, in a folder with none.
func TestHook_JudgesAPullRequestCommand(t *testing.T) {
	p := newPRProject(t)
	t.Setenv("WIPNOTE_PROJECT_DIR", "")
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	if _, _, err := paths.CreateExternalStore(p.code, paths.OriginInit, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	p.write("b.go", "package a\n\nvar one = 2\n")
	commit := "git commit -m 'feat: change one'"
	if out := p.hook(p.code, commit); !strings.Contains(out, "file-twice") || !strings.Contains(out, "--fixup=") {
		t.Errorf("in a project: %s", out)
	}
	if out := p.hook(p.code, hooksAck+"='the owner agreed' "+commit); strings.Contains(out, `"deny"`) || !strings.Contains(out, "the owner agreed") {
		t.Errorf("with a reason: %s", out)
	}

	for command, want := range map[string]string{
		"gh pr create --title T --body B": "wipnote pr open --title <title> --body-file <file>",
		"gh pr ready":                     "wipnote pr ready",
	} {
		if out := p.hook(p.code, command); !strings.Contains(out, `"deny"`) || !strings.Contains(strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(out), want) {
			t.Errorf("%s: %s", command, out)
		}
	}
	if out := p.hook(p.code, "git push origin topic"); strings.Contains(out, `"deny"`) {
		t.Errorf("a push: %s", out)
	}

	plain := filepath.Join(t.TempDir(), "plain")
	p.git("clone", "-q", p.origin, plain)
	t.Chdir(plain)
	p.code = plain
	p.git("switch", "-q", "-c", "topic")
	p.write("b.go", "package a\n")
	p.git("commit", "-q", "-m", "feat: add b")
	p.write("b.go", "package a\n\nvar two = 2\n")
	if out := p.hook(plain, commit); strings.Contains(out, "file-twice") {
		t.Errorf("no store and no setting: %s", out)
	}
	writeUserConfig(t, `{"pr":{"hooks":true}}`)
	if out := p.hook(plain, commit); !strings.Contains(out, "file-twice") {
		t.Errorf("no store, turned on: %s", out)
	}
	if _, err := os.Stat(filepath.Join(plain, ".wipnote")); err == nil {
		t.Error("the hook made a store")
	}
}

func writeUserConfig(t *testing.T, settings string) {
	t.Helper()
	file := paths.UserConfigPath()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
}

// hook runs `wipnote hook pretooluse` for a shell command and returns its answer.
func (p prProject) hook(dir, command string) string {
	p.t.Helper()
	gate, redirect, reply, override := hooks.PRGate, hooks.DelegateRedirect, hooks.DelegateStopReply, hookHarnessOverride
	defer func() {
		hooks.PRGate, hooks.DelegateRedirect, hooks.DelegateStopReply, hookHarnessOverride = gate, redirect, reply, override
	}()
	event, err := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "session_id": "pr-hook", "cwd": dir,
		"tool_name": "Bash", "tool_input": map[string]string{"command": command}})
	if err != nil {
		p.t.Fatal(err)
	}
	out, _, err := captureHookCommand(p.t, event, func() error {
		cmd := hookCmd()
		cmd.SetArgs([]string{"--harness", "claude", "pretooluse"})
		return cmd.Execute()
	})
	if err != nil {
		p.t.Fatal(err)
	}
	return out
}

// Without --base the commands compare with origin's default branch.
func TestPRCommands_TheDefaultBranch(t *testing.T) {
	p := newPRProject(t)
	p.git("push", "-q", "origin", "main:trunk")
	p.git("--git-dir="+p.origin, "symbolic-ref", "HEAD", "refs/heads/trunk")
	p.git("push", "-q", "origin", ":main")
	p.git("fetch", "-q", "--prune", "origin")
	for _, args := range [][]string{{"check"}, {"ready"}} {
		if out, err := p.run(args...); err == nil || !strings.Contains(err.Error(), "origin's default branch") {
			t.Errorf("%v with no default branch: err %v\n%s", args, err, out)
		}
	}
	p.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if out, err := p.run("check"); err != nil || !strings.Contains(out, "against origin/trunk") {
		t.Errorf("check: err %v\n%s", err, out)
	}
	if out, err := p.open("Fine." + merge); err != nil || !strings.Contains(p.file("calls"), "--base=trunk") {
		t.Errorf("open: err %v\n%s", err, out)
	}
	if out, err := p.ready(); err != nil {
		t.Errorf("ready: err %v\n%s", err, out)
	}
}

// One decision: what the hook refuses in a commit, pr check finds after it.
func TestHook_AgreesWithPRCheckOnAnItemID(t *testing.T) {
	for name, settings := range map[string]string{"ids kept out": `{}`, "ids allowed in git": `{"git":{"itemIds":true}}`, "rule off": `{"pr":{"off":["item-id"]}}`} {
		t.Run(name, func(t *testing.T) {
			p := newPRProject(t)
			t.Setenv("WIPNOTE_PROJECT_DIR", "")
			t.Setenv("CLAUDE_PROJECT_DIR", "")
			if _, _, err := paths.CreateExternalStore(p.code, paths.OriginInit, func(string) error { return nil }); err != nil {
				t.Fatal(err)
			}
			writeUserConfig(t, settings)
			p.write("id.go", "package a\n\n// feat-11111111 asked for it.\n")
			refused := strings.Contains(p.hook(p.code, "git commit -m 'feat: add an id'"), "[item-id]")
			p.git("commit", "-q", "-m", "feat: add an id")
			out, _ := p.run("check")
			if found := strings.Contains(out, "[item-id]"); found != refused || refused != (name != "rule off") {
				t.Errorf("the hook refuses: %v, pr check finds: %v\n%s", refused, found, out)
			}
		})
	}
}

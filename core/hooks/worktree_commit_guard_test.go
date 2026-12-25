package hooks

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/agent"
)

// TestCheckSubagentCommitGuard_SubagentOnMain verifies that a sub-agent session
// is blocked from committing on main/master, while an orchestrator (no parent)
// is always allowed.
func TestCheckSubagentCommitGuard_SubagentOnMain(t *testing.T) {
	// Sub-agent (has parent) on main → must be blocked.
	t.Run("subagent_on_main_is_blocked", func(t *testing.T) {
		tmpDir := t.TempDir()
		if err := initTestGitRepoOnBranch(t, tmpDir, "main"); err != nil {
			t.Skipf("cannot init git repo: %v", err)
		}
		commitEvent := &CloudEvent{
			ToolName:  "Bash",
			SessionID: "sub-sess-abc12345",
			CWD:       tmpDir,
			ToolInput: map[string]any{
				"command": "git commit -m \"test commit\"",
			},
		}
		reason := checkSubagentCommitGuard(commitEvent, "parent-sess-xyz", tmpDir)
		if reason == "" {
			t.Fatal("expected sub-agent commit on main to be blocked, but it was allowed")
		}
		if !strings.Contains(reason, "blocked") {
			t.Errorf("expected 'blocked' in reason, got: %q", reason)
		}
		if !strings.Contains(reason, "main") {
			t.Errorf("expected branch 'main' in reason, got: %q", reason)
		}
	})

	// Orchestrator (no parent) on main → must be allowed.
	t.Run("orchestrator_on_main_is_allowed", func(t *testing.T) {
		tmpDir := t.TempDir()
		if err := initTestGitRepoOnBranch(t, tmpDir, "main"); err != nil {
			t.Skipf("cannot init git repo: %v", err)
		}
		commitEvent := &CloudEvent{
			ToolName:  "Bash",
			SessionID: "sub-sess-abc12345",
			CWD:       tmpDir,
			ToolInput: map[string]any{
				"command": "git commit -m \"test commit\"",
			},
		}
		reason := checkSubagentCommitGuard(commitEvent, "", tmpDir)
		if reason != "" {
			t.Errorf("expected orchestrator commit on main to be allowed, got: %q", reason)
		}
	})

	// Sub-agent with WIPNOTE_AGENT_BRANCH=1 → escape hatch, allowed.
	t.Run("subagent_with_agent_branch_env_is_allowed", func(t *testing.T) {
		tmpDir := t.TempDir()
		if err := initTestGitRepoOnBranch(t, tmpDir, "main"); err != nil {
			t.Skipf("cannot init git repo: %v", err)
		}
		commitEvent := &CloudEvent{
			ToolName:  "Bash",
			SessionID: "sub-sess-abc12345",
			CWD:       tmpDir,
			ToolInput: map[string]any{
				"command": "git commit -m \"test commit\"",
			},
		}
		t.Setenv("WIPNOTE_AGENT_BRANCH", "1")
		reason := checkSubagentCommitGuard(commitEvent, "parent-sess-xyz", tmpDir)
		if reason != "" {
			t.Errorf("expected WIPNOTE_AGENT_BRANCH=1 to allow commit, got: %q", reason)
		}
	})

	// Sub-agent on any branch but main/master → allowed.
	t.Run("subagent_on_agent_branch_is_allowed", func(t *testing.T) {
		tmpDir := t.TempDir()
		if err := initTestGitRepoOnBranch(t, tmpDir, "worktree-agent-feat-123"); err != nil {
			t.Skipf("cannot init git repo: %v", err)
		}
		agentBranchEvent := &CloudEvent{
			ToolName:  "Bash",
			SessionID: "sub-sess-abc12345",
			CWD:       tmpDir,
			ToolInput: map[string]any{
				"command": "git commit -m \"test\"",
			},
		}
		reason := checkSubagentCommitGuard(agentBranchEvent, "parent-sess-xyz", tmpDir)
		if reason != "" {
			t.Errorf("expected a branch other than main/master to allow commit, got: %q", reason)
		}
	})

	// Gemini run_shell_command → should be blocked (cross-harness coverage).
	t.Run("gemini_run_shell_command_is_blocked", func(t *testing.T) {
		tmpDir := t.TempDir()
		if err := initTestGitRepoOnBranch(t, tmpDir, "main"); err != nil {
			t.Skipf("cannot init git repo: %v", err)
		}
		commitEvent := &CloudEvent{
			ToolName:  "run_shell_command",
			SessionID: "sub-sess-abc12345",
			CWD:       tmpDir,
			ToolInput: map[string]any{
				"command": "git commit -m \"test commit\"",
			},
		}
		reason := checkSubagentCommitGuard(commitEvent, "parent-sess-xyz", tmpDir)
		if reason == "" {
			t.Fatal("expected sub-agent commit via run_shell_command on main to be blocked, but it was allowed")
		}
		if !strings.Contains(reason, "blocked") {
			t.Errorf("expected 'blocked' in reason, got: %q", reason)
		}
	})

	// Antigravity run_command → should be blocked (cross-harness coverage).
	t.Run("antigravity_run_command_is_blocked", func(t *testing.T) {
		tmpDir := t.TempDir()
		if err := initTestGitRepoOnBranch(t, tmpDir, "main"); err != nil {
			t.Skipf("cannot init git repo: %v", err)
		}
		commitEvent := &CloudEvent{
			ToolName:  "run_command",
			SessionID: "sub-sess-abc12345",
			CWD:       tmpDir,
			ToolInput: map[string]any{
				"command": "git commit -m \"test commit\"",
			},
		}
		reason := checkSubagentCommitGuard(commitEvent, "parent-sess-xyz", tmpDir)
		if reason == "" {
			t.Fatal("expected sub-agent commit via run_command on main to be blocked, but it was allowed")
		}
		if !strings.Contains(reason, "blocked") {
			t.Errorf("expected 'blocked' in reason, got: %q", reason)
		}
	})

	// Codex exec_command with "cmd" key → should be blocked (cross-harness coverage).
	t.Run("codex_exec_command_is_blocked", func(t *testing.T) {
		tmpDir := t.TempDir()
		if err := initTestGitRepoOnBranch(t, tmpDir, "main"); err != nil {
			t.Skipf("cannot init git repo: %v", err)
		}
		commitEvent := &CloudEvent{
			ToolName:  "exec_command",
			SessionID: "sub-sess-abc12345",
			CWD:       tmpDir,
			ToolInput: map[string]any{
				"cmd": "git commit -m \"test commit\"",
			},
		}
		reason := checkSubagentCommitGuard(commitEvent, "parent-sess-xyz", tmpDir)
		if reason == "" {
			t.Fatal("expected sub-agent commit via exec_command on main to be blocked, but it was allowed")
		}
		if !strings.Contains(reason, "blocked") {
			t.Errorf("expected 'blocked' in reason, got: %q", reason)
		}
	})

	// Codex functions.exec_command with "cmd" key → should be blocked (cross-harness coverage).
	t.Run("codex_functions_exec_command_is_blocked", func(t *testing.T) {
		tmpDir := t.TempDir()
		if err := initTestGitRepoOnBranch(t, tmpDir, "main"); err != nil {
			t.Skipf("cannot init git repo: %v", err)
		}
		commitEvent := &CloudEvent{
			ToolName:  "functions.exec_command",
			SessionID: "sub-sess-abc12345",
			CWD:       tmpDir,
			ToolInput: map[string]any{
				"cmd": "git commit -m \"test commit\"",
			},
		}
		reason := checkSubagentCommitGuard(commitEvent, "parent-sess-xyz", tmpDir)
		if reason == "" {
			t.Fatal("expected sub-agent commit via functions.exec_command on main to be blocked, but it was allowed")
		}
		if !strings.Contains(reason, "blocked") {
			t.Errorf("expected 'blocked' in reason, got: %q", reason)
		}
	})

	// Non-shell tool → always allowed.
	t.Run("non_shell_tool_is_allowed", func(t *testing.T) {
		tmpDir := t.TempDir()
		if err := initTestGitRepoOnBranch(t, tmpDir, "main"); err != nil {
			t.Skipf("cannot init git repo: %v", err)
		}
		writeEvent := &CloudEvent{
			ToolName:  "Write",
			SessionID: "sub-sess-abc12345",
			CWD:       tmpDir,
			ToolInput: map[string]any{
				"file_path": "/tmp/foo.go",
				"content":   "package main",
			},
		}
		reason := checkSubagentCommitGuard(writeEvent, "parent-sess-xyz", tmpDir)
		if reason != "" {
			t.Errorf("expected non-shell tool to be allowed, got: %q", reason)
		}
	})

	// Bash but not a commit command → allowed.
	t.Run("non_commit_bash_is_allowed", func(t *testing.T) {
		tmpDir := t.TempDir()
		if err := initTestGitRepoOnBranch(t, tmpDir, "main"); err != nil {
			t.Skipf("cannot init git repo: %v", err)
		}
		lsEvent := &CloudEvent{
			ToolName:  "Bash",
			SessionID: "sub-sess-abc12345",
			CWD:       tmpDir,
			ToolInput: map[string]any{
				"command": "git status",
			},
		}
		reason := checkSubagentCommitGuard(lsEvent, "parent-sess-xyz", tmpDir)
		if reason != "" {
			t.Errorf("expected non-commit Bash to be allowed, got: %q", reason)
		}
	})
}

// commitGuardRepos is a repository on main, a linked worktree of it on a
// feature branch, and an unrelated repository on main.
type commitGuardRepos struct {
	main, feature, other string
}

func newCommitGuardRepos(t *testing.T) commitGuardRepos {
	t.Helper()
	r := commitGuardRepos{main: initMainRepo(t), other: initMainRepo(t)}
	r.feature = filepath.Join(t.TempDir(), "wt")
	if out, err := exec.Command("git", "-C", r.main, "worktree", "add", "-q", "-b", "feature", r.feature).CombinedOutput(); err != nil {
		t.Fatalf("git worktree add: %v\n%s", err, out)
	}
	git := func(args ...string) {
		t.Helper()
		args = append([]string{"-C", r.main, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	// gone.txt is tracked and deleted, and docs is a folder and a branch.
	if err := os.MkdirAll(filepath.Join(r.main, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"gone.txt", "docs/a.md"} {
		if err := os.WriteFile(filepath.Join(r.main, name), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "gone.txt", "docs/a.md")
	git("commit", "-q", "-m", "files")
	if err := os.Remove(filepath.Join(r.main, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	for _, branch := range []string{"feature2", "feature3", "docs"} {
		git("branch", branch)
	}
	return r
}

// expand replaces MAIN, FEATURE and OTHER with the repositories' folders.
func (r commitGuardRepos) expand(cmd string) string {
	return strings.NewReplacer("MAIN", r.main, "FEATURE", r.feature, "OTHER", r.other).Replace(cmd)
}

func (r commitGuardRepos) check(t *testing.T, cwd, cmd string) string {
	t.Helper()
	return checkSubagentCommitGuard(&CloudEvent{ToolName: "Bash", SessionID: "sub-session", CWD: r.expand(cwd),
		ToolInput: map[string]any{"command": r.expand(cmd)}}, "parent-session", r.main)
}

// A subagent rarely types a bare `git commit`: it stages first, or names the
// folder. The guard once matched only a command that begins with "git commit",
// so every one of these landed on main (bug-2e5081b4).
func TestSubagentCommitGuard_BlocksCommitThatLandsOnMain(t *testing.T) {
	t.Setenv("WIPNOTE_AGENT_BRANCH", "")
	r := newCommitGuardRepos(t)
	cases := []struct{ name, cwd, cmd string }{
		{"bare", "MAIN", `git commit -m x`},
		{"after add", "MAIN", `git add a.go && git commit -m x`},
		{"on its own line", "MAIN", "git add a.go\ngit commit -m x"},
		{"after a semicolon", "MAIN", `git status; git commit -m x`},
		{"heredoc message", "MAIN", "git add a.go && git commit -m \"$(cat <<'EOF'\nfix: it's done\n\ncd FEATURE && git switch feature\nEOF\n)\""},
		{"env prefix", "MAIN", `GIT_EDITOR=true git commit --amend`},
		{"config option", "MAIN", `git -c user.name=x commit -m x`},
		{"command git", "MAIN", `command git commit -m x`},
		{"-C main from the worktree", "FEATURE", `git -C MAIN commit -m x`},
		{"cd main from the worktree", "FEATURE", `cd MAIN && git add a.go && git commit -m x`},
		{"subshell in main", "FEATURE", `(cd MAIN && git commit -m x)`},
		{"cd ended with its subshell", "MAIN", `(cd FEATURE && go test ./...) && git commit -m x`},
		{"switch back to main", "FEATURE", `cd MAIN && git switch feature2 && git switch main && git commit -m x`},
		{"restored a file first", "MAIN", `git checkout -- a.go && git commit -m x`},
		{"restored a file without --", "MAIN", `git checkout seed.txt && git commit -m x`},
		{"restored a deleted file", "MAIN", `git checkout gone.txt && git commit -m x`},
		{"restored the folder", "MAIN", `git checkout . && git commit -m x`},
		{"checkout HEAD", "MAIN", `git checkout HEAD && git commit -m x`},
		{"env wrapper", "MAIN", `env GIT_EDITOR=true git commit --amend`},
		{"switched away and back", "MAIN", `git switch -c fix && git switch - && git commit -m x`},
		{"switch to main with -", "FEATURE", `cd MAIN && git checkout feature3 && git checkout - && git commit -m x`},
		{"popd back to main", "MAIN", `pushd FEATURE && popd && git commit -m x`},
		{"cd with --", "FEATURE", `cd -- MAIN && git commit -m x`},
		{"cd with a flag", "FEATURE", `cd -P MAIN && git commit -m x`},
		{"redirected subshell", "MAIN", `(cd FEATURE && go test ./...) >/dev/null 2>&1 && git commit -m x`},
		{"piped subshell", "MAIN", "(cd FEATURE && go test ./...) 2>&1 | tail -3\ngit commit -m x"},
		{"nested subshells", "MAIN", `((cd FEATURE && ls); git commit -m x)`},
		{"-C main from another repository", "OTHER", `git -C MAIN commit -m x`},
		{"new branch in the other folder", "MAIN", `git -C FEATURE checkout -b feature4 && git commit -m x`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if reason := r.check(t, c.cwd, c.cmd); !strings.Contains(reason, "branch=main") {
				t.Errorf("commit lands on main but was allowed: %q (reason %q)", c.cmd, reason)
			}
		})
	}
}

func TestSubagentCommitGuard_AllowsCommitElsewhereAndText(t *testing.T) {
	t.Setenv("WIPNOTE_AGENT_BRANCH", "")
	r := newCommitGuardRepos(t)
	cases := []struct{ name, cwd, cmd string }{
		{"in the worktree", "FEATURE", `git add a.go && git commit -m x`},
		{"-C the worktree from main", "MAIN", `git -C FEATURE add a.go && git -C FEATURE commit -m x`},
		{"cd the worktree from main", "MAIN", `cd FEATURE && git add a.go && git commit -m x`},
		{"builtin cd", "MAIN", `builtin cd FEATURE; git add a.go && git commit -m x`},
		{"command cd", "MAIN", `command cd FEATURE && git commit -m x`},
		{"pushd", "MAIN", `pushd FEATURE >/dev/null && git commit -m x`},
		{"subshell in the worktree", "MAIN", `(cd FEATURE && git commit -m x)`},
		{"the remedy the guard prints", "MAIN", `git checkout -b worktree-agent-x && git commit -m x`},
		{"switch -c first", "MAIN", `git switch -c feature4 && git add a.go && git commit -m x`},
		{"existing branch first", "MAIN", `git checkout feature3 && git commit -m x`},
		{"switch --create=", "MAIN", `git switch --create=fix && git commit -m x`},
		{"attached -b", "MAIN", `git checkout -bfix && git commit -m x`},
		{"branch named like a folder", "MAIN", `git switch docs && git commit -m x`},
		{"dry run", "MAIN", `git commit --dry-run`},
		{"detached at main", "MAIN", `git switch --detach main && git commit -m x`},
		{"parenthesis in a message", "FEATURE", `echo "a) b" && git commit -m "fix (x)" && git commit -m ":)"`},
		{"command substitution", "MAIN", `(cd FEATURE && echo $(date) && git commit -m x)`},
		{"attached --git-dir", "MAIN", `git --git-dir=OTHER/.git --work-tree=OTHER commit -m x`},
		{"session standing in another repository", "OTHER", `git commit -m x`},
		{"popd back to the worktree", "FEATURE", `pushd MAIN && git status && popd && git commit -m x`},
		{"folder in a variable", "MAIN", `W=FEATURE; cd "$W" && git commit -m x`},
		{"-C a variable", "MAIN", `W=FEATURE; git -C $W commit -m x`},
		{"folder from a command", "MAIN", `cd "$(mktemp -d)" && git init -q && git commit -m x`},
		{"another repository", "MAIN", `cd OTHER && git commit -m x`},
		{"folder that does not exist yet", "MAIN", `mkdir -p MAIN-new && cd MAIN-new && git init -q && git commit -m x`},
		{"text in quotes", "MAIN", `echo "git add a; git commit -m x"`},
		{"text in a heredoc", "MAIN", "cat > n.md <<'EOF'\ngit commit -m x\nEOF"},
		{"wipnote with prose", "MAIN", `wipnote bug create "guard: git add && git commit passes"`},
		{"commit-tree", "MAIN", `git add a.go && git commit-tree HEAD^{tree}`},
		{"commit-graph", "MAIN", `git commit-graph write`},
		{"log about commits", "MAIN", `git log --grep "git commit" | head`},
		{"wipnote commit queue", "MAIN", `wipnote commit-queue flush`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if reason := r.check(t, c.cwd, c.cmd); reason != "" {
				t.Errorf("wrongly blocked %q: %s", c.cmd, reason)
			}
		})
	}
}

// The whole hook, with the parent taken from session-families.json: a chained
// commit is blocked for the subagent and stays open to the orchestrator.
func TestPreToolUse_SubagentChainedCommitOnMain(t *testing.T) {
	clearNestedEnv(t)
	t.Setenv("WIPNOTE_NO_AUTO_WRITER", "1")
	t.Setenv("WIPNOTE_AGENT_BRANCH", "")
	const root, child = "019ee380-abcd-7000-8000-0000000088c0", "019ee380-abcd-7000-8000-0000000088c1"
	projectDir := initMainRepo(t)
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv("WIPNOTE_PROJECT_DIR", projectDir)
	if err := agent.RegisterSessionFamily(projectDir, child, root); err != nil {
		t.Fatal(err)
	}
	blocked := func(sessionID, agentID string) bool {
		t.Helper()
		res, err := PreToolUse(&CloudEvent{SessionID: sessionID, AgentID: agentID, CWD: projectDir, ToolName: "Bash",
			ToolInput: map[string]any{"command": `git add seed.txt && git commit -m "agent work"`}})
		if err != nil {
			t.Fatal(err)
		}
		return res != nil && res.Decision == "block" && strings.Contains(res.Reason, "Sub-agent git commit blocked")
	}
	if !blocked(child, "worktree-coder-1") {
		t.Error("a subagent with its own session committed on main")
	}
	if !blocked(root, "worktree-coder-1") {
		t.Error("a subagent sharing the orchestrator's session committed on main")
	}
	if blocked(root, "claude-code") {
		t.Error("the orchestrator was blocked as a subagent")
	}
}

// initTestGitRepoOnBranch initialises a minimal git repo in dir on the given branch.
func initTestGitRepoOnBranch(t *testing.T, dir, branch string) error {
	t.Helper()
	run := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run("init"); err != nil {
		return fmt.Errorf("git init: %v\n%s", err, out)
	}
	if out, err := run("config", "user.email", "test@test.com"); err != nil {
		return fmt.Errorf("git config email: %v\n%s", err, out)
	}
	if out, err := run("config", "user.name", "Test"); err != nil {
		return fmt.Errorf("git config name: %v\n%s", err, out)
	}
	// Write a file and commit so HEAD exists before branch rename.
	if err := os.WriteFile(dir+"/README", []byte("test"), 0o644); err != nil {
		return fmt.Errorf("write README: %v", err)
	}
	if out, err := run("add", "."); err != nil {
		return fmt.Errorf("git add: %v\n%s", err, out)
	}
	if out, err := run("commit", "-m", "init"); err != nil {
		return fmt.Errorf("git commit: %v\n%s", err, out)
	}
	// Rename current branch to the target branch.
	if out, err := run("branch", "-m", branch); err != nil {
		return fmt.Errorf("git branch -m: %v\n%s", err, out)
	}
	return nil
}

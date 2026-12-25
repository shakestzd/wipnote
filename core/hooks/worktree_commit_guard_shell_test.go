package hooks

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// How the commit guard reads the shell: background lists, substitutions,
// comments and line continuations. The folder and branch rules are tested in
// worktree_commit_guard_test.go.

func TestSubagentCommitGuard_ShellFormsThatLandOnMain(t *testing.T) {
	t.Setenv("WIPNOTE_AGENT_BRANCH", "")
	r := newCommitGuardRepos(t)
	cases := []struct{ name, cwd, cmd string }{
		{"after a switch with a comment", "FEATURE", "git switch main # return to integration\ngit commit -m x"},
		{"comment ending in a backslash", "MAIN", "git status # see C:\\\ngit commit -m x"},
		{"after line continuation", "MAIN", "git add a && \\\n git commit -m x"},
		{"after comment with quotes", "MAIN", "# don't \"worry\"\ngit add a\ngit commit -m x"},
		{"in substitution after comment", "MAIN", "echo $(# don't worry\ngit commit -m x)"},
		{"backgrounded cd stays on main", "MAIN", `cd FEATURE & git commit -m x`},
		{"backgrounded and-list stays on main", "MAIN", `cd FEATURE && ls & git commit -m x`},
		{"backgrounded switch stays on main", "MAIN", `git switch -c fix && ls & git commit -m x`},
		{"substitution on main", "MAIN", `echo $(git commit -m x)`},
		{"substitution changes to main", "FEATURE", `echo $(cd MAIN && git commit -m x)`},
		{"quoted substitution on main", "MAIN", `echo "$(git commit -m x)"`},
		{"quoted substitution changes to main", "FEATURE", `echo "$(cd MAIN && git commit -m x)"`},
		{"assigned substitution on main", "MAIN", `OUT=$(git commit -m x); echo $OUT`},
		{"assigned substitution after cd to main", "FEATURE", `cd MAIN && OUT=$(git commit -m x)`},
		{"backtick substitution on main", "MAIN", "OUT=`git commit -m x`"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if reason := r.check(t, c.cwd, c.cmd); !strings.Contains(reason, "branch=main") {
				t.Errorf("commit lands on main but was allowed: %q (reason %q)", c.cmd, reason)
			}
		})
	}
}

func TestSubagentCommitGuard_ShellFormsThatLandElsewhere(t *testing.T) {
	t.Setenv("WIPNOTE_AGENT_BRANCH", "")
	r := newCommitGuardRepos(t)
	cases := []struct{ name, cwd, cmd string }{
		{"hash inside word", "MAIN", "cd FEATURE && echo a#b\ngit commit -m x"},
		{"after a switch with a comment", "MAIN", "git switch feature3 # continue work on (the) feature branch\ngit commit -m x"},
		{"comment in a substitution", "MAIN", "OUT=\"$(cd FEATURE # don't stay\ngit commit -m x)\""},
		{"comment after cd", "MAIN", "cd FEATURE # don't\ngit commit -m x"},
		{"hash in commit message", "FEATURE", `git commit -m '#1 fix'`},
		{"escaped quotes in a message", "FEATURE", `git commit -m "say \"a\" & cd MAIN; git commit -m y"`},
		{"odd escape count in a message", "FEATURE", `git commit -m "say \\\"a\\\" & cd MAIN; git commit -m y"`},
		{"assigned substitution after cd", "MAIN", `cd FEATURE && OUT=$(git commit -m x)`},
		{"piped substitution after cd", "MAIN", `cd FEATURE && echo "$(git commit -m x 2>&1 | tail -3)"`},
		{"substitution branch name", "MAIN", `git switch -c $(echo fix) && git commit -m x`},
		{"assigned substitution after checkout", "MAIN", `git checkout -b fix && OUT=$(git commit -m x)`},
		{"backtick substitution after cd", "MAIN", "cd FEATURE && OUT=`git commit -m x`"},
		{"substitution changes worktree", "MAIN", `echo $(cd FEATURE && git commit -m x)`},
		{"assigned substitution changes worktree", "MAIN", `OUT=$(cd FEATURE && git commit -m x); echo $OUT`},
		{"quoted substitution changes worktree", "MAIN", `echo "$(cd FEATURE && git commit -m x)"`},
		{"quoted assigned substitution changes worktree", "MAIN", `OUT="$(cd FEATURE && git commit -m x)"; echo "$OUT"`},
		{"redirected cd changes worktree", "MAIN", `cd FEATURE &>out && git commit -m x`},
		{"fd redirected cd changes worktree", "MAIN", `cd FEATURE >&2 && git commit -m x`},
		{"stderr redirected cd changes worktree", "MAIN", `cd FEATURE 2>&1 && git commit -m x`},
		{"heredoc substitution in message", "FEATURE", "git commit -m \"$(cat <<'EOF'\ncd MAIN && git commit -m nope\nEOF\n)\""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if reason := r.check(t, c.cwd, c.cmd); reason != "" {
				t.Errorf("wrongly blocked %q: %s", c.cmd, reason)
			}
		})
	}
}

func TestSubagentCommitGuard_PreviousBranchOperand(t *testing.T) {
	t.Setenv("WIPNOTE_AGENT_BRANCH", "")
	r := newCommitGuardRepos(t)
	if out, err := exec.Command("git", "-C", r.main, "switch", "feature2").CombinedOutput(); err != nil {
		t.Fatalf("git switch feature2: %v\n%s", err, out)
	}
	for _, cmd := range []string{
		`git switch - && git commit -m x`,
		`git checkout - && git commit -m x`,
		`git switch @{-1} && git commit -m x`,
		`git checkout @{-1} && git commit -m x`,
	} {
		t.Run(cmd, func(t *testing.T) {
			if reason := r.check(t, "MAIN", cmd); !strings.Contains(reason, "branch=main") {
				t.Errorf("commit on previous branch was allowed: %q (reason %q)", cmd, reason)
			}
		})
	}
}

func TestSubagentCommitGuard_LargeCommandStaysFast(t *testing.T) {
	t.Setenv("WIPNOTE_AGENT_BRANCH", "")
	r := newCommitGuardRepos(t)
	t.Run("commits", func(t *testing.T) {
		start := time.Now()
		if reason := r.check(t, "FEATURE", strings.Repeat("git commit -m x;", 2000)); reason != "" {
			t.Fatal(reason)
		}
		if elapsed := time.Since(start); elapsed >= 2*time.Second {
			t.Errorf("2000 commits took %v", elapsed)
		}
	})
	t.Run("substitutions", func(t *testing.T) {
		start := time.Now()
		splitCommitShellSegments(strings.Repeat("echo $(true) commit;", 20000))
		if elapsed := time.Since(start); elapsed >= 2*time.Second {
			t.Errorf("20000 substitutions took %v", elapsed)
		}
	})
}

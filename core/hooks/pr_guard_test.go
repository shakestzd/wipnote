package hooks

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// stubPRGate installs a gate for one test and returns the calls it got.
func stubPRGate(t *testing.T, verdict PRVerdict) *[]PRCall {
	t.Helper()
	calls := &[]PRCall{}
	prev := PRGate
	PRGate = func(_ context.Context, call PRCall) PRVerdict {
		*calls = append(*calls, call)
		return verdict
	}
	t.Cleanup(func() { PRGate = prev })
	return calls
}

func text(s string) *string { return &s }

// TestPRCalls is one table of shell lines and what the gate is asked.
// wipnote:size-ok: one flat table; splitting it would hide which command reads as what.
func TestPRCalls(t *testing.T) {
	repo, _ := quietProject(t)
	t.Setenv("GH_REPO", "")
	t.Setenv("GH_HOST", "")
	for _, dir := range []string{"sub", "other"} {
		if err := os.Mkdir(filepath.Join(repo, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "body.md"), []byte("the body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const later = "git commit comes before it in the line. Commit in a call of its own to have it checked."
	commit := func(c PRCommit) PRCall { return PRCall{Action: PRActionCommit, Dir: repo, Commit: c} }
	open := func(named string) PRCall { return PRCall{Action: PRActionOpen, Dir: repo, Repo: named} }
	ready := func(named string) PRCall { return PRCall{Action: PRActionReady, Dir: repo, Repo: named} }
	heredoc := func(delim, body string) string { return "\"$(cat <<" + delim + "\n" + body + "\nEOF\n)\"" }
	for _, tc := range []struct {
		line string
		want []PRCall
	}{
		{"git status && git log -p && go test ./...", nil},
		{"echo 'git commit -m x; gh pr create'", nil},
		{"git push; git push origin topic; gh pr view; gh pr edit 7 --title x", nil},
		{"git commit -m 'feat: a' -m b", []PRCall{commit(PRCommit{Message: text("feat: a\n\nb")})}},
		{"git commit -m " + heredoc("'EOF'", "feat: a\n\nIt's 1) $done"), []PRCall{commit(PRCommit{Message: text("feat: a\n\nIt's 1) $done")})}},
		{"git commit -m " + heredoc("EOF", "feat: a"), []PRCall{commit(PRCommit{Message: text("feat: a")})}},
		{"git commit -m " + heredoc("EOF", "feat: $WHAT"), []PRCall{commit(PRCommit{})}},
		{"git commit -F - <<'EOF'\nfeat: a\nEOF", []PRCall{commit(PRCommit{Message: text("feat: a")})}},
		{"git commit -F - <<EOF\nfeat: `date`\nEOF", []PRCall{commit(PRCommit{})}},
		{"cat body.md | git commit -F -", []PRCall{commit(PRCommit{})}},
		{"git commit -F body.md", []PRCall{commit(PRCommit{Message: text("the body")})}},
		{"echo x > body.md && git commit -F body.md", []PRCall{commit(PRCommit{})}}, // the file is not written yet
		{"git commit -F later.md", []PRCall{commit(PRCommit{})}},
		{`git commit -m "$(make message)"`, []PRCall{commit(PRCommit{})}},
		{`git commit -m "$MSG"`, []PRCall{commit(PRCommit{})}},
		{`git commit -m "feat: ${WHAT}"`, []PRCall{commit(PRCommit{})}},
		{`git commit --message=feat:$WHAT`, []PRCall{commit(PRCommit{})}},
		{`git commit -m $'feat: a\n\nb'`, []PRCall{commit(PRCommit{})}},
		{`git commit -m 'feat: $x' -m "5\$ and $ 5"`, []PRCall{commit(PRCommit{Message: text("feat: $x\n\n5$ and $ 5")})}},
		{"git commit -am x --amend", []PRCall{commit(PRCommit{Message: text("x"), All: true, Amend: true})}},
		{"git commit --amend --only -m x", []PRCall{commit(PRCommit{Message: text("x"), Only: true, Amend: true})}},
		{"git commit --amend --no-edit", []PRCall{commit(PRCommit{Message: text(""), Amend: true})}},
		{`git commit --amend -m "$MSG"`, []PRCall{commit(PRCommit{Amend: true})}},
		{"git commit --amend -C main", []PRCall{commit(PRCommit{Amend: true})}},
		{"git commit --amend", []PRCall{commit(PRCommit{Amend: true})}}, // an editor can change the message
		{"git commit -F body.md -e; git commit -m x --edit; git commit -m x --cleanup=strip", []PRCall{
			commit(PRCommit{}), commit(PRCommit{Unknown: later}), commit(PRCommit{Unknown: later})}},
		{"git --help commit -m x; git -h commit; git --version commit", nil},
		{"git commit --fixup=abc -i a.go", []PRCall{commit(PRCommit{Squash: true, Include: true, Paths: []string{"a.go"}})}},
		{"git commit --dry-run -m x; git commit --help", nil},
		{"git add -A a.go && git commit -m x", []PRCall{commit(PRCommit{Message: text("x"), Adds: []PRAdd{{Dir: repo, Args: []string{"-A", "--", "a.go"}}}})}},
		{"git add -N a.go; git commit -m x", []PRCall{commit(PRCommit{Message: text("x"), Adds: []PRAdd{{Dir: repo, Args: []string{"-N", "--", "a.go"}}}})}},
		{"cd sub; git commit -m x", []PRCall{{Action: PRActionCommit, Dir: filepath.Join(repo, "sub"), Commit: PRCommit{Message: text("x")}}}},
		{"gh pr create -t T -b B", []PRCall{open("")}},
		{"gh pr new --web; bash -c 'gh pr create'", []PRCall{open(""), open("")}},
		{"gh pr create -R o/r -t T; gh -R o/r pr create; gh pr --repo=o/r create", []PRCall{open("o/r"), open("o/r"), open("o/r")}},
		{"GH_REPO=o/r gh pr create", []PRCall{open("o/r")}},
		{"gh pr create --dry-run; gh pr create --help", nil},
		{"gh pr create --dry-run=false; gh pr create --dry-run=true", []PRCall{open("")}},
		{"gh pr create -H other -B next", []PRCall{{Action: PRActionOpen, Dir: repo, Head: "other", Base: "next"}}},
		{"gh pr create --head=me:other", []PRCall{{Action: PRActionOpen, Dir: repo, Head: "me:other"}}},
		{"GH_HOST=h.test gh pr create", []PRCall{{Action: PRActionOpen, Dir: repo, Host: "h.test"}}},
		{"gh pr ready; gh pr ready topic", []PRCall{ready(""), {Action: PRActionReady, Dir: repo, Head: "topic"}}},
		{"gh pr ready --undo=false; gh pr ready --undo=true; gh pr ready --undo=$X", []PRCall{ready("")}},
		{"gh pr ready 7 --repo o/r; gh pr ready 8 --undo", []PRCall{{Action: PRActionReady, Dir: repo, Repo: "o/r", Head: "7"}}},
		{"gh pr ready https://github.com/o/r/pull/7", []PRCall{{Action: PRActionReady, Dir: repo, Repo: "https://github.com/o/r", Head: "https://github.com/o/r/pull/7"}}},
		{"gh api repos/o/r/pulls -f title=T", nil},
	} {
		calls := stubPRGate(t, PRVerdict{})
		checkPRGuard(shellEvent(repo, tc.line))
		if len(*calls)+len(tc.want) > 0 && !reflect.DeepEqual(*calls, tc.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.line, *calls, tc.want)
		}
	}
}

// The check stages an earlier add. It simulates nothing else, and says so.
func TestPRCalls_ACommitThatItCannotTell(t *testing.T) {
	repo, _ := quietProject(t)
	for line, want := range map[string][]string{
		"git commit -m a && git commit -m b; git commit -m c":        {"", "git commit comes before", "git commit comes before"},
		"git commit -m a && git add b.go && git commit -m b":         {"", "git commit comes before"},
		"git reset --soft HEAD~2 && git commit -m a":                 {"git reset comes before"},
		"git add a.go && git commit -m a":                            {""},
		"git commit -m a --pathspec-from-file=list":                  {"--pathspec-from-file"},
		"git commit -m a --pathspec-from-file list":                  {"--pathspec-from-file"},
		"git add --pathspec-from-file=- < list && git commit -m a":   {"--pathspec-from-file"},
		"git add -p && git commit -m a":                              {"git add -p"},
		"git add *.go && git commit -m a":                            {"The shell expands a path of git add"},
		"git commit -m a -- lib/?.go":                                {"The shell expands a path of git commit"},
		"git commit -m a -- lib/{a,b}.go":                            {"The shell expands"},
		`git commit -m a -- "$FILE"`:                                 {"The shell expands"},
		`git add '*.go' && git commit -m a -- '*.go' "x[1]" \*`:      {""},
		"git add --refresh . && git commit -m a":                     {"git add --refresh"},
		"git -C. commit -m a":                                        {"another checkout"},
		"git --git-dir=x commit -m a":                                {"another checkout"},
		"git --work-tree x commit -m a":                              {"another checkout"},
		"GIT_INDEX_FILE=x git commit -m a":                           {"another checkout"},
		"git --git-dir x add a.go && git commit -m a":                {"another checkout"},
		"git commit --patch -m a":                                    {"git commit asks"},
		"if true; then cd missing; fi; git commit -m a; git push -q": {""},
	} {
		calls := stubPRGate(t, PRVerdict{})
		checkPRGuard(shellEvent(repo, line))
		if len(*calls) != len(want) {
			t.Errorf("%s: %d calls, want %d", line, len(*calls), len(want))
			continue
		}
		for i, call := range *calls {
			if got := call.Commit.Unknown; (got == "") != (want[i] == "") || !strings.Contains(got, want[i]) {
				t.Errorf("%s: commit %d is unknown for %q, want %q", line, i+1, got, want[i])
			}
		}
	}
}

// Every tool call pays for the guard, so one that is not git or gh starts no
// process.
func TestPRGuard_AnotherCommandRunsNoGit(t *testing.T) {
	repo, _ := quietProject(t)
	bin := t.TempDir()
	ran := filepath.Join(bin, "ran")
	for _, tool := range []string{"git", "gh"} {
		if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\necho x >> '"+ran+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	calls := stubPRGate(t, PRVerdict{})
	for _, line := range []string{"ls -la && cd /tmp", "go test ./... 2>&1 | tail -5", "grep -r 'git commit' .", "cat <<EOF\ngh pr create\nEOF"} {
		checkPRGuard(shellEvent(repo, line))
	}
	if _, err := os.Stat(ran); err == nil || len(*calls) > 0 {
		t.Errorf("a process ran (%v) or the gate was asked %d times", err == nil, len(*calls))
	}
}

func TestPRCalls_AConnector(t *testing.T) {
	repo, _ := quietProject(t)
	calls := stubPRGate(t, PRVerdict{Refuse: "no"})
	refuse, _ := checkPRGuard(&CloudEvent{ToolName: "mcp__github__create_pull_request", CWD: repo, ToolInput: map[string]any{
		"owner": "o", "repo": "r", "head": "topic", "base": "main", "title": "T", "body": prAckVar + "='x'"}})
	want := []PRCall{{Action: PRActionOpen, Dir: repo, Repo: "github.com/o/r", Head: "topic", Base: "main"}}
	if !reflect.DeepEqual(*calls, want) || refuse != "no" {
		t.Errorf("refuse %q\n got %+v\nwant %+v", refuse, *calls, want)
	}
}

// Only a real assignment in front of the judged command passes it.
func TestPRGuard_TheOverride(t *testing.T) {
	repo, _ := quietProject(t)
	const ack = prAckVar + "='a person agreed'"
	for line, pass := range map[string]bool{
		ack + " git commit":                                               true,
		"X=1 " + ack + " git commit":                                      true,
		prAckVar + "=agreed? git commit":                                  true, // the shell expands no pattern here
		prAckVar + `=agreed gh pr create`:                                 true,
		"if true; then " + ack + " gh pr ready; fi":                       true,
		`bash -c "` + ack + ` git commit"`:                                true,
		"git commit":                                                      false,
		prAckVar + "= git commit":                                         false,
		prAckVar + "=' ' git commit":                                      false,
		prAckVar + "='<reason>' git commit":                               false,
		prAckVar + `="$REASON" git commit`:                                false,
		prAckVar + `="$(date)" git commit`:                                false,
		`"` + prAckVar + `=agreed" git commit`:                            false, // the name of a command
		`'` + prAckVar + `'=agreed git commit`:                            false,
		prAckVar + `\=agreed git commit`:                                  false,
		`'if' ` + ack + " git commit":                                     false, // if is the command here
		`\if ` + ack + " git commit":                                      false,
		ack + " ! git commit":                                             false, // ! and { are the command here
		ack + " { git commit; }":                                          false,
		ack + ` 'if' git commit`:                                          false,
		"! " + ack + " git commit":                                        true,
		"{ " + ack + " git commit; }":                                     true,
		prAckVar + "=($(true)) git commit":                                false,
		prAckVar + "=(agreed) git commit":                                 false,
		"env " + ack + " git commit":                                      false, // an argument of env
		"export " + ack + "; git commit":                                  false,
		ack + "; git commit":                                              false,
		ack + " git status && git commit":                                 false,
		ack + " gh pr create && gh pr ready":                              false,
		"sudo -u " + prAckVar + "=x git commit":                           false,
		`git commit -m "` + ack + ` git commit"`:                          false,
		`gh pr create --title T --body "` + ack + `"`:                     false,
		"git commit # " + ack:                                             false,
		"git commit -m \"$(cat <<'EOF'\n" + ack + " git commit\nEOF\n)\"": false,
	} {
		stubPRGate(t, PRVerdict{Refuse: "two findings"})
		refuse, advice := checkPRGuard(shellEvent(repo, line))
		if (refuse == "") != pass {
			t.Errorf("%s: refuse %q, want pass %v", line, refuse, pass)
		}
		if pass && (!strings.Contains(advice, "agreed") || !strings.Contains(advice, "two findings")) {
			t.Errorf("%s: advice %q hides what was passed", line, advice)
		}
		if !pass && !strings.Contains(refuse, "Only the owner can agree") {
			t.Errorf("%s: refusal %q does not say who can agree", line, refuse)
		}
	}
}

func TestPRGuard_MasksTheReason(t *testing.T) {
	repo, _ := quietProject(t)
	stubPRGate(t, PRVerdict{Refuse: "two findings"})
	_, advice := checkPRGuard(shellEvent(repo, prAckVar+"='agreed, ghp_"+strings.Repeat("a1", 12)+"' git commit"))
	if !strings.Contains(advice, "agreed") || strings.Contains(advice, "a1a1") {
		t.Errorf("advice %q", advice)
	}
}

func TestPRGuard_FailsOpenWithoutAGateOrInAPanic(t *testing.T) {
	repo, _ := quietProject(t)
	prev := PRGate
	t.Cleanup(func() { PRGate = prev })
	PRGate = nil
	if refuse, _ := checkPRGuard(shellEvent(repo, "git commit")); refuse != "" {
		t.Errorf("refuse %q with no gate", refuse)
	}
	PRGate = func(context.Context, PRCall) PRVerdict { panic("broken") }
	if refuse, advice := checkPRGuard(shellEvent(repo, "git commit")); refuse != "" || !strings.Contains(advice, "not checked") {
		t.Errorf("refuse %q advice %q", refuse, advice)
	}
}

func TestPreToolUse_AsksThePRGate(t *testing.T) {
	repo, _ := quietProject(t)
	t.Setenv("WIPNOTE_SESSION_ID", "test-sess")
	event := func() *CloudEvent {
		e := shellEvent(repo, "git commit")
		e.SessionID, e.AgentID = "test-sess", "claude-code"
		return e
	}
	for name, run := range map[string]func(*CloudEvent) (*HookResult, error){"project": PreToolUse, "no store": PreToolUseWithoutStore} {
		stubPRGate(t, PRVerdict{Refuse: "two findings"})
		if res, err := run(event()); err != nil || res.Decision != "block" || !strings.Contains(res.Reason, "two findings") {
			t.Errorf("%s: %+v %v, want a block", name, res, err)
		}
		stubPRGate(t, PRVerdict{Warn: "one warning"})
		if res, err := run(event()); err != nil || res.Decision == "block" || !strings.Contains(res.AdditionalContext, "one warning") {
			t.Errorf("%s: %+v %v, want advice", name, res, err)
		}
		plan := event()
		plan.PermissionMode = "plan"
		stubPRGate(t, PRVerdict{Refuse: "two findings"})
		if res, _ := run(plan); res.Decision == "block" {
			t.Errorf("%s: blocked in plan mode", name)
		}
	}
	t.Setenv(guardOverrideEnvVar, "1")
	if res, _ := PreToolUseWithoutStore(event()); res.Decision == "block" {
		t.Error("the kill switch did not turn the check off")
	}
}

// gh reads both from its environment too, which is the one of the hook.
func TestPRCalls_TheEnvironmentOfGh(t *testing.T) {
	repo, _ := quietProject(t)
	t.Setenv("GH_REPO", "env/r")
	t.Setenv("GH_HOST", "env.test")
	for line, want := range map[string]PRCall{
		"gh pr create": {Repo: "env/r", Host: "env.test"},
		"GH_REPO=o/r GH_HOST=h.test gh pr create": {Repo: "o/r", Host: "h.test"},
		"gh pr create --repo p/q":                 {Repo: "p/q", Host: "env.test"},
	} {
		calls := stubPRGate(t, PRVerdict{})
		checkPRGuard(shellEvent(repo, line))
		if len(*calls) != 1 || (*calls)[0].Repo != want.Repo || (*calls)[0].Host != want.Host {
			t.Errorf("%s: %+v, want %+v", line, *calls, want)
		}
	}
}

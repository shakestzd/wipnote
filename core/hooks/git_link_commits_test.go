package hooks

import (
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/gitlink"
)

func TestLinkCommitsAfter_LinksTheCommitToTheBranchItem(t *testing.T) {
	repo, owner := quietProject(t)
	var calls []string
	saved := runLinkCLIFn
	runLinkCLIFn = func(_ string, args ...string) error {
		calls = append(calls, strings.Join(args, " "))
		return nil
	}
	t.Cleanup(func() { runLinkCLIFn = saved })
	name, err := gitlink.BranchName(repo, guardItem, "feature", "feature/"+guardItem, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	quietGit(t, repo, "checkout", "-q", "-b", name)
	out := quietGit(t, repo, "commit", "--allow-empty", "-m", "add login")
	event := shellEvent(repo, "git commit --allow-empty -m 'add login'")
	event.ToolResult = map[string]any{"stdout": out}

	linkCommitsAfter(event, &toolUseContext{ProjectDir: owner})
	want := "feature link-commit " + guardItem + " " + quietGit(t, repo, "rev-parse", "HEAD")
	if len(calls) != 1 || calls[0] != want {
		t.Fatalf("calls = %q, want %q", calls, want)
	}

	if b := gitlink.ForItem(owner, guardItem); b[0].Tip != quietGit(t, repo, "rev-parse", "HEAD") {
		t.Errorf("recorded tip = %q, want the new commit", b[0].Tip)
	}

	calls = nil
	two := shellEvent(repo, "git commit -m a && git commit -m b")
	two.ToolResult = map[string]any{"stdout": quietGit(t, repo, "commit", "--allow-empty", "-m", "a") + "\n" +
		quietGit(t, repo, "commit", "--allow-empty", "-m", "b")}
	linkCommitsAfter(two, &toolUseContext{ProjectDir: owner})
	if len(calls) != 2 || gitlink.ForItem(owner, guardItem)[0].Tip != quietGit(t, repo, "rev-parse", "HEAD") {
		t.Errorf("two commits in one command: calls = %q, want both linked and the last as tip", calls)
	}

	calls = nil
	linkCommitsAfter(shellEvent(repo, "git commit --dry-run"), &toolUseContext{ProjectDir: owner})
	if len(calls) != 0 {
		t.Errorf("a dry run made no commit, but calls = %q", calls)
	}
}

func TestLinkCommitsAfter_ReadsGitAgainAfterAPull(t *testing.T) {
	repo, owner := quietProject(t)
	refreshed := 0
	savedStart := startLinkRefreshFn
	startLinkRefreshFn = func(string) { refreshed++ }
	t.Cleanup(func() { startLinkRefreshFn = savedStart })
	linkCommitsAfter(shellEvent(repo, "git pull --rebase"), &toolUseContext{ProjectDir: owner})
	if refreshed != 1 {
		t.Errorf("refreshes after a pull = %d, want one", refreshed)
	}
}

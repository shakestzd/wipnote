package hooks

import (
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/gitlink"
)

// historyMovers are the commands after which an item's work may sit in other
// commits than before.
var historyMovers = []string{"pull", "fetch", "merge", "rebase", "pr merge"}

// runLinkCLIFn runs a wipnote link command. A seam for tests.
var runLinkCLIFn = func(projectDir string, args ...string) error {
	return exec.Command(selfBinary(), append([]string{"--project-dir", projectDir}, args...)...).Run()
}

// startLinkRefreshFn reads git again in the background, so a pull never waits
// for it. A test binary never starts it: its executable is the test suite.
var startLinkRefreshFn = func(projectDir string) {
	exe := selfBinary()
	if strings.HasSuffix(exe, ".test") {
		return
	}
	cmd := exec.Command(exe, "--project-dir", projectDir, "link", "commits")
	cmd.SysProcAttr = detachAttr()
	if cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}

// linkCommitsAfter keeps the store's record of an item's commits current in a
// repo that keeps ids out of git, where no commit message names the item.
func linkCommitsAfter(event *CloudEvent, ctx *toolUseContext) {
	calls := shellCalls(shellCommand(event.ToolInput), event.CWD)
	moved := slices.ContainsFunc(calls, func(c shellCall) bool { return slices.Contains(historyMovers, c.sub) })
	calls = slices.DeleteFunc(calls, func(c shellCall) bool { return c.sub != "commit" || c.has("--dry-run") })
	committed := len(calls) > 0
	if (!committed && !moved) || gitlink.RulesFor(ctx.ProjectDir) == "" {
		return
	}
	if committed {
		for _, c := range newCommits(calls, shellOutput(event.ToolResult)) {
			linkCommit(ctx, c)
		}
	}
	if moved {
		startLinkRefreshFn(ctx.ProjectDir)
	}
}

// linkCommit records c as its branch's newest commit and links it to the item
// the branch belongs to.
func linkCommit(ctx *toolUseContext, c madeCommit) {
	if err := gitlink.SawCommit(ctx.ProjectDir, c.branch, c.sha); err != nil {
		debugLog(ctx.ProjectDir, "[posttooluse] record tip of %s failed: %v", c.branch, err)
	}
	id := gitlink.ItemOf(ctx.ProjectDir, c.branch)
	if id == "" || strings.HasPrefix(id, "trk-") {
		if active := activeItem(ctx); active != "" {
			id = active // a track's branch holds the work of several items
		}
	}
	if id == "" {
		return
	}
	if err := runLinkCLIFn(ctx.ProjectDir, inferTypeName(id), "link-commit", id, c.sha); err != nil {
		debugLog(ctx.ProjectDir, "[posttooluse] link %s to %s failed: %v", c.sha, id, err)
	}
}

// activeItem is the item the agent, or the session that dispatched it, works on.
func activeItem(ctx *toolUseContext) string {
	if id := runWorkItem(ctx); id != "" || ctx.ParentSessionID == "" {
		return id
	}
	return canonicalActiveWorkItem(ctx.ProjectDir, ctx.ParentSessionID)
}

// madeCommit is a commit a shell command made, and the branch it is on.
type madeCommit struct{ sha, branch string }

// newCommits returns the commits that calls, the `git commit` commands of one
// shell line, just made. Git's own output names each. A quiet commit prints
// nothing, so then HEAD counts, but only when the last thing that moved it was
// a commit made just now.
func newCommits(calls []shellCall, output string) []madeCommit {
	last := calls[len(calls)-1]
	if last.dir == "" {
		return nil
	}
	run := func(args ...string) string { return guardGit(last.dir, args...) }
	var made []madeCommit
	for _, m := range commitLineRe.FindAllStringSubmatch(output, -1) {
		if sha := run("rev-parse", "--verify", "-q", m[2]+"^{commit}"); sha != "" {
			made = append(made, madeCommit{sha: sha, branch: m[1]})
		}
	}
	at, _ := strconv.ParseInt(run("log", "-1", "--format=%ct"), 10, 64)
	quiet := last.has("-q", "--quiet")
	if quiet && strings.HasPrefix(run("reflog", "-1", "--format=%gs"), "commit") && time.Since(time.Unix(at, 0)) < time.Minute {
		made = append(made, madeCommit{sha: run("rev-parse", "HEAD"), branch: run("branch", "--show-current")})
	}
	return made
}

// shellOutput is what a shell command printed. Claude Code reports it as
// stdout, the other harnesses under the keys summarizeToolOutput reads.
func shellOutput(result map[string]any) string {
	if out, ok := result["stdout"].(string); ok {
		return out
	}
	return summarizeToolOutput(result)
}

// commitLineRe matches the line git prints for a new commit, such as
// "[main abc1234] subject", "[main (root-commit) abc1234] subject" or
// "[detached HEAD abc1234] subject".
var commitLineRe = regexp.MustCompile(`(?m)^\[(detached HEAD|\S+)(?: \(root-commit\))? ([0-9a-f]{4,64})\] `)

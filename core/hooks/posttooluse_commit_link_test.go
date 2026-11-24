package hooks

import (
	"errors"
	"testing"
)

type linkCall struct{ typeName, id, hash string }

// stubLinkCommitCLI records the links the commit hook would write.
func stubLinkCommitCLI(t *testing.T, err error) *[]linkCall {
	t.Helper()
	var calls []linkCall
	prev := linkCommitCLIFn
	linkCommitCLIFn = func(typeName, id, hash string) error {
		calls = append(calls, linkCall{typeName, id, hash})
		return err
	}
	t.Cleanup(func() { linkCommitCLIFn = prev })
	return &calls
}

// A commit made while a work item is active is linked to it by hash. The
// commit message names no work item (feat-cef12cf2).
func TestPostToolUse_LinksACommitToTheActiveItem(t *testing.T) {
	calls := stubLinkCommitCLI(t, nil)
	stubCompleteWorkItemCLI(t)
	ctx := &toolUseContext{SessionID: "s1", FeatureID: "bug-0a1b2c3d", ProjectDir: t.TempDir()}
	event := &CloudEvent{
		ToolName:   "Bash",
		ToolInput:  map[string]any{"command": `git commit -m "fix the parser"`},
		ToolResult: map[string]any{"output": "[work 1a2b3c4] fix the parser\n 1 file changed, 1 insertion(+)\n"},
	}
	postToolUseRespond(event, ctx)
	if len(*calls) != 1 {
		t.Fatalf("link calls = %d, want 1", len(*calls))
	}
	if got := (*calls)[0]; got != (linkCall{"bug", "bug-0a1b2c3d", "1a2b3c4"}) {
		t.Errorf("link call = %+v", got)
	}
}

func TestLinkCommitToActiveItem_NoActiveItemWritesNothing(t *testing.T) {
	calls := stubLinkCommitCLI(t, nil)
	ctx := &toolUseContext{SessionID: "s1", ProjectDir: t.TempDir()}
	if id := linkCommitToActiveItem("1a2b3c4", ctx); id != "" || len(*calls) != 0 {
		t.Errorf("linked %q with %d calls, want none", id, len(*calls))
	}
	if id := linkCommitToActiveItem("", &toolUseContext{FeatureID: "feat-0a1b2c3d"}); id != "" || len(*calls) != 0 {
		t.Errorf("an empty hash linked %q", id)
	}
}

// A commit in another repository does not resolve, so link-commit fails. The
// hook reports no link and does not fail the tool call.
func TestLinkCommitToActiveItem_FailureIsNotALink(t *testing.T) {
	stubLinkCommitCLI(t, errors.New("commit not found"))
	ctx := &toolUseContext{SessionID: "s1", FeatureID: "feat-0a1b2c3d", ProjectDir: t.TempDir()}
	if id := linkCommitToActiveItem("1a2b3c4", ctx); id != "" {
		t.Errorf("a failed link reported %q", id)
	}
}

// git prints more than a plain branch name before the hash.
func TestParseGitCommitOutput_BranchShapes(t *testing.T) {
	for line, want := range map[string]string{
		"[main 1a2b3c4] fix":                 "1a2b3c4",
		"[release/1.2 1a2b3c4] fix":          "1a2b3c4",
		"[main (root-commit) 1a2b3c4] first": "1a2b3c4",
		"[detached HEAD 1a2b3c4] fix":        "1a2b3c4",
		"no commit here [see docs] at all":   "",
	} {
		if hash, _ := parseGitCommitOutput(line); hash != want {
			t.Errorf("parseGitCommitOutput(%q) hash = %q, want %q", line, hash, want)
		}
	}
}

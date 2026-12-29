package hooks

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/secretscan"
)

// PRGate judges one command by the rules for commits and pull requests.
// `wipnote hook` sets it to internal/prgate.Judge: the rules live in the root
// module, which core cannot import. Nil turns the check off.
var PRGate func(ctx context.Context, call PRCall) PRVerdict

// PRVerdict is the gate's answer. Refuse stops the command and Warn goes with
// it. Both are ready to show: they quote text of the repository as data.
type PRVerdict struct{ Refuse, Warn string }

// PRAction is what a command does.
type PRAction string

const (
	PRActionCommit PRAction = "git commit"
	PRActionOpen   PRAction = "opening a pull request"
	PRActionReady  PRAction = "marking a pull request ready"
)

// PRCall is one command to judge, before it runs.
type PRCall struct {
	Action PRAction
	Dir    string   // where it runs
	Repo   string   // the repository that a pull request command names, or ""
	Host   string   // the host that GH_HOST gives, or ""
	Head   string   // the branch or the pull request that the command names, or ""
	Base   string   // the branch that it wants to merge into, or ""
	Commit PRCommit // for PRActionCommit
}

// PRCommit is what a git commit takes.
type PRCommit struct {
	Unknown                   string  // why the check cannot tell its files, or ""
	Message                   *string // "" for the old one of an amend, nil when only a run shows it
	Squash                    bool    // --fixup or --squash
	All, Include, Only, Amend bool
	Paths                     []string
	Adds                      []PRAdd
}

// PRAdd is a git add earlier in the same line.
type PRAdd struct {
	Dir  string
	Args []string
}

// prAckVar passes the check of one command. It counts only as an assignment
// in front of that command.
const prAckVar = "PR_READY_ACK"

// prGuardBudget ends the check well before the harness ends the hook.
const prGuardBudget = 10 * time.Second

// guardPullRequest judges commits by the rules of wipnote pr check, and sends
// what opens a pull request or marks one ready to wipnote's own command.
func guardPullRequest(st *preToolState) *guardOutcome {
	refuse, advice := checkPRGuard(st.event)
	st.prAdvice = advice
	return blockIf(refuse)
}

// PreToolUseWithoutStore is the part of PreToolUse for a folder that no
// wipnote store serves: only guardPullRequest, which the user's settings turn on
// there. It records nothing, because there is nowhere to record.
func PreToolUseWithoutStore(event *CloudEvent) (*HookResult, error) {
	if guardOverrideEnabled() || event.PermissionMode == "plan" {
		return &HookResult{}, nil
	}
	refuse, advice := checkPRGuard(event)
	if refuse != "" {
		return block(refuse).result, nil
	}
	return &HookResult{AdditionalContext: advice}, nil
}

// checkPRGuard asks the gate about each command of the event that it judges.
// It fails open: a gate that is missing or breaks lets the command run.
func checkPRGuard(event *CloudEvent) (refuse, advice string) {
	if PRGate == nil {
		return "", ""
	}
	defer func() {
		if r := recover(); r != nil {
			refuse, advice = "", fmt.Sprintf("wipnote: this command was not checked against the pull request rules: %v", r)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), prGuardBudget)
	defer cancel()
	var refusals, notes []string
	for _, c := range judgedCalls(event) {
		v := PRGate(ctx, c.call)
		if v.Warn != "" {
			notes = append(notes, v.Warn)
		}
		switch {
		case v.Refuse == "":
		case c.ack != "":
			notes = append(notes, fmt.Sprintf("Passed with %s=%q. Give this reason in the description of the pull request too.\n%s",
				prAckVar, secretscan.Redact(c.ack), v.Refuse))
		case c.shell:
			refusals = append(refusals, v.Refuse+"\nOnly the owner can agree to pass this. After that, put "+prAckVar+"='<reason>' in front of this command.")
		default:
			refusals = append(refusals, v.Refuse)
		}
	}
	return strings.Join(refusals, "\n\n"), strings.Join(notes, "\n\n")
}

// judgedCall is a call for the gate and the reason to pass it, if one was given.
type judgedCall struct {
	call  PRCall
	ack   string
	shell bool
}

func judgedCalls(event *CloudEvent) []judgedCall {
	if !isShellTool(event.ToolName) {
		if strings.HasSuffix(event.ToolName, "create_pull_request") {
			return []judgedCall{{call: connectorCall(event)}}
		}
		return nil
	}
	calls := shellCalls(shellCommand(event.ToolInput), event.CWD)
	calls = slices.DeleteFunc(calls, func(c shellCall) bool { return c.elsewhere })
	var out []judgedCall
	for i, c := range calls {
		if call, ok := c.prCall(calls[:i]); ok {
			out = append(out, judgedCall{call: call, ack: ackReason(c.assignment(prAckVar)), shell: true})
		}
	}
	return out
}

// ackReason is the reason in the value of prAckVar, or "" when a person could
// not read one there.
func ackReason(value string) string {
	if value = strings.TrimSpace(value); !knownText(value) || value == "<reason>" {
		return ""
	}
	return value
}

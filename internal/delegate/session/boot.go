package session

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/containerwrite"
)

// ScrubbedEnv is the inherited session env boot removes before it starts the
// launcher. Left in place, the parent variables make session_start mark the
// worker as a subagent of its caller (bug-5333ea49) and the session ids leak
// the caller's identity. The worker is its own root; the caller link travels
// only in CallerEnv and the ledger's caller_session.
var ScrubbedEnv = []string{
	"WIPNOTE_PARENT_SESSION", "WIPNOTE_PARENT_EVENT", "WIPNOTE_PARENT_PROMPT_EVENT", "WIPNOTE_PARENT_AGENT",
	"WIPNOTE_NESTING_DEPTH", "WIPNOTE_SESSION_ID", "WIPNOTE_OTEL_SESSION_ID", "WIPNOTE_SESSION_FAMILY_ID",
	"WIPNOTE_AGENT_ID", "WIPNOTE_AGENT_TYPE", "WIPNOTE_CONTINUED_FROM", "WIPNOTE_HARNESS",
	"WIPNOTE_PROJECT_DIR", RunEnv, CallerEnv, CodexSelectionEnv, containerwrite.PlaceEnv,
	// Another session's continuation: the launcher sets its own when it resumes.
	"WIPNOTE_CONTINUE_HANDOFF_B64", "WIPNOTE_HANDOFF_FROM", "WIPNOTE_HANDOFF_PROMPT", "WIPNOTE_HANDOFF_DRAFT",
}

// BootEnv returns environ without ScrubbedEnv, plus the worker's run and,
// when there is one, its caller.
func BootEnv(environ []string, runID, caller string) []string {
	drop := map[string]bool{}
	for _, k := range ScrubbedEnv {
		drop[k] = true
	}
	out := make([]string, 0, len(environ)+2)
	for _, kv := range environ {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[k] {
			out = append(out, kv)
		}
	}
	out = append(out, RunEnv+"="+runID)
	if caller != "" {
		out = append(out, CallerEnv+"="+caller)
	}
	return out
}

// BootArgv is the launcher argv: wipnote claude, codex or antigravity, in place
// (the caller's cwd, no worktree chooser), with the brief as the first
// prompt (not for agy, whose brief is typed later: brief_antigravity.go). No --settings: the launcher's plugin hooks are the worker's hooks
// (q-settings). A Claude flag would go after "--" (Phase B). A resumed worker
// gets --resume <id> (both launchers take it) and no --name: the resumed
// session keeps its own name (slice 20). A one-shot run's Args follow the
// brief (slice 22).
func BootArgv(exe string, info Info, brief string) []string {
	argv := []string{exe, info.Harness, "--in-place"}
	if info.ResumeSession != "" {
		argv = append(argv, "--resume", info.ResumeSession)
	}
	if info.Harness == HarnessClaude {
		argv = append(argv, claudeDirArgs(info)...)
	}
	if info.ResumeSession == "" && info.Harness == HarnessClaude {
		argv = append(argv, "--name", ClaudeSessionName(info.CallerLabel, WorkerTitle(info.Name, info.WorkItem, info.WorkTitle)))
	}
	if info.Harness != HarnessClaude && info.WorkDir != "" {
		// The agy and Codex launchers find the project root from the folder
		// that holds the store, so a worktree worker would open the project
		// root. --worktree names the folder the harness runs in; hooks stay on
		// the root (bug-dbcf915b).
		argv = append(argv, "--worktree", info.WorkDir)
	}
	if info.Harness == HarnessAntigravity && info.WorkItem != "" && info.ResumeSession == "" {
		// The launcher hands the item to the first prompt hook, which claims
		// it under the conversation id: agy has no id before that hook.
		argv = append(argv, "--work-item", info.WorkItem)
	}
	if info.Harness == HarnessAntigravity {
		// No first prompt for agy: -i runs it behind the folder-trust dialog
		// (bug-dbcf915b). The brief stays in the inbox and deliverBrief types
		// it once agy shows its input box.
		brief = ""
	}
	own := append(agyTrustArgs(info), codexUpdateArgs(info)...)
	if brief != "" || len(own) > 0 || len(info.Args) > 0 || len(info.Flags) > 0 {
		argv = append(argv, "--")
	}
	if brief != "" {
		argv = append(argv, brief)
	}
	argv = append(argv, own...)
	argv = append(argv, info.CodexOverrides...)
	// The prompt goes before the launch args: a variadic flag such as
	// --mcp-config would read a later prompt as one of its values.
	return append(append(argv, info.Args...), info.Flags...)
}

// agyTrustArgs trusts the worker's folder for this agy session only: agy
// never saves --settings (verified on agy 1.5.20, bug-dbcf915b). It covers a
// spawn whose settings-file seed failed. No folder means no flag.
func agyTrustArgs(info Info) []string {
	if info.Harness != HarnessAntigravity || info.Cwd == "" {
		return nil
	}
	js, err := json.Marshal(map[string][]string{"trustedWorkspaces": {info.Cwd}})
	if err != nil {
		return nil
	}
	return []string{"--settings", string(js)}
}

// codexUpdateArgs turns Codex's update check off: its question opens before the
// first prompt, and nobody watches a worker's pane to answer it
// (bug-784a3444). A key the caller set wins.
func codexUpdateArgs(info Info) []string {
	const key = "check_for_update_on_startup"
	if info.Harness != HarnessCodex {
		return nil
	}
	for _, u := range flagUnits(HarnessCodex, append(slices.Clone(info.Args), info.Flags...)) {
		if u.name == "c:"+key {
			return nil
		}
	}
	return []string{"-c", key + "=false"}
}

// NoOrchestratorFlag is the launcher flag that leaves the orchestrator and
// research-routing prompt out of a lean worker: it is not an orchestrator.
const NoOrchestratorFlag = "--no-orchestrator-prompt"

// claudeDirArgs (plus NoOrchestratorFlag for a lean worker) tell the Claude launcher where claude runs (--work-dir,
// every boot, a resume too: a session is found only from its own dir) and
// which project is the wipnote root (--project-dir, the run store's).
func claudeDirArgs(info Info) []string {
	var out []string
	if info.WorkDir != "" {
		out = append(out, "--work-dir", info.WorkDir)
	}
	if info.WorkDir != "" && info.ProjectDir != "" {
		out = append(out, "--project-dir", info.ProjectDir)
	}
	if info.Lean {
		out = append(out, NoOrchestratorFlag)
	}
	return out
}

// Preamble is put before the brief and every sent task (decision R): the worker answers
// with delegate reply, which writes the task's result file that wait and result read.
// Writing the file by hand stays the fallback for a worker without the command.
func Preamble(info Info, mailDir string) string {
	if info.Setup.Profile == ProfileReview {
		return reviewPreamble(info)
	}
	result := filepath.Join(mailDir, "outbox", info.Task+"-result.json")
	question := filepath.Join(mailDir, "outbox", info.Task+"-q1.json")
	return fmt.Sprintf(`You are the wipnote delegate worker %q (run %s, work item %s).
When you finish the task below, give your final answer with
  wipnote delegate reply --task %s "<your answer>"
(for a long answer, pipe it in: wipnote delegate reply --task %s --file -).
Then end your turn with one short line such as "Replied." and wait for the next
task: do not repeat your answer, the caller reads only the reply.
Read only what the task needs: search first, then print the ranges you need, not whole files.
If you need an answer from your caller first, run
  wipnote delegate reply --task %s --ask --option "<choice>" "<question>"
and end your turn; the answer is typed to you.
Only if that command fails, write {"body": "<your answer>"} to %s
(or {"body": "<question>", "options": ["..."]} to %s, q2, q3 for later ones):
write a temporary file in the same folder first, then rename it to that name.

---

`, info.Name, info.Run, info.WorkItem, info.Task, info.Task, info.Task, result, question)
}

// reviewPreamble is the preamble of a review worker (bug-9f3b580f). It has no
// shell and no write tool, so it never runs delegate reply: its Stop hook
// saves the final message of the turn as the task's result.
func reviewPreamble(info Info) string {
	return fmt.Sprintf(`You are the wipnote delegate worker %q (run %s, work item %s).
You are read-only: you have no shell and no tool that writes a file.
When you finish the task below, end your turn with your full answer as your final message; it is saved as your result.
Do not add a second summary after it: the caller reads only that message.
Read only what the task needs: search first, then read the ranges you need, not whole files.

---

`, info.Name, info.Run, info.WorkItem)
}

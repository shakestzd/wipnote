package hooks

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
)

// checkSubagentCommitGuard blocks a command whose git commit would land on
// main/master when the current session is a sub-agent, wherever in the command
// the commit stands. Orchestrators (sessions without a parent) are always
// allowed — they may need to commit to main intentionally.
//
// Escape hatches (all allow):
//   - Session has no parent → orchestrator → allow.
//   - WIPNOTE_AGENT_BRANCH=1 env var is set → explicitly authorised → allow.
//   - The commit lands on any other branch, or in another repository → allow.
func checkSubagentCommitGuard(event *CloudEvent, parentSessionID string, projectDir string) string {
	if !isShellTool(event.ToolName) {
		return ""
	}

	// Only applies to sub-agents: sessions with a parent.
	if parentSessionID == "" {
		return "" // orchestrator — allow
	}

	// Escape hatch: explicit per-agent branch env var.
	if agentBranchEnvSet() {
		return ""
	}

	home, cwd := paths.CodeRoot(projectDir), event.CWD
	if cwd == "" {
		cwd = home
	}
	branch := protectedCommitBranch(shellCommand(event.ToolInput), cwd, home)
	if branch == "" {
		return ""
	}

	sessionShort := event.SessionID
	if len(sessionShort) > 8 {
		sessionShort = sessionShort[:8]
	}
	parentShort := parentSessionID
	if len(parentShort) > 8 {
		parentShort = parentShort[:8]
	}

	return fmt.Sprintf(
		"Sub-agent git commit blocked on protected branch.\n"+
			"  session=%s  branch=%s  parent=%s\n"+
			"Sub-agents must not commit directly to main/master. "+
			"Remediation: create a per-agent branch first:\n"+
			"  git checkout -b worktree-agent-<name>\n"+
			"Then commit and merge to the track branch via the orchestrator.",
		sessionShort, branch, parentShort,
	)
}

// agentBranchEnvSet returns true when WIPNOTE_AGENT_BRANCH=1 is set in the
// current process environment. Dispatch tooling sets it to authorise a session
// to commit on whatever branch it is on.
func agentBranchEnvSet() bool {
	return strings.TrimSpace(os.Getenv("WIPNOTE_AGENT_BRANCH")) == "1"
}

// commitWalk follows a chained command far enough to say which branch each
// `git commit` in it lands on: it tracks `cd`, `git -C` and branch switches
// (bug-2e5081b4). A folder it cannot know, such as one held in a variable, has
// no branch, so the guard allows that commit.
type commitWalk struct {
	dir      string            // current folder, "" when unknown
	outer    []string          // folders to return to when a subshell ends
	pushed   []string          // folders popd returns to
	switched map[string]string // worktree top level to the branch cmd switched it to
	previous map[string]string // worktree top level to the branch before that
	cache    *commitWalkCache
}

type commitWalkCache struct {
	common, top, branch, previous map[string]string
}

// protectedCommitBranch returns main or master when a commit in cmd would land
// on it, or "". cmd starts in cwd. Only commits to the repository of home count:
// a scratch repository on main needs no protection.
func protectedCommitBranch(cmd, cwd, home string) string {
	if cwd == "" || !strings.Contains(cmd, "commit") {
		return ""
	}
	cache := newCommitWalkCache()
	w := &commitWalk{dir: cwd, switched: map[string]string{}, previous: map[string]string{}, cache: cache}
	repository := w.commonGitDir(home)
	if repository == "" {
		repository = w.commonGitDir(cwd)
	}
	return w.protectedIn(stripHeredocBodies(cmd), repository)
}

func newCommitWalkCache() *commitWalkCache {
	return &commitWalkCache{
		common: map[string]string{}, top: map[string]string{},
		branch: map[string]string{}, previous: map[string]string{},
	}
}

func (w *commitWalk) protectedIn(cmd, repository string) string {
	listStart := w.clone()
	for _, part := range splitCommitShellSegments(cmd) {
		for _, substitution := range part.substitutions {
			if branch := w.clone().protectedIn(substitution, repository); branch != "" {
				return branch
			}
		}
		segment := strings.TrimSpace(part.text)
		command := strings.TrimLeft(segment, "( ")
		w.enterAndLeave(segment[:len(segment)-len(command)])
		name, args := splitShellCommandArgs(tokenizeShellWords(command))
		if name == "builtin" || name == "command" || name == "env" {
			name, args = splitShellCommandArgs(args)
		}
		switch strings.TrimRight(name, ")") {
		case "cd":
			w.dir = changeFolder(w.dir, args)
		case "pushd":
			w.pushed = append(w.pushed, w.dir)
			w.dir = changeFolder(w.dir, args)
		case "popd":
			w.dir = ""
			if last := len(w.pushed) - 1; last >= 0 {
				w.dir, w.pushed = w.pushed[last], w.pushed[:last]
			}
		case "git":
			branch, dir := w.runGit(args)
			if (branch == "main" || branch == "master") && w.commonGitDir(dir) == repository {
				return branch
			}
		}
		w.enterAndLeave(command)
		if part.background {
			*w = *listStart
		}
		if part.listEnd {
			listStart = w.clone()
		}
	}
	return ""
}

func (w *commitWalk) clone() *commitWalk {
	return &commitWalk{
		dir:      w.dir,
		outer:    append([]string(nil), w.outer...),
		pushed:   append([]string(nil), w.pushed...),
		switched: cloneBranches(w.switched),
		previous: cloneBranches(w.previous),
		cache:    w.cache,
	}
}

func cloneBranches(source map[string]string) map[string]string {
	clone := make(map[string]string, len(source))
	for worktree, branch := range source {
		clone[worktree] = branch
	}
	return clone
}

// enterAndLeave applies the unquoted parentheses in text: the folder a subshell
// starts in is the folder the command is in again when it ends.
func (w *commitWalk) enterAndLeave(text string) {
	var quote byte
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\\':
			i++
		case c == '\'' || c == '"':
			quote = c
		case c == '(':
			w.outer = append(w.outer, w.dir)
		case c == ')' && len(w.outer) > 0:
			last := len(w.outer) - 1
			w.dir, w.outer = w.outer[last], w.outer[:last]
		}
	}
}

// runGit applies one git call to the walk. For a commit it returns the branch
// the commit lands on and the folder it runs in.
func (w *commitWalk) runGit(args []string) (branch, dir string) {
	dir = w.dir
	for len(args) > 1 && strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "-C":
			dir = changeFolder(dir, args[1:2])
			args = args[1:]
		case "-c":
			args = args[1:]
		case "--git-dir", "--work-tree":
			dir = ""
			args = args[1:]
		default:
			if strings.HasPrefix(args[0], "--git-dir=") || strings.HasPrefix(args[0], "--work-tree=") {
				dir = ""
			}
		}
		args = args[1:]
	}
	if len(args) == 0 || dir == "" {
		return "", ""
	}
	switch strings.TrimRight(args[0], ")") {
	case "commit":
		if slices.Contains(args, "--dry-run") {
			break
		}
		return w.branchOf(dir), dir
	case "checkout", "switch":
		target := switchTarget(args[1:])
		if target == "" || (args[0] == "checkout" && isTrackedPath(dir, target)) {
			break
		}
		top, before := w.topLevel(dir), w.branchOf(dir)
		if target == "-" || target == "@{-1}" {
			target = w.previous[top]
			if target == "" {
				target = w.previousBranchIn(dir)
			}
		}
		w.switched[top], w.previous[top] = target, before
	}
	return "", ""
}

// branchOf returns the branch dir is on at this point of the command.
func (w *commitWalk) branchOf(dir string) string {
	if branch, ok := w.switched[w.topLevel(dir)]; ok {
		return branch
	}
	return cachedGitValue(w.cache.branch, dir, currentBranchIn)
}

// changeFolder returns the folder after `cd args…` from dir, or "" when it
// cannot be known without running the shell.
func changeFolder(dir string, args []string) string {
	for len(args) > 1 && slices.Contains([]string{"--", "-L", "-P"}, args[0]) {
		args = args[1:]
	}
	if len(args) == 0 {
		return ""
	}
	target := strings.TrimRight(args[0], ")")
	if target == "" || strings.HasPrefix(target, "-") || strings.ContainsAny(target, "$`~*") {
		return ""
	}
	if filepath.IsAbs(target) {
		return target
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, target)
}

// switchTarget returns the branch `git checkout` or `git switch` moves to, "-"
// for the previous one, "HEAD" when it detaches, or "" when it stays.
func switchTarget(args []string) string {
	createFlags := []string{"-b", "-B", "-c", "-C", "--create", "--force-create", "--orphan"}
	var operands []string
	detached := false
	for i, a := range args {
		a = strings.TrimRight(a, ")")
		flag, value, attached := strings.Cut(a, "=")
		switch {
		case a == "--":
			return ""
		case slices.Contains(createFlags, a) && i+1 < len(args):
			return strings.TrimRight(args[i+1], ")")
		case len(a) > 2 && (strings.HasPrefix(a, "-b") || strings.HasPrefix(a, "-B")):
			return a[2:]
		case attached && slices.Contains(createFlags, flag):
			return value
		case a == "--detach" || a == "-d":
			detached = true
		case a == "-" || !strings.HasPrefix(a, "-"):
			operands = append(operands, a)
		}
	}
	if detached {
		return "HEAD"
	}
	if len(operands) != 1 || operands[0] == "HEAD" {
		return ""
	}
	return operands[0]
}

// isTrackedPath reports whether git tracks name in dir, also when the file is
// deleted: `git checkout name` then restores it and switches no branch.
func isTrackedPath(dir, name string) bool {
	return exec.Command("git", "-C", dir, "ls-files", "--error-unmatch", "--", name).Run() == nil
}

// topLevel names the worktree of dir, so that a switch in one of its folders
// is seen from another.
func topLevel(dir string) string {
	if top, err := paths.GitTopLevel(dir); err == nil {
		return top
	}
	return dir
}

// commonGitDir names the repository of dir, the same for a checkout and its
// linked worktrees, or "" when dir is not in one.
func commonGitDir(dir string) string {
	if dir == "" {
		return ""
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func cachedGitValue(cache map[string]string, dir string, load func(string) string) string {
	if value, ok := cache[dir]; ok {
		return value
	}
	value := load(dir)
	cache[dir] = value
	return value
}

func (w *commitWalk) commonGitDir(dir string) string {
	return cachedGitValue(w.cache.common, dir, commonGitDir)
}

func (w *commitWalk) topLevel(dir string) string {
	return cachedGitValue(w.cache.top, dir, topLevel)
}

func (w *commitWalk) previousBranchIn(dir string) string {
	return cachedGitValue(w.cache.previous, dir, func(dir string) string {
		out, err := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "@{-1}").Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	})
}

// Package paths provides shared path-resolution utilities for the wipnote
// CLI and hook runner.
package paths

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ProjectDirOptions configures the unified project-directory resolver.
// Zero value is safe: all optional fields default to "not set".
type ProjectDirOptions struct {
	// ExplicitDir is the value of the --project-dir CLI flag.
	// When non-empty it is checked first and an error is returned if it
	// does not contain a .wipnote directory.
	ExplicitDir string

	// EventCWD is the "cwd" field extracted from a CloudEvent payload.
	// Checked after CLAUDE_PROJECT_DIR and git-common-dir resolution.
	EventCWD string

	// WalkLevels is the maximum number of parent directories to traverse
	// during the CWD walk-up phase.  0 means "no limit" (walk to root).
	WalkLevels int

	// SessionID enables session-scoped hint lookup when set (hook context).
	// CLI callers leave this empty and skip the hint step entirely.
	SessionID string
}

// ResolveProjectDir locates the project root (the directory that contains
// .wipnote/) using the following priority order:
//
//  1. opts.ExplicitDir (--project-dir flag) — hard error if set but invalid
//  2. WIPNOTE_PROJECT_DIR env var — written by yolo mode (subagent override);
//     takes precedence over ambient CLAUDE_PROJECT_DIR
//  3. CLAUDE_PROJECT_DIR env var — gated on WIPNOTE_SESSION_ID being set to
//     avoid picking up stale values from a parent shell (fix for bug-71fc095f)
//  4. Session-scoped hint file — written by SubagentStart for worktree
//     subagents whose CLAUDE_ENV_FILE is unset; read via ReadSessionHint()
//  5. ResolveViaGitCommonDir() — worktree → main repo root or shadow root
//  6. In a git repo (toplevel != $HOME): the nearest .wipnote from the start
//     dir up to the toplevel, else the shadow root, else the start dir. The
//     walk never goes above the toplevel; see external.go.
//  7. opts.EventCWD — direct .wipnote check
//  8. os.Getwd() — direct .wipnote check
//  9. Walk-up from opts.EventCWD (limited by WalkLevels when > 0)
//  10. Walk-up from os.Getwd() (unlimited)
//
// Returns the store owner (the parent of .wipnote/), which for an external
// store is not the source repo: paths.CodeRoot maps one to the other.
// A folder that steps 1 to 4 name and that no store serves is an error, never
// a reason to go on: the next step could select another project. Steps 2 to 4
// return the named folder with the error, so a hook that drops the error acts
// on a folder with no store. All other failures fall back gracefully.
//
// A store that `wipnote store move` made replaces the in-repo store whichever
// step found it: an old commit can put that folder back in the code root.
func ResolveProjectDir(opts ProjectDirOptions) (string, error) {
	dir, err := resolveProjectDir(opts)
	if err != nil {
		return dir, err
	}
	return currentStore(dir), nil
}

func resolveProjectDir(opts ProjectDirOptions) (string, error) {
	// 1. Explicit flag — highest priority, hard-fail on miss.
	if opts.ExplicitDir != "" {
		return resolveExplicitDir(opts.ExplicitDir)
	}
	// 2-4. A store named by the environment or by a session hint.
	if by, dir := namedProject(opts); dir != "" {
		return resolveNamedStore(by, dir)
	}
	// 5-6. Inside a git repo, git decides.
	startDir := opts.EventCWD
	if startDir == "" {
		startDir, _ = os.Getwd()
	}
	if dir, ok := resolveInGit(startDir, opts.WalkLevels); ok {
		return dir, nil
	}
	// 7-10. Outside git, the folders themselves decide.
	return resolveOutsideGit(opts)
}

// resolveExplicitDir is step 1: the folder --project-dir names, or an error.
func resolveExplicitDir(dir string) (string, error) {
	if validStoreOwner(dir) {
		return dir, nil
	}
	if IsExternalStore(dir) {
		return "", fmt.Errorf("--project-dir %q: this store's code root is gone (a moved project gets a new store)", dir)
	}
	// A folder served by an app-owned store names that store.
	if shadow := ExternalStoreFor(dir); shadow != "" {
		return shadow, nil
	}
	return "", fmt.Errorf("--project-dir %q: no .wipnote directory found. cd into a repo with .wipnote/ or set $CLAUDE_PROJECT_DIR", dir)
}

// namedProject is the project folder the environment or a session hint names
// (steps 2 to 4), and what names it. Both are "" when nothing does.
func namedProject(opts ProjectDirOptions) (by, dir string) {
	// 2. WIPNOTE_PROJECT_DIR env var — written by yolo mode (subagent override);
	// takes precedence over ambient CLAUDE_PROJECT_DIR.
	if d := os.Getenv("WIPNOTE_PROJECT_DIR"); d != "" {
		return "WIPNOTE_PROJECT_DIR", d
	}

	// 3. CLAUDE_PROJECT_DIR env var — only trusted when WIPNOTE_SESSION_ID is
	// also set, confirming the value was written by the current Claude Code
	// session's hook runner (not inherited as a stale value from a parent shell).
	// A stale value split one session's records between two projects.
	if d := os.Getenv("CLAUDE_PROJECT_DIR"); d != "" && os.Getenv("WIPNOTE_SESSION_ID") != "" {
		return "CLAUDE_PROJECT_DIR", d
	}

	// 4. Session-scoped hint file — written by SubagentStart for worktree
	// subagents whose CLAUDE_ENV_FILE is unset; read via ReadSessionHint().
	// Only consulted when SessionID is provided (hook context). CLI callers
	// don't set SessionID and skip this.
	if opts.SessionID != "" {
		if d := ReadSessionHint(opts.SessionID); d != "" {
			return "the session hint", d
		}
	}
	return "", ""
}

// resolveNamedStore is the store of the project that by names as dir. A moved
// store comes first: its old folder is often gone, and a check of that folder
// alone would find no store. The error names dir, which comes back with it.
func resolveNamedStore(by, dir string) (string, error) {
	if owner := currentStore(dir); validStoreOwner(owner) {
		return owner, nil
	}
	if IsExternalStore(dir) {
		return dir, fmt.Errorf("%s names %q: this store's code root is gone (a moved project gets a new store)", by, dir)
	}
	if owner := StoreOwnerFor(dir); validStoreOwner(owner) {
		return owner, nil
	}
	return dir, fmt.Errorf("%s names %q: %w", by, dir, ErrNoStore)
}

// resolveInGit is steps 5 and 6. It reports false when startDir is outside git
// and holds no store of its own.
func resolveInGit(startDir string, walkLevels int) (string, bool) {
	// 5. Git worktree detection — resolve linked worktrees to main repo root.
	if dir := ResolveViaGitCommonDir(startDir); dir != "" {
		return dir, true
	}

	// 6. Inside a git repo the toplevel bounds the search. A store right at the
	// start dir is the nearest whatever the repo, so it costs no git process.
	if hasStoreAt(startDir) {
		return startDir, true
	}
	if scope, ok := scopeOf(startDir); ok {
		if dir := scope.inRepoStore(startDir, walkLevels); dir != "" {
			return dir, true
		}
		if shadow := scope.shadow(); shadow != "" {
			return shadow, true
		}
		return startDir, true
	}
	return "", false
}

// resolveOutsideGit is steps 7 to 10: direct checks, then a walk up the tree.
func resolveOutsideGit(opts ProjectDirOptions) (string, error) {
	// 7. EventCWD direct check: its .wipnote, or a shadow root keyed by it.
	if opts.EventCWD != "" {
		if owner := ownerAt(opts.EventCWD, true); owner != "" {
			return owner, nil
		}
	}

	// 8. Process CWD direct check.
	if wd, err := os.Getwd(); err == nil {
		if owner := ownerAt(wd, true); owner != "" {
			return owner, nil
		}
	}

	// 9. Walk-up from EventCWD (limited when WalkLevels > 0).
	if opts.EventCWD != "" {
		if found := walkUpForWipnote(opts.EventCWD, opts.WalkLevels); found != "" {
			return found, nil
		}
		return opts.EventCWD, nil
	}

	// 10. Walk-up from process CWD (unlimited).
	if wd, err := os.Getwd(); err == nil {
		if found := walkUpForWipnote(wd, 0); found != "" {
			return found, nil
		}
	}

	// Fallback: return best-effort directory without error (mirrors prior hook
	// behaviour where ResolveProjectDir never returned an empty string).
	if wd, err := os.Getwd(); err == nil {
		return wd, nil
	}
	return "", errors.New("no .wipnote directory found. cd into a repo with .wipnote/ or run `wipnote status` to confirm your project dir")
}

// walkUpForWipnote traverses parent directories looking for a store: a .wipnote/
// in the folder or a shadow root keyed by it. $HOME is passed over.
// maxLevels == 0 means walk all the way to the filesystem root.
func walkUpForWipnote(start string, maxLevels int) string {
	dir := start
	for i := 0; maxLevels == 0 || i < maxLevels; i++ {
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
		if owner := ownerAt(dir, false); owner != "" {
			return owner
		}
	}
	return ""
}

// ResolveViaGitCommonDir detects when dir is inside a git linked worktree and
// returns the main repository root (i.e. the parent of the shared .git dir).
//
// When running in a linked worktree, `git rev-parse --git-common-dir` returns
// something like `../../.git` or an absolute path — its parent directory is the
// main repo root.  When running in the main worktree the command returns the
// literal string `.git`, which means we are NOT in a linked worktree; in that
// case the function returns "" so the caller falls through to its normal
// walk-up logic.
//
// The function also verifies that the resolved main repo root contains a
// `.wipnote/` directory before returning it, so callers can use the return
// value directly as a project root without a second stat. When it does not,
// and no in-repo store sits between dir and its toplevel, the repo's shadow
// root is returned if it exists: linked worktrees share an external store too.
// A repo whose toplevel is $HOME counts as no repo (see scopeOf).
//
// If dir is empty the function uses os.Getwd().
// All errors are silently ignored; on any failure the function returns "".
func ResolveViaGitCommonDir(dir string) string {
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil || dir == "" {
			return ""
		}
	}

	cmd, cancel := boundedGit(dir, "rev-parse", "--git-common-dir")
	defer cancel()
	out, err := cmd.Output()
	if err != nil {
		return "" // not a git repo, or git not installed
	}

	gitCommonDir := strings.TrimSpace(string(out))
	if gitCommonDir == "" || gitCommonDir == ".git" {
		// ".git" means we are in the main worktree, not a linked worktree.
		// Let the caller's normal walk-up handle it.
		return ""
	}

	// For linked worktrees the path may be relative (e.g. "../../.git").
	if !filepath.IsAbs(gitCommonDir) {
		gitCommonDir = filepath.Join(dir, gitCommonDir)
	}
	gitCommonDir = filepath.Clean(gitCommonDir)

	mainRepoRoot := filepath.Dir(gitCommonDir)

	scope, inScope := scopeOf(dir)
	if !inScope {
		if _, err := GitTopLevel(dir); err == nil {
			return "" // a work tree scopeOf refused: its toplevel is $HOME
		}
	}
	// scopeOf knows the shared root of a submodule (its superproject's) and of a
	// separate git dir (the main worktree), which Dir(common dir) does not.
	if inScope && scope.MainRoot != realDir(mainRepoRoot) {
		mainRepoRoot = scope.MainRoot
	}
	if hasStoreAt(mainRepoRoot) {
		return mainRepoRoot
	}
	if inScope && scope.inRepoStore(dir, 0) == "" {
		return scope.shadow()
	}
	return ""
}

// GetGitRemoteURL returns the remote origin URL for the given directory by
// running `git -C <dir> remote get-url origin`.  It returns an empty string
// on any error (not a git repo, no origin remote, git not installed, etc.).
// If dir is empty, the function returns "" immediately.
func GetGitRemoteURL(dir string) string {
	if dir == "" {
		return ""
	}
	cmd := exec.Command("git", "-C", dir, "remote", "get-url", "origin")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// SessionHintPath returns the path to the session-scoped project dir hint.
func SessionHintPath(sessionID string) string {
	return filepath.Join(os.TempDir(), "wipnote-session-"+sessionID+".projectdir")
}

// ReadSessionHint reads the project directory from a session-scoped hint file.
// Returns "" when the file does not exist or cannot be read.
func ReadSessionHint(sessionID string) string {
	if sessionID == "" {
		return ""
	}
	b, err := os.ReadFile(SessionHintPath(sessionID))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// WriteSessionHint writes the project directory to a session-scoped hint file.
func WriteSessionHint(sessionID, projectDir string) {
	if sessionID == "" || projectDir == "" {
		return
	}
	_ = os.WriteFile(SessionHintPath(sessionID), []byte(projectDir), 0o644)
}

// CleanupSessionHint removes the session-scoped hint file.
func CleanupSessionHint(sessionID string) {
	if sessionID == "" {
		return
	}
	_ = os.Remove(SessionHintPath(sessionID))
}

// CleanupGlobalHint removes the legacy global hint file if it exists.
// Called once at startup to clean up stale state from older versions.
func CleanupGlobalHint() {
	_ = os.Remove(filepath.Join(os.TempDir(), "wipnote-project-dir.hint"))
}

// SubagentContext holds the identity of a subagent written at SubagentStart
// so that later PreToolUse/PostToolUse hook subprocesses (which cannot read
// CLAUDE_ENV_FILE) can still resolve their agent_id and parent_event_id.
type SubagentContext struct {
	AgentID       string    `json:"agent_id"`
	ParentEventID string    `json:"parent_event_id"`
	StartedAt     time.Time `json:"started_at"`
}

// subagentHintDir returns the directory used for per-subagent hint files.
func subagentHintDir(sessionID string) string {
	return filepath.Join(os.TempDir(), "wipnote-subagents", sessionID)
}

// WriteSubagentHint persists the subagent context to a per-subagent file so
// that PreToolUse/PostToolUse hook processes can resolve it via
// ReadSubagentHint when CLAUDE_ENV_FILE is unset.
func WriteSubagentHint(sessionID, agentID, parentEventID string) {
	if sessionID == "" || agentID == "" {
		return
	}
	dir := subagentHintDir(sessionID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	ctx := SubagentContext{
		AgentID:       agentID,
		ParentEventID: parentEventID,
		StartedAt:     time.Now().UTC(),
	}
	data, err := json.Marshal(ctx)
	if err != nil {
		return
	}
	path := filepath.Join(dir, agentID+".json")
	_ = os.WriteFile(path, data, 0o644)
}

// ReadSubagentHint reads the most recently started subagent context for a
// session. When multiple subagents are active concurrently, it returns the
// one with the latest StartedAt timestamp.
// Returns a zero SubagentContext when no hint files exist.
func ReadSubagentHint(sessionID string) SubagentContext {
	if sessionID == "" {
		return SubagentContext{}
	}
	dir := subagentHintDir(sessionID)
	entries, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(entries) == 0 {
		return SubagentContext{}
	}
	var best SubagentContext
	for _, path := range entries {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var ctx SubagentContext
		if err := json.Unmarshal(data, &ctx); err != nil {
			continue
		}
		if best.AgentID == "" || ctx.StartedAt.After(best.StartedAt) {
			best = ctx
		}
	}
	return best
}

// CleanupSubagentHint removes the hint file for a specific subagent.
// Called from SubagentStop so stale files do not linger between sessions.
func CleanupSubagentHint(sessionID, agentID string) {
	if sessionID == "" || agentID == "" {
		return
	}
	path := filepath.Join(subagentHintDir(sessionID), agentID+".json")
	_ = os.Remove(path)
}

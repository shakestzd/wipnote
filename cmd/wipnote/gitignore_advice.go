package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/commitqueue"
)

// gitignore_advice.go — detection and explanation of the ".wipnote/ is
// gitignored" misconfiguration (GH#172, bug-e59a0d57).
//
// The privacy instinct behind ignoring .wipnote/ is correct: session
// transcripts under .wipnote/sessions/ contain user prompts verbatim. But the
// work-item artifacts (features/, bugs/, spikes/, tracks/) MUST reach git —
// every deferred artifact-commit intent names one, and an intent against an
// ignored path can never succeed. Without a probe the queue retried blind,
// dead-lettered real state, and `check --gate` pointed at `commit-queue flush`,
// the one action that cannot work. These helpers turn one `git check-ignore`
// call into a targeted explanation.

// wipnoteGitignoreAdvice is the remediation appended to every ignored-path
// message: keep prompts private by ignoring the session/telemetry paths by
// name instead of the whole tree. The nested-ignore caveat matters: a
// trailing-slash `.wipnote/` rule stops git descending, so a `!` negation
// inside is silently ignored; only `.wipnote/*` lets a negation apply.
const wipnoteGitignoreAdvice = "wipnote needs its work-item artifacts committed. " +
	"If you are ignoring .wipnote/ to keep prompts out of git, ignore " +
	".wipnote/sessions/ (and the other runtime paths listed in .wipnote/.gitignore) " +
	"instead of the whole tree. Note: a `.wipnote/` rule blocks any `!` negation " +
	"beneath it — use `.wipnote/*` with `!.wipnote/features/` etc. if you negate."

// isGitIgnored reports whether relPath (repo-relative) is ignored by git in
// repoRoot, and names the matching rule as "<source>:<line>:<pattern>". Only
// untracked paths can be ignored (git check-ignore skips tracked files), which
// is exactly the case where `git add` refuses the path. Any git error
// (not a repo, git missing) reads as "not ignored" so the probe can never
// block a commit that git itself would accept.
//
// The decision comes from plain `check-ignore -q`. The verbose form cannot
// make it: `-v` also prints (and exits 0 for) a path whose last matching rule
// is a `!` negation, so a repo that re-includes `!.wipnote/**/*.html` would be
// reported as ignoring the very artifacts it un-ignores.
func isGitIgnored(repoRoot, relPath string) (rule string, ignored bool) {
	if exec.Command("git", "-C", repoRoot, "check-ignore", "-q", "--", relPath).Run() != nil {
		return "", false // exit 1 = not ignored; 128 = not a repo/other error
	}
	out, err := exec.Command("git", "-C", repoRoot, "check-ignore", "-v", "--", relPath).Output()
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(string(out))
	if line == "" {
		return "", false
	}
	// Format: <source>:<linenum>:<pattern><TAB><pathname>
	if tab := strings.IndexByte(line, '\t'); tab >= 0 {
		line = line[:tab]
	}
	return line, true
}

// gitIgnoredIntentError returns an error wrapping commitqueue.ErrPathIgnored
// naming the first of relPaths that git ignores, or nil when none is ignored.
func gitIgnoredIntentError(repoRoot string, relPaths []string) error {
	for _, rel := range relPaths {
		if rule, ignored := isGitIgnored(repoRoot, rel); ignored {
			return fmt.Errorf("commit-queue: %s is ignored by git rule %s, so this intent can never succeed. %s: %w",
				filepath.ToSlash(rel), rule, wipnoteGitignoreAdvice, commitqueue.ErrPathIgnored)
		}
	}
	return nil
}

// warnIfIntentPathsIgnored prints the ignored-path explanation to w at enqueue
// time so the operator learns about the misconfiguration when the intent is
// recorded, not after five silent retries. The intent is still recorded — the
// artifact state it names is real and the queue is where `check --gate` looks
// for it — so this is advisory only.
func warnIfIntentPathsIgnored(w io.Writer, repoRoot string, relPaths []string) {
	if err := gitIgnoredIntentError(repoRoot, relPaths); err != nil {
		fmt.Fprintf(w, "warning: %v\n", err)
	}
}

// warnIfNewStoreIgnored is init's warning that git ignores store folders whose
// files must be committed (GH#172). It returns true when it printed one.
func warnIfNewStoreIgnored(w io.Writer, repoRoot string) bool {
	var ignored []ignoredStoreFolder
	if isGitRepo(repoRoot) {
		ignored = ignoredStoreFolders(repoRoot)
	} else {
		ignored = ignoredStoreFoldersBeforeGitInit(repoRoot)
	}
	if len(ignored) == 0 {
		return false
	}
	fmt.Fprintln(w, "warning: git ignores these store folders, so new files in them can never be committed:")
	for _, f := range ignored {
		fmt.Fprintf(w, "  %s by git rule %s\n", f.path, f.rule)
	}
	fmt.Fprintf(w, "  %s\n", wipnoteGitignoreAdvice)
	return true
}

// ignoredStoreFoldersBeforeGitInit answers for a folder that is not a git
// repository yet. It copies the folder's .gitignore into a throwaway repository,
// so git still applies the rules. Any error reads as "not ignored".
func ignoredStoreFoldersBeforeGitInit(root string) []ignoredStoreFolder {
	rules, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if err != nil {
		return nil
	}
	tmp, err := os.MkdirTemp("", "wipnote-ignore-probe-*")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(tmp)
	if os.WriteFile(filepath.Join(tmp, ".gitignore"), rules, 0o600) != nil ||
		exec.Command("git", "init", "-q", tmp).Run() != nil {
		return nil
	}
	return ignoredStoreFolders(tmp)
}

// reportIgnoredStore is `launcher doctor`'s check for the same fault. It prints
// nothing when the store is healthy or lives outside the repo.
func reportIgnoredStore(w io.Writer, repoRoot string) {
	// The store may be the main checkout's, and a .wipnote/ here may hold only
	// runtime files, so the store resolver decides which folder git must accept.
	owner := paths.StoreOwnerFor(repoRoot)
	if owner == "" || paths.IsExternalStore(owner) {
		return
	}
	ignored := ignoredStoreFolders(owner)
	if len(ignored) == 0 {
		return
	}
	fmt.Fprintln(w, "--- .wipnote store ---")
	for _, f := range ignored {
		fmt.Fprintf(w, "  IGNORED: new files in %s by git rule %s\n", f.path, f.rule)
	}
	fmt.Fprintf(w, "  remediation: %s\n\n", wipnoteGitignoreAdvice)
}

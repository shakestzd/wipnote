package main

// `wipnote pr tidy` rewrites a branch to one commit per work item
// (feat-a2deb179). It runs `git rebase -i` with a todo list written in
// advance, so git itself replays and reorders the commits. A backup ref is
// written first. A conflict, or a final tree that differs from the old one,
// puts the branch back on the backup.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// prTidyOptions are the flags of `pr tidy`.
type prTidyOptions struct {
	DryRun      bool
	AllowPushed bool
}

// prTidyResult says what tidy did.
type prTidyResult struct {
	Groups    []prPlanGroup
	BackupRef string
	Rewritten bool
}

// runPRTidy plans and, unless DryRun, applies the rewrite in dir.
func runPRTidy(dir, base string, opts prTidyOptions, w io.Writer) (*prTidyResult, error) {
	branch, err := prTidyPreflight(dir)
	if err != nil {
		return nil, err
	}
	r, err := loadPRRange(dir, base)
	if err != nil {
		return nil, err
	}
	for _, c := range r.Commits {
		if len(c.Parents) > 1 {
			return nil, fmt.Errorf("cannot tidy: %s is a merge commit; run git rebase %s first", c.Short, r.Base)
		}
	}
	pushed, err := prPushedCommits(dir, r)
	if err != nil {
		return nil, err
	}
	res := &prTidyResult{Groups: planPRTidy(r.Commits)}
	writePRTidyPlan(w, res.Groups)
	if !prPlanChanges(res.Groups) {
		fmt.Fprintln(w, "Nothing to tidy: each work item already has one commit.")
		return res, nil
	}
	if opts.DryRun {
		fmt.Fprintln(w, "Dry run: nothing changed.")
		return res, nil
	}
	// A preview and a branch with nothing to tidy rewrite nothing, so only a
	// real rewrite of pushed commits needs the flag.
	if pushed > 0 && !opts.AllowPushed {
		return res, fmt.Errorf("cannot tidy: %d commits in the range are already on the upstream branch; rerun with --allow-pushed to rewrite them", pushed)
	}
	if err := prApplyTidy(dir, branch, r, res, w); err != nil {
		return res, err
	}
	if pushed > 0 {
		fmt.Fprintln(w, "These commits were pushed before. The next push needs --force-with-lease. wipnote did not push.")
	}
	return res, nil
}

// prApplyTidy writes the backup, rebases and checks the tree.
func prApplyTidy(dir, branch string, r *prRange, res *prTidyResult, w io.Writer) error {
	// Everything is pinned to the head the plan was made from. A commit that
	// lands on the branch after the plan is in no todo line and would be lost.
	if head, err := prGit(dir, "rev-parse", "HEAD"); err != nil || head != r.Head {
		return fmt.Errorf("cannot tidy: the branch moved while the plan was made (was %s); run wipnote pr tidy again", shortSHA(r.Head))
	}
	treeBefore, err := prGit(dir, "rev-parse", r.Head+"^{tree}")
	if err != nil {
		return err
	}
	backup, err := prWriteBackup(dir, branch, r.Head)
	if err != nil {
		return err
	}
	res.BackupRef = backup
	fmt.Fprintf(w, "Backup: %s\nRestore with: git reset --hard %s\n", backup, backup)
	if err := prRebaseGroups(dir, r, res.Groups); err != nil {
		return prRestore(dir, backup, err)
	}
	treeAfter, err := prGit(dir, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return prRestore(dir, backup, err)
	}
	if treeAfter != treeBefore {
		return prRestore(dir, backup, fmt.Errorf("the rewritten tree %s differs from the old tree %s", shortSHA(treeAfter), shortSHA(treeBefore)))
	}
	res.Rewritten = true
	fmt.Fprintf(w, "Tidied: %d commits, tree unchanged (%s).\n", len(res.Groups), shortSHA(treeAfter))
	return nil
}

// prTidyPreflight refuses a state a rewrite could damage and returns the
// current branch name.
func prTidyPreflight(dir string) (string, error) {
	branch, err := prGit(dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || branch == "" {
		return "", errors.New("cannot tidy: HEAD is detached; check out the branch first")
	}
	for _, p := range []string{"rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD"} {
		if prGitPathExists(dir, p) {
			return "", fmt.Errorf("cannot tidy: a rebase, merge or cherry-pick is in progress (%s); finish or abort it first", p)
		}
	}
	if err := prRefuseDirty(dir, "cannot tidy"); err != nil {
		return "", err
	}
	return branch, nil
}

// prPushedCommits counts the range's commits that the upstream already holds.
// A branch with no upstream has none.
func prPushedCommits(dir string, r *prRange) (int, error) {
	upstream, err := prGit(dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if err != nil || upstream == "" {
		return 0, nil
	}
	out, err := prGit(dir, "rev-list", r.MergeBase+".."+upstream)
	if err != nil {
		return 0, err
	}
	onUpstream := map[string]bool{}
	for _, sha := range strings.Fields(out) {
		onUpstream[sha] = true
	}
	n := 0
	for _, c := range r.Commits {
		if onUpstream[c.SHA] {
			n++
		}
	}
	return n, nil
}

// prWriteBackup creates refs/wipnote/backup/<branch>/<UTC timestamp> at head.
// It never overwrites a ref: a second backup in the same second gets a suffix.
func prWriteBackup(dir, branch, head string) (string, error) {
	var last error
	stamp := time.Now().UTC().Format("20060102T150405Z")
	base := "refs/wipnote/backup/" + branch + "/" + stamp
	for i := 1; i <= 20; i++ {
		ref := base
		if i > 1 {
			ref = fmt.Sprintf("%s-%d", base, i)
		}
		_, err := prGit(dir, "update-ref", ref, head, "")
		if err == nil {
			return ref, nil
		}
		last = err
	}
	return "", fmt.Errorf("cannot write a backup ref under %s: %w", base, last)
}

// prRebaseGroups runs `git rebase -i` with the plan as its todo list.
func prRebaseGroups(dir string, r *prRange, groups []prPlanGroup) error {
	tmp, err := os.MkdirTemp("", "wipnote-pr-tidy-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	todo, err := prTodoList(tmp, groups)
	if err != nil {
		return err
	}
	todoPath := filepath.Join(tmp, "todo")
	if err := os.WriteFile(todoPath, []byte(todo), 0o644); err != nil {
		return err
	}
	env := []string{"GIT_SEQUENCE_EDITOR=cp -- " + shellQuote(todoPath)}
	_, err = prGitEnvRun(dir, env,
		"-c", "rebase.autoSquash=false", "-c", "rebase.updateRefs=false",
		"-c", "rebase.missingCommitsCheck=error", "-c", "rebase.abbreviateCommands=false",
		"rebase", "--interactive", "--empty=keep", "--no-autosquash", r.MergeBase)
	if err != nil {
		return prConflictError(dir, r, err)
	}
	return nil
}

// prTodoList writes each group's message file and returns the todo list.
func prTodoList(tmp string, groups []prPlanGroup) (string, error) {
	var b strings.Builder
	for i, g := range groups {
		fmt.Fprintf(&b, "pick %s\n", g.Commits[0].SHA)
		if len(g.Commits) == 1 {
			continue
		}
		for _, c := range g.Commits[1:] {
			fmt.Fprintf(&b, "fixup %s\n", c.SHA)
		}
		msgPath := filepath.Join(tmp, fmt.Sprintf("message-%d.txt", i))
		if err := os.WriteFile(msgPath, []byte(prGroupMessage(g)), 0o644); err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "exec git commit --quiet --amend --no-verify --allow-empty --cleanup=verbatim --file %s\n", shellQuote(msgPath))
	}
	return b.String(), nil
}

// prConflictError names the commit the rebase stopped on, the files that
// conflicted and the other commits in the range that touch them.
func prConflictError(dir string, r *prRange, cause error) error {
	var stopped *prCommit
	done := strings.Split(strings.TrimSpace(prReadGitPath(dir, "rebase-merge/done")), "\n")
	if fields := strings.Fields(done[len(done)-1]); len(fields) >= 2 {
		for i := range r.Commits {
			if strings.HasPrefix(r.Commits[i].SHA, fields[1]) {
				stopped = &r.Commits[i]
			}
		}
	}
	if stopped == nil {
		return fmt.Errorf("rebase failed: %w", cause)
	}
	files, _ := prGit(dir, "diff", "--name-only", "--diff-filter=U")
	var conflicted []string // one path per line: a path can hold spaces
	for _, f := range strings.Split(files, "\n") {
		if f != "" {
			conflicted = append(conflicted, f)
		}
	}
	if len(conflicted) == 0 {
		// Not a conflict: an empty result, a missing identity, a failed exec.
		return fmt.Errorf("rebase stopped on %s %q: %w", stopped.Short, stopped.Subject, cause)
	}
	var others []string
	for _, c := range r.Commits {
		if c.SHA != stopped.SHA && prTouchesAny(c, conflicted) {
			others = append(others, fmt.Sprintf("%s %q", c.Short, c.Subject))
		}
	}
	return fmt.Errorf("commit %s %q collided with %s in %s when moved into its work item's commit",
		stopped.Short, stopped.Subject, strings.Join(others, ", "), strings.Join(conflicted, ", "))
}

func prTouchesAny(c prCommit, paths []string) bool {
	for _, f := range c.Files {
		for _, p := range paths {
			if f.Path == p {
				return true
			}
		}
	}
	return false
}

// prRestore puts the branch back as it was. An unfinished rebase is aborted,
// which restores the branch as git found it, including a commit that landed
// after the plan. Only a finished rebase is undone by a reset to the backup.
func prRestore(dir, backup string, cause error) error {
	if prGitPathExists(dir, "rebase-merge") || prGitPathExists(dir, "rebase-apply") {
		if _, err := prGit(dir, "rebase", "--abort"); err != nil {
			return fmt.Errorf("%v; git rebase --abort also failed: %v; the old commits are at %s", cause, err, backup)
		}
		return fmt.Errorf("%w; the rebase was aborted and the branch is as it was (backup %s)", cause, backup)
	}
	if _, err := prGit(dir, "reset", "--quiet", "--hard", backup); err != nil {
		return fmt.Errorf("%v; restoring %s also failed: %v", cause, backup, err)
	}
	return fmt.Errorf("%w; the branch is restored to %s", cause, backup)
}

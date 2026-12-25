package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/shakestzd/wipnote/core/guardprofile"
	"github.com/shakestzd/wipnote/core/paths"
)

// strayRename moves the folder. Tests replace it.
var strayRename = os.Rename

// applyStrayRemoval moves the folder into the store's archive, copies the guard
// profile when the store has none, and says what is left for the owner to do.
// The move comes first, so a move that fails leaves the store's content as it was.
func applyStrayRemoval(w io.Writer, plan *strayPlan) error {
	moved, err := archiveStray(plan)
	if err != nil {
		return fmt.Errorf("store remove-stray: %s was not moved: %w", plan.dir, err)
	}
	if err := settleMovedStray(w, plan, moved); err != nil {
		if back := strayRename(moved, plan.dir); back != nil {
			return fmt.Errorf("store remove-stray: %w; the folder is now %s and could not be put back: %v", err, moved, back)
		}
		_ = os.Remove(filepath.Dir(moved)) // empty now; a leftover does no harm
		return fmt.Errorf("store remove-stray: %w; %s was put back", err, plan.dir)
	}
	fmt.Fprintf(w, "\nMoved %s to %s.\nDelete that copy once you miss nothing from it.\n", plan.dir, moved)
	if owner := paths.StoreOwnerFor(plan.codeRoot); owner != "" {
		fmt.Fprintf(w, "wipnote now reads %s here.\n", filepath.Join(owner, ".wipnote"))
	}
	if n := len(plan.tracked); n > 0 {
		fmt.Fprintf(w, "Git tracked %d file(s) in it. Record the removal, or the next checkout brings them back:\n", n)
		fmt.Fprintf(w, "  git -C %s commit -m \"chore(wipnote): remove the stray in-repo .wipnote/\" -- .wipnote\n", shellQuote(plan.codeRoot))
	}
	for _, wt := range otherWorktreesWithFolder(plan.codeRoot) {
		fmt.Fprintf(w, "Another worktree has the folder too: wipnote store remove-stray %s\n", shellQuote(wt))
	}
	fmt.Fprintln(w, "If the folder comes back, a session that started earlier still writes to it. End that session and run this again.")
	return nil
}

// archiveStray renames the folder to archive/stray/<name>/.wipnote in the store.
// A rename takes every file along, one written since the plan was made included.
// The copy keeps the name .wipnote, so the plan's checks can read it there.
func archiveStray(plan *strayPlan) (string, error) {
	name := filepath.Base(plan.codeRoot) + "-" + time.Now().UTC().Format("20060102T150405.000000000Z")
	dir, err := strayArchiveDir(plan.store, name)
	if err != nil {
		return "", err
	}
	holder := filepath.Join(dir, name)
	if err := os.Mkdir(holder, 0o700); err != nil {
		return "", err
	}
	dest := filepath.Join(holder, filepath.Base(plan.dir))
	if err = strayRename(plan.dir, dest); err != nil {
		_ = os.Remove(holder) // empty; a leftover does no harm
	}
	if errors.Is(err, syscall.EXDEV) {
		return "", fmt.Errorf("the store is on another disk (%s); move the folder yourself", dir)
	}
	return dest, err
}

// strayArchiveDir makes the store's archive/stray and checks that git ignores
// name in it, because session records and logs can hold secrets. It follows no
// link and never writes to a .gitignore that is already there.
func strayArchiveDir(store, name string) (string, error) {
	dir := filepath.Join(store, ".wipnote")
	for _, part := range []string{"archive", "stray"} {
		dir = filepath.Join(dir, part)
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
		if fi, err := os.Lstat(dir); err != nil {
			return "", err
		} else if !fi.IsDir() {
			return "", fmt.Errorf("%s is not a folder (a link or a file)", dir)
		}
	}
	policy := filepath.Join(dir, ".gitignore")
	f, err := os.OpenFile(policy, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err == nil {
		_, err = f.WriteString("*\n")
		err = errors.Join(err, f.Close())
	}
	if err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	if _, err := paths.GitOutput(store, "check-ignore", "--quiet", "--", ".wipnote/archive/stray/"+name); err != nil {
		return "", fmt.Errorf("git does not ignore files in %s, or could not say (%w); check %s", dir, err, policy)
	}
	return dir, nil
}

// settleMovedStray applies the plan's own checks to the moved folder, because a
// session or the store may have changed since the plan was made. It then copies
// the guard profile when the plan says so. An error means the folder must go back.
func settleMovedStray(w io.Writer, plan *strayPlan, moved string) error {
	now := &strayPlan{codeRoot: filepath.Dir(moved), dir: moved, store: plan.store}
	var err error
	if now.entries, err = classifyStrayEntries(moved); err != nil {
		return err
	}
	if b := strayBlockers(now); len(b) > 0 {
		// The folder goes back, so name its files by the path they will have.
		reasons := strings.ReplaceAll(strings.Join(b, " "), moved, plan.dir)
		return fmt.Errorf("the check after the move failed: %s", reasons)
	}
	if !bytes.Equal(now.profile, plan.profile) || now.moveProfile != plan.moveProfile {
		return errors.New("a guard profile changed during the move, here or in the store; run this again")
	}
	if plan.moveProfile {
		return installStrayProfile(w, plan.store, now.profile)
	}
	return nil
}

// installStrayProfile writes profile into the store, which has none, and commits
// it in the store's own repo. It takes the bytes that were checked, because the
// moved file can still change.
func installStrayProfile(w io.Writer, store string, profile []byte) error {
	dst := filepath.Join(store, filepath.FromSlash(guardprofile.RelPath))
	// The file is gone, so any status is a change the user has not committed, such
	// as a staged edit or removal. The commit below would replace it.
	if tracked, err := paths.GitOutput(store, "status", "--porcelain", "--", guardprofile.RelPath); err != nil {
		return fmt.Errorf("ask git about the store's guard profile: %w", err)
	} else if tracked != "" {
		return fmt.Errorf("git in %s has an uncommitted change to %s; restore the file or commit its removal, then run this again", store, guardprofile.RelPath)
	}
	copied, err := writeNewFile(bytes.NewReader(profile), 0o644, dst)
	if err != nil {
		return fmt.Errorf("copy the guard profile to %s: %w", dst, err)
	}
	if !copied {
		return fmt.Errorf("the store gained a guard profile (%s) since the check; run this again", dst)
	}
	fmt.Fprintf(w, "\nCopied the guard profile to %s.\n", dst)
	if err := commitStrayProfile(store); err != nil {
		fmt.Fprintf(w, "warning: the profile is in the store but the store commit failed: %v\n", err)
	}
	return nil
}

// commitStrayProfile commits only the profile. It uses paths.GitOutput so that
// an inherited GIT_DIR cannot send the commit to another repo.
func commitStrayProfile(store string) error {
	_, err := withGitMutationLock(store, func() ([]byte, error) {
		if _, err := paths.GitOutput(store, "add", "--", guardprofile.RelPath); err != nil {
			return nil, err
		}
		_, err := paths.GitOutput(store, "commit", "--quiet", "--no-verify",
			"-m", "chore(wipnote): keep the guard profile from the in-repo folder", "--", guardprofile.RelPath)
		return nil, err
	})
	return err
}

// otherWorktreesWithFolder lists the repo's other checkouts that hold a
// .wipnote/ of their own.
func otherWorktreesWithFolder(codeRoot string) []string {
	out, err := paths.GitOutput(codeRoot, "worktree", "list", "--porcelain")
	if err != nil {
		return nil // only a hint: the folder is already moved
	}
	var found []string
	for _, line := range strings.Split(out, "\n") {
		wt, ok := strings.CutPrefix(line, "worktree ")
		if !ok || sameRealDir(wt, codeRoot) {
			continue
		}
		if fi, err := os.Lstat(filepath.Join(wt, ".wipnote")); err == nil && fi.IsDir() {
			found = append(found, wt)
		}
	}
	sort.Strings(found)
	return found
}

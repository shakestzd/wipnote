package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/guardprofile"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/worktree"
	"github.com/shakestzd/wipnote/internal/bgproc"
	"github.com/spf13/cobra"
)

// A launcher, `guard init` or a running session can leave a .wipnote/ in a
// repo whose store is app-owned (bug-3b6dcfb8). The folder holds a guard
// profile or runtime files and no work items. The hook on .wipnote/ stops an
// agent from deleting it, so this command is the way to remove it
// (feat-b2690a5d). One entry it does not know, or one that marks a store, and
// the folder stays. It names entries by folder and file name only, so it moves
// the folder into the store's archive and deletes nothing.

// strayLiveProcs lists the processes that may still use root's .wipnote/. An
// error means that could not be checked. Tests replace it.
var strayLiveProcs = func(root string) ([]bgproc.Proc, error) {
	return bgproc.InUse(context.Background(), root, doctorInspectOpts())
}

const storeRemoveStrayHelp = `A project whose store is app-owned (under ~/.wipnote/projects) needs no
.wipnote/ in its folder. A launcher, guard setup or a running session can
still leave one there, with a guard profile or runtime files and no work
items. This removes that folder. With no argument it looks at the top of the
checkout you are in. Give a folder to look at another checkout or worktree.

It lists what it found and changes nothing unless you pass --apply. With
--apply it moves the folder to archive/stray in the store and deletes nothing.
Delete that copy yourself once you miss nothing from it.

It moves the folder only when all of this holds:
  - An app-owned store serves the project.
  - The folder holds no work-item folder (features/, bugs/, spikes/, tracks/,
    plans/, specs/) and no styles.css. Those mark a store.
  - Every entry is a runtime file wipnote knows (logs/, sessions/, locks, pid
    files) or guard-profile.yaml.
  - No running wipnote background process may still use it, as far as the
    lease and pid files in it tell.
  - The folder and the store are on the same disk.

When one of these cannot be checked, the folder stays and the reason is shown.
A writer in a container counts as running while its heartbeat is fresh. So a
writer that crashed can keep the folder for up to 30 seconds.

It checks again after the move, and puts the folder back when a check fails.
It cannot see a process that starts after that last check. Such a process may
make a new .wipnote/ in the project. Start no session while this runs.

It copies a guard profile to the app-owned store when the store has none. When
both have one, the folder stays if the guards differ or a profile is not valid.
It also stays if its profile is approved and the store's is not. Who approved a
profile, and when, does not count as a difference.

Files that git tracks leave the working tree only. It prints the git commit
that records the removal.`

func storeRemoveStrayCmd() *cobra.Command {
	var apply bool
	cmd := &cobra.Command{
		Use:   "remove-stray [folder]",
		Short: "Remove a stray .wipnote/ from a repo that an app-owned store serves",
		Long:  storeRemoveStrayHelp,
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := ""
			if len(args) == 1 {
				dir = args[0]
			}
			return runStoreRemoveStray(cmd.OutOrStdout(), dir, apply)
		},
	}
	cmd.Flags().BoolVar(&apply, "apply", false, "move the folder to the store's archive (default: list what would move)")
	return cmd
}

// strayEntry is one top-level entry of the folder and what it is.
type strayEntry struct {
	name string
	kind string // strayKind*
}

const (
	strayKindRuntime = "runtime"
	strayKindProfile = "guard profile"
	strayKindStore   = "store content"
	strayKindUnknown = "unknown"
)

// strayPlan is what the command found and what stops the removal, if anything.
type strayPlan struct {
	codeRoot    string // the checkout whose .wipnote/ is examined
	dir         string // codeRoot/.wipnote, or "" when there is none
	store       string // the shadow root that serves the project
	entries     []strayEntry
	profile     []byte // guard-profile.yaml as it was checked, or nil
	profileNote string // what happens to guard-profile.yaml; "" when there is none
	moveProfile bool   // copy the profile into the store after the move
	tracked     []string
	blockers    []string
}

func runStoreRemoveStray(w io.Writer, dir string, apply bool) error {
	plan, err := planStrayRemoval(dir)
	if err != nil {
		return fmt.Errorf("store remove-stray: %w", err)
	}
	if plan.dir == "" {
		fmt.Fprintf(w, "No .wipnote/ in %s. Nothing to remove.\n", plan.codeRoot)
		return nil
	}
	printStrayPlan(w, plan)
	if len(plan.blockers) > 0 {
		fmt.Fprintf(w, "\n%s stays. Reasons:\n", plan.dir)
		for _, b := range plan.blockers {
			fmt.Fprintf(w, "  - %s\n", b)
		}
		return fmt.Errorf("store remove-stray: %s was not removed", plan.dir)
	}
	if !apply {
		fmt.Fprintf(w, "\nDry run: would move %s to the store's archive. Nothing was changed. Pass --apply to move it.\n", plan.dir)
		return nil
	}
	return applyStrayRemoval(w, plan)
}

// planStrayRemoval examines dir's .wipnote/ (dir "" is the top of the current
// checkout). An error means the folder is not one this command ever removes. A
// plan with no dir means there is no .wipnote/ there.
func planStrayRemoval(dir string) (*strayPlan, error) {
	codeRoot, key, err := strayRoots(dir)
	if err != nil {
		return nil, err
	}
	if paths.IsReservedDir(codeRoot) {
		return nil, fmt.Errorf("%s holds wipnote's own home, which is never removed", codeRoot)
	}
	if paths.IsExternalStore(codeRoot) {
		return nil, fmt.Errorf("%s is an app-owned store, not a project folder", codeRoot)
	}
	plan := &strayPlan{codeRoot: codeRoot}
	strayDir := filepath.Join(codeRoot, ".wipnote")
	fi, err := os.Lstat(strayDir)
	if errors.Is(err, os.ErrNotExist) {
		return plan, nil
	}
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%s is not a folder (a link or a file); remove it yourself", strayDir)
	}
	plan.dir = strayDir
	if plan.store, err = strayServingStore(codeRoot, key); err != nil {
		return nil, err
	}
	if plan.entries, err = classifyStrayEntries(strayDir); err != nil {
		return nil, err
	}
	if plan.tracked, err = strayTrackedFiles(codeRoot); err != nil {
		return nil, err
	}
	plan.blockers = strayBlockers(plan)
	return plan, nil
}

// strayRoots gives the folder to examine and the folder its app-owned store is
// keyed by: the repo's main checkout, or the folder itself outside a repo.
func strayRoots(dir string) (codeRoot, key string, err error) {
	explicit := dir != ""
	if !explicit {
		if dir, err = os.Getwd(); err != nil {
			return "", "", err
		}
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return "", "", err
	}
	if fi, serr := os.Stat(dir); serr != nil || !fi.IsDir() {
		return "", "", fmt.Errorf("%s is not a folder", dir)
	}
	top, gerr := paths.GitOutput(dir, "rev-parse", "--show-toplevel")
	if gerr != nil || top == "" {
		if _, serr := os.Lstat(filepath.Join(dir, ".git")); serr == nil {
			return "", "", fmt.Errorf("git cannot read the repo at %s: %w", dir, gerr)
		}
		return dir, dir, nil // not in a repo: the folder keys its own store
	}
	if key = paths.MainRepoRoot(dir); key == "" {
		return "", "", fmt.Errorf("%s is in a repo at the top of the home folder, which has no project store", dir)
	}
	if !explicit {
		dir = top
	}
	return dir, key, nil
}

// strayServingStore is the shadow root that serves the project keyed by key,
// or an error when the in-repo folder is the only store the project can have.
func strayServingStore(codeRoot, key string) (string, error) {
	store := paths.ShadowRootFor(key)
	if !paths.IsStoreOwner(store) || !paths.IsExternalStore(store) || !sameRealDir(paths.CodeRoot(store), key) {
		return "", fmt.Errorf("no app-owned store serves %s, so its .wipnote/ is left alone (`wipnote init` makes one)", key)
	}
	// A store in the main checkout or in a folder nearer to codeRoot wins over
	// the app-owned one. Store content in codeRoot itself is a blocker later on.
	if owner := paths.StoreOwnerFor(codeRoot); !sameRealDir(owner, store) && !sameRealDir(owner, codeRoot) {
		return "", fmt.Errorf("the repo keeps its store in %s, so no app-owned store serves %s", filepath.Join(owner, ".wipnote"), codeRoot)
	}
	return store, nil
}

// sameRealDir compares two folders by real path.
func sameRealDir(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return ra == rb
}

// classifyStrayEntries names each top-level entry of the folder.
func classifyStrayEntries(strayDir string) ([]strayEntry, error) {
	des, err := os.ReadDir(strayDir)
	if err != nil {
		return nil, err
	}
	entries := make([]strayEntry, 0, len(des))
	for _, d := range des {
		entries = append(entries, strayEntry{name: d.Name(), kind: strayEntryKind(strayDir, d)})
	}
	return entries, nil
}

func strayEntryKind(strayDir string, d os.DirEntry) string {
	name := d.Name()
	switch {
	case paths.IsStoreMarker(name):
		return strayKindStore
	case d.IsDir():
		if worktree.IsRuntimeArtifact(name, true) || (name == "migrations" && onlyDoneMarkers(filepath.Join(strayDir, name))) {
			return strayKindRuntime
		}
		return strayKindUnknown
	case !d.Type().IsRegular() && d.Type() != os.ModeSocket:
		return strayKindUnknown // a link or a device: never guessed at
	case name == filepath.Base(guardprofile.RelPath):
		return strayKindProfile
	case name == ".gitignore", worktree.IsRuntimeArtifact(name, false): // a launcher writes .gitignore itself
		return strayKindRuntime
	}
	return strayKindUnknown
}

// onlyDoneMarkers reports a migrations/ folder that holds nothing but runtime
// files, such as the *.done markers a launch writes.
func onlyDoneMarkers(dir string) bool {
	des, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, d := range des {
		if !d.Type().IsRegular() || !worktree.IsRuntimeArtifact("migrations/"+d.Name(), false) {
			return false
		}
	}
	return true
}

// strayTrackedFiles lists the files under codeRoot/.wipnote that git tracks.
func strayTrackedFiles(codeRoot string) ([]string, error) {
	if paths.MainRepoRoot(codeRoot) == "" {
		return nil, nil // not in a repo
	}
	out, err := paths.GitOutput(codeRoot, "ls-files", "--", ".wipnote")
	if err != nil {
		return nil, fmt.Errorf("list the files git tracks: %w", err)
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

// strayEntryBlockers lists the reasons in the entries alone.
func strayEntryBlockers(entries []strayEntry) []string {
	var blockers, store, unknown []string
	for _, e := range entries {
		switch e.kind {
		case strayKindStore:
			store = append(store, e.name)
		case strayKindUnknown:
			unknown = append(unknown, e.name)
		}
	}
	if len(store) > 0 {
		blockers = append(blockers, fmt.Sprintf("It holds store content (%s), so it is a store and not a stray folder.", strings.Join(store, ", ")))
	}
	if len(unknown) > 0 {
		blockers = append(blockers, fmt.Sprintf("It holds entries wipnote does not know (%s). Move or delete them yourself, then run this again.", strings.Join(unknown, ", ")))
	}
	return blockers
}

// strayBlockers lists every reason the folder stays. It also settles what
// happens to the guard profile.
func strayBlockers(plan *strayPlan) []string {
	blockers := strayEntryBlockers(plan.entries)
	if slices.ContainsFunc(plan.entries, func(e strayEntry) bool { return e.kind == strayKindProfile }) {
		if b := settleStrayProfile(plan); b != "" {
			blockers = append(blockers, b)
		}
	}
	live, err := strayLiveProcs(plan.codeRoot)
	if err != nil {
		blockers = append(blockers, fmt.Sprintf("The processes that use it could not be checked (%v), so one may still run.", err))
	}
	for _, p := range live {
		blockers = append(blockers, fmt.Sprintf("A wipnote %s process (pid %d, named by %s) runs and may still use the folder. End the sessions that use it, then run this again. If that process serves another project, delete the file that names it yourself.", p.Kind, p.PID, p.Source))
	}
	return blockers
}

// settleStrayProfile compares the folder's guard profile with the store's. It
// returns a blocker, or "" with plan.profileNote and plan.moveProfile set.
func settleStrayProfile(plan *strayPlan) string {
	storeFile := filepath.Join(plan.store, filepath.FromSlash(guardprofile.RelPath))
	var err error
	if plan.profile, err = os.ReadFile(filepath.Join(plan.dir, filepath.Base(guardprofile.RelPath))); err != nil {
		return fmt.Sprintf("Its guard profile cannot be read (%v). Fix or delete it yourself.", err)
	}
	mine, err := guardprofile.Parse(plan.profile) // these bytes, which the store may get
	if err = errors.Join(err, guardprofile.Validate(mine)); err != nil {
		return fmt.Sprintf("Its guard profile cannot be used (%v). Fix or delete it yourself.", err)
	}
	theirs, err := loadValidProfile(plan.store)
	switch {
	case err != nil:
		return fmt.Sprintf("The store's guard profile %s cannot be used (%v). Fix it yourself.", storeFile, err)
	case theirs == nil:
		plan.moveProfile = true
		plan.profileNote = "the store has none: it is copied to " + storeFile
		return ""
	case guardprofile.Signature(mine) != guardprofile.Signature(theirs):
		return fmt.Sprintf("Its guard profile differs from the store's (%s). Compare the two and delete one yourself.", storeFile)
	case guardprofile.IsApproved(mine) && !guardprofile.IsApproved(theirs):
		return fmt.Sprintf("Its guard profile is approved and the store's copy (%s) is not. Run `wipnote guard init` to approve the store's, or delete one yourself.", storeFile)
	}
	plan.profileNote = "same guards as the store's"
	return ""
}

// loadValidProfile loads root's guard profile and rejects an invalid one. A
// signature leaves out phases it does not know, so it cannot show that two
// profiles are the same unless both are valid.
func loadValidProfile(root string) (*guardprofile.Profile, error) {
	p, err := guardprofile.Load(root)
	if err != nil {
		return nil, err
	}
	return p, guardprofile.Validate(p)
}

func printStrayPlan(w io.Writer, plan *strayPlan) {
	fmt.Fprintf(w, "In-repo folder:   %s\n", plan.dir)
	fmt.Fprintf(w, "App-owned store:  %s\n", filepath.Join(plan.store, ".wipnote"))
	if len(plan.entries) == 0 {
		fmt.Fprintln(w, "  (the folder is empty)")
	}
	for _, e := range plan.entries {
		note := ""
		if e.kind == strayKindProfile && plan.profileNote != "" {
			note = "  (" + plan.profileNote + ")"
		}
		fmt.Fprintf(w, "  %-14s %s%s\n", e.kind, e.name, note)
	}
	if n := len(plan.tracked); n > 0 {
		fmt.Fprintf(w, "Tracked by git:   %d file(s)\n", n)
	}
}

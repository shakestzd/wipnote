package main

import (
	"bytes"
	"os/exec"
	"strings"
	"time"
)

// patchIDProp names, on a committed_in edge, the commit's stable patch id: a
// hash of the change itself. A rebase, an amend and a reword all give a commit
// a new hash and keep its patch id, so the id says which commit a rewritten
// one became (feat-cef12cf2).
const patchIDProp = "patch_id"

// liveRefArgs select the commits a link may point at: those a branch, a remote
// branch, a tag or HEAD reaches. `--all` is wrong here. It also follows refs
// such as a `wipnote pr tidy` backup, which keep a rewritten commit alive.
var liveRefArgs = []string{"--branches", "--remotes", "--tags", "HEAD"}

// commitPatchID returns the stable patch id of one commit, or "" when the
// commit is missing or changes nothing (a merge, an empty commit).
func commitPatchID(repoRoot, hash string) string {
	diff, err := exec.Command("git", "-C", repoRoot, "diff-tree", "--root", "-p", "--no-color", "--no-ext-diff", hash).Output()
	if err != nil || len(diff) == 0 {
		return ""
	}
	ids := patchIDs(repoRoot, diff)
	for id := range ids {
		return id
	}
	return ""
}

// patchIDs runs `git patch-id --stable` over patch text that carries one or
// more commits, and maps each patch id to the commits that have it, in the
// order git listed them.
func patchIDs(repoRoot string, patch []byte) map[string][]string {
	cmd := exec.Command("git", "-C", repoRoot, "patch-id", "--stable")
	cmd.Stdin = bytes.NewReader(patch)
	out, err := cmd.Output()
	ids := map[string][]string{}
	if err != nil {
		return ids
	}
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) == 2 {
			ids[f[0]] = append(ids[f[0]], f[1])
		}
	}
	return ids
}

// livePatchIDs maps patch id to live commits, for commits committed at or
// after since. The bound keeps the diff work small: a rewritten commit is
// always committed after the commit it replaces.
func livePatchIDs(repoRoot string, since time.Time) map[string][]string {
	args := []string{"-C", repoRoot, "log", "-p", "--no-color", "--no-ext-diff", "--format=commit %H"}
	if !since.IsZero() {
		args = append(args, "--since="+since.Format(time.RFC3339))
	}
	patch, err := exec.Command("git", append(args, liveRefArgs...)...).Output()
	if err != nil {
		return map[string][]string{}
	}
	return patchIDs(repoRoot, patch)
}

// commitTime returns a commit's committer time, or the zero time when the
// commit object is gone.
func commitTime(repoRoot, hash string) time.Time {
	out, err := exec.Command("git", "-C", repoRoot, "log", "-1", "--format=%cI", hash).Output()
	if err != nil {
		return time.Time{}
	}
	at, _ := time.Parse(time.RFC3339, strings.TrimSpace(string(out)))
	return at
}

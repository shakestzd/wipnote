package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// reincludeAll is a .gitignore that ignores the store and re-includes every
// folder that must reach git.
func reincludeAll() string {
	rules := ".wipnote/*\n"
	for _, f := range storeFolders {
		if f.tracked {
			rules += "!.wipnote/" + f.dir + "/\n"
		}
	}
	return rules
}

// TestIgnoredStore_InitAndDoctorAgree runs both checks over the same rules. Each
// must name exactly the ignored folders, before and after `git init`.
func TestIgnoredStore_InitAndDoctorAgree(t *testing.T) {
	all := []string{"features", "bugs", "spikes", "tracks", "plans"}
	cases := []struct {
		name, gitignore string
		want            []string
	}{
		{"no rule", "", nil},
		{"runtime only", "# ok\n.wipnote/sessions/\n*.log\n", nil},
		{"whole tree", "node_modules/\n.wipnote/\n", all},
		{"bare", ".wipnote\n", all},
		{"anchored", "/.wipnote/\n", all},
		{"one folder", ".wipnote/bugs/\n", []string{"bugs"}},
		{"features re-included", ".wipnote/*\n!.wipnote/features/\n", all[1:]},
		{"all re-included", reincludeAll(), nil},
		{"by id prefix", ".wipnote/features/feat-*.html\n.wipnote/bugs/bug-*\n.wipnote/spikes/spk-*\n.wipnote/tracks/trk-*\n.wipnote/plans/plan-*\n", all},
		{"plan yaml only", ".wipnote/plans/*.yaml\n", []string{"plans"}},
		{"plan html only", ".wipnote/plans/*.html\n", []string{"plans"}},
		{"names the store never writes", ".wipnote/spikes/spike-*\n.wipnote/tracks/track-*\n.wipnote/bugs/*.yaml\n", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repoRoot, _ := setupIgnoredWipnoteRepo(t)
			// /tmp, because t.TempDir may sit inside this repository.
			plain, err := os.MkdirTemp("/tmp", "wipnote-no-git-*")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(plain) })
			for _, root := range []string{repoRoot, plain} {
				if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(tc.gitignore), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var doctor, initRepo, initPlain bytes.Buffer
			reportIgnoredStore(&doctor, repoRoot)
			warnIfNewStoreIgnored(&initRepo, repoRoot)
			warnIfNewStoreIgnored(&initPlain, plain)
			for who, out := range map[string]string{
				"doctor": doctor.String(), "init": initRepo.String(), "init before git": initPlain.String(),
			} {
				assertNamesFolders(t, who, out, all, tc.want)
			}
		})
	}
}

// assertNamesFolders checks which folders out pairs with a git rule. The advice
// text mentions folders too, but names no rule.
func assertNamesFolders(t *testing.T, who, out string, all, want []string) {
	t.Helper()
	var named []string
	for _, dir := range all {
		if strings.Contains(out, ".wipnote/"+dir+"/ by git rule .gitignore:") {
			named = append(named, dir)
		}
	}
	if strings.Join(named, ",") != strings.Join(want, ",") {
		t.Errorf("%s names %v, want %v:\n%s", who, named, want, out)
	}
	if len(want) == 0 && out != "" {
		t.Errorf("%s should stay silent:\n%s", who, out)
	}
}

// TestIgnoredStore_PolicyNoneNamesOnlyPlans: policy none commits and queues
// nothing for other items, but creating a plan still commits its files.
func TestIgnoredStore_PolicyNoneNamesOnlyPlans(t *testing.T) {
	repoRoot, _ := setupIgnoredWipnoteRepo(t)
	isolateProjectDir(t, repoRoot)
	projectDirFlag = repoRoot
	t.Cleanup(func() { projectDirFlag = "" })
	t.Setenv("WIPNOTE_ARTIFACT_COMMIT_POLICY", "none")

	check := func(want []string) {
		t.Helper()
		var doctor, initOut bytes.Buffer
		reportIgnoredStore(&doctor, repoRoot)
		warnIfNewStoreIgnored(&initOut, repoRoot)
		all := []string{"features", "bugs", "spikes", "tracks", "plans"}
		assertNamesFolders(t, "doctor", doctor.String(), all, want)
		assertNamesFolders(t, "init", initOut.String(), all, want)
	}

	check([]string{"plans"})
	if err := runPlanCreateYAML("Ignored plan", "", ""); err == nil {
		t.Error("creating a plan git ignores succeeded, so the report is wrong")
	}

	rules := ".wipnote/*\n!.wipnote/plans/\n"
	if err := os.WriteFile(filepath.Join(repoRoot, ".gitignore"), []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}
	check(nil)
	if err := runPlanCreateYAML("Tracked plan", "", ""); err != nil {
		t.Errorf("creating a plan git accepts: %v", err)
	}
}

// TestQueuedFoldersMustReachGit: a queued commit for a folder the ignored-store
// check skips would fail with no warning.
func TestQueuedFoldersMustReachGit(t *testing.T) {
	for _, f := range storeFolders {
		if f.queued && (!f.tracked || f.itemType == "") {
			t.Errorf("queued folder %q must be tracked and name its item type", f.dir)
		}
	}
}

// TestReportIgnoredStore_FollowsTheStoreInUse: a linked worktree uses the main
// checkout's store, and a .wipnote/ with only runtime files is no store.
func TestReportIgnoredStore_FollowsTheStoreInUse(t *testing.T) {
	repoRoot, _ := setupIgnoredWipnoteRepo(t)
	linked := filepath.Join(filepath.Dir(repoRoot), "linked")
	if out, err := exec.Command("git", "-C", repoRoot, "worktree", "add", "-q", linked).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var out bytes.Buffer
	if reportIgnoredStore(&out, linked); !strings.Contains(out.String(), "bugs") {
		t.Errorf("the main checkout's ignored store went unreported from a linked worktree: %q", out.String())
	}

	if err := os.RemoveAll(filepath.Join(repoRoot, ".wipnote")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoRoot, ".wipnote", "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if reportIgnoredStore(&out, repoRoot); out.Len() != 0 {
		t.Errorf("a folder with only runtime files was reported as a store: %q", out.String())
	}
}

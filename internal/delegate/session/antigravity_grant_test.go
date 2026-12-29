package session

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

// inRepoStore gives repo a store of its own, with a marker that makes it one.
func inRepoStore(t *testing.T, repo string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(repo, ".wipnote", "bugs"), 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(repo, ".wipnote")
}

// readWrite is the read and the write rule of each folder.
func readWrite(dirs ...string) []string {
	var out []string
	for _, d := range dirs {
		out = append(out, "read_file("+d+")", "write_file("+d+")")
	}
	return out
}

// wantGitRules is what a worker in the linked worktree named wt may do in repo's
// git folder: write what a commit writes, and read the rest.
func wantGitRules(repo, wt string) []string {
	git := filepath.Join(repo, ".git")
	return append(readWrite(git+"/objects", git+"/refs", git+"/logs", git+"/worktrees/"+wt), "read_file("+git+")")
}

// wantNoWrite fails when a rule lets agy write path: one that names it or a
// folder above it, since a folder rule covers everything in the folder.
func wantNoWrite(t *testing.T, rules []string, path string) {
	t.Helper()
	for _, rule := range rules {
		dir, write := strings.CutPrefix(rule, "write_file(")
		rel, err := filepath.Rel(strings.TrimSuffix(dir, ")"), path)
		if write && (err != nil || filepath.IsLocal(rel)) {
			t.Errorf("%s lets the worker write %s", rule, path)
		}
	}
}

func grantOf(t *testing.T, owner, cwd string) ([]string, string) {
	t.Helper()
	rules, note := AgyGrant(owner, cwd, nil, "")
	return rules.Allow, note
}

// The worktree's own git dir is writable as a folder, but not the files in it
// that choose git's config: a worker could name a hooks folder there, and git
// would run it outside the sandbox. agy lets a deny rule win over an allow rule.
func TestAgyGrant_DeniesTheConfigInTheWorktreesGitDir(t *testing.T) {
	repo := extRepo(t)
	inRepoStore(t, repo)
	wt := filepath.Join(filepath.Dir(repo), "wt")
	extGit(t, repo, "worktree", "add", "-q", "-b", "w", wt)
	dir := repo + "/.git/worktrees/wt"
	want := []string{"write_file(" + dir + "/config.worktree)", "write_file(" + dir + "/commondir)",
		"write_file(" + dir + "/gitdir)", "write_file(" + dir + "/modules)"}
	rules, note := AgyGrant(repo, wt, nil, "")
	if !slices.Equal(rules.Deny, want) || note != "" {
		t.Fatalf("deny %q (note %q)\nwant %q", rules.Deny, note, want)
	}
	info, _ := AgyWorkerGrant(Info{Name: "w1", Harness: HarnessAntigravity, Cwd: wt}, repo, "")
	if argv := strings.Join(BootArgv("wipnote", info, ""), " "); !strings.Contains(argv, `"deny":["`+strings.Join(want, `","`)+`"]`) {
		t.Fatalf("the boot line lacks the deny rules: %s", argv)
	}
	// With no git folder granted there is nothing to deny.
	if rules, _ := AgyGrant(repo, repo, nil, ""); len(rules.Deny) != 0 {
		t.Fatalf("main checkout: deny %q", rules.Deny)
	}
}

// agy's sandbox hides every folder outside the workspace, so a worktree worker
// could not read its work item or commit. It may write the store and the four
// git folders a Codex worker gets. The git folder itself, with config, hooks
// and info, is never writable: hooks run outside the sandbox.
func TestAgyGrant_WorktreeWorkerGetsTheStoreAndNarrowGitFolders(t *testing.T) {
	for _, kind := range []string{"in-repo", "app-owned"} {
		t.Run(kind, func(t *testing.T) {
			repo := extRepo(t)
			owner := repo
			var store []string
			if kind == "in-repo" {
				store = readWrite(inRepoStore(t, repo))
			} else {
				shadow, _, err := paths.CreateExternalStore(repo, paths.OriginInit, nil)
				if err != nil {
					t.Fatal(err)
				}
				// wipnote finds the store by its project.json.
				owner, store = shadow, append(readWrite(shadow+"/.wipnote"), "read_file("+shadow+"/project.json)")
			}
			wt := filepath.Join(repo, ".claude", "worktrees", "w1")
			extGit(t, repo, "worktree", "add", "-q", "-b", "delegate/w1", wt)

			got, note := grantOf(t, owner, wt)
			// The shadow root is a git repository too.
			for _, path := range []string{"", ".git", ".git/config", ".git/hooks/pre-commit", ".git/info/attributes", "project.json"} {
				if kind == "app-owned" {
					wantNoWrite(t, got, filepath.Join(owner, path))
				}
			}
			for _, path := range []string{"", "config", "hooks", "hooks/pre-commit", "info", "info/attributes", "packed-refs", "HEAD"} {
				wantNoWrite(t, got, filepath.Join(repo, ".git", path))
			}
			if want := append(slices.Clone(store), wantGitRules(repo, "w1")...); !slices.Equal(got, want) || note != "" {
				t.Fatalf("rules %q (note %q)\nwant  %q", got, note, want)
			}
			// In the main checkout the worker's own git folder is .git itself.
			if got, note := grantOf(t, owner, repo); !slices.Equal(got, store) || note != "" {
				t.Fatalf("main checkout: rules %q (note %q), want the store only", got, note)
			}
		})
	}
}

// The git folders are left out, with a reason the person can read, for another
// repository's checkout and for a repository the narrow list does not fit.
func TestAgyGrant_SaysWhyTheGitFoldersAreLeftOut(t *testing.T) {
	repo := extRepo(t)
	store := inRepoStore(t, repo)
	base := filepath.Dir(repo)
	other, wt := filepath.Join(base, "other"), filepath.Join(base, "wt")
	extGit(t, base, "clone", "-q", repo, other)
	extGit(t, repo, "worktree", "add", "-q", "-b", "w", wt)

	got, note := grantOf(t, repo, other)
	if !slices.Equal(got, readWrite(store)) || !strings.Contains(note, "not a worktree of this project") {
		t.Fatalf("another repository: rules %q, note %q", got, note)
	}
	logs := filepath.Join(repo, ".git", "logs")
	if err := os.RemoveAll(logs); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, ".git", "hooks"), logs); err != nil {
		t.Fatal(err)
	}
	got, note = grantOf(t, repo, wt)
	if !slices.Equal(got, readWrite(store)) || !strings.Contains(note, "symlink") || !strings.Contains(note, "cannot commit") {
		t.Fatalf("a linked git folder: rules %q, note %q", got, note)
	}
}

// agy's rules are action(target) strings whose escaping is not documented, so
// a folder whose name could be read as another one gets no rule.
func TestAgyGrant_LeavesOutAFolderTheRuleSyntaxCouldMisread(t *testing.T) {
	base := filepath.Dir(extRepo(t))
	for _, name := range []string{"a)b", "a(b", "a*b", "a?b", "a,b", "a[b]", "a{b}", `a\b`, `a"b`, "a\tb", "a~b", "a:b"} {
		dir := filepath.Join(base, "odd", name)
		inRepoStore(t, dir)
		if got, note := grantOf(t, dir, dir); len(got) != 0 || !strings.Contains(note, "store") {
			t.Errorf("%s: rules %q, note %q", name, got, note)
		}
	}
	for _, name := range []string{"my project", "Projekt-Übung_2.0+x@y", "Cafe\u0301", "हिन्दी"} {
		dir := filepath.Join(base, "fine", name)
		store := inRepoStore(t, dir)
		if got, _ := grantOf(t, dir, dir); !slices.Equal(got, readWrite(store)) {
			t.Errorf("%s: rules %q", name, got)
		}
	}

	odd := filepath.Join(base, "odd", "repo)")
	if err := os.MkdirAll(odd, 0o755); err != nil {
		t.Fatal(err)
	}
	extGit(t, odd, "init", "-q")
	extGit(t, odd, "commit", "-q", "--allow-empty", "-m", "first")
	wt := filepath.Join(base, "wt")
	extGit(t, odd, "worktree", "add", "-q", "-b", "w", wt)
	if got, note := grantOf(t, odd, wt); len(got) != 0 || !strings.Contains(note, "cannot commit") {
		t.Errorf("git folder: rules %q, note %q", got, note)
	}
}

// The grant travels in the one --settings value beside the folder's trust, and
// only an Antigravity worker gets it.
func TestAgyWorkerGrant_JoinsTheTrustOfTheBootLine(t *testing.T) {
	repo := extRepo(t)
	store := inRepoStore(t, repo)
	info, note := AgyWorkerGrant(Info{Name: "w1", Harness: HarnessAntigravity, Cwd: repo}, repo, "")
	want := []string{"wipnote", "antigravity", "--in-place", "--", "--settings",
		`{"permissions":{"allow":["read_file(` + store + `)","write_file(` + store + `)"]},"trustedWorkspaces":["` + repo + `"]}`}
	if got := BootArgv("wipnote", info, ""); !slices.Equal(got, want) || note != "" {
		t.Fatalf("argv %q (note %q)\nwant %q", got, note, want)
	}
	for _, h := range []string{HarnessClaude, HarnessCodex} {
		info, _ := AgyWorkerGrant(Info{Name: "w1", Harness: h, Cwd: repo}, repo, "")
		if got := BootArgv("wipnote", info, ""); slices.Contains(got, "--settings") {
			t.Errorf("a %s worker got --settings: %q", h, got)
		}
	}
}

// agy replaces the user's saved permission rules with the ones in --settings.
// A grant must carry the saved rules, or a worker would lose the user's own
// denials. Rules that wipnote cannot read leave the grant out, so agy keeps them.
func TestAgyGrant_KeepsTheUsersSavedRules(t *testing.T) {
	repo := extRepo(t)
	store := readWrite(inRepoStore(t, repo))
	for _, c := range []struct {
		saved string
		want  AgyRules
	}{
		{`{"permissions":{"allow":["command(make)"],"ask":["command(git push)"],"deny":["read_file(/secret)"]}}`,
			AgyRules{Allow: append(slices.Clone(store), "command(make)"), Ask: []string{"command(git push)"}, Deny: []string{"read_file(/secret)"}}},
		{`{"permissions":{}}`, AgyRules{Allow: store}},
		{`{"colorScheme":"dark"}`, AgyRules{Allow: store}},
		{`{"permissions":{"deny":"read_file(/secret)"}}`, AgyRules{}},
		{`{"permissions":{"never":["read_file(/secret)"]}}`, AgyRules{}},
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(c.saved), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, _ := AgyGrant(repo, repo, nil, path); !reflect.DeepEqual(got, c.want) {
			t.Errorf("saved %s: rules %+v\nwant %+v", c.saved, got, c.want)
		}
		// Nothing to grant: no rules of ours, so agy keeps the saved ones.
		if got, _ := AgyGrant(t.TempDir(), t.TempDir(), nil, path); !reflect.DeepEqual(got, AgyRules{}) {
			t.Errorf("nothing to grant, saved %s: rules %+v", c.saved, got)
		}
	}
}

package gitlink_test

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/worktree"
)

const item = "feat-0a1b2c3d"

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

func commit(t *testing.T, dir, file, body string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", file)
	run(t, dir, "commit", "-q", "-m", "change "+file)
	return run(t, dir, "rev-parse", "HEAD")
}

// project makes a repo served by an app-owned store that holds one item.
func project(t *testing.T) (repo, owner string) {
	t.Helper()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", filepath.Join(base, "home"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(base, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	cfg := "[user]\n\tname = t\n\temail = t@t\n[init]\n\tdefaultBranch = main\n"
	if err := os.WriteFile(filepath.Join(base, "gitconfig"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	repo = filepath.Join(base, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "init", "-q")
	commit(t, repo, "a.txt", "a")
	owner, _, err := paths.CreateExternalStore(repo, paths.OriginInit, func(dir string) error {
		if err := os.MkdirAll(filepath.Join(dir, "features"), 0o755); err != nil {
			return err
		}
		html := `<html><head><title>Add login page</title></head><body><article id="` + item +
			`" data-type="feature" data-status="todo"><header><h1>Add login page</h1></header></article></body></html>`
		return os.WriteFile(filepath.Join(dir, "features", item+".html"), []byte(html), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return repo, owner
}

func branch(t *testing.T, repo string) string {
	t.Helper()
	name, err := gitlink.BranchName(repo, item, "feature", "feature/"+item, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	run(t, repo, "checkout", "-q", "-b", name)
	return name
}

func TestBranchName_AppOwnedStoreUsesTheTitle(t *testing.T) {
	repo, owner := project(t)
	run(t, repo, "branch", "feature/add-login-page")
	name := branch(t, repo)
	if name != "feature/add-login-page-2" {
		t.Fatalf("branch = %q, want a free name made from the title", name)
	}
	again, _ := gitlink.BranchName(repo, item, "feature", "feature/"+item, "HEAD")
	if again != name {
		t.Errorf("second call = %q, want %q", again, name)
	}
	if got := gitlink.ItemOf(owner, name); got != item {
		t.Errorf("store maps the branch to %q, want %s", got, item)
	}
}

func TestBranchName_AfterAFailedStart(t *testing.T) {
	repo, owner := project(t)
	name, err := gitlink.BranchName(repo, item, "feature", "feature/"+item, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	commit(t, repo, "later.txt", "x") // the branch was never made and main moved
	again, _ := gitlink.BranchName(repo, item, "feature", "feature/"+item, "HEAD")
	if b := record(t, owner); again != name || b.BaseSHA != run(t, repo, "rev-parse", "HEAD") {
		t.Errorf("name=%q base=%s, want %q cut from the new HEAD", again, b.BaseSHA, name)
	}
	if err := gitlink.Forget(owner, name); err != nil || len(gitlink.ForItem(owner, item)) != 0 {
		t.Errorf("Forget left %v (%v)", gitlink.ForItem(owner, item), err)
	}
}

func TestBranchName_KeepsAndRecordsAnOldBranch(t *testing.T) {
	repo, owner := project(t)
	old := "feature/" + item
	run(t, repo, "checkout", "-q", "-b", old)
	cut := run(t, repo, "rev-parse", "HEAD")
	commit(t, repo, "b.txt", "b")
	if name, err := gitlink.BranchName(repo, item, "feature", old, "HEAD"); err != nil || name != old {
		t.Fatalf("name=%q err=%v, want %q", name, err, old)
	}
	if b := record(t, owner); b.BaseSHA != cut {
		t.Errorf("base=%s, want %s, where the branch left main", b.BaseSHA, cut)
	}
}

func TestClaudeWorktrees_KeepApartWithNoIDInTheBranch(t *testing.T) {
	repo, _ := project(t)
	for _, name := range []string{"worker-a-" + item, "worker-b-" + item, item} {
		path := filepath.Join(repo, ".claude", "worktrees", name)
		got, err := worktree.CreateForClaudeHook(repo, path, name, io.Discard)
		if err != nil || filepath.Base(got) != name {
			t.Errorf("worktree for %s = %q (%v), want its own folder", name, got, err)
		}
	}
	if refs := run(t, repo, "for-each-ref", "refs/heads"); strings.Contains(refs, item) {
		t.Errorf("a branch holds the item id:\n%s", refs)
	}
}

func TestIDsAllowed_ConfigDecidesBeforeTheStoreKind(t *testing.T) {
	_, owner := project(t)
	if gitlink.IDsAllowed(owner) {
		t.Error("an app-owned store must keep ids out of git by default")
	}
	cfg := filepath.Join(owner, ".wipnote", "config.json")
	if err := os.WriteFile(cfg, []byte(`{"git":{"itemIds":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if !gitlink.IDsAllowed(owner) {
		t.Error("git.itemIds=true must allow ids")
	}
}

func TestAdopt_RecordsABranchOnceWithWhereItLeftMain(t *testing.T) {
	repo, owner := project(t)
	run(t, repo, "checkout", "-q", "-b", "pr/topic")
	cut := run(t, repo, "rev-parse", "HEAD")
	commit(t, repo, "b.txt", "b")
	if got, err := gitlink.Adopt(owner, "pr/topic", ""); got != "" || err != nil {
		t.Fatalf("a branch that nobody owns: %q (%v)", got, err)
	}
	if got, err := gitlink.Adopt(owner, "pr/topic", item); got != item || err != nil {
		t.Fatalf("owner %q (%v), want %s", got, err, item)
	}
	if b := record(t, owner); b.Name != "pr/topic" || b.BaseSHA != cut {
		t.Errorf("record = %+v, want pr/topic cut from %s", b, cut)
	}
	for _, asked := range []string{"bug-0a1b2c3d", ""} {
		if got, err := gitlink.Adopt(owner, "pr/topic", asked); got != item || err != nil {
			t.Errorf("asked for %q: owner %q (%v), want %s", asked, got, err, item)
		}
	}
}

// Of items that adopt one branch at once, one wins and every caller hears it.
func TestAdopt_ARaceHasOneOwner(t *testing.T) {
	repo, owner := project(t)
	run(t, repo, "branch", "pr/topic")
	got := make(chan string, 8)
	for i := range cap(got) {
		go func() {
			id, err := gitlink.Adopt(owner, "pr/topic", fmt.Sprintf("bug-0000000%d", i))
			if err != nil {
				id = err.Error()
			}
			got <- id
		}()
	}
	first := <-got
	for range cap(got) - 1 {
		if id := <-got; id != first {
			t.Errorf("two owners: %s and %s", first, id)
		}
	}
	if gitlink.ItemOf(owner, "pr/topic") != first {
		t.Errorf("the store has %q, the callers were told %q", gitlink.ItemOf(owner, "pr/topic"), first)
	}
}

// A record that cannot be read is a failure, and never "nobody owns it".
func TestAdopt_ABrokenRecordIsAnError(t *testing.T) {
	_, owner := project(t)
	if err := os.WriteFile(filepath.Join(owner, ".wipnote", gitlink.FileName), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, asked := range []string{"", item} {
		if got, err := gitlink.Adopt(owner, "pr/topic", asked); err == nil || got != "" {
			t.Errorf("asked for %q: owner %q, no error", asked, got)
		}
	}
}

// The person's choice replaces the recorded item, and nothing else of the record.
func TestAssign(t *testing.T) {
	repo, owner := project(t)
	run(t, repo, "checkout", "-q", "-b", "pr/topic")
	cut := run(t, repo, "rev-parse", "HEAD")
	commit(t, repo, "b.txt", "b")
	if _, err := gitlink.Adopt(owner, "pr/topic", "bug-0a1b2c3d"); err != nil {
		t.Fatal(err)
	}
	for _, unknown := range []string{"feat-99999999", "", "x", item + "x", "see " + item, "../features/" + item} {
		if _, err := gitlink.Assign(owner, "pr/topic", unknown); err == nil || gitlink.ItemOf(owner, "pr/topic") != "bug-0a1b2c3d" {
			t.Errorf("%q: err %v, item %q", unknown, err, gitlink.ItemOf(owner, "pr/topic"))
		}
	}
	for _, want := range []string{"bug-0a1b2c3d", item} {
		if replaced, err := gitlink.Assign(owner, "pr/topic", strings.ToUpper(item)); err != nil || replaced != want {
			t.Errorf("replaced %q (%v), want %s", replaced, err, want)
		}
		if b := record(t, owner); b.ItemID != item || b.BaseSHA != cut {
			t.Errorf("record = %+v, want %s and the same base", b, item)
		}
	}
	if err := gitlink.Forget(owner, "pr/topic"); err != nil {
		t.Fatal(err)
	}
	if replaced, err := gitlink.Assign(owner, "pr/topic", item); err != nil || replaced != "" || record(t, owner).BaseSHA != cut {
		t.Errorf("a branch with no record: replaced %q (%v), %+v", replaced, err, record(t, owner))
	}
}

func record(t *testing.T, owner string) gitlink.Branch {
	t.Helper()
	all := gitlink.ForItem(owner, item)
	if len(all) != 1 {
		t.Fatalf("recorded branches = %v, want one", all)
	}
	return all[0]
}

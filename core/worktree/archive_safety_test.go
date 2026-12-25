package worktree

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func assertNotArchived(t *testing.T, e Entry, path, why string) {
	t.Helper()
	if e.Action != "" || e.Archive != "" || !strings.HasPrefix(e.Reason, "cannot archive ignored files: ") ||
		!strings.Contains(e.Reason, why) {
		t.Errorf("entry = %+v, want kept: %s", e, why)
	}
	if _, err := os.Stat(filepath.Join(path, "build", "notes.txt")); err != nil {
		t.Fatalf("file lost: %v", err)
	}
}

func TestClean_RefusesUnsafeArchiveFolder(t *testing.T) {
	repo, path := ignoringWorktree(t, "build/notes.txt")
	other, _ := addWT(t, repo, "eeeeeee9")
	gitRun(t, repo, "worktree", "lock", other)
	linked, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linked, "archive")); err != nil {
		t.Fatal(err)
	}
	for store, why := range map[string]string{
		linked:                           "is not under the store",
		filepath.Join(path, ".wipnote"):  "is inside the git worktree",
		filepath.Join(other, ".wipnote"): "is inside the git worktree",
	} {
		assertNotArchived(t, cleanInto(t, repo, path, store), path, why)
	}
	for _, dir := range []string{outside, filepath.Join(other, ".wipnote")} {
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("wrote into %s: %v", dir, left)
		}
	}
}

func TestClean_LeavesAnExistingArchiveFolderGitignore(t *testing.T) {
	for _, existing := range []string{"mine\n", ""} {
		repo, path := ignoringWorktree(t, "build/notes.txt")
		store := t.TempDir()
		ignore := filepath.Join(store, "archive", "worktrees", ".gitignore")
		writeFile(t, filepath.Join(filepath.Dir(ignore), "older"), "x")
		if existing != "" {
			writeFile(t, ignore, existing)
		}
		if e := cleanInto(t, repo, path, store); e.Action != "removed" {
			t.Fatalf("entry = %+v, want removed", e)
		}
		got, err := os.ReadFile(ignore)
		if string(got) != existing || (existing == "" && !os.IsNotExist(err)) {
			t.Errorf(".gitignore = %q, %v; want %q left alone", got, err, existing)
		}
	}
}

// whenRemoving runs do after the archive is written and the guards are read.
func whenRemoving(t *testing.T, do func()) {
	t.Helper()
	beforeRemoval = do
	t.Cleanup(func() { beforeRemoval = func() {} })
}

func TestClean_KeepsWorktreeWhenFilesChangeDuringArchive(t *testing.T) {
	for name, change := range map[string]func(path string){
		"new file": func(p string) { writeFile(t, filepath.Join(p, "build", "late.txt"), "late") },
		"new size": func(p string) { writeFile(t, filepath.Join(p, "build", "notes.txt"), "longer than before, much") },
		"new content of the same size and time": func(p string) {
			file := filepath.Join(p, "build", "notes.txt")
			info, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, file, "BODY of build/notes.txt")
			if err := os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		},
	} {
		repo, path := ignoringWorktree(t, "build/notes.txt")
		store := t.TempDir()
		whenRemoving(t, func() { change(path) })
		assertNotArchived(t, cleanInto(t, repo, path, store), path, "changed before removal")
		found, _ := filepath.Glob(filepath.Join(store, "archive", "worktrees", "*"))
		for _, f := range found {
			if strings.HasSuffix(f, ".tar.gz") || strings.Contains(f, ".tmp-") {
				t.Errorf("%s: archive left behind: %s", name, f)
			}
		}
	}
}

func TestArchive_RefusesAFileSwappedAfterListing(t *testing.T) {
	for name, swap := range map[string]func(file, secret string) error{
		"symlink":       func(file, secret string) error { return os.Symlink(secret, file) },
		"other regular": func(file, secret string) error { return os.Rename(secret, file) },
	} {
		_, path := ignoringWorktree(t, "build/notes.txt")
		files, err := ignoredFiles(path)
		if err != nil {
			t.Fatal(err)
		}
		secret := filepath.Join(t.TempDir(), "secret")
		writeFile(t, secret, "body of build/notes.txt")
		file := filepath.Join(path, "build", "notes.txt")
		// Keep the listed file alive so its inode cannot be handed out again.
		if err := os.Rename(file, file+".old"); err != nil {
			t.Fatal(err)
		}
		if err := swap(file, secret); err != nil {
			t.Fatal(err)
		}
		if err := writeTarGz(io.Discard, path, files); err == nil {
			t.Errorf("%s: archived a swapped file", name)
		}
	}
}

// Nothing was listed, so nothing was archived: a file that appears before the
// removal must keep the worktree.
func TestClean_KeepsWorktreeWhenAFileAppearsAfterAnEmptyListing(t *testing.T) {
	repo, path := ignoringWorktree(t)
	late := filepath.Join(path, "build", "notes.txt")
	calls := 0
	entries, err := CleanWorktrees(repo, repo, true, func() (Guards, error) {
		if calls++; calls == 2 { // the last check before the removal
			writeFile(t, late, "late")
		}
		return Guards{StoreDir: t.TempDir()}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertNotArchived(t, find(t, entries, path), path, "changed before removal")
}

func TestWriteStarIgnore_LeavesAnExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".gitignore")
	writeFile(t, path, "mine\n")
	if err := writeStarIgnore(path); err != nil {
		t.Fatalf("an existing file is success, got %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "mine\n" {
		t.Errorf(".gitignore = %q, %v; want it untouched", got, err)
	}
}

// A store is committed, with the project or as an app-owned store's own repo,
// unless git ignores the folder.
func TestClean_RefusesArchiveFolderGitDoesNotIgnore(t *testing.T) {
	for name, ignore := range map[string]string{"no rule": "", "rule that lets archives through": "!*.tar.gz\n",
		"rule that lets temporary files through": "*.tar.gz\n.tmp-0\n", "app-owned store": ""} {
		repo, path := ignoringWorktree(t, "build/notes.txt")
		store := filepath.Join(repo, "store")
		if name == "app-owned store" {
			store = newRepo(t)
		}
		dir := filepath.Join(store, "archive", "worktrees")
		writeFile(t, filepath.Join(dir, "older"), "x")
		if ignore != "" {
			writeFile(t, filepath.Join(dir, ".gitignore"), ignore)
		}
		e := cleanInto(t, repo, path, store)
		assertNotArchived(t, e, path, "git does not ignore")
		if found, _ := filepath.Glob(filepath.Join(dir, "*.tar.gz")); len(found) != 0 {
			t.Errorf("%s: archive written: %v", name, found)
		}
	}
}

func TestClean_ArchivesIntoIgnoredStoreInMainCheckout(t *testing.T) {
	repo, path := ignoringWorktree(t, "build/notes.txt")
	// A new folder ignores itself, even where no other rule covers the store.
	if e := cleanInto(t, repo, path, filepath.Join(repo, "store")); e.Action != "removed" || e.Archive == "" {
		t.Errorf("entry = %+v, want removed with an archive", e)
	}
	if out := gitRun(t, repo, "status", "--porcelain", "--untracked-files=all", "--", "store"); strings.Contains(out, ".tar.gz") {
		t.Errorf("git would commit the archive:\n%s", out)
	}
}

// The archive is the only other copy, so it is read back before the removal.
func TestClean_KeepsWorktreeWhenTheArchiveIsLost(t *testing.T) {
	for name, damage := range map[string]func(archive string) error{
		"deleted":   os.Remove,
		"cut short": func(archive string) error { return errors.Join(os.Chmod(archive, 0o600), os.Truncate(archive, 40)) },
	} {
		t.Run(name, func(t *testing.T) {
			repo, path := ignoringWorktree(t, "build/notes.txt")
			store := t.TempDir()
			whenRemoving(t, func() {
				found, _ := filepath.Glob(filepath.Join(store, "archive", "worktrees", "*.tar.gz"))
				if len(found) != 1 {
					t.Fatalf("archives = %v, want one", found)
				}
				if err := damage(found[0]); err != nil {
					t.Fatal(err)
				}
			})
			assertNotArchived(t, cleanInto(t, repo, path, store), path, "gone or damaged")
		})
	}
}

func TestClean_ArchivesLinksAndModes(t *testing.T) {
	repo, path := ignoringWorktree(t, "build/run.sh")
	if err := os.Chmod(filepath.Join(path, "build", "run.sh"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("run.sh", filepath.Join(path, "build", "link")); err != nil {
		t.Fatal(err)
	}
	if e := cleanInto(t, repo, path, t.TempDir()); e.Action != "removed" || e.Archive == "" {
		t.Errorf("entry = %+v, want removed with an archive", e)
	}
}

// A program that writes to the old path during the removal must not lose it.
func TestPutBack(t *testing.T) {
	repo, path := ignoringWorktree(t, "build/notes.txt")
	aside, err := setAside(repo, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("still at its old path: %v", err)
	}
	writeFile(t, filepath.Join(path, "late.txt"), "late")
	if err := putBack(repo, aside, path); err == nil {
		t.Error("moved the worktree into a folder made meanwhile")
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := putBack(repo, aside, path); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(path, "build", "notes.txt")); err != nil || string(got) != "body of build/notes.txt" {
		t.Errorf("file = %q, %v", got, err)
	}
	gitRun(t, path, "status")
}

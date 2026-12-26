package worktree

import (
	"os"
	"path/filepath"
	"testing"
)

// The spare archive of a failed run is deleted. A file that took its place is
// someone else's, whenever it was put there.
func TestClean_DeletesOnlyTheArchiveItWrote(t *testing.T) {
	const theirs = "another program's file"
	for name, seam := range map[string]*func(){"before the comparison": &beforeRemoval, "after it": &beforeLastCheck} {
		t.Run(name, func(t *testing.T) {
			repo, path := ignoringWorktree(t, "build/notes.txt")
			store := t.TempDir()
			var archive string
			*seam = func() {
				found, _ := filepath.Glob(filepath.Join(store, "archive", "worktrees", "*.tar.gz"))
				if len(found) != 1 {
					t.Fatalf("archives = %v, want one", found)
				}
				archive = found[0]
				// The old file stays, so its inode cannot be handed out again.
				if err := os.Rename(archive, archive+".old"); err != nil {
					t.Fatal(err)
				}
				writeFile(t, archive, theirs)
			}
			t.Cleanup(func() { *seam = func() {} })
			assertNotArchived(t, cleanInto(t, repo, path, store), path, "")
			if got, err := os.ReadFile(archive); err != nil || string(got) != theirs {
				t.Errorf("replacement = %q, %v; want it untouched", got, err)
			}
		})
	}
}

// An ignored file that cannot be opened cannot be archived, so the dry run must
// not promise the removal.
func TestClean_DryRunSaysWhenAnIgnoredFileCannotBeOpened(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	repo, path := ignoringWorktree(t, "build/notes.txt")
	if err := os.Chmod(filepath.Join(path, "build", "notes.txt"), 0); err != nil {
		t.Fatal(err)
	}
	store := t.TempDir()
	for _, apply := range []bool{false, true} {
		entries, err := CleanWorktrees(repo, repo, apply, fixed(Guards{StoreDir: store}))
		if err != nil {
			t.Fatal(err)
		}
		e := find(t, entries, path)
		if e.Removable {
			t.Errorf("apply %v: entry = %+v, want kept", apply, e)
		}
		assertNotArchived(t, e, path, "notes.txt")
	}
}

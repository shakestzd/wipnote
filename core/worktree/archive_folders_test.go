package worktree

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mkdirMode makes a folder with exactly this mode, whatever the umask is.
func mkdirMode(t *testing.T, path string, mode fs.FileMode) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func tarFolders(t *testing.T, path string) map[string]fs.FileMode {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]fs.FileMode{}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return got
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeDir {
			got[strings.TrimSuffix(h.Name, "/")] = h.FileInfo().Mode().Perm()
		}
	}
}

// A private folder restored without its mode would be open to other users.
func TestClean_ArchivesFoldersWithTheirModes(t *testing.T) {
	repo, path := ignoringWorktree(t, "build/keys/id.txt", "logs/x.test")
	want := map[string]fs.FileMode{
		"build":       0o750,
		"build/keys":  0o700,
		"build/empty": 0o711,
		"dist":        0o700, // ignored, and nothing in it
		"logs":        0o700, // not ignored, but there for an ignored file alone
	}
	for dir, mode := range want {
		mkdirMode(t, filepath.Join(path, dir), mode)
	}
	e := cleanInto(t, repo, path, t.TempDir())
	if e.Action != "removed" || e.Archive == "" {
		t.Fatalf("entry = %+v, want removed with an archive", e)
	}
	got := tarFolders(t, e.Archive)
	for dir, mode := range want {
		if m, ok := got[dir]; !ok || m != mode {
			t.Errorf("%s: archived = %v with mode %o, want %o", dir, ok, m, mode)
		}
	}
}

func TestClean_KeepsWorktreeWhenAFolderChangesDuringArchive(t *testing.T) {
	for name, change := range map[string]func(path string){
		"new mode":         func(p string) { mkdirMode(t, filepath.Join(p, "build"), 0o700) },
		"new empty folder": func(p string) { mkdirMode(t, filepath.Join(p, "build", "late"), 0o755) },
	} {
		t.Run(name, func(t *testing.T) {
			repo, path := ignoringWorktree(t, "build/notes.txt")
			mkdirMode(t, filepath.Join(path, "build"), 0o755)
			whenRemoving(t, func() { change(path) })
			assertNotArchived(t, cleanInto(t, repo, path, t.TempDir()), path, "changed before removal")
		})
	}
}

// The comparison takes time, so the archive can go between it and the removal.
func TestClean_KeepsWorktreeWhenTheArchiveGoesAfterTheComparison(t *testing.T) {
	for name, damage := range map[string]func(archive string) error{
		"deleted": os.Remove,
		"moved":   func(archive string) error { return os.Rename(archive, archive+".moved") },
		"cut":     func(archive string) error { return errors.Join(os.Chmod(archive, 0o600), os.Truncate(archive, 40)) },
		"replaced": func(archive string) error {
			body, err := os.ReadFile(archive)
			// The old file stays, so its inode cannot be handed out again.
			return errors.Join(err, os.Rename(archive, archive+".old"), os.WriteFile(archive, body, 0o600))
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo, path := ignoringWorktree(t, "build/notes.txt")
			store := t.TempDir()
			beforeLastCheck = func() {
				found, _ := filepath.Glob(filepath.Join(store, "archive", "worktrees", "*.tar.gz"))
				if len(found) != 1 {
					t.Fatalf("archives = %v, want one", found)
				}
				if err := damage(found[0]); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() { beforeLastCheck = func() {} })
			assertNotArchived(t, cleanInto(t, repo, path, store), path, "gone or changed")
		})
	}
}

// What the dry run calls removable, --yes must be able to archive.
func TestClean_DryRunSaysWhenTheStoreCannotTakeTheArchive(t *testing.T) {
	repo, path := ignoringWorktree(t, "build/notes.txt")
	file := filepath.Join(t.TempDir(), "file")
	writeFile(t, file, "x")
	tracked := newRepo(t)
	writeFile(t, filepath.Join(tracked, "archive", "worktrees", "older"), "x")
	stores := map[string]string{"none": "", "a file": file, "in the worktree": filepath.Join(path, ".wipnote"),
		"git would commit it": tracked}
	if os.Geteuid() != 0 {
		readOnly := t.TempDir()
		mkdirMode(t, readOnly, 0o555)
		t.Cleanup(func() { _ = os.Chmod(readOnly, 0o755) })
		stores["read-only"] = readOnly
	}
	for name, store := range stores {
		for _, apply := range []bool{false, true} {
			entries, err := CleanWorktrees(repo, repo, apply, fixed(Guards{StoreDir: store}))
			if err != nil {
				t.Fatal(err)
			}
			if e := find(t, entries, path); e.Removable {
				t.Errorf("%s, apply %v: entry = %+v, want kept", name, apply, e)
			} else {
				assertNotArchived(t, e, path, "")
			}
		}
	}
	store := t.TempDir()
	entries, err := CleanWorktrees(repo, repo, false, fixed(Guards{StoreDir: store}))
	if err != nil {
		t.Fatal(err)
	}
	if e := find(t, entries, path); !e.Removable {
		t.Errorf("good store: entry = %+v, want removable", e)
	}
	if left, _ := os.ReadDir(store); len(left) != 0 {
		t.Errorf("the dry run wrote %v", left)
	}
}

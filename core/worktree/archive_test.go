package worktree

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ignoringWorktree is a clean, merged worktree holding the given ignored files.
func ignoringWorktree(t *testing.T, files ...string) (repo, path string) {
	t.Helper()
	noGH(t)
	repo = newRepo(t)
	writeFile(t, filepath.Join(repo, ".gitignore"), ".env\nbuild/\ndist/\n.wipnote/\n*.test\n")
	commitFile(t, repo, "seed.txt")
	path, _ = addWT(t, repo, "eeeeeee1")
	commitFile(t, repo, "after.txt")
	for _, f := range files {
		writeFile(t, filepath.Join(path, f), "body of "+f)
	}
	return
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func cleanInto(t *testing.T, repo, path, store string) Entry {
	t.Helper()
	entries, err := CleanWorktrees(repo, repo, true, fixed(Guards{StoreDir: store}))
	if err != nil {
		t.Fatal(err)
	}
	return find(t, entries, path)
}

func tarBodies(t *testing.T, path string) map[string]string {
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
	got := map[string]string{}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return got
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		got[h.Name] = string(body)
	}
}

func TestClean_ArchivesIgnoredFilesBeforeRemoval(t *testing.T) {
	files := []string{".env", "build/notes.txt", "dist/out.txt", ".wipnote/n.html", "x.test"}
	repo, path := ignoringWorktree(t, files...)
	store := t.TempDir()
	dir := filepath.Join(store, "archive", "worktrees")
	e := cleanInto(t, repo, path, store)
	if e.Action != "removed" || filepath.Base(filepath.Dir(e.Archive)) != "worktrees" ||
		!strings.HasPrefix(filepath.Base(e.Archive), "eeeeeee1-") || !strings.HasSuffix(e.Archive, ".tar.gz") {
		t.Fatalf("entry = %+v, want removed with an archive under %s", e, dir)
	}
	got := tarBodies(t, e.Archive)
	for _, f := range files {
		if got[f] != "body of "+f {
			t.Errorf("archive[%s] = %q", f, got[f])
		}
	}
}

func TestClean_KeepsWorktreeWhenArchiveFails(t *testing.T) {
	repo, path := ignoringWorktree(t, "build/notes.txt")
	notADir := filepath.Join(t.TempDir(), "file")
	writeFile(t, notADir, "x")
	for _, dir := range []string{notADir, ""} {
		e := cleanInto(t, repo, path, dir)
		if e.Action != "" || !strings.HasPrefix(e.Reason, "cannot archive ignored files: ") {
			t.Errorf("dir %q: entry = %+v, want kept", dir, e)
		}
		if _, err := os.Stat(filepath.Join(path, "build", "notes.txt")); err != nil {
			t.Fatalf("file lost: %v", err)
		}
	}
}

func TestClean_KeepsWorktreeWithIgnoredFilesOverTheLimit(t *testing.T) {
	repo, path := ignoringWorktree(t, "build/big.bin")
	if err := os.Truncate(filepath.Join(path, "build", "big.bin"), 200<<20+1); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	e := cleanInto(t, repo, path, dir)
	if e.Removable || e.Action != "" || e.Reason != "ignored files exceed 200 MB" {
		t.Errorf("entry = %+v, want kept for size", e)
	}
}

func TestClean_NoArchiveWithoutIgnoredFiles(t *testing.T) {
	repo, path := ignoringWorktree(t)
	dir := t.TempDir()
	if e := cleanInto(t, repo, path, dir); e.Action != "removed" || e.Archive != "" {
		t.Errorf("entry = %+v, want removed with no archive", e)
	}
	if _, err := os.Stat(filepath.Join(dir, "archive")); !os.IsNotExist(err) {
		t.Errorf("archive dir created: %v", err)
	}
}

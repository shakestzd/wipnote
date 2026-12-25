package oneshot

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// named resolves the folders argv names, as a guard that compares them does.
func named(t *testing.T, argv []string, cwd string) []string {
	t.Helper()
	var got []string
	for _, dir := range ArgvDirs(argv, cwd) {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatalf("%v: %v", argv, err)
		}
		got = append(got, real)
	}
	return got
}

func TestArgvDirs(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := func(parts ...string) string {
		p := filepath.Join(append([]string{root}, parts...)...)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	repo := dir("repo")
	first, second, spaced := dir("repo", "first"), dir("repo", "second"), dir("repo", "my project")
	dir("other", "subdir")
	linked, lexical := dir("other", "wt"), dir("repo", "wt")
	if err := os.Symlink(filepath.Join(root, "other", "subdir"), filepath.Join(repo, "link")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		argv []string
		want []string
	}{
		{[]string{"claude", "-p", "--add-dir", "first", "second", "fix this"}, []string{first, second}},
		{[]string{"claude", "-p", "--add-dir", "first", "my project", "fix this"}, []string{first, spaced}},
		{[]string{"claude", "-p", "--add-dir", "first", "--model", "second"}, []string{first}},
		{[]string{"codex", "exec", "--add-dir=first", "-C", "second", "first"}, []string{first, second}},
		{[]string{"codex", "exec", "-Cfirst", "--cd=second", "fix"}, []string{first, second}},
		{[]string{"codex", "exec", "-C=first", "fix"}, []string{first}},
		{[]string{"codex", "exec", "-C", "link/../wt", "fix"}, []string{linked, lexical}},
		{[]string{"codex", "exec", "fix"}, nil},
	} {
		if got := named(t, c.argv, repo); !slices.Equal(got, c.want) {
			t.Errorf("%v = %v, want %v", c.argv, got, c.want)
		}
	}
}

package paths

import (
	"os"
	"path/filepath"
	"testing"
)

// Two spellings of one folder on a case-insensitive file system get one app
// store (PR 390 finding 11).
func TestShadowRootFor_CaseSpellingsShareOneRoot(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(base, "home"))
	lower, upper := filepath.Join(base, "dev", "code"), filepath.Join(base, "DEV", "CODE")
	if err := os.MkdirAll(lower, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(upper); err != nil {
		t.Skip("the file system is case-sensitive")
	}
	if got := diskCase(upper); got != lower {
		t.Errorf("diskCase(%s) = %s, want %s", upper, got, lower)
	}
	if a, b := ShadowRootFor(lower), ShadowRootFor(upper); a != b {
		t.Errorf("one folder has two shadow roots:\n%s\n%s", a, b)
	}
}

// A path that does not exist keeps its spelling.
func TestDiskCase_MissingPathKeepsItsSpelling(t *testing.T) {
	p := filepath.Join(t.TempDir(), "No", "Such")
	real, _ := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(p)))
	want := filepath.Join(real, "No", "Such")
	if got := diskCase(want); got != want {
		t.Errorf("diskCase(%s) = %s", want, got)
	}
}

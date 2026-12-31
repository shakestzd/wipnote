package config

import (
	"os"
	"path/filepath"
	"testing"
)

// The history refuses these names. A create must find that out before it writes,
// because the undo needs the history too.
func TestCreateChecksTheVersionBeforeItWrites(t *testing.T) {
	c, h := newHistory(t)
	for _, name := range []string{"zoe-notes.md", "a\nb.md"} {
		path := filepath.Join(c.project.given, ".claude/rules", name)
		for _, dryRun := range []bool{true, false} {
			done, err := c.Write(Edit{Verb: "create", Path: path, Value: "text\n", Act: Act{DryRun: dryRun}})
			if err == nil || done != (Change{}) {
				t.Errorf("%q, dry run %v: %+v %v", name, dryRun, done, err)
			}
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("%q was written: %v", name, err)
		}
	}
	if items, err := os.ReadDir(filepath.Join(c.home.given, backupDir)); len(items) != 0 {
		t.Errorf("a refused create left a backup: %v %v", items, err)
	}
	if tip, err := h.tip(); tip != "" || err != nil {
		t.Error("a refused create left a version", tip, err)
	}
}

// A new file has a second name for a moment. When that name does not go away,
// the file must not stay: an undo refuses a file with two names.
func TestCreateLeavesNoFileWithTwoNames(t *testing.T) {
	original := linkFile
	t.Cleanup(func() { linkFile = original })
	for name, test := range map[string]struct {
		then func(dir *os.Root, tmp string) error
		done bool
	}{
		"another program removed the second name": {(*os.Root).Remove, true},
		"the second name cannot be removed": {func(dir *os.Root, tmp string) error {
			if err := dir.Rename(tmp, "kept"); err != nil {
				return err
			}
			return dir.MkdirAll(tmp+"/full", 0o700)
		}, false},
	} {
		dir := t.TempDir()
		linkFile = func(root *os.Root, tmp, target string) error {
			if err := original(root, tmp, target); err != nil {
				return err
			}
			return test.then(root, tmp)
		}
		err := place{dir}.create("a.md", []byte("text"), privateMode)
		_, gone := os.Lstat(filepath.Join(dir, "a.md"))
		if (err == nil) != test.done || (gone == nil) != test.done {
			t.Errorf("%s: %v, file: %v", name, err, gone)
		}
	}
}

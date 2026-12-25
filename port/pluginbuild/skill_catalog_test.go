package pluginbuild

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
)

// skillFilesUnder returns every file below dir. An absent dir is the one
// expected absence and gives no files. Any other walk error is returned.
func skillFilesUnder(dir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	return files, err
}

// TestNoSkillOrCommandSource checks the source tree ships no skill, no skills
// index and no slash command (feat-9796e97f). Guidance lives in the system
// prompt, the worker rules and each command's --help.
func TestNoSkillOrCommandSource(t *testing.T) {
	manifestPath, err := FindManifest(".")
	if err != nil {
		t.Skipf("no live manifest: %v", err)
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(manifestPath)))
	for _, dir := range []string{"skills", "commands"} {
		files, err := skillFilesUnder(filepath.Join(root, "plugin", dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			t.Errorf("plugin/%s should hold no file, found %s", dir, f)
		}
	}
}

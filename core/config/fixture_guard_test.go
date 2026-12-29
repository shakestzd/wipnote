package config

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"testing"
)

// Look up the account home independently of the HOME set by a test.
func protectFixture(t *testing.T, roots ...string) {
	t.Helper()
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	for _, root := range append(roots, home) {
		if err := fixtureRootError(root, account.HomeDir, os.TempDir()); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
}

func fixtureRootError(root, real, temp string) error {
	paths := []string{root, real, temp}
	for i, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return err
		}
		paths[i], err = filepath.EvalSymlinks(abs)
		if err != nil {
			return err
		}
	}
	root, real, temp = paths[0], paths[1], paths[2]
	within := func(base, target string) bool {
		rel, err := filepath.Rel(base, target)
		return err == nil && filepath.IsLocal(rel)
	}
	if root == real || within(real, root) && !(temp != real && within(real, temp) && within(temp, root)) {
		return fmt.Errorf("refusing config fixture under real home: %s", root)
	}
	return nil
}

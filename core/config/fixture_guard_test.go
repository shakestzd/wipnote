package config

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"testing"
)

// protectFixture looks up the account home itself, because a test changes HOME.
func protectFixture(t *testing.T, roots ...string) {
	t.Helper()
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		if err := fixtureRootError(root, account.HomeDir, os.TempDir()); err != nil {
			t.Fatal(err)
		}
	}
}

func fixtureRootError(root, real, temp string) error {
	if root == "" {
		return errors.New("empty config fixture root")
	}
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

func TestFixtureRootGuard(t *testing.T) {
	real := t.TempDir()
	child, temp, link := filepath.Join(real, "projects"), filepath.Join(real, "temporary"), filepath.Join(t.TempDir(), "link")
	for _, dir := range []string{child, temp} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(child, link); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{"", real, child, link} {
		if fixtureRootError(root, real, temp) == nil {
			t.Errorf("allowed %q", root)
		}
	}
	if err := fixtureRootError(temp, real, temp); err != nil {
		t.Fatal(err)
	}
}

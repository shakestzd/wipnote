package main

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"testing"
)

func TestConfigFixtureIsolation(t *testing.T) {
	inherited := t.TempDir()
	t.Setenv("HOME", inherited)
	t.Setenv("CLAUDE_PROJECT_DIR", inherited)
	configFixtureDir(t)
	if home := os.Getenv("HOME"); home == "" || home == inherited {
		t.Error("fixture inherited HOME")
	}
	if os.Getenv("CLAUDE_PROJECT_DIR") != "" {
		t.Error("fixture did not clear CLAUDE_PROJECT_DIR")
	}
	if _, err := os.Stat(filepath.Join(".wipnote", "features")); err != nil {
		t.Error(err)
	}
}

type configGuardTB struct {
	testing.TB
	failed bool
}

func (f *configGuardTB) Fatalf(string, ...any) { f.failed = true }

func TestConfigFixtureGuardRejectsRealHome(t *testing.T) {
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(account.HomeDir, link); err != nil {
		t.Fatal(err)
	}
	configFixtureDir(t)
	old := projectDirFlag
	defer func() { projectDirFlag = old }()
	for _, root := range []string{account.HomeDir, link} {
		for _, asProject := range []bool{false, true} {
			home, project := root, t.TempDir()
			if asProject {
				home, project = project, home
			}
			t.Setenv("HOME", home)
			projectDirFlag = project
			fake := &configGuardTB{TB: t}
			guardConfigFixture(fake)
			if !fake.failed {
				t.Errorf("accepted real home %s (project=%t)", root, asProject)
			}
		}
	}
}

var configAccount, configAccountErr = user.Current()

func guardConfigFixture(t testing.TB) {
	t.Helper()
	if configAccountErr != nil {
		t.Fatalf("account home: %v", configAccountErr)
		return
	}
	check := func(root string) {
		if err := configFixtureRootError(root, configAccount.HomeDir, os.TempDir()); err != nil {
			t.Fatalf("%v", err)
		}
	}
	check(os.Getenv("HOME"))
	project, err := configProjectDir()
	if err != nil {
		t.Fatalf("resolve config project: %v", err)
		return
	}
	check(project)
}

func configFixtureRootError(root, real, temp string) error {
	if root == "" {
		return fmt.Errorf("empty config fixture root")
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

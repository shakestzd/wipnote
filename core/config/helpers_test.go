package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/claudesettings"
)

// homes makes an empty home and project folder and points HOME at the first.
func homes(t *testing.T) (home, project string) {
	t.Helper()
	home, project = filepath.Join(t.TempDir(), "zoe"), filepath.Join(t.TempDir(), "acme")
	for _, dir := range []string{home, project} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	protectFixture(t, home, project)
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	managed := claudesettings.ManagedPath
	claudesettings.ManagedPath = filepath.Join(t.TempDir(), "managed-settings.json")
	t.Cleanup(func() { claudesettings.ManagedPath = managed })
	return home, project
}

func newConfig(t *testing.T) Config {
	t.Helper()
	c, err := New(homes(t))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// shown is everything the user gets to see of path.
func shown(c Config, path string) string {
	out, err := c.Show(path)
	if err != nil {
		return string(out) + err.Error()
	}
	return string(out)
}

func fixture(t *testing.T, root, path, body string) string {
	t.Helper()
	p := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	protectFixture(t, root)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// historyText is everything git holds: file contents, file names and messages.
func historyText(t *testing.T, home string) string {
	t.Helper()
	dir := filepath.Join(home, historyDir)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return ""
	}
	out, err := exec.Command("git", "-C", dir, "log", "--all", "-p", "--root", "--no-renames").CombinedOutput()
	if err != nil {
		return ""
	}
	return string(out)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func show(home, project, path string) (string, string) {
	c, err := New(home, project)
	if err != nil {
		return "", err.Error()
	}
	out, err := c.Show(path)
	return string(out), errText(err)
}

func save(home, project string) (string, error) {
	c, err := New(home, project)
	if err != nil {
		return "", err
	}
	saved, err := c.Save()
	return strings.Join(saved.Skipped, "\n"), err
}

func rollback(home, project, version, path string) error {
	c, err := New(home, project)
	if err == nil {
		_, err = c.Rollback(version, path, Act{})
	}
	return err
}

func set(home, project, path, key, value string) error {
	c, err := New(home, project)
	if err == nil {
		_, err = c.Write(Edit{Verb: "set", Path: path, Key: key, Value: value})
	}
	return err
}

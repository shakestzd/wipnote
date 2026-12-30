package config

import (
	"os"
	"path/filepath"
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

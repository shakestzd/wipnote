package claudesettings

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFiles(t *testing.T) {
	home, config, launch, checkout := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	managed := ManagedPath
	ManagedPath = "/managed.json"
	t.Cleanup(func() { ManagedPath = managed })
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_PROJECT_DIR", t.TempDir()) // only a caller that asks for it reads it
	both := func(dir string) []string {
		return []string{filepath.Join(dir, ".claude/settings.json"), filepath.Join(dir, ".claude/settings.local.json")}
	}
	for name, c := range map[string]struct {
		config   string
		projects []string
		want     []string
	}{
		"home":             {"", nil, both(home)[:1]},
		"empty project":    {"", []string{""}, both(home)[:1]},
		"config folder":    {config, nil, []string{filepath.Join(config, "settings.json")}},
		"two projects":     {"", []string{launch, checkout}, slices.Concat(both(home)[:1], both(launch), both(checkout))},
		"home is no twice": {"", []string{home, home}, both(home)},
	} {
		t.Setenv("CLAUDE_CONFIG_DIR", c.config)
		if got, err := Files(c.projects...); err != nil || !slices.Equal(got, append(slices.Clone(c.want), "/managed.json")) {
			t.Errorf("%s:\n got %q %v\nwant %q and the managed file", name, got, err, c.want)
		}
	}
}

func TestManagedFilesAreSorted(t *testing.T) {
	dir, managed := t.TempDir(), ManagedPath
	ManagedPath = filepath.Join(dir, "managed-settings.json")
	t.Cleanup(func() { ManagedPath = managed })
	want := []string{ManagedPath}
	for _, name := range []string{"20-b.json", "10-a.json", ".00-hidden.json", "30-c.txt"} {
		if err := os.MkdirAll(managedDir(), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(managedDir(), name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want = append(want, filepath.Join(dir, "managed-settings.d", "10-a.json"), filepath.Join(dir, "managed-settings.d", "20-b.json"))
	got, err := Files()
	if err != nil || len(got) != 4 || !slices.Equal(got[1:], want) {
		t.Errorf("got %q %v, want %q last", got, err, want)
	}
	if Managed(got[0]) || !Managed(want[0]) || !Managed(want[1]) {
		t.Error("only the managed files are an administrator's")
	}
}

// A link to a managed file is that file, whoever made the link.
func TestALinkToAManagedFileIsManaged(t *testing.T) {
	home, dir, managed := t.TempDir(), t.TempDir(), ManagedPath
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	ManagedPath = filepath.Join(dir, "managed-settings.json")
	t.Cleanup(func() { ManagedPath = managed })
	if err := os.WriteFile(ManagedPath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ManagedPath, filepath.Join(home, File)); err != nil {
		t.Fatal(err)
	}
	if got, err := Files(); err != nil || !slices.Equal(got, []string{ManagedPath}) {
		t.Errorf("got %q %v, want the managed file alone", got, err)
	}
}

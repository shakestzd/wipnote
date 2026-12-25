package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writePluginJSON creates a plugin.json with the given version in a temporary
// directory and returns the plugin root path.
func writePluginJSON(t *testing.T, version string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, ".claude-plugin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir .claude-plugin: %v", err)
	}
	data, err := json.Marshal(map[string]string{"version": version})
	if err != nil {
		t.Fatalf("marshal plugin.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o644); err != nil {
		t.Fatalf("write plugin.json: %v", err)
	}
	return root
}

func TestVersionMismatchWarning(t *testing.T) {
	for _, tc := range []struct{ name, cli, plugin, want string }{
		{"match", "0.48.1", "0.48.1", ""},
		{"mismatch", "0.48.1", "0.47.0", "CLI v0.48.1 != plugin v0.47.0"},
		{"dev CLI", "dev", "0.47.0", ""},
		{"dev plugin", "0.48.1", "dev", ""},
		{"no plugin root", "0.48.1", "", ""},
		{"dev build of the plugin's release", "0.55.6-34-ge86030cc", "0.55.6", ""},
		{"pre-release is not stripped", "1.0.0-rc.1", "1.0.0", "CLI v1.0.0-rc.1 != plugin v1.0.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := ""
			if tc.plugin != "" {
				root = writePluginJSON(t, tc.plugin)
			}
			t.Setenv("CLAUDE_PLUGIN_ROOT", root)
			origCLI := CLIVersion
			CLIVersion = tc.cli
			defer func() { CLIVersion = origCLI }()

			got := versionMismatchWarning()
			if (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
				t.Errorf("versionMismatchWarning() = %q, want it to hold %q", got, tc.want)
			}
		})
	}
}

func TestStripGitDescribeSuffix(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"0.55.6-34-ge86030cc", "0.55.6"},
		{"0.55.6", "0.55.6"},
		{"1.0.0-rc.1", "1.0.0-rc.1"},
		{"1.2.3-alpha", "1.2.3-alpha"},
		{"2.0.0-100-gabcdef0123456", "2.0.0"},
		{"dev", "dev"},
		{"", ""},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			got := stripGitDescribeSuffix(test.input)
			if got != test.want {
				t.Errorf("stripGitDescribeSuffix(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

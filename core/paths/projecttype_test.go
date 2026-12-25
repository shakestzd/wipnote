package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectProjectType(t *testing.T) {
	cases := []struct {
		name  string
		files []string
		want  ProjectType
	}{
		{"no markers", nil, ProjectTypeUnknown},
		{"pyproject", []string{"pyproject.toml"}, ProjectTypePython},
		{"requirements", []string{"requirements.txt"}, ProjectTypePython},
		{"node", []string{"package.json"}, ProjectTypeNode},
		// Go appears first in projectTypeMarkers, so it wins.
		{"go beats python", []string{"go.mod", "pyproject.toml"}, ProjectTypeGo},
		{"monorepo packages/", []string{"packages/api/go.mod"}, ProjectTypeGo},
		{"monorepo src/", []string{"src/myapp/Cargo.toml"}, ProjectTypeRust},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range c.files {
				path := filepath.Join(dir, f)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				writeFile(t, path, "")
			}
			if got := DetectProjectType(dir); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
	if got := DetectProjectType(""); got != ProjectTypeUnknown {
		t.Errorf("empty projectDir: got %q, want %q", got, ProjectTypeUnknown)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

package pluginbuild

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// newRuleFiles are the path-scoped rules added in feat-6f99bc47.
var newRuleFiles = []string{
	".claude/rules/plugin-source-layering.md",
	".claude/rules/worktree-artifacts.md",
}

func repoRootForTest(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "packages", "plugin-core", "manifest.json")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("repo root not found")
		}
		dir = parent
	}
}

func readRepoFile(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b)
}

func TestNewRulesHavePathsMatchingTrackedFiles(t *testing.T) {
	root := repoRootForTest(t)
	out, err := exec.Command("git", "-C", root, "ls-files").Output()
	if err != nil {
		t.Fatal(err)
	}
	tracked := strings.Split(string(out), "\n")
	for _, rule := range newRuleFiles {
		globs := rulePaths(t, readRepoFile(t, root, rule), rule)
		for _, g := range globs {
			if !anyTrackedMatches(tracked, g) {
				t.Errorf("%s: paths entry %q matches no tracked file", rule, g)
			}
		}
	}
}

// rulePaths reads the paths list from a rule file's frontmatter.
func rulePaths(t *testing.T, text, name string) []string {
	t.Helper()
	parts := strings.SplitN(text, "---\n", 3)
	if len(parts) < 3 || !strings.Contains(parts[1], "paths:") {
		t.Fatalf("%s has no paths frontmatter", name)
	}
	var globs []string
	for _, l := range strings.Split(parts[1], "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "- ") {
			globs = append(globs, strings.Trim(strings.TrimPrefix(l, "- "), `"'`))
		}
	}
	if len(globs) == 0 {
		t.Fatalf("%s has an empty paths list", name)
	}
	return globs
}

// anyTrackedMatches treats the glob as a prefix up to its first star, plus a
// suffix after the last star when the glob has a file extension.
func anyTrackedMatches(tracked []string, glob string) bool {
	i := strings.Index(glob, "*")
	if i < 0 {
		for _, f := range tracked {
			if f == glob {
				return true
			}
		}
		return false
	}
	prefix := glob[:i]
	suffix := glob[strings.LastIndex(glob, "*")+1:]
	for _, f := range tracked {
		if strings.HasPrefix(f, prefix) && strings.HasSuffix(f, suffix) {
			return true
		}
	}
	return false
}

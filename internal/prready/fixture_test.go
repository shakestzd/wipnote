package prready

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// fixture is a throwaway repository on the branch topic, one commit after main.
type fixture struct {
	t   *testing.T
	dir string
}

const releasedLog = "# Changelog\n\n## [Unreleased]\n\n### Added\n- next\n\n## [1.0.0]\n\n### Added\n- first\n"

func newFixture(t *testing.T) fixture {
	t.Helper()
	t.Setenv("HOME", "/home/"+"alice") // homePath is in it, and nothing reads the folder
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	f := fixture{t, t.TempDir()}
	f.git("init", "-q", "-b", "main")
	f.git("config", "user.email", "test@example.test")
	f.git("config", "user.name", "Test")
	f.write("base.go", "package a\n\nfunc a() {\n\tone()\n\ttwo()\n}\n")
	f.write("CHANGELOG.md", releasedLog)
	f.commit("base")
	f.git("checkout", "-q", "-b", "topic")
	return f
}

func (f fixture) git(args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = f.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f fixture) write(name, text string) {
	f.t.Helper()
	path := filepath.Join(f.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// commit commits everything and returns the short sha.
func (f fixture) commit(message string) string {
	f.t.Helper()
	f.git("add", "-A")
	f.git("commit", "-q", "--allow-empty", "-m", message)
	return f.git("rev-parse", "HEAD")[:shortSHA]
}

// merge merges new work on main into topic.
func (f fixture) merge(message string) {
	f.t.Helper()
	f.git("checkout", "-q", "main")
	f.write("other.go", "package a\n")
	f.commit("other work")
	f.git("checkout", "-q", "topic")
	f.git("merge", "-q", "--no-ff", "-m", message, "main")
}

// read reads the branch after a fetch of main.
func (f fixture) read() Branch {
	f.t.Helper()
	f.git("update-ref", "refs/remotes/origin/main", "main")
	b, err := Read(context.Background(), gitwatch.ExecRunner{Dir: f.dir}, "main")
	if err != nil {
		f.t.Fatal(err)
	}
	return b
}

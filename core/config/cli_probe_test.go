package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCLIConfigRollbackProbe(t *testing.T) {
	bin := os.Getenv("CONFIG_PROBE_BIN")
	if bin == "" {
		t.Skip("requires freshly built CLI")
	}
	project, home, outside := t.TempDir(), t.TempDir(), t.TempDir()
	protectFixture(t, home, project, outside)
	const name = ".claude/settings.json"
	fixture(t, project, name, `{"theme":"initial"}`)
	p := fixture(t, outside, "settings.json", `{"theme":"outside"}`)
	run := func(args ...string) (string, error) {
		cmd := exec.Command(bin, append([]string{"config"}, args...)...)
		cmd.Dir = project
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "CLAUDE_PROJECT_DIR=" + project, "TMPDIR=" + t.TempDir()}
		b, err := cmd.CombinedOutput()
		return string(b), err
	}
	if out, err := run("save"); err != nil {
		t.Fatal(out, err)
	} else {
		t.Log(out)
	}
	if out, err := run("log", name); err != nil || out == "" {
		t.Fatal("missing version", out, err)
	}
	dir := filepath.Join(project, ".claude")
	if err := os.Rename(dir, dir+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		t.Fatal(err)
	}
	out, err := run("rollback", "HEAD", name)
	if err == nil {
		t.Fatal("outside rollback succeeded", out)
	}
	t.Log(err, out)
	expectFile(t, p, `{"theme":"outside"}`)
}

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigProjectResolution(t *testing.T) {
	run := versionCLI(t)
	parent, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{".claude", "sub/.claude"} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	const file = ".claude/settings.json"
	writeVersion(t, file, `{"theme":"parent"}`)
	writeVersion(t, "sub/"+file, `{"theme":"child"}`)
	t.Chdir("sub")
	guardConfigFixture(t)
	t.Setenv("WIPNOTE_PROJECT_DIR", "")
	t.Setenv("CLAUDE_PROJECT_DIR", parent)
	if out := run("set", file, "theme", `"changed"`, "--dry-run"); !strings.Contains(out, `-  "theme": "parent"`) {
		t.Errorf("set: %s", out)
	}
	if out := run("show", file); !strings.Contains(out, "parent") {
		t.Errorf("show: %s", out)
	}
	old := projectDirFlag
	defer func() { projectDirFlag = old }()
	projectDirFlag = "."
	if out := run("show", file); !strings.Contains(out, "child") {
		t.Errorf("explicit: %s", out)
	}
	projectDirFlag = ""
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	if out := run("show", file); !strings.Contains(out, "parent") {
		t.Error("walk missed parent")
	}
}

func TestConfigDiffDottedTag(t *testing.T) {
	run := versionCLI(t)
	writeVersion(t, ".mcp.json", "{}")
	run("save")
	store := filepath.Join(os.Getenv("HOME"), ".wipnote", "config")
	if err := exec.Command("git", "-C", store, "tag", "v1.0").Run(); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(".claude", 0700); err != nil {
		t.Fatal(err)
	}
	writeVersion(t, ".claude/settings.local.json", `{"theme":"new"}`)
	run("save")
	if out := run("diff", "HEAD", "v1.0"); !strings.Contains(out, "deleted file mode 100644") {
		t.Errorf("diff: %q", out)
	}
}

func TestConfigDiffUnknownArgument(t *testing.T) {
	run := versionCLI(t)
	writeVersion(t, ".mcp.json", "{}")
	run("save")
	guardConfigFixture(t)
	cmd := configCmd()
	cmd.SetArgs([]string{"diff", "HEAD", "missing.json"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "unknown revision or path") {
		t.Errorf("got %v", err)
	}
}

func configFixtureDir(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("WIPNOTE_PROJECT_DIR", "")
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	old := projectDirFlag
	projectDirFlag = ""
	t.Cleanup(func() { projectDirFlag = old })
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(".wipnote/features", 0700); err != nil {
		t.Fatal(err)
	}
	guardConfigFixture(t)
	return home
}

func TestConfigProjectFrom(t *testing.T) {
	run := versionCLI(t)
	parent, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	writeVersion(t, "input", "parent")
	if err := os.Mkdir("child", 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir("child")
	writeVersion(t, "input", "child")
	t.Setenv("CLAUDE_PROJECT_DIR", parent)
	if out := run("create", ".claude/rules/a.md", "--from", "input", "--dry-run"); !strings.Contains(out, "+parent") {
		t.Errorf("create: %s", out)
	}
}

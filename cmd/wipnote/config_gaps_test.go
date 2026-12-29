package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func configStreams(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	guardConfigFixture(t)
	f, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	old := os.Stdout
	os.Stdout = f
	defer func() { os.Stdout = old }()
	var warnings bytes.Buffer
	cmd := configCmd()
	cmd.SetErr(&warnings)
	cmd.SetArgs(args)
	err = cmd.Execute()
	b, e := os.ReadFile(f.Name())
	if e != nil {
		t.Fatal(e)
	}
	return string(b), warnings.String(), err
}

func TestConfigStdout(t *testing.T) {
	run := versionCLI(t)
	writeVersion(t, ".mcp.json", `{"mode":"old"}`)
	run("save", "-m", "baseline")
	writeVersion(t, ".mcp.json", `{"mode":"new"}`)
	for _, c := range []struct{ args, want string }{
		{"list", ".mcp.json"}, {"show .mcp.json", "new"}, {"why Read", "Read"},
		{"save", "Saved configuration"}, {"log", "baseline"}, {"diff HEAD~1 HEAD", "old"}, {"rollback HEAD~1 .mcp.json", "Backup:"},
	} {
		t.Run(strings.Fields(c.args)[0], func(t *testing.T) {
			out, warn, err := configStreams(t, strings.Fields(c.args)...)
			if err != nil || !strings.Contains(out, c.want) || strings.Contains(warn, c.want) {
				t.Fatalf("stdout=%q stderr=%q err=%v", out, warn, err)
			}
			if strings.HasPrefix(c.args, "rollback") && !strings.Contains(warn, "key order") {
				t.Error("missing warning")
			}
		})
	}
}

func TestConfigRollbackPreview(t *testing.T) {
	run := versionCLI(t)
	writeVersion(t, ".mcp.json", `{"mode":"old","env":{"A":"plantOld"}}`)
	run("save")
	history := run("log")
	live := `{"mode":"new","env":{"A":"plantLive"}}`
	writeVersion(t, ".mcp.json", live)
	out := run("rollback", "HEAD", ".mcp.json", "--dry-run")
	for _, want := range []string{"--- ", "+++ ", "@@ -", "old", "new"} {
		if !strings.Contains(out, want) || strings.Contains(out, "plant") {
			t.Fatal(out)
		}
	}
	b, err := os.ReadFile(".mcp.json")
	if err != nil || string(b) != live || run("log") != history {
		t.Fatal("preview changed file or history")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".wipnote/config-backups")); !os.IsNotExist(err) {
		t.Fatal("preview created backup")
	}
}
func TestConfigPreviewRefusal(t *testing.T) {
	home := configFixtureDir(t)
	_, warn, err := configStreams(t, "rollback", "HEAD", "outside", "--dry-run")
	if err == nil || !strings.Contains(warn, "outside untracked config inventory") {
		t.Fatal(err, warn)
	}
	if _, err := os.Stat(filepath.Join(home, ".wipnote")); !os.IsNotExist(err) {
		t.Fatal("created store")
	}
}
func TestConfigPointer(t *testing.T) {
	for _, c := range []writeCase{
		{"set", `{"name.x@market":1}`, `{"name.x@market":2}`, "/name.x@market 2"},
		{"set", `{}`, `{"":2}`, "/ 2"},
		{"unset", `{"name.x@market":1}`, "{}", "/name.x@market"},
		{"add", `{"a.b/~":[1]}`, `{"a.b/~":[1,2]}`, "/a.b~1~0 2"},
		{"remove", `{"a.b/~":[1, 2]}`, `{"a.b/~":[1]}`, "/a.b~1~0 2"},
	} {
		t.Run(c.verb, func(t *testing.T) { checkWriteCLI(t, c) })
	}
}
func TestConfigPointerState(t *testing.T) {
	home := configFixtureDir(t)
	p := filepath.Join(home, ".claude.json")
	writeVersion(t, p, `{"mcpServers":{"x.y":1}}`)
	for _, key := range []string{"/mcpServers/x.y", "/mcpServers/~2", "/other/key"} {
		_, _, err := configStreams(t, "set", p, key, "2", "--dry-run")
		if (err == nil) != (key == "/mcpServers/x.y") {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func TestConfigInventoryTiming(t *testing.T) {
	home := configFixtureDir(t)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	if err := exec.Command(git, "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(".claude/rules", 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		writeVersion(t, fmt.Sprintf(".claude/rules/%d.md", i), "rule")
	}
	wrapper := filepath.Join(home, "git")
	// inventoryGit clears HOME.
	project, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	writeVersion(t, wrapper, "#!/bin/sh\necho \"$@\" >> \""+project+"/calls\"\nexec \""+git+"\" \"$@\"\n")
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", home+":"+os.Getenv("PATH"))
	for _, args := range [][]string{{"list"}, {"show", ".claude/rules/0.md"}} {
		writeVersion(t, "calls", "")
		start := time.Now()
		_, _, err := configStreams(t, args...)
		if err != nil {
			t.Fatal(err)
		}
		elapsed := time.Since(start)
		b, err := os.ReadFile("calls")
		if err != nil {
			t.Fatal(err)
		}
		n := strings.Count(string(b), "ls-files")
		t.Logf("%s %v ls-files=%d", args[0], elapsed, n)
		if n != 1 {
			t.Errorf("expected one ls-files")
		}
	}
}

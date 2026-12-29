package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func versionCLI(t *testing.T) func(...string) string {
	t.Helper()
	configFixtureDir(t)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		guardConfigFixture(t)
		cmd := configCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
}
func writeVersion(t *testing.T, path, data string) {
	t.Helper()
	guardConfigFixture(t)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}
func TestConfigSaveObjects(t *testing.T) {
	run := versionCLI(t)
	writeVersion(t, ".mcp.json", `{"mcpServers":{"a":{"env":{"A":"plantEnv"},"args":["--token","plantArg"],"url":"https://plantUser@example.org?a=plantURL"}}}`)
	writeVersion(t, ".claude.json", `{"private":"plantState","mcpServers":{"demo":{}}}`)
	if err := os.Rename(".claude.json", filepath.Join(os.Getenv("HOME"), ".claude.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(".claude", 0700); err != nil {
		t.Fatal(err)
	}
	writeVersion(t, ".claude/settings.json", `{"ignored":"plantTracked"}`)
	for _, args := range [][]string{{"init", "-q"}, {"update-index", "--add", ".claude/settings.json"}} {
		if err := exec.Command("git", args...).Run(); err != nil {
			t.Fatal(err)
		}
	}
	run("save")
	b, err := exec.Command("git", "-C", filepath.Join(os.Getenv("HOME"), ".wipnote/config"), "cat-file", "--batch-all-objects", "--batch").Output()
	if err != nil || bytes.Contains(b, []byte("plant")) || !bytes.Contains(b, []byte("demo")) || !bytes.Contains(b, []byte("example.org")) {
		t.Fatal("object scan failed")
	}
}
func TestConfigVersionHistory(t *testing.T) {
	run := versionCLI(t)
	writeVersion(t, ".mcp.json", `{"mode":"old"}`)
	run("save", "-m", "baseline")
	first := strings.Fields(run("log", ".mcp.json"))[0]
	writeVersion(t, ".mcp.json", `{"mode":"new"}`)
	run("save", "-m", "second")
	log := run("log", ".mcp.json")
	if !strings.Contains(log, "baseline") || !strings.Contains(log, "external") || !strings.Contains(log, "second") {
		t.Fatal("missing history")
	}
	for _, args := range [][]string{{"diff", first, "HEAD", ".mcp.json"}, {"diff", first, ".mcp.json"}} {
		diff := run(args...)
		if !strings.Contains(diff, "old") || !strings.Contains(diff, "new") {
			t.Fatal("missing diff")
		}
	}
}
func TestConfigVersionRollback(t *testing.T) {
	run := versionCLI(t)
	writeVersion(t, ".mcp.json", `{"mode":"old","env":{"A":"plantOld"}}`)
	run("save")
	live := `{"mode":"new","env":{"A":"plantLive"}}`
	writeVersion(t, ".mcp.json", live)
	out := run("rollback", "HEAD", ".mcp.json")
	if !strings.Contains(out, "key order and spacing may change") {
		t.Fatal("missing JSON formatting notice")
	}
	line, _, _ := strings.Cut(out, "\n")
	backup, err := os.ReadFile(strings.TrimSpace(strings.TrimPrefix(line, "Backup: ")))
	if err != nil || string(backup) != live {
		t.Fatal("backup missing")
	}
	b, _ := os.ReadFile(".mcp.json")
	if !bytes.Contains(b, []byte("plantLive")) || !bytes.Contains(b, []byte("old")) {
		t.Fatal("restore failed")
	}
	if log := run("log"); !strings.Contains(log, "external") || !strings.Contains(log, "Rollback") {
		t.Fatal("missing rollback history")
	}
}
func TestConfigRollbackMalformed(t *testing.T) {
	run := versionCLI(t)
	writeVersion(t, ".mcp.json", "{}")
	run("save")
	writeVersion(t, ".mcp.json", "{")
	guardConfigFixture(t)
	cmd := configCmd()
	cmd.SetArgs([]string{"rollback", "HEAD", ".mcp.json"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "invalid JSON") {
		t.Fatal("expected parse refusal")
	}
}

func TestConfigRollbackState(t *testing.T) {
	run := versionCLI(t)
	path := filepath.Join(os.Getenv("HOME"), ".claude.json")
	writeVersion(t, path, `{"mcpServers":{"a":{"args":["--token","plantOld"]}}}`)
	run("save")
	writeVersion(t, path, `{"other":123,"mcpServers":{"a":{"args":["--token","plantLive"],"extra":true}}}`)
	run("rollback", "HEAD", path)
	b, _ := os.ReadFile(path)
	if !bytes.Contains(b, []byte("plantLive")) || !bytes.Contains(b, []byte("123")) || bytes.Contains(b, []byte("extra")) {
		t.Fatal("state changed outside MCP or restore failed")
	}
}
func TestConfigRollbackText(t *testing.T) {
	run := versionCLI(t)
	if err := os.MkdirAll(".claude/rules", 0700); err != nil {
		t.Fatal(err)
	}
	path := ".claude/rules/a.md"
	writeVersion(t, path, "original\n")
	run("save")
	writeVersion(t, path, "modified\n")
	run("rollback", "HEAD", path)
	b, _ := os.ReadFile(path)
	if string(b) != "original\n" {
		t.Fatal("missing original")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	run("save")
	if !strings.Contains(run("diff", "HEAD~1", "HEAD", path), "deleted file") {
		t.Fatal("missing deletion")
	}
}

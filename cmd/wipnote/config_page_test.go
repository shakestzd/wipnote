package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigPageInstallsAndReplaces(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HERDR_APP_HOME", home)
	run := func(args ...string) (string, error) {
		cmd := configCmd()
		var out strings.Builder
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(append([]string{"page"}, args...))
		err := cmd.Execute()
		return out.String(), err
	}
	out, err := run()
	if err != nil || !strings.Contains(out, "tab.new --name Config --mod wipnote-config") {
		t.Fatalf("err %v, out:\n%s", err, out)
	}
	main := filepath.Join(home, "mods", "wipnote-config", "main.js")
	if err := os.WriteFile(main, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := run(); err == nil || !strings.Contains(err.Error(), "--replace") {
		t.Fatalf("a second install must refuse: err %v, out:\n%s", err, out)
	}
	if out, err := run("--replace"); err != nil || !strings.Contains(out, "moved the existing files to") {
		t.Fatalf("err %v, out:\n%s", err, out)
	}
	if text, err := os.ReadFile(main); err != nil || string(text) == "mine" {
		t.Fatalf("main.js was not replaced: %v", err)
	}
}

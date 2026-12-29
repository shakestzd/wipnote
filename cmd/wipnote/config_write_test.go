package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type writeCase struct{ verb, before, after, args string }

func TestConfigWriteCLI(t *testing.T) {
	for _, c := range []writeCase{
		{"set", `{ "z":0, "x" : 1 }`, `{ "z":0, "x" : 42 }`, "x 42"},
		{"unset", `{"x":1,"z":2}`, `{"z":2}`, "x"},
		{"add", `{"permissions":{"deny":[1, 2]}}`, `{"permissions":{"deny":[1, 2, 3]}}`, "permissions.deny 3"},
		{"remove", `{"x":[1, 2]}`, `{"x":[1]}`, "x 2"},
		{"create", "", "new", "--from input"},
		{"replace", "old", "new", "--from input"},
		{"delete", "old", "", ""},
	} {
		t.Run(c.verb, func(t *testing.T) {
			checkWriteCLI(t, c)
		})
	}
}

func checkWriteCLI(t *testing.T, c writeCase) {
	home := configFixtureDir(t)
	project, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	projectDirFlag = project
	guardConfigFixture(t)
	p := filepath.Join(project, ".claude/settings.json")
	args := strings.Fields(c.args)
	if c.before == "old" || c.before == "" {
		p = filepath.Join(project, ".claude/rules/a.md")
		if len(args) > 0 {
			args[1] = filepath.Join(project, "input")
			if e := os.WriteFile(args[1], []byte("new"), 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	if c.before != "" {
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(c.before), 0600); e != nil {
			t.Fatal(e)
		}
	}
	for _, dry := range []bool{true, false} {
		runWriteCase(t, c, home, p, args, dry)
	}
}
func runWriteCase(t *testing.T, c writeCase, home, p string, args []string, dry bool) {
	guardConfigFixture(t)
	cmd := configCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	a := append([]string{c.verb, p}, args...)
	want := c.after
	if dry {
		a = append(a, "--dry-run")
		want = c.before
	}
	cmd.SetArgs(a)
	if e := cmd.Execute(); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(p)
	if string(b) != want || want == "" && !os.IsNotExist(e) {
		t.Fatal("wrong live file")
	}
	if !strings.Contains(out.String(), "+++") || !dry && !strings.Contains(out.String(), "Backup") {
		t.Fatal(out.String())
	}
	if dry {
		if _, e := os.Stat(filepath.Join(home, ".wipnote")); !os.IsNotExist(e) {
			t.Fatal("dry-run wrote store")
		}
	}
}

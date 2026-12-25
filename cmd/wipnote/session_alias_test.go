package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/sessionalias"
)

// sessionRun runs one session command and returns what it printed.
func sessionRun(args ...string) (string, error) {
	cmd := sessionCmd()
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestSessionAliasCommands(t *testing.T) {
	const sid = "0f0e0d0c-aaaa-bbbb-cccc-444455556666"
	root := t.TempDir()
	dir := filepath.Join(root, ".wipnote")
	if err := os.MkdirAll(filepath.Join(dir, "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	prev := projectDirFlag
	projectDirFlag = root
	t.Cleanup(func() { projectDirFlag = prev })

	run := func(args ...string) (string, error) {
		return sessionRun(append([]string{"alias"}, args...)...)
	}
	record := func() sessionalias.Record {
		r, found, err := sessionalias.NewStore(dir).Get(sid)
		if err != nil || !found {
			t.Fatalf("Get: found=%v err=%v", found, err)
		}
		return r
	}

	if _, err := run("set", sid, "release review"); err != nil {
		t.Fatal(err)
	}
	if r := record(); r.Alias != "release review" || r.Source != "manual" || !r.Locked {
		t.Fatalf("after set: %+v", r)
	}
	out, err := run("show", sid)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{sid, "release review", "manual", "locked:   true"} {
		if !strings.Contains(out, want) {
			t.Errorf("show output lacks %q:\n%s", want, out)
		}
	}
	if _, err := run("unlock", sid); err != nil {
		t.Fatal(err)
	}
	if r := record(); r.Alias != "release review" || r.Locked {
		t.Fatalf("after unlock: %+v", r)
	}
	if _, err := run("show", "no-such-session"); err == nil {
		t.Error("show of a missing record should fail")
	}
	if _, err := run("set", sid, "two\nlines"); err == nil {
		t.Error("invalid alias accepted")
	}
}

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/scratch"
)

func runScratch(t *testing.T, args ...string) string {
	t.Helper()
	cmd := scratchCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("scratch %v: %v\n%s", args, err, out.String())
	}
	return out.String()
}

func TestScratchImport(t *testing.T) {
	p := newExternalProject(t)
	store := filepath.Join(p.store(t), ".wipnote")
	pad := filepath.Join(p.base, "sess-1", "pad")
	if err := os.MkdirAll(pad, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"tool.py": "print(1)\n", "shot.png": "x"} {
		if err := os.WriteFile(filepath.Join(pad, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for session, dir := range map[string]string{"sess-1": pad, "sess-2": filepath.Join(p.base, "gone"), "sess-3": p.code} {
		if err := scratch.Update(store, session, func(m *scratch.Manifest) error { m.ScratchpadDir = dir; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	saved := filepath.Join(store, "scratch", "sess-1", "files", "tool.py")

	out := runScratch(t, "import", "--dry-run")
	for _, want := range []string{"sess-1  to save: 1, skipped: 1 (not-authored 1)", "sess-2  folder gone", "sess-3  folder not proven", "Files to save: 1. Sessions read: 1. Folders gone: 1. Folders not proven: 1. Dry run: nothing was written."} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run printed no %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(saved); !os.IsNotExist(err) {
		t.Fatalf("a dry run saved the script (%v)", err)
	}
	if out = runScratch(t, "import"); !strings.Contains(out, "sess-1  saved: 1, skipped: 1 (not-authored 1)") || !strings.Contains(out, "Files saved: 1. Sessions read: 1. Folders gone: 1. Folders not proven: 1.") {
		t.Errorf("import printed:\n%s", out)
	}
	if data, err := os.ReadFile(saved); err != nil || string(data) != "print(1)\n" {
		t.Errorf("saved copy = %q, %v", data, err)
	}
	if out = runScratch(t, "import"); !strings.Contains(out, "Files saved: 0.") {
		t.Errorf("a second import printed:\n%s", out)
	}
	if out, _, err := runWorkshop(t, "find", "print(1)"); err != nil || !strings.Contains(out, saved) {
		t.Errorf("workshop find does not see the imported script: %v\n%s", err, out)
	}
}

func TestScratchImport_NamesAFileItCouldNotSave(t *testing.T) {
	p := newExternalProject(t)
	store := filepath.Join(p.store(t), ".wipnote")
	pad := filepath.Join(p.base, "sess-1", "pad")
	if err := os.MkdirAll(pad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pad, "tool.py"), []byte("print(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := scratch.Update(store, "sess-1", func(m *scratch.Manifest) error { m.ScratchpadDir = pad; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store, "scratch", "sess-1", "files"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := scratchCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"import"})
	if err := cmd.Execute(); err == nil || !strings.Contains(out.String(), "failed: tool.py") {
		t.Errorf("import = %v, want an error and the file's name:\n%s", err, out.String())
	}
}

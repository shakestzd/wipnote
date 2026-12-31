package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// delegateTestProject is a temp project with no environment pointing a
// store elsewhere.
func delegateTestProject(t *testing.T) string {
	t.Helper()
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "HERDR_") || name == "WIPNOTE_PROJECT_DIR" || name == "CLAUDE_PROJECT_DIR" {
			t.Setenv(name, "")
			os.Unsetenv(name)
		}
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".wipnote", "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// wipnote delegate view <run-id> prints a finished run from the project's
// run store and returns: its log, status and answer.
func TestDelegateView_PrintsFinishedRun(t *testing.T) {
	dir := delegateTestProject(t)
	store, err := runstore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	rf, err := store.CreateRun("dlg-00112233445566")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		runstore.FileLabel:   "cdx: list",
		runstore.FileCleanMD: "### Assistant\n\nhello\n",
		runstore.FileLastMD:  "the answer\n",
	} {
		if err := rf.WriteFile(name, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := rf.Finish(0, time.Now()); err != nil {
		t.Fatal(err)
	}
	projectDirFlag = dir
	defer func() { projectDirFlag = "" }()
	var out bytes.Buffer
	cmd := delegateCmd()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"view", "dlg-00112233445566"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"cdx: list", "hello", "finished · 0 steps", "--- answer ---\nthe answer"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	cmd = delegateCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"view", "dlg-ffffffffffffff"})
	if err := cmd.Execute(); err == nil {
		t.Error("an unknown run should fail")
	}
}

func TestDelegateViewSources(t *testing.T) {
	doc, err := os.ReadFile("../../docs/design/delegate.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), "### 2.3 `wipnote delegate view")
	if !ok {
		t.Fatal("missing delegate view section")
	}
	section, _, _ = strings.Cut(section, "### 2.4")
	for _, text := range []string{delegateViewCmd().Long, section} {
		if !strings.Contains(text, "Antigravity and Codex reviews") {
			t.Error("missing plain output rule for Antigravity and Codex reviews")
		}
	}
	for _, text := range []string{delegateViewCmd().Short, section} {
		if !strings.Contains(text, "raw.log") || !strings.Contains(text, "clean.md") || !strings.Contains(text, "clean.log") {
			t.Errorf("missing log sources in %q", text)
		}
	}
}

func TestDelegateViewRules(t *testing.T) {
	for _, want := range []string{"Only structured reads and searches group", "three lines", "exit code 0", "•", "exit 1"} {
		if !strings.Contains(delegateViewCmd().Long, want) {
			t.Errorf("help lacks %q", want)
		}
	}
}

func TestDelegateViewDocs(t *testing.T) {
	for _, path := range []string{"../../docs/design/delegate.md", "../../CHANGELOG.md"} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Only structured reads and searches group", "✓ means exit code 0", "⏎", "clean.md"} {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s lacks %s", path, want)
			}
		}
	}
}

func TestDelegateViewFallbackTiming(t *testing.T) {
	doc, err := os.ReadFile("../../docs/design/delegate.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(doc), "### 2.3 `wipnote delegate view")
	section, _, _ = strings.Cut(section, "### 2.4")
	for _, text := range []string{delegateViewCmd().Long, section} {
		for _, want := range []string{"at exit", "startup notes", "log path"} {
			if !strings.Contains(text, want) {
				t.Errorf("missing %q in fallback rules", want)
			}
		}
	}
}

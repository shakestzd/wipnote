package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// pulls sets what GitHub says about the pull requests with a commit.
func (p prProject) pulls(merged bool, head string) {
	p.t.Helper()
	at := "null"
	if merged {
		at = `"2026-01-02T03:04:05Z"`
	}
	answer := fmt.Sprintf(`[{"number":3,"merged_at":%s,"head":{"sha":"%s"},"base":{"ref":"main"}}]`, at, head)
	if err := os.WriteFile(filepath.Join(p.gh, "pulls"), []byte(answer), 0o644); err != nil {
		p.t.Fatal(err)
	}
}

// newStackedProject puts topic on a lower branch that was squash merged. Each
// of the lower commits changes b.go, so they break rules. It returns their last.
func newStackedProject(t *testing.T) (p prProject, lower string) {
	t.Helper()
	p = newPRProject(t)
	for _, n := range []string{"2", "3"} {
		p.write("b.go", "package a\n\nvar one = "+n+"\n")
		p.git("commit", "-q", "-m", "feat: add one")
	}
	lower = p.git("rev-parse", "HEAD")
	p.git("switch", "-q", "main")
	p.git("merge", "-q", "--squash", "topic")
	p.git("commit", "-q", "-m", "feat: add one (#3)")
	p.git("push", "-q", "origin", "main")
	p.git("switch", "-q", "topic")
	p.write("c.go", "package a\n")
	p.git("commit", "-q", "-m", "feat: add c")
	return p, lower
}

func TestPROpen_AMergedLowerBranch(t *testing.T) {
	p, lower := newStackedProject(t)
	p.pulls(true, lower)
	out, err := p.open(merge, "--check")
	if err == nil || !strings.HasPrefix(err.Error(), "1 findings") || !strings.Contains(out, "[stacked-branch] the first 3 commits are merged already") {
		t.Fatalf("err %v\n%s", err, out)
	}
	if calls := p.file("calls"); strings.Count(calls, "\n") != 1 {
		t.Errorf("want one read:\n%s", calls)
	}
	_, command, _ := strings.Cut(out, "fix: ")
	command, _, _ = strings.Cut(command, "\n")
	if !strings.HasSuffix(command, "git rebase --onto 'origin/main' "+lower) {
		t.Fatalf("the command is %q", command)
	}
	run := exec.Command("sh", "-c", command)
	run.Dir = p.code
	if text, err := run.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", command, err, text)
	}
	out, err = p.open(merge, "--check")
	if err != nil || !strings.Contains(out, "Checks passed: 1 commits") || strings.Count(p.file("calls"), "\n") != 1 {
		t.Errorf("after the command, with no findings and no read: %v\n%s\n%s", err, out, p.file("calls"))
	}
}

// Without a merged pull request that ends in the branch the findings are the
// same as ever. One line says what was not checked, and only when a read failed.
func TestPROpen_NoMergedLowerBranch(t *testing.T) {
	for name, tc := range map[string]struct {
		set func(p prProject, lower string)
		why string // "" when GitHub answered
	}{
		"a failed read":    {func(prProject, string) {}, "HTTP 502"},
		"not merged":       {func(p prProject, lower string) { p.pulls(false, lower) }, ""},
		"another head":     {func(p prProject, _ string) { p.pulls(true, p.git("rev-parse", "main")) }, ""},
		"no server at all": {func(p prProject, _ string) { p.git("remote", "set-url", "origin", p.origin) }, "not the address of a GitHub repository"},
	} {
		t.Run(name, func(t *testing.T) {
			p, lower := newStackedProject(t)
			tc.set(p, lower)
			out, err := p.open(merge, "--check")
			if err == nil || strings.Contains(out, "are merged already: pull request #") || !strings.Contains(out, "[fix-commit]") || !strings.Contains(out, "[file-twice] b.go is changed by 3 commits") {
				t.Errorf("err %v\n%s", err, out)
			}
			if failed := tc.why != ""; strings.Contains(out, "Not checked whether") != failed || !strings.Contains(out, tc.why) {
				t.Errorf("want one line with %q, and none without a failure:\n%s", tc.why, out)
			}
		})
	}
}

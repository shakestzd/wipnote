package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// prStub is a worker that writes text to file, commits it and keeps its brief.
func prStub(file, text string, commit ...string) string {
	return `printf '%s\n' "$@" > "$CLAUDE_ARGV"
printf %s '` + text + `' > ` + file + `
git add -A
git commit -q ` + strings.Join(commit, " ") + `
echo '{"type":"result","subtype":"success","is_error":false,"result":"RESULT: fixed"}'
`
}

// Built from parts, so that this file holds none of them.
var (
	prHomePath   = "/home/" + "somebody/project"
	prCredential = "ghp_" + strings.Repeat("a", 36)
	prOther      = "ghp_" + strings.Repeat("b", 36)
	prUnsure     = "pass" + "word=hunter2"
)

const (
	prPersonReview = `{"author":{"__typename":"User","login":"u"}}`
	prNewCommit    = `-m 'fix one.txt'`
)

func (w *prFollowWorld) wantPushed(pushed bool) string {
	w.t.Helper()
	code, out, err := w.follow(w.item)
	want := 1 // three attempts, and then only the person can go on
	if pushed {
		want = 0
	}
	if err != nil || code != want || (w.remote() != w.first) != pushed {
		w.t.Errorf("exit %d, %v; want a push: %v\n%s", code, err, pushed, out)
	}
	return out
}

func TestPRFollow_AFixThatBreaksARuleIsNotPushed(t *testing.T) {
	for name, c := range map[string]struct{ claude, reviews, file, rule, words, fix string }{
		"the own home":          {prStub("one.txt", "'\"$HOME\"'/x", "--fixup=HEAD"), "", "one.txt", "[home-path]", "holds the home folder path", "mark"},
		"an unsure credential":  {prStub("one.txt", prUnsure, "--fixup=HEAD"), "", "one.txt", "[credential]", "holds text that looks like a credential", "mark"},
		"a token in a test":     {prStub("one_test.go", prCredential, "--fixup=HEAD"), "", "one_test.go", "[credential]", "which a test file can invent", "mark"},
		"a login":               {prStub("one.txt", prCredential, "--fixup=HEAD"), "", "one.txt", "[credential]", "holds a credential in a known format", "mark"},
		"a login as a name":     {prStub(prCredential, "x", "--fixup=HEAD"), "", "***", "[credential]", "the name of ***", "mark"},
		"after a review":        {prStub("one.txt", prCredential, prNewCommit), prPersonReview, "one.txt", "[credential]", "holds a credential in a known format", "mark"},
		"a fixup nobody folds":  {prStub("one.txt", "fixed", "--fixup=HEAD"), prPersonReview, "add one.txt", "[fix-commit]", "is not squashed", "--autosquash"},
		"a commit with nothing": {prStub("one.txt", "one.txt", "--allow-empty", "-m again"), prPersonReview, "", "", "changes no file", ""},
		"an id after a review":  {prStub("one.txt", "feat-11111111", prNewCommit), prPersonReview, "one.txt", "[item-id]", "holds a wipnote item id", "mark"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newPRFollowWorld(t, c.claude)
			w.reviews = c.reviews
			out := w.wantPushed(false)
			for where, text := range map[string]string{"the follow": out, "the next brief": w.stubFile("")} {
				if !strings.Contains(text, "not pushed") && !strings.Contains(text, "was not pushed") || strings.Contains(text, prCredential) || strings.Contains(text, os.Getenv("HOME")+"/x") {
					t.Errorf("%s:\n%s", where, text)
				}
				for _, want := range []string{c.file, c.rule, c.words, c.fix} {
					if !strings.Contains(text, want) {
						t.Errorf("%s lacks %q:\n%s", where, want, text)
					}
				}
			}
		})
	}
}

// prConfig writes the config of the test's store.
func prConfig(t *testing.T, text string) {
	t.Helper()
	store, err := findWipnoteDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store, "config.json"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// What the pull request had before is not the worker's. Another one is, also in
// the place of the old one.
func TestPRFollow_OnlyWhatTheWorkerAddedStopsAPush(t *testing.T) {
	for name, c := range map[string]struct {
		claude, reviews string
		pushed          bool
	}{
		"folded in":               {prStub("one.txt", "fixed", "--fixup=HEAD~1"), "", true},
		"after a review":          {prStub("one.txt", "fixed", prNewCommit), prPersonReview, true},
		"another file name":       {"git mv old.txt new.txt\n" + prStub("three.txt", "fixed", "--fixup=HEAD"), "", true},
		"another name on top":     {"git mv old.txt new.txt\n" + prStub("three.txt", "fixed", prNewCommit), prPersonReview, true},
		"one more":                {prStub("old.txt", prCredential+"\n"+prOther, "--fixup=HEAD"), "", false},
		"another in its place":    {prStub("old.txt", prOther, "--fixup=HEAD"), "", false},
		"one more after a review": {prStub("old.txt", prOther, prNewCommit), prPersonReview, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newPRFollowWorld(t, c.claude)
			w.reviews = c.reviews
			prConfig(t, `{"pr":{"maxCommits":2}}`)
			w.write("one.txt", "again")
			w.git(w.work, "commit", "-q", "-a", "-m", "change one.txt for feat-11111111")
			w.write("old.txt", prCredential)
			w.commitAll("add old.txt")
			w.git(w.work, "push", "-q", "origin", "fix/one")
			w.first = w.remote()
			out := w.wantPushed(c.pushed)
			if strings.Contains(out, "[credential] ") == c.pushed || strings.Count(out, "Fix: ") > 4 {
				t.Errorf("want only the credential as a reason:\n%s", out)
			}
		})
	}
}

// The base has a credential that the pull request took out, and the worker puts
// it back.
func TestPRFollow_WhatTheBaseHasStopsOnlyACommitOnTop(t *testing.T) {
	for name, c := range map[string]struct {
		claude, reviews string
		pushed          bool
	}{
		"folded":        {prStub("base.txt", prCredential, "--fixup=HEAD"), "", true},
		"folded, twice": {prStub("base.txt", prCredential+"\n"+prCredential, "--fixup=HEAD"), "", false},
		"on top":        {prStub("base.txt", prCredential, prNewCommit), prPersonReview, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newPRFollowWorld(t, c.claude)
			w.reviews = c.reviews
			w.git(w.work, "checkout", "-q", "main")
			w.write("base.txt", prCredential)
			w.commitAll("change base.txt")
			w.git(w.work, "push", "-q", "origin", "main")
			w.git(w.work, "checkout", "-q", "fix/one")
			w.git(w.work, "rebase", "-q", "main")
			w.write("base.txt", "clean")
			w.write("two.txt", "two")
			w.commitAll("clean base.txt")
			w.git(w.work, "push", "-q", "--force", "origin", "fix/one")
			w.first = w.remote()
			w.wantPushed(c.pushed)
		})
	}
}

// A home path that is not the user's stops nothing, and the person sees it.
func TestPRFollow_AnUnsureHomePathIsANotice(t *testing.T) {
	w := newPRFollowWorld(t, prStub("one.txt", prHomePath, "--fixup=HEAD"))
	out := w.wantPushed(true)
	if strings.Count(out, "notice: ") != 1 || !strings.Contains(out, "notice: one.txt - [home-path] line 1") {
		t.Errorf("want one notice:\n%s", out)
	}
}

// The person is on another branch, in a folder of it, and never fetched the
// base. The check reads neither.
func TestPRFollow_TheCheckJudgesTheGivenCommit(t *testing.T) {
	for text, pushed := range map[string]bool{"fixed": true, prHomePath: true, prCredential: false} {
		w := newPRFollowWorld(t, prStub("one.txt", text, "--fixup=HEAD"))
		w.git(w.work, "checkout", "-q", "-b", "mine", "main")
		w.write("mine/mine.txt", prCredential)
		w.commitAll("mine")
		w.git(w.work, "branch", "-D", "fix/one")
		w.git(w.work, "update-ref", "-d", "refs/remotes/origin/main")
		t.Chdir(filepath.Join(w.work, "mine"))
		w.wantPushed(pushed)
	}
}

// The end of the time limit is no fault of the repository.
func TestPRCheck_AnEndedContextIsItsError(t *testing.T) {
	w := newPRFollowWorld(t, prStubFixes)
	check, err := newPRCheck(prFollowPlace{dir: w.work, store: w.work}, "fix/one", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()
	if _, err := check.Reasons(ctx, w.first, w.first, w.first); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err %v, want the time limit", err)
	}
}

// A misspelt rule would stay on in silence, so the person hears of it first.
func TestPRFollow_ABrokenSettingStopsItBeforeAnyWorker(t *testing.T) {
	w := newPRFollowWorld(t, prStubFixes)
	prConfig(t, `{"pr":{"off":["file-twise"]}}`)
	if _, _, err := w.follow(w.item); err == nil || !strings.Contains(err.Error(), "file-twise") {
		t.Errorf("err %v, want the unknown rule named", err)
	}
	if _, err := os.Stat(os.Getenv("CLAUDE_ARGV")); err == nil {
		t.Error("a worker ran")
	}
}

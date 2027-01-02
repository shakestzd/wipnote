package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

type coldReply struct {
	Handoff   string  `json:"handoff"`
	Prompt    string  `json:"prompt"`
	Opened    *string `json:"opened"`
	OpenError string  `json:"open_error"`
	Uncertain bool    `json:"uncertain"`
}

// replaceOpenTab lets open answer for the tab opener during the test.
func replaceOpenTab(t *testing.T, open func(herdr.TabSpec) (string, error)) {
	t.Helper()
	old := openTab
	openTab = func(_ context.Context, _ herdr.Env, s herdr.TabSpec) (string, error) { return open(s) }
	t.Cleanup(func() { openTab = old })
}

// newSessionStart runs `usage cold --fresh-start --new-session --json` in dir
// with the tab opener replaced: no real tab is ever opened. The session's shell
// is in dir, or in the folder shell names.
func newSessionStart(t *testing.T, dir, transcript string, open func(herdr.TabSpec) (string, error), shell ...string) (coldReply, int) {
	t.Helper()
	n := 0
	replaceOpenTab(t, func(s herdr.TabSpec) (string, error) { n++; return open(s) })
	t.Setenv("WIPNOTE_PROJECT_DIR", dir)
	t.Chdir(append(shell, dir)[0])
	var out bytes.Buffer
	o := usageColdOpts{session: handoffSID, transcript: transcript, fresh: true, newSession: true, jsonOut: true}
	if err := runUsageCold(&out, o, time.Now()); err != nil {
		t.Fatal(err)
	}
	var r coldReply
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("json: %v: %s", err, out.String())
	}
	if r.Opened == nil {
		t.Fatalf("no \"opened\" in %s", out.String())
	}
	return r, n
}

func heldFile(dir string) string {
	return filepath.Join(dir, ".wipnote", "sessions", handoffSID, "cold-prompt.md")
}

func TestUsageCold_NewSessionOpensATab(t *testing.T) {
	dir, transcript := handoffProject(t, "keep going")
	var spec herdr.TabSpec
	r, n := newSessionStart(t, dir, transcript, func(s herdr.TabSpec) (string, error) { spec = s; return "t9", nil })
	if *r.Opened != "t9" || r.Handoff == "" || n != 1 {
		t.Fatalf("reply = %+v after %d opens", r, n)
	}
	if len(spec.Argv) != 6 || !slices.Equal(spec.Argv[1:], []string{"claude", "--handoff-from", handoffSID, "--name", spec.Name}) {
		t.Errorf("argv = %q", spec.Argv)
	}
	want, _ := filepath.EvalSymlinks(dir)
	if got, _ := filepath.EvalSymlinks(spec.Cwd); got != want {
		t.Errorf("cwd = %q, want %q", spec.Cwd, want)
	}
	if data, err := os.ReadFile(heldFile(dir)); err != nil || string(data) != "keep going" {
		t.Errorf("the prompt must wait for the launch: %q, %v", data, err)
	}
}

func TestUsageCold_NewSessionFallsBackLikeFreshStart(t *testing.T) {
	dir, transcript := handoffProject(t, "keep going")
	r, n := newSessionStart(t, dir, transcript, func(herdr.TabSpec) (string, error) { return "", errors.New("no window is open") })
	if *r.Opened != "" || r.Uncertain || r.OpenError != "no window is open" || n != 1 {
		t.Errorf("reply = %+v after %d opens", r, n)
	}
	if r.Handoff == "" || r.Prompt != "keep going" {
		t.Errorf("fallback must return the handoff and the held prompt: %+v", r)
	}
	if _, err := os.Stat(heldFile(dir)); !os.IsNotExist(err) {
		t.Errorf("a returned prompt must be taken, as --fresh-start does: %v", err)
	}
}

// With no transcript the prompt cannot be judged or returned, so it stays.
func TestUsageCold_FallbackKeepsAPromptItCannotReturn(t *testing.T) {
	dir, _ := handoffProject(t, "keep going")
	missing := filepath.Join(t.TempDir(), "none.jsonl")
	r, _ := newSessionStart(t, dir, missing, func(herdr.TabSpec) (string, error) { return "", errors.New("no window is open") })
	if r.Prompt != "" || *r.Opened != "" {
		t.Errorf("reply = %+v", r)
	}
	if data, err := os.ReadFile(heldFile(dir)); err != nil || string(data) != "keep going" {
		t.Errorf("a prompt nobody returned was dropped: %q, %v", data, err)
	}
}

// A late tab must lose to a fallback that already received the text.
func TestUsageCold_UncertainOpenClaimsBeforeReturn(t *testing.T) {
	dir, transcript := handoffProject(t, "keep going")
	r, n := newSessionStart(t, dir, transcript, func(herdr.TabSpec) (string, error) {
		return "", fmt.Errorf("%w: herdr-app tab.new", herdr.ErrTabUncertain)
	})
	if *r.Opened != "" || !r.Uncertain || r.OpenError == "" || r.Handoff == "" || n != 1 {
		t.Errorf("reply = %+v after %d opens", r, n)
	}
	if _, err := os.Stat(heldFile(dir)); !os.IsNotExist(err) || r.Prompt != "keep going" {
		t.Errorf("uncertain fallback = %q, %v", r.Prompt, err)
	}
}

func TestUsageCold_NewSessionOpensNothingWithoutAHandoff(t *testing.T) {
	dir, transcript := handoffProject(t, "keep going")
	if err := os.WriteFile(filepath.Join(dir, ".wipnote", "config.json"), []byte(`{"usage":{"handoff":false}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r, n := newSessionStart(t, dir, transcript, func(herdr.TabSpec) (string, error) { return "t9", nil })
	if n != 0 || *r.Opened != "" || r.Handoff != "" || r.Prompt != "keep going" {
		t.Errorf("reply = %+v after %d opens", r, n)
	}
}

func TestUsageCold_NewSessionNeedsFreshStart(t *testing.T) {
	cmd := usageColdCmd()
	cmd.SetArgs([]string{"--new-session", "--session", handoffSID})
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "--fresh-start") {
		t.Errorf("err = %v, want a refusal that names --fresh-start", err)
	}
}

// The session's shell may be in a nested repo, whose store has no handoff.
func TestUsageCold_NewSessionOpensInTheSessionsProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir, transcript := handoffProject(t, "keep going")
	gitIn(t, dir, "init", "-q")
	nested := filepath.Join(dir, "site")
	gitIn(t, dir, "init", "-q", nested)
	var spec herdr.TabSpec
	r, _ := newSessionStart(t, dir, transcript, func(s herdr.TabSpec) (string, error) { spec = s; return "t9", nil }, nested)
	if *r.Opened != "t9" || !sameFolder(spec.Cwd, dir) {
		t.Errorf("reply = %+v, cwd = %q, want the project %q", r, spec.Cwd, dir)
	}
}

func TestHandoffTabDir_KeepsAFolderOfTheSameProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir, wt := t.TempDir(), filepath.Join(t.TempDir(), "wt")
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "-c", "user.name=T", "-c", "user.email=t@t.com", "commit", "-q", "--allow-empty", "-m", "x")
	gitIn(t, dir, "worktree", "add", "-q", wt)
	sub := filepath.Join(dir, "sub")
	for _, d := range []string{sub, filepath.Join(dir, ".wipnote", "features")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, cwd := range map[string]string{"root": dir, "subfolder": sub, "linked worktree": wt} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(cwd)
			if got := handoffTabDir(dir, ""); !sameFolder(got, cwd) {
				t.Errorf("tab folder = %q, want %q", got, cwd)
			}
		})
	}
}

// An app-owned store is not in the project, and no session can work in it.
func TestHandoffTabDir_OpensAtTheCodeRootOfAnAppOwnedStore(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	code := t.TempDir()
	gitIn(t, code, "init", "-q")
	owner, _, err := paths.CreateExternalStore(code, paths.OriginInit, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, cwd := range []string{t.TempDir(), code} {
		t.Chdir(cwd)
		if got := handoffTabDir(owner, ""); !sameFolder(got, code) {
			t.Errorf("from %s: tab folder = %q, want %q", cwd, got, code)
		}
	}
}

// bug-f64ea474: the session works in a linked worktree and its shell is in a
// nested repo. The main checkout is on another branch, so the tab must open in
// the worktree. A subagent's own worktree is not the session's.
func TestUsageCold_NewSessionOpensInTheSessionsWorktree(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir, transcript := handoffProject(t, "keep going")
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "-c", "user.name=T", "-c", "user.email=t@t.com", "commit", "-q", "--allow-empty", "-m", "x")
	trees := filepath.Join(dir, ".claude", "worktrees")
	wt, agent, gone := filepath.Join(trees, "wt"), filepath.Join(trees, "agent"), filepath.Join(trees, "gone")
	gitIn(t, dir, "worktree", "add", "-q", wt)
	gitIn(t, dir, "worktree", "add", "-q", agent)
	nested, sub := filepath.Join(wt, "site"), filepath.Join(wt, "sub")
	gitIn(t, wt, "init", "-q", nested)
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	last, err := os.ReadFile(transcript)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		folders []string // the session's folders, oldest first
		want    string
	}{
		"worktree session":            {[]string{dir, wt, nested}, wt},
		"subfolder of the worktree":   {[]string{sub, nested}, wt},
		"worktree removed since":      {[]string{wt, gone, nested}, wt},
		"main checkout session":       {[]string{wt, dir, nested}, dir},
		"no folder in the transcript": {nil, dir},
	} {
		t.Run(name, func(t *testing.T) {
			var lines strings.Builder
			for _, f := range tc.folders {
				fmt.Fprintf(&lines, `{"type":"user","cwd":%q}`+"\n", f)
			}
			fmt.Fprintf(&lines, `{"type":"user","isSidechain":true,"cwd":%q}`+"\n", agent)
			if err := os.WriteFile(transcript, append([]byte(lines.String()), last...), 0o644); err != nil {
				t.Fatal(err)
			}
			var spec herdr.TabSpec
			newSessionStart(t, dir, transcript, func(s herdr.TabSpec) (string, error) { spec = s; return "t9", nil }, nested)
			if !sameFolder(spec.Cwd, tc.want) {
				t.Errorf("tab folder = %q, want %q", spec.Cwd, tc.want)
			}
		})
	}
}

// projectWithCommittedStore is a project whose .wipnote is in git, so its
// linked worktree wt holds a copy of the store.
func projectWithCommittedStore(t *testing.T) (dir, wt string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir, wt = t.TempDir(), filepath.Join(t.TempDir(), "wt")
	commitStore(t, dir)
	gitIn(t, dir, "worktree", "add", "-q", wt)
	if !paths.HasStore(wt) {
		t.Fatal("the worktree has no copy of the store")
	}
	return dir, wt
}

// commitStore makes dir a repo with a store holding one bug in its history.
func commitStore(t *testing.T, dir string) {
	t.Helper()
	bugs := filepath.Join(dir, ".wipnote", "bugs")
	if err := os.MkdirAll(bugs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bugs, "bug-1.html"), []byte("<p>bug</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "add", "-A")
	commitEmpty(t, dir)
}

func commitEmpty(t *testing.T, dir string) {
	t.Helper()
	gitIn(t, dir, "-c", "user.name=T", "-c", "user.email=t@t.com", "commit", "-q", "--allow-empty", "-m", "x")
}

// folderTranscript is a transcript of a session that worked in folders, oldest first.
func folderTranscript(t *testing.T, folders ...string) string {
	t.Helper()
	var lines strings.Builder
	for _, f := range folders {
		fmt.Fprintf(&lines, `{"type":"user","cwd":%q}`+"\n", f)
	}
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte(lines.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// A linked worktree with its own copy of a committed store is still the project.
func TestHandoffTabDir_WorktreeWithACommittedStore(t *testing.T) {
	dir, wt := projectWithCommittedStore(t)
	sub, nested := filepath.Join(wt, "sub"), filepath.Join(wt, "site")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	commitStore(t, nested)
	for name, tc := range map[string]struct{ shell, last, want string }{
		"shell in the worktree":             {wt, dir, wt},
		"shell in a subfolder of it":        {sub, dir, sub},
		"shell in a nested repository":      {nested, wt, wt},
		"both in the nested repository":     {nested, nested, dir},
		"shell nested, session in the main": {nested, dir, dir},
	} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(tc.shell)
			if got := handoffTabDir(dir, folderTranscript(t, tc.last)); !sameFolder(got, tc.want) {
				t.Errorf("tab folder = %q, want %q", got, tc.want)
			}
		})
	}
}

// Other repositories near the project are not the project, with a store or without.
func TestHandoffTabDir_RefusesOtherRepositories(t *testing.T) {
	dir, _ := projectWithCommittedStore(t)
	parent := t.TempDir()
	sibling := filepath.Join(parent, "sibling")
	commitStore(t, sibling)
	siblingTree := filepath.Join(parent, "sibling-wt")
	gitIn(t, sibling, "worktree", "add", "-q", siblingTree)
	// git names dir as the parent of this bare repo, which is not dir's own repo.
	bare, bareTree := filepath.Join(dir, "tools.git"), filepath.Join(dir, "tools")
	gitIn(t, dir, "clone", "-q", "--bare", sibling, bare)
	gitIn(t, bare, "worktree", "add", "-q", bareTree)
	plain, plainTree := filepath.Join(dir, "plain.git"), filepath.Join(dir, "plain")
	empty := filepath.Join(parent, "empty")
	gitIn(t, parent, "init", "-q", empty)
	commitEmpty(t, empty)
	gitIn(t, dir, "clone", "-q", "--bare", empty, plain)
	gitIn(t, plain, "worktree", "add", "-q", plainTree)
	for name, shell := range map[string]string{
		"sibling": sibling, "worktree of a sibling": siblingTree, "bare repository": bare,
		"worktree of a bare repository": bareTree, "the same without a store": plainTree,
	} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(shell)
			if got := handoffTabDir(dir, folderTranscript(t, shell)); !sameFolder(got, dir) {
				t.Errorf("tab folder = %q, want the project %q", got, dir)
			}
		})
	}
}

// A submodule's root is no linked worktree: the tab opens in the checkout that
// holds the submodule.
func TestHandoffTabDir_SessionInASubmodule(t *testing.T) {
	dir, wt := projectWithCommittedStore(t)
	lib := t.TempDir()
	gitIn(t, lib, "init", "-q")
	commitEmpty(t, lib)
	for _, checkout := range []string{dir, wt} {
		gitIn(t, checkout, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "lib")
	}
	elsewhere := t.TempDir()
	for name, checkout := range map[string]string{"main checkout": dir, "linked worktree": wt} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(elsewhere)
			got := handoffTabDir(dir, folderTranscript(t, filepath.Join(checkout, "lib")))
			if !sameFolder(got, checkout) {
				t.Errorf("tab folder = %q, want %q", got, checkout)
			}
		})
	}
}

func TestSwitchTabAcknowledgment(t *testing.T) {
	for _, outcome := range []string{"uncertain", "opened", "claimed before error"} {
		t.Run(outcome, func(t *testing.T) {
			dir, transcript := handoffProject(t, "keep going")
			r, _ := newSessionStart(t, dir, transcript, func(herdr.TabSpec) (string, error) {
				switch outcome {
				case "opened":
					return "t9", nil
				case "uncertain":
					return "", herdr.ErrTabUncertain
				default:
					if c := hooks.ClaimHeldPrompt(dir, handoffSID, transcript); c.Text != "keep going" {
						t.Fatal(c)
					}
					return "", errors.New("late failure")
				}
			})
			want := ""
			if outcome == "uncertain" {
				want = "keep going"
			}
			if r.Prompt != want {
				t.Fatalf("old session got %q", r.Prompt)
			}
		})
	}
}

func TestUncertainTabHasOneWinner(t *testing.T) {
	for _, early := range []bool{true, false} {
		dir, transcript := handoffProject(t, "keep going")
		var tab string
		r, _ := newSessionStart(t, dir, transcript, func(herdr.TabSpec) (string, error) {
			if early {
				tab = hooks.ClaimHeldPrompt(dir, handoffSID, transcript).Text
			}
			return "", herdr.ErrTabUncertain
		})
		if !early {
			tab = hooks.ClaimHeldPrompt(dir, handoffSID, transcript).Text
		}
		if r.Prompt+tab != "keep going" || early != (tab != "") {
			t.Errorf("early=%t tab=%q fallback=%q", early, tab, r.Prompt)
		}
	}
}

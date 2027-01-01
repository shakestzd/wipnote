package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

const handoffSID = "0b1c2d3e-aaaa-bbbb-cccc-111122223333"

// handoffProject is a project whose session handoffSID went cold with prompt
// held ("" for none) and wrote its handoff.
func handoffProject(t *testing.T, prompt string) (dir, transcript string) {
	t.Helper()
	dir = t.TempDir()
	sess := filepath.Join(dir, ".wipnote", "sessions", handoffSID)
	for _, d := range []string{sess, filepath.Join(dir, ".wipnote", "features")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	t.Setenv("WIPNOTE_USAGE_GUARD", "")
	transcript = filepath.Join(root, "projects", "-p", handoffSID+".jsonl")
	ts := time.Now().Add(-20 * time.Minute).UTC().Format(time.RFC3339Nano)
	line := `{"type":"assistant","timestamp":"` + ts + `","message":{"id":"m1","usage":{"input_tokens":0,"cache_read_input_tokens":200000,"output_tokens":1}}}` + "\n"
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	if prompt != "" {
		if err := os.WriteFile(filepath.Join(sess, "cold-prompt.md"), []byte(prompt), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	html := `<article id="feat-history" data-type="feature" data-status="in-progress" data-node-props='{"progress_notes":[{"kind":"next","session_id":"` + handoffSID + `","text":"Check the draft","time":"2026-01-01T01:00:00Z"}]}'></article>`
	if err := os.WriteFile(filepath.Join(dir, ".wipnote", "features", "feat-history.html"), []byte(html), 0644); err != nil {
		t.Fatal(err)
	}
	if st := hooks.FreshStartHandoff(dir, handoffSID, transcript, time.Now()); st.Handoff == "" {
		t.Fatal("no handoff written")
	}
	return dir, transcript
}

func TestTakeHandoff_SendsTheHeldPromptWhole(t *testing.T) {
	for _, prompt := range []string{"keep going", "line one\nline 'two' $HOME\n", "--resume the work", "-p"} {
		dir, _ := handoffProject(t, prompt)
		claim, err := takeHandoff(dir, handoffSID, time.Now(), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		// After "--" claude reads the prompt as text, whatever it starts with.
		args := withFirstPrompt([]string{"--model", "opus"}, claim.Text)
		if want := []string{"--model", "opus", "--", prompt}; !slices.Equal(args, want) {
			t.Errorf("args = %q, want %q", args, want)
		}
		got := buildClaudeArgs(LaunchOpts{Name: "n", ExtraArgs: args}, "/tmp/p.md")
		if !slices.Equal(got[len(got)-2:], []string{"--", prompt}) {
			t.Errorf("the prompt is not last on claude's command line: %q", got)
		}
	}
	dir, _ := handoffProject(t, "")
	if claim, err := takeHandoff(dir, handoffSID, time.Now(), io.Discard); err != nil || len(withFirstPrompt(nil, claim.Text)) != 0 {
		t.Errorf("no held prompt: %+v, %v", claim, err)
	}
}

func TestTakeHandoff_RefusesAnUnusableSession(t *testing.T) {
	dir, _ := handoffProject(t, "keep going")
	for _, bad := range []string{".", "..", "a/b", `a\b`, "never-seen"} {
		if _, err := takeHandoff(dir, bad, time.Now(), io.Discard); err == nil {
			t.Errorf("session %q accepted", bad)
		}
	}
}

// A CLAUDE_CONFIG_DIR the new tab does not have hides the transcript.
func TestTakeHandoff_SaysWhenItCannotJudgeThePrompt(t *testing.T) {
	dir, _ := handoffProject(t, "keep going")
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	var warn bytes.Buffer
	claim, err := takeHandoff(dir, handoffSID, time.Now(), &warn)
	if err != nil || claim.Text != "" {
		t.Fatalf("claim = %+v, %v", claim, err)
	}
	if !strings.Contains(warn.String(), filepath.Join(handoffSID, "cold-prompt.md")) {
		t.Errorf("warning = %q, want the prompt's path", warn.String())
	}
	if _, err := os.Stat(heldFile(dir)); err != nil {
		t.Errorf("the prompt was lost: %v", err)
	}
}

func TestHandoffFrom_NeverReachesNestedLaunches(t *testing.T) {
	t.Setenv("WIPNOTE_HANDOFF_FROM", handoffSID)
	t.Setenv("WIPNOTE_HANDOFF_PROMPT", "cold-prompt.claimed-1-1.md")
	t.Setenv("WIPNOTE_HANDOFF_DRAFT", "draft-prompt.1.md")
	for name, env := range map[string][]string{
		"claude": buildClaudeLaunchEnv(t.TempDir(), nil),
		"codex":  withHarnessEnv(os.Environ(), harnessCodex),
		"worker": session.BootEnv(os.Environ(), "dlg-0123456789ab", ""),
	} {
		for _, kv := range env {
			if strings.HasPrefix(kv, "WIPNOTE_HANDOFF_") {
				t.Errorf("%s inherits %s", name, kv)
			}
		}
	}
}

func TestClaudeHandoffFrom_ConflictsWithOtherSessionFlags(t *testing.T) {
	for _, flag := range []string{"--continue", "--init", "--auto", "--dev", "--resume=x"} {
		cmd := claudeCmd()
		cmd.SetArgs([]string{"--handoff-from", handoffSID, flag})
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "handoff-from") {
			t.Errorf("%s with --handoff-from: err = %v", flag, err)
		}
	}
}

// A session in a linked worktree continues there, not in the main checkout.
func TestHandoffWorkDir_StaysInTheWorktree(t *testing.T) {
	main := t.TempDir()
	wt := filepath.Join(t.TempDir(), "wt")
	for _, args := range [][]string{{"init", "-q"}, {"commit", "-q", "--allow-empty", "-m", "x"}, {"worktree", "add", "-q", wt}} {
		if out, err := exec.Command("git", append([]string{"-C", main}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(main, ".wipnote", "features"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(wt, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(wt)
	got, _ := filepath.EvalSymlinks(handoffWorkDir(sub))
	if got != want {
		t.Errorf("worktree: %q, want %q", got, want)
	}
	if got := handoffWorkDir(main); got != "" {
		t.Errorf("main checkout: %q, want the usual project root", got)
	}
}

// handoffLaunchEnv is the environment of a launch in dir from a pane that
// inherited another session's variables.
func handoffLaunchEnv(t *testing.T, dir string) {
	t.Helper()
	plugin, err := filepath.Abs(filepath.Join("..", "..", "plugin"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("WIPNOTE_PLUGIN_DIR", plugin)
	t.Setenv("WIPNOTE_OTEL_ENABLED", "0")
	for _, k := range session.ScrubbedEnv {
		t.Setenv(k, "") // restored after the launch unsets it
	}
	t.Setenv("WIPNOTE_PROJECT_DIR", t.TempDir()) // leaked from another session's project
	t.Setenv("WIPNOTE_DELEGATE_RUN", "dlg-0123456789ab")
	t.Setenv("WIPNOTE_CONTINUE_HANDOFF_B64", "b3RoZXI=")
	t.Setenv("WIPNOTE_CONTINUED_FROM", "other")
	t.Chdir(dir)
}

// fakeClaudeOnPath puts a claude on PATH that starts no session: it records its
// last two arguments, environment and folder in the returned folder.
func fakeClaudeOnPath(t *testing.T) (rec string) {
	t.Helper()
	bin, rec := t.TempDir(), t.TempDir()
	script := `#!/bin/sh
for last; do prev=$sep; sep=$last; done
printf '%s' "$prev" > "` + rec + `/sep"
printf '%s' "$last" > "` + rec + `/prompt"
env > "` + rec + `/env"
pwd -P > "` + rec + `/pwd"
ls "$WIPNOTE_PROJECT_DIR/.wipnote/sessions/` + handoffSID + `" > "` + rec + `/held"
`
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return rec
}

// The whole launch, with a fake claude that records what it was started with.
func TestLaunchClaudeHandoff_StartsClaudeWithPromptAndSource(t *testing.T) {
	const prompt = "--not-a-flag: first line\nsecond 'line' with $HOME"
	dir, _ := handoffProject(t, prompt)
	rec := fakeClaudeOnPath(t)
	handoffLaunchEnv(t, dir)

	if err := launchClaudeHandoff(nil, handoffSource{session: handoffSID, draft: "draft-prompt.1.md"}, "", "", "", true); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(rec, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if read("sep") != "--" || read("prompt") != prompt {
		t.Errorf("claude got %q then %q, want -- then the held prompt", read("sep"), read("prompt"))
	}
	want, _ := filepath.EvalSymlinks(dir)
	if got := strings.TrimSpace(read("pwd")); got != want {
		t.Errorf("claude ran in %q, want %q", got, want)
	}
	env := read("env")
	if !strings.Contains(env, "WIPNOTE_HANDOFF_FROM="+handoffSID+"\n") {
		t.Errorf("claude's environment does not name the source:\n%s", env)
	}
	if !strings.Contains(env, "WIPNOTE_HANDOFF_DRAFT=draft-prompt.1.md\n") {
		t.Errorf("claude's environment does not name its draft:\n%s", env)
	}
	for _, leaked := range []string{"WIPNOTE_DELEGATE_RUN=dlg-", "WIPNOTE_CONTINUE_HANDOFF_B64=b", "WIPNOTE_CONTINUED_FROM=other"} {
		if strings.Contains(env, leaked) {
			t.Errorf("%s reached claude", leaked)
		}
	}
	// While claude runs the prompt is claimed, and the claim's name goes along.
	name := ""
	for _, f := range strings.Fields(read("held")) {
		if strings.HasPrefix(f, "cold-prompt") {
			name = f
		}
	}
	if name == "" || name == "cold-prompt.md" || !strings.Contains(env, "WIPNOTE_HANDOFF_PROMPT="+name+"\n") {
		t.Errorf("claim file %q is not the one claude was told of", name)
	}
	// This claude ended with no SessionStart: the text stays in the claimed file.
	if data, err := os.ReadFile(filepath.Join(filepath.Dir(heldFile(dir)), name)); err != nil || string(data) != prompt {
		t.Errorf("claimed file = %q, %v", data, err)
	}
}

func TestRestorePrompt_NamesTheFileItCannotPutBack(t *testing.T) {
	dir, _ := handoffProject(t, "keep going")
	claim, err := takeHandoff(dir, handoffSID, time.Now(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(heldFile(dir), []byte("a newer one"), 0o644); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	restorePrompt(claim, &warn)
	if !strings.Contains(warn.String(), claim.File) {
		t.Errorf("warning = %q, want the path of %s", warn.String(), claim.File)
	}
}

func TestLaunchClaudeHandoff_RestoresThePromptWhenClaudeNeverStarts(t *testing.T) {
	dir, _ := handoffProject(t, "keep going")
	handoffLaunchEnv(t, dir)
	t.Setenv("PATH", "/usr/bin:/bin") // no claude here
	if err := launchClaudeHandoff(nil, handoffSource{session: handoffSID}, "", "", "", true); err == nil {
		t.Fatal("launched without claude")
	}
	if data, err := os.ReadFile(heldFile(dir)); err != nil || string(data) != "keep going" {
		t.Errorf("held prompt = %q, %v", data, err)
	}
}

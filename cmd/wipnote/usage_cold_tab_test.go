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

	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

type coldReply struct {
	Handoff   string  `json:"handoff"`
	Prompt    string  `json:"prompt"`
	Opened    *string `json:"opened"`
	OpenError string  `json:"open_error"`
	Uncertain bool    `json:"uncertain"`
}

// newSessionStart runs `usage cold --fresh-start --new-session --json` in dir
// with the tab opener replaced: no real tab is ever opened.
func newSessionStart(t *testing.T, dir, transcript string, open func(herdr.TabSpec) (string, error)) (coldReply, int) {
	t.Helper()
	n := 0
	old := openTab
	openTab = func(_ context.Context, _ herdr.Env, s herdr.TabSpec) (string, error) { n++; return open(s) }
	t.Cleanup(func() { openTab = old })
	t.Setenv("WIPNOTE_PROJECT_DIR", dir)
	t.Chdir(dir)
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
	if len(spec.Argv) != 4 || !slices.Equal(spec.Argv[1:], []string{"claude", "--handoff-from", handoffSID}) {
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

// The tab may exist, and its launch may be about to take the prompt.
func TestUsageCold_UncertainOpenLeavesThePrompt(t *testing.T) {
	dir, transcript := handoffProject(t, "keep going")
	r, n := newSessionStart(t, dir, transcript, func(herdr.TabSpec) (string, error) {
		return "", fmt.Errorf("%w: herdr-app tab.new", herdr.ErrTabUncertain)
	})
	if *r.Opened != "" || !r.Uncertain || r.OpenError == "" || r.Handoff == "" || n != 1 {
		t.Errorf("reply = %+v after %d opens", r, n)
	}
	if data, err := os.ReadFile(heldFile(dir)); err != nil || string(data) != "keep going" {
		t.Errorf("held prompt = %q, %v, want it left on disk", data, err)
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

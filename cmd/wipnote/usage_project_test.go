package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

// The report and --this-project take the same sessions: those of the checkout
// and of its worktrees, and none of a project whose path encodes alike.
func TestUsageFreshStartReport_CountsTheWorktreesOfTheProject(t *testing.T) {
	_, f := freshReport(t, 0, switchedAt.Add(8*24*time.Hour))
	project, err := filepath.EvalSymlinks(filepath.Dir(f.store))
	if err != nil {
		t.Fatal(err)
	}
	f.write(usage.ThresholdsPath(f.store), usage.ThresholdRecord{Event: usage.EventID("wt", 250_000, 1), Time: switchedAt, Session: "wt",
		Threshold: 250_000, Ordinal: 1, Root: true, Outcome: usage.OutcomeReached})
	session := func(dir, id string, before, after int) {
		f.write(filepath.Join(f.root, strings.NewReplacer("/", "-", ".", "-", "_", "-").Replace(dir), id+".jsonl"), fmt.Sprintf(`{"type":"user","cwd":%q}`, dir),
			f.call(id+"b", switchedAt.Add(-time.Hour), before, "/a"), f.call(id+"a", switchedAt.Add(time.Hour), after, "/a"))
	}
	check := func(want, calls string) {
		t.Helper()
		for _, args := range [][]string{nil, {"--this-project"}} {
			out, err := executeUsageCmd(append([]string{"--transcripts", f.root}, args...)...)
			if err != nil || !strings.Contains(out, want+"\n") {
				t.Errorf("%v %v: missing %q in\n%s", args, err, want, out)
			}
			if len(args) > 0 && !strings.Contains(out, calls) {
				t.Errorf("%v: missing %q in\n%s", args, calls, out)
			}
		}
	}
	session(filepath.Join(project, ".claude", "worktrees", "w"), "wt", 200_000, 80_000)
	// A subagent belongs where its session does, in whatever folder it ran.
	folder := strings.NewReplacer("/", "-", ".", "-", "_", "-").Replace(filepath.Join(project, ".claude", "worktrees", "w"))
	f.write(filepath.Join(f.root, folder, "wt", "subagents", "agent-1.jsonl"), `{"type":"user","cwd":"/elsewhere"}`, strings.Replace(f.call("sub", switchedAt, 5, "/a"), project, "/elsewhere", 1))
	check("200k before (1 calls), 80k after (1 calls), change -60%", "in 3 calls across 1 sessions")
	session(project, "main", 50_000, 60_000)
	session(filepath.Dir(project)+"-"+filepath.Base(project), "alike", 1_000, 900_000)
	check("125k before (2 calls), 70k after (2 calls), change -44%", "in 5 calls across 2 sessions")
}

func TestUsageFreshStartReport_StoreThatIsOff(t *testing.T) {
	_, f := freshReport(t, 4, switchedAt.Add(8*24*time.Hour))
	f.write(filepath.Join(f.store, "config.json"), `{"usage":{"fresh_start":"off"}}`)
	out, err := executeUsageCmd("--transcripts", f.root)
	if want := "change -88% (the switch is off in this store now)\n"; err != nil || !strings.Contains(out, want) {
		t.Errorf("%v: missing %q in\n%s", err, want, out)
	}
}

// A launcher started through a symlink offers the session that Claude Code
// filed under the real path, as the report counts it.
func TestLatestClaudeTranscriptSession_ThroughASymlink(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	projects, real, link := t.TempDir(), filepath.Join(base, "real"), filepath.Join(base, "link")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(projects, strings.NewReplacer("/", "-", "_", "-").Replace(real))
	writeTranscript(t, folder, "here", []string{userLine(real, "work")}, time.Now())
	if got := latestClaudeTranscriptSession(projects, link); got == nil || got.ID != "here" {
		t.Errorf("got %+v, want the session of the real folder", got)
	}
}

// Sessions of a sibling whose folder shares the prefix use up no candidate.
func TestLatestClaudeTranscriptSession_PastManyOfASibling(t *testing.T) {
	projects, root := t.TempDir(), filepath.Join(t.TempDir(), "app")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(projects, strings.NewReplacer("/", "-", "_", "-").Replace(root))
	writeTranscript(t, folder, "here", []string{userLine(root, "work")}, time.Now().Add(-time.Hour))
	for i := range claudeTranscriptCandidates + 1 {
		writeTranscript(t, folder+"-copy", fmt.Sprintf("other%d", i), []string{userLine(root+"-copy", "other")}, time.Now())
	}
	if got := latestClaudeTranscriptSession(projects, root); got == nil || got.ID != "here" {
		t.Errorf("got %+v, want this project's session", got)
	}
}

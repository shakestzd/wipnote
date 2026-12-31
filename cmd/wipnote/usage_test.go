package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/limits"
)

// usageProject is a delegate run project (stub claude on PATH, temp HOME)
// with the clock fixed and the stub's argv captured.
func usageProject(t *testing.T) (dir, argvFile string) {
	t.Helper()
	fixture, err := filepath.Abs(filepath.Join("..", "..", "internal", "limits", "testdata", "usage_report.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	dir = delegateRunProject(t)
	argvFile = filepath.Join(t.TempDir(), "argv")
	t.Setenv("STUB_ARGV", argvFile)
	t.Setenv("STUB_STDOUT", fixture)
	usageNow = func() time.Time { return time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { usageNow = time.Now })
	return dir, argvFile
}

func executeUsageCmd(args ...string) (string, error) {
	var out bytes.Buffer
	cmd := usageCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestUsageReadsTheStoreOnly(t *testing.T) {
	_, argvFile := usageProject(t)
	out, err := executeUsageCmd("--format", "json")
	if err != nil || out != `{"schema":1,"generated_at":"2026-12-07T14:00:00Z","meters":[]}`+"\n" {
		t.Fatalf("empty json %q err %v", out, err)
	}
	if out, err = executeUsageCmd(); err != nil || !strings.Contains(out, "wipnote usage refresh") {
		t.Fatalf("empty text %q err %v", out, err)
	}
	if _, err := os.Stat(argvFile); err == nil {
		t.Fatal("usage started a probe")
	}
	if _, err := executeUsageCmd("--format", "xml"); err == nil {
		t.Fatal("unknown format accepted")
	}
}

func TestUsageText(t *testing.T) {
	usageProject(t)
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC) }
	snap := func(kind, scope string, pct float64, taken time.Time) limits.Snapshot {
		return limits.Snapshot{Provider: "claude", Kind: kind, Scope: scope, Percent: pct, ResetsAt: at(12, 6),
			TakenAt: taken, Source: "usage_report", Provenance: "official"}
	}
	err := limits.DefaultStore().Append(
		snap("weekly_all", "", 23, at(7, 13)),
		snap("weekly_scoped", "Fable", 40, at(7, 3)), snap("weekly_scoped", "Fable", 60, at(7, 13)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := executeUsageCmd("--format", "text")
	if err != nil {
		t.Fatal(err)
	}
	want := "claude weekly_all: 23% (official), resets 2026-12-12 06:00Z (official), burn unknown, exhaustion unknown\n" +
		"claude weekly_scoped Fable: 60% (official), resets 2026-12-12 06:00Z (official), burn 2.00%/h (estimate), exhaustion 2026-12-08 09:00Z (estimate)\n"
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}

func TestUsageRefreshProbesOnHaikuAndStores(t *testing.T) {
	dir, argvFile := usageProject(t)
	out, err := executeUsageCmd("refresh")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	argv, _ := os.ReadFile(argvFile)
	if got := strings.Join(strings.Fields(string(argv)), " "); got != "--output-format stream-json --verbose -p /usage --model haiku" {
		t.Errorf("argv %q", got)
	}
	got, err := limits.DefaultStore().History()
	if err != nil || len(got) != 2 || got[0].Percent != 23 || got[1].Scope != "Fable" {
		t.Fatalf("history %+v err %v", got, err)
	}
	if !strings.Contains(out, "claude weekly_scoped Fable: 44%") {
		t.Errorf("output %q", out)
	}
	if row := onlyRow(t, dir); row.Model != "haiku" || row.Label != "usage probe" {
		t.Errorf("ledger row %+v", row)
	}
}

func TestUsageRefreshFailsClearly(t *testing.T) {
	usageProject(t)
	t.Setenv("STUB_STDOUT", "")
	if _, err := executeUsageCmd("refresh"); err == nil || !strings.Contains(err.Error(), "no limits") || !strings.Contains(err.Error(), "dlg-") {
		t.Errorf("no report: %v", err)
	}
	t.Setenv("STUB_EXIT", "3")
	if _, err := executeUsageCmd("refresh"); err == nil || !strings.Contains(err.Error(), "exited 3") {
		t.Errorf("failed claude: %v", err)
	}
}

func TestUsageSharedCommand(t *testing.T) {
	count := 0
	for _, cmd := range buildRoot().Commands() {
		if cmd.Name() == "usage" {
			count++
			for _, name := range []string{"cold", "draft", "refresh"} {
				if sub, _, err := cmd.Find([]string{name}); err != nil || sub.Name() != name {
					t.Errorf("missing usage %s", name)
				}
			}
		}
	}
	if count != 1 {
		t.Errorf("got %d usage commands, want 1", count)
	}
}

func TestUsageBothReports(t *testing.T) {
	usageProject(t)
	out, err := executeUsageCmd()
	if err != nil || !strings.Contains(out, "Claude Code usage, last 30 days") || !strings.Contains(out, "No current limit snapshots") {
		t.Errorf("bare usage: %q, %v", out, err)
	}
	out, err = executeUsageCmd("--json")
	if err != nil || !strings.Contains(out, `"top_work_items"`) || strings.Contains(out, "No current limit snapshots") {
		t.Errorf("transcript JSON: %q, %v", out, err)
	}
}

func TestUsageLocalFlags(t *testing.T) {
	dir, _ := usageProject(t)
	old := projectDirFlag
	t.Cleanup(func() { projectDirFlag = old })
	for _, args := range [][]string{{"--item", "X"}, {"--json"}, {"--days", "7"}, {"--top", "3"}, {"--this-project"}, {"--actions"}, {"--transcripts", dir}} {
		_, err := runCLI(t, append([]string{"usage", "--format", "json"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), "--format") || !strings.Contains(err.Error(), args[0]) {
			t.Errorf("want error naming --format and %s, got %v", args[0], err)
		}
	}
	out, err := runCLI(t, "--project-dir", dir, "usage")
	if err != nil || !strings.Contains(out, "No current limit snapshots") {
		t.Errorf("inherited flag hid limits: %v, %.80q", err, out)
	}
	out, err = runCLI(t, "usage", "--days", "7")
	if err != nil || !strings.Contains(out, "last 7 days") || strings.Contains(out, "No current limit snapshots") {
		t.Errorf("local flag should select transcripts: %v, %.80q", err, out)
	}
}

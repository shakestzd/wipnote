package main

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/shakestzd/wipnote/core/sessionalias"
	"github.com/shakestzd/wipnote/core/sessionledger"
)

const (
	viewOld   = "aaaa1111-0000-0000-0000-000000000001" // open, silent for 48h
	viewBusy  = "bbbb2222-0000-0000-0000-000000000002" // open, tool call just now
	viewDone  = "cccc3333-0000-0000-0000-000000000003" // ended long ago
	viewTwin  = "dddd4444-0000-0000-0000-000000000004" // shares an alias with viewDone
	viewPlain = "eeee5555-0000-0000-0000-000000000005" // no alias
)

func viewProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, ".wipnote")
	for _, sub := range []string{"features", "sessions"} { // features makes it a store
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	prev := projectDirFlag
	projectDirFlag = root
	t.Cleanup(func() { projectDirFlag = prev })
	ledger := sessionledger.NewStore(dir)
	start := time.Now().UTC().Add(-48 * time.Hour)
	for i, sid := range []string{viewPlain, viewTwin, viewDone, viewBusy, viewOld} {
		at := start.Add(time.Duration(i) * time.Second)
		if _, err := ledger.Open(sessionledger.Record{SessionID: sid, Harness: "claude", StartedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	for _, sid := range []string{viewDone, viewTwin, viewPlain} {
		if err := ledger.Close(sid, start.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	entry := `<section data-activity-log><li data-ts="` + time.Now().UTC().Format(time.RFC3339) + `"></li></section>`
	if err := os.WriteFile(filepath.Join(dir, "sessions", viewBusy+".html"), []byte(entry), 0o644); err != nil {
		t.Fatal(err)
	}
	store := sessionalias.NewStore(dir)
	for sid, ctx := range map[string]sessionalias.Context{
		viewOld:  {Title: "Old job", WorkItem: "feat-aaaa", Track: "trk-1", Family: "fam-1", Role: "coder"},
		viewBusy: {Title: "Busy job", WorkItem: "feat-bbbb"},
	} {
		if _, err := store.Assign(sid, func() sessionalias.Context { return ctx }); err != nil {
			t.Fatal(err)
		}
	}
	for _, sid := range []string{viewDone, viewTwin} {
		if _, err := store.Set(sid, "release review"); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// lineWith returns the first output line holding sub.
func lineWith(t *testing.T, out, sub string) string {
	t.Helper()
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, sub) {
			return line
		}
	}
	t.Fatalf("no line with %q in:\n%s", sub, out)
	return ""
}

func TestSessionListShowsAliasBesideID(t *testing.T) {
	viewProject(t)
	out, err := sessionRun("list")
	if err != nil {
		t.Fatal(err)
	}
	if h := lineWith(t, out, "SESSION"); !strings.HasPrefix(strings.Join(strings.Fields(h), " "), "SESSION ALIAS AGENT") {
		t.Errorf("header = %q", h)
	}
	if got := lineWith(t, out, "aaaa1111-"); !strings.Contains(got, "Old job · coder aaaa") {
		t.Errorf("row = %q", got)
	}
	if f := strings.Fields(lineWith(t, out, "eeee5555-")); len(f) < 2 || f[1] != "-" {
		t.Errorf("row with no alias = %q", f)
	}
}

func TestSessionListGroupsByRecordFields(t *testing.T) {
	viewProject(t)
	for by, heading := range map[string]string{
		"item": "feat-aaaa", "track": "trk-1", "family": "fam-1", "worker": "coder",
	} {
		out, err := sessionRun("list", "--group", by)
		if err != nil {
			t.Fatal(err)
		}
		head, row := strings.Index(out, "\n"+by+": "+heading+"\n"), strings.Index(out, "aaaa1111-")
		rest, plain := strings.Index(out, "\nungrouped\n"), strings.Index(out, "eeee5555-")
		if head < 0 || row < head || rest < row || plain < rest {
			t.Errorf("--group %s: heading %d row %d ungrouped %d plain %d:\n%s", by, head, row, rest, plain, out)
		}
	}
	if _, err := sessionRun("list", "--group", "colour"); err == nil {
		t.Error("unknown group accepted")
	}
}

// The age of a stale session is the time since its newest evidence, which is
// less than the time since it started.
func TestSessionListFlagsStaleSessions(t *testing.T) {
	dir := viewProject(t)
	viewEvidence(t, dir, viewOld, time.Now().Add(-30*time.Hour), false)
	out, err := sessionRun("list")
	if err != nil {
		t.Fatal(err)
	}
	old := lineWith(t, out, "aaaa1111-")
	last := old[strings.LastIndex(old, "  ")+2:] // the LAST CALL column
	text, evidence, _ := strings.Cut(last, " ago ")
	age, err := time.ParseDuration(text)
	if err != nil || age < 30*time.Hour || age > 31*time.Hour || evidence != "(tool call)" {
		t.Errorf("last call = %q (%v), want 30h since a tool call", last, err)
	}
	if !strings.Contains(old, "  stale  ") {
		t.Errorf("silent open session = %q", old)
	}
	for _, id := range []string{"bbbb2222-", "cccc3333-"} {
		if got := lineWith(t, out, id); strings.Contains(got, "stale") {
			t.Errorf("flagged stale: %q", got)
		}
	}
}

func TestSessionListWritesNothing(t *testing.T) {
	dir := viewProject(t)
	before := treeHash(t, "", dir)
	for _, args := range [][]string{{"list"}, {"list", "--group", "item"}, {"list", "--active"}} {
		if _, err := sessionRun(args...); err != nil {
			t.Fatal(err)
		}
	}
	if !maps.Equal(before, treeHash(t, "", dir)) {
		t.Error("session list changed the store")
	}
}

func TestSessionCommandsResolveAUniqueAlias(t *testing.T) {
	dir := viewProject(t)
	const alias = "Busy job bbbb"
	for _, args := range [][]string{{"alias", "show", alias}, {"alias", "show", viewBusy}} {
		out, err := sessionRun(args...)
		if err != nil || !strings.Contains(out, viewBusy) {
			t.Errorf("%v: err=%v out=%s", args, err, out)
		}
	}
	if err := func() error { _, err := sessionRun("show", alias); return err }(); err != nil {
		t.Errorf("show by alias: %v", err)
	}
	if _, err := sessionRun("end", alias); err != nil {
		t.Fatal(err)
	}
	if r, _, _ := sessionledger.NewStore(dir).Get(viewBusy); r.IsOpen() {
		t.Error("end by alias left the session open")
	}
}

func TestSessionCommandsRefuseAnAmbiguousAlias(t *testing.T) {
	viewProject(t)
	for _, args := range [][]string{
		{"show", "release review"}, {"end", "release review"}, {"restore", "release review"},
		{"archive", "release review"}, {"alias", "show", "release review"},
		{"alias", "unlock", "release review"}, {"alias", "set", "release review", "new name"},
	} {
		_, err := sessionRun(args...)
		if err == nil || !strings.Contains(err.Error(), viewDone) || !strings.Contains(err.Error(), viewTwin) {
			t.Errorf("%v: err = %v", args, err)
		}
	}
}

func TestResumePickerShowsAliasWithShortID(t *testing.T) {
	root := filepath.Dir(viewProject(t))
	for _, env := range []string{"WIPNOTE_SESSION_ID", "CLAUDE_CODE_SESSION_ID", "CLAUDE_SESSION_ID",
		"CODEX_THREAD_ID", "CODEX_SESSION_ID", "WIPNOTE_OTEL_SESSION", "WIPNOTE_PARENT_SESSION"} {
		t.Setenv(env, "")
	}
	prev := latestClaudeTranscriptFn
	latestClaudeTranscriptFn = func(string) *claudeTranscriptSession {
		return &claudeTranscriptSession{ID: viewOld, Label: "fix the thing", ModTime: time.Now()}
	}
	t.Cleanup(func() { latestClaudeTranscriptFn = prev })
	grouped, err := listGroupedResumableSessionsForRoot(root, root, "claude")
	if err != nil {
		t.Fatal(err)
	}
	row := strings.Join(chooserRowLabels("claude", grouped), "\n")
	if !strings.Contains(row, "Old job · coder aaaa (aaaa1111)") || !strings.Contains(row, "fix the thing") {
		t.Errorf("picker rows:\n%s", row)
	}
}

// viewEvidence gives a session one tool call at callAt, and a signal written
// now when signal is set.
func viewEvidence(t *testing.T, dir, sid string, callAt time.Time, signal bool) {
	t.Helper()
	sessions := filepath.Join(dir, "sessions")
	entry := `<section data-activity-log><li data-ts="` + callAt.UTC().Format(time.RFC3339) + `"></li></section>`
	if err := os.WriteFile(filepath.Join(sessions, sid+".html"), []byte(entry), 0o644); err != nil {
		t.Fatal(err)
	}
	if !signal {
		return
	}
	if err := os.MkdirAll(filepath.Join(sessions, sid), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessions, sid, "events.ndjson"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSessionListStaleUsesNewestActivity(t *testing.T) {
	for name, c := range map[string]struct {
		callAt time.Duration
		signal bool
	}{
		"old tool call, fresh signal":  {-72 * time.Hour, true},
		"clock moved back since event": {72 * time.Hour, false},
	} {
		dir := viewProject(t)
		viewEvidence(t, dir, viewOld, time.Now().Add(c.callAt), c.signal)
		out, err := sessionRun("list")
		if err != nil {
			t.Fatal(err)
		}
		if got := lineWith(t, out, "aaaa1111-"); strings.Contains(got, "stale") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestSessionListPadsAliasByDisplayWidth(t *testing.T) {
	store := sessionalias.NewStore(viewProject(t))
	for sid, alias := range map[string]string{viewPlain: "漢字テスト", viewTwin: "e\u0301clair"} {
		if _, err := store.Set(sid, alias); err != nil {
			t.Fatal(err)
		}
	}
	out, err := sessionRun("list")
	if err != nil {
		t.Fatal(err)
	}
	column := func(line, cell string) int {
		before, _, found := strings.Cut(line, cell)
		if !found {
			t.Fatalf("no %q in %q", cell, line)
		}
		return lipgloss.Width(before)
	}
	want := column(lineWith(t, out, "SESSION"), "AGENT")
	for _, id := range []string{"aaaa1111-", "bbbb2222-", "cccc3333-", "dddd4444-", "eeee5555-"} {
		if row := lineWith(t, out, id); column(row, "claude") != want {
			t.Errorf("agent starts at cell %d, want %d: %q", column(row, "claude"), want, row)
		}
	}
}

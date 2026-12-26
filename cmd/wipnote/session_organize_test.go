package main

import (
	"crypto/sha256"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/ingest"
	"github.com/shakestzd/wipnote/core/sessionalias"
	"github.com/shakestzd/wipnote/core/sessionledger"
)

const (
	orgItem    = "1111aaaa-0000-0000-0000-000000000001"
	orgTopic   = "2222bbbb-0000-0000-0000-000000000002"
	orgUnknown = "3333cccc-0000-0000-0000-000000000003"
	orgLocked  = "4444dddd-0000-0000-0000-000000000004"
)

// organizeProject is a store with four ledger sessions: one with a claim, one
// with only a transcript, one with nothing and one locked by hand.
func organizeProject(t *testing.T) (dir, home string) {
	t.Helper()
	root, id := labelTestFeature(t, "Organize the sessions")
	dir, home = filepath.Join(root, ".wipnote"), t.TempDir()
	t.Setenv("HOME", home)
	prev := projectDirFlag
	projectDirFlag = root
	t.Cleanup(func() { projectDirFlag = prev })
	for i, sid := range []string{orgItem, orgTopic, orgUnknown, orgLocked} {
		started := time.Date(2026, 1, 1, 0, i, 0, 0, time.UTC)
		if _, err := sessionledger.NewStore(dir).Open(sessionledger.Record{SessionID: sid, Harness: "claude", StartedAt: started}); err != nil {
			t.Fatal(err)
		}
	}
	for _, sid := range []string{orgItem, orgLocked} {
		if _, _, err := claimledger.NewStore(dir).Open(sid, claimledger.Episode{
			WorkItemID: id, SessionID: sid, RootSessionID: sid, AgentID: "__root__"}); err != nil {
			t.Fatal(err)
		}
	}
	transcript := filepath.Join(home, ".claude", "projects", claudeProjectDirName(root), orgTopic+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"user","uuid":"u1","timestamp":"2026-01-01T00:00:00Z","message":{"role":"user","content":"tidy the docs"}}` + "\n"
	if err := os.WriteFile(transcript, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	shard := filepath.Join(dir, "sessions", orgItem, "events.ndjson")
	if err := os.MkdirAll(filepath.Dir(shard), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shard, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := sessionalias.NewStore(dir).Set(orgLocked, "hand picked"); err != nil {
		t.Fatal(err)
	}
	return dir, home
}

// treeHash maps each path under the roots to its content hash, skipping any
// folder named skip.
func treeHash(t *testing.T, skip string, roots ...string) map[string][32]byte {
	t.Helper()
	seen := map[string][32]byte{}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == skip {
					return filepath.SkipDir
				}
				seen[p] = [32]byte{}
				return nil
			}
			data, err := os.ReadFile(p)
			seen[p] = sha256.Sum256(data)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return seen
}

func organize(t *testing.T, args ...string) string {
	t.Helper()
	out, err := sessionRun(append([]string{"organize"}, args...)...)
	if err != nil {
		t.Fatalf("organize: %v", err)
	}
	return out
}

func TestOrganizePreviewWritesNothing(t *testing.T) {
	dir, home := organizeProject(t)
	before := treeHash(t, "", dir, home)
	out := organize(t)
	if !maps.Equal(before, treeHash(t, "", dir, home)) {
		t.Error("preview wrote to disk")
	}
	for _, want := range []string{
		"new       " + orgItem + "  Organize the sessions 1111",
		"new       " + orgTopic + "  tidy the docs 2222",
		"unknown   " + orgUnknown,
		"conflict  " + orgLocked + `  locked as "hand picked"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestOrganizeApplyIsRepeatableAndLeavesHistory(t *testing.T) {
	dir, home := organizeProject(t)
	// The alias folder is the only thing organize may change.
	history := treeHash(t, sessionalias.DirName, dir, home)
	organize(t, "--apply")
	if !maps.Equal(history, treeHash(t, sessionalias.DirName, dir, home)) {
		t.Error("--apply changed history")
	}
	store := sessionalias.NewStore(dir)
	for sid, want := range map[string]string{
		orgItem: "Organize the sessions 1111", orgTopic: "tidy the docs 2222", orgLocked: "hand picked",
	} {
		if r, _, err := store.Get(sid); err != nil || r.Alias != want {
			t.Errorf("%s = %q (%v), want %q", sid, r.Alias, err, want)
		}
	}
	if _, found, _ := store.Get(orgUnknown); found {
		t.Error("unknown session got an alias")
	}
	applied := treeHash(t, "", dir, home)
	organize(t, "--apply")
	if !maps.Equal(applied, treeHash(t, "", dir, home)) {
		t.Error("second --apply changed a file")
	}
}

func TestIngestNamesASessionFromItsTitle(t *testing.T) {
	dir, home := organizeProject(t)
	const sid = "5555eeee-0000-0000-0000-000000000005"
	path := filepath.Join(home, ".claude", "projects", claudeProjectDirName(filepath.Dir(dir)), sid+".jsonl")
	lines := `{"type":"user","uuid":"u1","timestamp":"2026-01-01T00:00:00Z","message":{"role":"user","content":"hello"}}` +
		"\n" + `{"type":"ai-title","aiTitle":"Repair the broken build"}` + "\n"
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	organize(t) // no write
	db := setupIngestTitleDB(t)
	if _, _, err := ingestFile(db, ingest.SessionFile{SessionID: sid, Path: path}, false); err != nil {
		t.Fatal(err)
	}
	r, _, _ := sessionalias.NewStore(dir).Get(sid)
	if r.Alias != "Repair the broken build 5555" {
		t.Errorf("alias = %q", r.Alias)
	}
	if want := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC); !r.SourceAt.Equal(want) {
		t.Errorf("source time = %s, want %s", r.SourceAt, want)
	}
}

// A delegate worker's role and work item come from its delegation row.
func TestOrganizeUsesTheDelegationRun(t *testing.T) {
	dir, _ := organizeProject(t)
	claimed, err := claimledger.NewStore(dir).ReadShard(orgItem)
	if err != nil || len(claimed) == 0 {
		t.Fatalf("claim: %v", err)
	}
	if _, err := delegationledger.NewStore(dir).Open(delegationledger.Record{
		Mode: "interactive", Harness: "claude", Name: "reviewer", Link: "sid",
		WorkItem: claimed[0].WorkItemID, WorkerSessions: []string{orgUnknown},
		Host: "host", Started: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	want := "new       " + orgUnknown + "  Organize the sessions · reviewer 3333"
	if out := organize(t); !strings.Contains(out, want) {
		t.Errorf("output lacks %q:\n%s", want, out)
	}
}

func TestOrganizeCountsAndListsSettledSessions(t *testing.T) {
	organizeProject(t)
	organize(t, "--apply")
	short := organize(t)
	for _, want := range []string{"unchanged: 2", "locked: 1"} {
		if !strings.Contains(short, want) {
			t.Errorf("output lacks %q:\n%s", want, short)
		}
	}
	if strings.Contains(short, orgTopic) {
		t.Errorf("unchanged session listed without --all:\n%s", short)
	}
	all := organize(t, "--all")
	for _, want := range []string{"unchanged " + orgTopic + "  tidy the docs 2222", "conflict  " + orgLocked} {
		if !strings.Contains(all, want) {
			t.Errorf("--all lacks %q:\n%s", want, all)
		}
	}
}

// A transcript read older than the stored name must not replace it.
func TestOrganizeKeepsANewerTitle(t *testing.T) {
	dir, home := organizeProject(t)
	store := sessionalias.NewStore(dir)
	newer := sessionalias.Context{Topic: "Newer title", Better: true, SourceAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	if _, err := store.Assign(orgTopic, func() sessionalias.Context { return newer }); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude", "projects", claudeProjectDirName(filepath.Dir(dir)), orgTopic+".jsonl")
	lines := `{"type":"user","uuid":"u1","timestamp":"2026-01-01T00:00:00Z","message":{"role":"user","content":"tidy"}}` +
		"\n" + `{"type":"ai-title","aiTitle":"Older title"}` + "\n"
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	organize(t, "--apply")
	if r, _, _ := store.Get(orgTopic); r.Alias != "Newer title 2222" {
		t.Errorf("alias = %q", r.Alias)
	}
}

// The first prompt is older than any stored title, so it must not replace one.
func TestOrganizeFirstPromptKeepsAStoredTitle(t *testing.T) {
	dir, _ := organizeProject(t)
	store := sessionalias.NewStore(dir)
	newer := sessionalias.Context{Topic: "Newer title", Better: true, SourceAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	if _, err := store.Assign(orgTopic, func() sessionalias.Context { return newer }); err != nil {
		t.Fatal(err)
	}
	organize(t, "--apply")
	if r, _, _ := store.Get(orgTopic); r.Alias != "Newer title 2222" {
		t.Errorf("alias = %q", r.Alias)
	}
}

// Codex and Antigravity users may never have run Claude Code.
func TestOrganizeWorksWithoutClaudeTranscripts(t *testing.T) {
	_, home := organizeProject(t)
	if err := os.RemoveAll(filepath.Join(home, ".claude")); err != nil {
		t.Fatal(err)
	}
	if out := organize(t); !strings.Contains(out, "Organize the sessions 1111") {
		t.Errorf("work item name missing:\n%s", out)
	}
}

// writeSessionTranscript puts a transcript of sid in Claude's folder for a project.
func writeSessionTranscript(t *testing.T, home, folder, sid string, lines ...string) {
	t.Helper()
	path := filepath.Join(home, ".claude", "projects", folder, sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func promptLine(cwd, text string) string {
	return `{"type":"user","uuid":"u1","cwd":"` + cwd + `","timestamp":"2026-01-01T00:00:00Z","message":{"role":"user","content":"` + text + `"}}`
}

func customTitleLine(title string) string {
	return `{"type":"custom-title","customTitle":"` + title + `"}`
}

// A launch from a worktree has the worktree's name in its default title. The
// title says nothing, so the first prompt names the session.
func TestOrganizeSkipsTheLaunchDefault(t *testing.T) {
	dir, home := organizeProject(t)
	const launch = "branch-20261218-03.24.44"
	state := filepath.Join(dir, "sessions", orgTopic, ".launch-name")
	if err := os.MkdirAll(filepath.Dir(state), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, []byte(launch+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{launch, filepath.Base(filepath.Dir(dir)) + "-20261218-03.24.44"} {
		writeSessionTranscript(t, home, claudeProjectDirName(filepath.Dir(dir)), orgTopic, customTitleLine(title), promptLine("", "tidy the docs"))
		if out := organize(t); !strings.Contains(out, "tidy the docs 2222") {
			t.Errorf("title %q:\n%s", title, out)
		}
	}
}

// Two projects can hold a transcript with one ID. Neither lends its title to
// the other, whichever folder is listed last.
func TestOrganizeIgnoresAnotherProjectsTranscript(t *testing.T) {
	dir, home := organizeProject(t)
	root := filepath.Dir(dir)
	own := claudeProjectDirName(root)
	if err := os.RemoveAll(filepath.Join(home, ".claude", "projects", claudeProjectDirName(filepath.Dir(dir)))); err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{"-", "zzz"} { // sorts before and after own
		for _, cwd := range []string{root, ""} {
			otherCwd := ""
			if cwd != "" {
				otherCwd = "/elsewhere/zulu"
			}
			writeSessionTranscript(t, home, own, orgTopic, customTitleLine("Own title"), promptLine(cwd, "tidy the docs"))
			writeSessionTranscript(t, home, other, orgTopic, customTitleLine("A much longer title of another project"), promptLine(otherCwd, "tidy the docs"))
			if out := organize(t); !strings.Contains(out, "Own title 2222") {
				t.Errorf("other folder %q, cwd %q:\n%s", other, cwd, out)
			}
		}
		if err := os.RemoveAll(filepath.Join(home, ".claude", "projects", other)); err != nil {
			t.Fatal(err)
		}
	}
}

// The only transcript with a session's ID can still be another project's.
func TestOrganizeSkipsALoneForeignTranscript(t *testing.T) {
	dir, home := organizeProject(t)
	if err := os.RemoveAll(filepath.Join(home, ".claude", "projects")); err != nil {
		t.Fatal(err)
	}
	for _, cwd := range []string{t.TempDir(), "/elsewhere/zulu", ""} {
		writeSessionTranscript(t, home, "-zulu", orgTopic, promptLine(cwd, "repair the export"))
		out := organize(t, "--apply")
		if r, found, _ := sessionalias.NewStore(dir).Get(orgTopic); found || strings.Contains(out, "repair the export") {
			t.Errorf("cwd %q: took %+v\n%s", cwd, r, out)
		}
	}
}

func TestOrganizeReportsAnUnreadableTranscript(t *testing.T) {
	dir, home := organizeProject(t)
	writeSessionTranscript(t, home, claudeProjectDirName(filepath.Dir(dir)), orgTopic, promptLine("", "tidy the docs"), strings.Repeat("x", 11<<20))
	out, err := sessionRun("organize", "--apply")
	if err == nil || !strings.Contains(out, "unread    "+orgTopic) {
		t.Errorf("read failure hidden: err=%v\n%s", err, out)
	}
	store := sessionalias.NewStore(dir)
	if r, _, _ := store.Get(orgItem); r.Alias != "Organize the sessions 1111" {
		t.Errorf("the other sessions were not named: %+v", r)
	}
}

func TestOrganizeUsesNoPromptWhenTitlesAreOff(t *testing.T) {
	dir, _ := organizeProject(t)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"session_titles":{"generate":false}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := organize(t); strings.Contains(out, "tidy the docs") || !strings.Contains(out, "unknown   "+orgTopic) {
		t.Errorf("prompt text offered as a name:\n%s", out)
	}
}

package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/ingest"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/sessionalias"
)

func aliasOf(t *testing.T, projectDir, sid string) sessionalias.Record {
	t.Helper()
	r, _, err := sessionalias.NewStore(filepath.Join(projectDir, ".wipnote")).Get(sid)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// titleFor sends one prompt and returns the title it gives the session.
func titleFor(t *testing.T, projectDir, sid, prompt string) string {
	t.Helper()
	res, err := UserPrompt(&CloudEvent{SessionID: sid, CWD: projectDir, Prompt: prompt})
	if err != nil {
		t.Fatalf("UserPrompt: %v", err)
	}
	if res.HookSpecificOutput == nil {
		return ""
	}
	return res.HookSpecificOutput.SessionTitle
}

// The alias is the title people see, with an id suffix.
func TestAliasFollowsTheSessionTitle(t *testing.T) {
	recordTitleJobs(t)
	t.Setenv(LaunchNameEnv, testLaunchName)
	const sid = "cccc4444-bbbb-cccc-dddd-eeee00000001"
	projectDir := taskClaimProject(t, sid, false)
	step := func(prompt, wantTitle, wantAlias string) {
		t.Helper()
		if got := titleFor(t, projectDir, sid, prompt); got != wantTitle {
			t.Errorf("%q: title = %q, want %q", prompt, got, wantTitle)
		}
		if r := aliasOf(t, projectDir, sid); r.Alias != wantAlias {
			t.Errorf("%q: alias = %q, want %q", prompt, r.Alias, wantAlias)
		}
	}
	step("tidy the docs", "tidy the docs", "tidy the docs cccc")
	step("and now something else", "", "tidy the docs cccc")
	if err := WritePendingGeneratedTitle(projectDir, sid, "Tidy up documentation"); err != nil {
		t.Fatal(err)
	}
	step("carry on with it", "Tidy up documentation", "Tidy up documentation cccc")

	// The separator in the title is the item's own, not a worker's name.
	const item = "spk-0a0b0c0d"
	writeCanonicalItem(t, projectDir, "spikes", item, "spike", "in-progress", "Cache · invalidation")
	openCanonicalClaim(t, filepath.Join(projectDir, ".wipnote"), sid, sid, "claude-code", item)
	if err := MarkSessionTitlePending(projectDir, sid, item); err != nil {
		t.Fatal(err)
	}
	step("carry on with it", "Cache · invalidation", "Cache · invalidation cccc")
}

// noAlias fails when sid has a record, or any record holds the text.
func noAlias(t *testing.T, projectDir, sid, text string) {
	t.Helper()
	if r := aliasOf(t, projectDir, sid); r.Alias != "" {
		t.Errorf("named %q", r.Alias)
	}
	files, _ := filepath.Glob(filepath.Join(projectDir, ".wipnote", sessionalias.DirName, "*"))
	for _, f := range files {
		if data, _ := os.ReadFile(f); strings.Contains(string(data), text) {
			t.Errorf("%s holds the prompt text", f)
		}
	}
}

func transcriptOf(title string, prompts ...string) *ingest.ParseResult {
	res := &ingest.ParseResult{Title: title, FileSize: 100}
	for i, p := range prompts {
		at := time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC)
		res.Messages = append(res.Messages, models.Message{Role: "user", Content: p, Timestamp: at})
	}
	return res
}

// With generated titles off, a prompt names nothing by any way in. A title of
// its own still does.
func TestGenerationOffKeepsPromptTextOutOfAliases(t *testing.T) {
	recordTitleJobs(t)
	t.Setenv(LaunchNameEnv, testLaunchName)
	const sid, prompt = "cccc4444-bbbb-cccc-dddd-eeee00000002", "tidy the private docs"
	projectDir := taskClaimProject(t, sid, false)
	writeProjectConfig(t, projectDir, `{"session_titles": {"generate": false}}`)
	titleFor(t, projectDir, sid, prompt)
	noAlias(t, projectDir, sid, prompt)
	for _, title := range []string{"", prompt, "tidy the priv", "Tidy  the PRIVATE…", testLaunchName + " · tidy the private",
		"branch-20261218-03.24.44 · tidy the private"} {
		RefreshIngestedSessionAlias(projectDir, sid, "", transcriptOf(title, prompt))
		noAlias(t, projectDir, sid, prompt)
	}
	RefreshIngestedSessionAlias(projectDir, sid, "", transcriptOf(prompt, "Title: "+prompt))
	noAlias(t, projectDir, sid, prompt)
	RefreshIngestedSessionAlias(projectDir, sid, "", transcriptOf("My own title", prompt))
	if r := aliasOf(t, projectDir, sid); r.Alias != "My own title cccc" {
		t.Errorf("alias = %q", r.Alias)
	}
}

func TestCredentialPromptNamesNothing(t *testing.T) {
	recordTitleJobs(t)
	t.Setenv(LaunchNameEnv, testLaunchName)
	const sid, prompt = "cccc4444-bbbb-cccc-dddd-eeee00000003", "API key is secret123"
	projectDir := taskClaimProject(t, sid, false)
	titleFor(t, projectDir, sid, prompt)
	noAlias(t, projectDir, sid, "secret123")
	for _, title := range []string{"", prompt} {
		RefreshIngestedSessionAlias(projectDir, sid, "", transcriptOf(title, prompt))
		noAlias(t, projectDir, sid, "secret123")
	}
	RefreshIngestedSessionAlias(projectDir, sid, "", transcriptOf("Rotate the API key", prompt))
	if r := aliasOf(t, projectDir, sid); r.Alias != "Rotate the API key cccc" {
		t.Errorf("a title of its own was dropped: %q", r.Alias)
	}
}

func TestClaimAndSessionStartRefreshTheAlias(t *testing.T) {
	const sid = "cccc4444-bbbb-cccc-dddd-eeee00000004"
	projectDir := sessionTitleProject(t, sid)
	run, err := delegationledger.NewStore(filepath.Join(projectDir, ".wipnote")).Open(delegationledger.Record{
		Mode: delegationledger.ModeInteractive, Harness: "claude", Name: "coder", Link: "tag", Host: "host"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(DelegateRunEnv, run.ID)
	t.Setenv(LaunchNameEnv, "") // the launcher clears it for a worker's name
	if err := MarkSessionTitlePending(projectDir, sid, "spk-0a0b0c0d"); err != nil {
		t.Fatal(err)
	}
	if r := aliasOf(t, projectDir, sid); r.Alias != "Research caching · coder cccc" || r.WorkItem != "spk-0a0b0c0d" {
		t.Fatalf("after claim: %+v", r)
	}
	const other = "eeee4444-bbbb-cccc-dddd-eeee00000005"
	openCanonicalClaim(t, filepath.Join(projectDir, ".wipnote"), other, other, "claude-code", "spk-0a0b0c0d")
	if _, err := SessionStart(&CloudEvent{SessionID: other, CWD: projectDir}, projectDir); err != nil {
		t.Fatal(err)
	}
	if r := aliasOf(t, projectDir, other); r.Alias != "Research caching · coder eeee" {
		t.Fatalf("after session start: %+v", r)
	}
}

func TestLockedAliasSurvivesEveryTrigger(t *testing.T) {
	t.Setenv(LaunchNameEnv, "")
	const sid = "cccc4444-bbbb-cccc-dddd-eeee00000006"
	projectDir := sessionTitleProject(t, sid)
	store := sessionalias.NewStore(filepath.Join(projectDir, ".wipnote"))
	if _, err := store.Set(sid, "hand picked"); err != nil {
		t.Fatal(err)
	}
	if err := MarkSessionTitlePending(projectDir, sid, "spk-0a0b0c0d"); err != nil {
		t.Fatal(err)
	}
	if _, err := SessionStart(&CloudEvent{SessionID: sid, CWD: projectDir}, projectDir); err != nil {
		t.Fatal(err)
	}
	titleFor(t, projectDir, sid, "carry on")
	RefreshSessionAlias(projectDir, sid, AliasHint{Topic: "ingested title", Better: true})
	if r := aliasOf(t, projectDir, sid); r.Alias != "hand picked" || r.Revision != 1 || !r.Locked {
		t.Fatalf("locked record changed: %+v", r)
	}
}

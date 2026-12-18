package hooks

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/ingest"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/sessionalias"
)

func TestAliasPanicFailsNoHook(t *testing.T) {
	const sid = "ffff4444-bbbb-cccc-dddd-eeee00000001"
	projectDir := sessionTitleProject(t, sid)
	prev := assignAlias
	calls := 0
	assignAlias = func(*sessionalias.Store, string, func() sessionalias.Context) error {
		calls++
		panic("injected")
	}
	t.Cleanup(func() { assignAlias = prev })
	titleFor(t, projectDir, sid, "carry on")
	if _, err := SessionStart(&CloudEvent{SessionID: sid, CWD: projectDir}, projectDir); err != nil {
		t.Fatal(err)
	}
	RefreshIngestedSessionAlias(projectDir, sid, "", transcriptOf("a title", "hello"))
	if calls != 3 {
		t.Errorf("alias calls = %d, want 3", calls)
	}
}

// An open claim is newer knowledge than the item the session was launched for.
func TestOpenClaimBeatsTheHintedItem(t *testing.T) {
	const sid = "ffff4444-bbbb-cccc-dddd-eeee00000003"
	projectDir := sessionTitleProject(t, sid)
	got := SessionAliasContext(projectDir, sid, AliasHint{WorkItem: "feat-99999999"})
	if got.WorkItem != "spk-0a0b0c0d" || got.Title != "Research caching" {
		t.Errorf("context = %+v", got)
	}
}

// A deleted work item has no title; the latest claim that still has one names
// the session.
func TestLookupSkipsAClaimedItemThatNoLongerExists(t *testing.T) {
	const sid = "ffff4444-bbbb-cccc-dddd-eeee00000004"
	projectDir := taskClaimProject(t, sid, false)
	writeCanonicalItem(t, projectDir, "spikes", "spk-0a0b0c0d", "spike", "done", "Research caching")
	store := claimledger.NewStore(filepath.Join(projectDir, ".wipnote"))
	for i, item := range []string{"spk-0a0b0c0d", "feat-99999999"} {
		at := time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC)
		if _, _, err := store.Open(sid, claimledger.Episode{WorkItemID: item, SessionID: sid,
			RootSessionID: sid, AgentID: "__root__", StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Close(sid, sid, "__root__", item, claimledger.OutcomeCompleted, at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	got := SessionAliasContext(projectDir, sid, AliasHint{})
	if got.WorkItem != "spk-0a0b0c0d" || got.Title != "Research caching" {
		t.Errorf("context = %+v", got)
	}
}

// An open claim on a deleted item must not hide an earlier item that exists.
func TestLookupSkipsAnOpenClaimOnAMissingItem(t *testing.T) {
	const sid = "ffff4444-bbbb-cccc-dddd-eeee00000005"
	projectDir := sessionTitleProject(t, sid) // open claim on spk-0a0b0c0d
	wipnoteDir := filepath.Join(projectDir, ".wipnote")
	openCanonicalClaim(t, wipnoteDir, sid, sid, "claude-code", "feat-99999999")
	got := SessionAliasContext(projectDir, sid, AliasHint{})
	if got.WorkItem != "spk-0a0b0c0d" || got.Title != "Research caching" {
		t.Errorf("context = %+v", got)
	}
}

func TestOutOfOrderIngestKeepsTheNewerTitle(t *testing.T) {
	const sid = "ffff4444-bbbb-cccc-dddd-eeee00000006"
	projectDir := taskClaimProject(t, sid, false)
	newer := transcriptOf("Newer title", "one", "two")
	newer.FileSize = 200
	for _, tr := range []*ingest.ParseResult{newer,
		transcriptOf("Older by a message", "one"), transcriptOf("Older by a title line", "one", "two")} {
		RefreshIngestedSessionAlias(projectDir, sid, "", tr)
		if r := aliasOf(t, projectDir, sid); r.Alias != "Newer title ffff" {
			t.Errorf("after %q alias = %q", tr.Title, r.Alias)
		}
	}
}

// An alias must not go on naming work that was deleted.
func TestIngestReplacesTheNameOfADeletedItem(t *testing.T) {
	const sid, item = "ffff4444-bbbb-cccc-dddd-eeee00000007", "spk-0a0b0c0d"
	projectDir := sessionTitleProject(t, sid)
	wipnoteDir := filepath.Join(projectDir, ".wipnote")
	RefreshSessionAlias(projectDir, sid, AliasHint{})
	if r := aliasOf(t, projectDir, sid); r.WorkItem != item {
		t.Fatalf("setup: %+v", r)
	}
	if err := os.Remove(filepath.Join(wipnoteDir, "spikes", item+".html")); err != nil {
		t.Fatal(err)
	}
	RefreshIngestedSessionAlias(projectDir, sid, "", transcriptOf("Replacement", "one"))
	if r := aliasOf(t, projectDir, sid); r.Alias != "Replacement ffff" || r.WorkItem != "" || r.Track != "" {
		t.Errorf("record = %+v", r)
	}
}

func TestSubagentStartKeepsTheParentAlias(t *testing.T) {
	const sid = "ffff4444-bbbb-cccc-dddd-eeee00000008"
	projectDir := sessionTitleProject(t, sid)
	if _, err := SessionStart(&CloudEvent{SessionID: sid, CWD: projectDir, AgentID: "agent-1"}, projectDir); err != nil {
		t.Fatal(err)
	}
	if r := aliasOf(t, projectDir, sid); r.Alias != "" {
		t.Errorf("subagent start named the session %q", r.Alias)
	}
}

// A title can repeat only the end of a prompt, or only the credential in it.
func TestATitleNeverGivesAwayAPromptsCredential(t *testing.T) {
	const sid = "ffff4444-bbbb-cccc-dddd-eeee00000009"
	projectDir := taskClaimProject(t, sid, false)
	for _, c := range []struct{ title, prompt, secret string }{
		{"API key secret123", "Please rotate API key secret123", "secret123"},
		{"Rotate secret123 today", "Please rotate API key secret123", "secret123"},
		{"Log in with hunter", "my password is hunter, log in", "hunter"},
		{"Rotate hunter today", "Please rotate password hunter", "hunter"},
		{"Rotate hunter.blue today", "Please rotate password=hunter.blue", "hunter"},
		{"Log in with hunter", "use hunter as the database password", "hunter"},
		{"Try correct horse", "the passphrase is correct horse battery", "correct"},
		{"Connect as admin swordfish", "open postgres://admin:swordfish@host/db", "swordfish"},
		{"Set up secr1…", "API_KEY=secr1tvalue in the build", "secr1"},
	} {
		RefreshIngestedSessionAlias(projectDir, sid, "", transcriptOf(c.title, c.prompt))
		noAlias(t, projectDir, sid, c.secret)
	}
	RefreshIngestedSessionAlias(projectDir, sid, "", transcriptOf("Fix the token refresh in login", "the login token refresh fails, fix it"))
	if r := aliasOf(t, projectDir, sid); r.Alias != "Fix the token refresh in login ffff" {
		t.Errorf("a title without the credential was dropped: %q", r.Alias)
	}
}

// A file that cannot be read right now is no deleted item.
func TestAnUnreadableItemKeepsTheNameItGave(t *testing.T) {
	const sid, item = "ffff4444-bbbb-cccc-dddd-eeee00000010", "spk-0a0b0c0d"
	projectDir := sessionTitleProject(t, sid)
	RefreshSessionAlias(projectDir, sid, AliasHint{})
	before := aliasOf(t, projectDir, sid)
	if before.WorkItem != item {
		t.Fatalf("setup: %+v", before)
	}
	path := filepath.Join(projectDir, ".wipnote", "spikes", item+".html")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, path); err != nil { // fails to open for every user
		t.Fatal(err)
	}
	RefreshIngestedSessionAlias(projectDir, sid, "", transcriptOf("Replacement", "one"))
	if r := aliasOf(t, projectDir, sid); r != before {
		t.Errorf("record = %+v, want %+v", r, before)
	}
}

// A last message without a time must not undo the order of two reads.
func TestAMessageWithoutATimeKeepsTheReadOrder(t *testing.T) {
	const sid = "ffff4444-bbbb-cccc-dddd-eeee00000011"
	projectDir := taskClaimProject(t, sid, false)
	longer, shorter := transcriptOf("Newer title", "one", "two"), transcriptOf("Older title", "one", "two")
	longer.FileSize = 200
	for _, tr := range []*ingest.ParseResult{longer, shorter} {
		tr.Messages[1].Timestamp = time.Time{}
		RefreshIngestedSessionAlias(projectDir, sid, "", tr)
	}
	if r := aliasOf(t, projectDir, sid); r.Alias != "Newer title ffff" {
		t.Errorf("alias = %q", r.Alias)
	}
}

// The model can quote the prompt it names. Its title is shown as it is.
func TestAGeneratedTitleNeverRepeatsAPromptsCredential(t *testing.T) {
	const sid = "ffff4444-bbbb-cccc-dddd-eeee00000012"
	projectDir := taskClaimProject(t, sid, false)
	for title, want := range map[string]string{"Rotate secret123 today": "", "Rotate the API key": "Rotate the API key"} {
		dir := sessionStateDir(projectDir, sid)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, titlePromptFile), []byte("Please rotate API key secret123"), 0o600); err != nil {
			t.Fatal(err)
		}
		model := func(context.Context, string, string) (string, error) { return title, nil }
		job := TitleJob{ProjectDir: projectDir, SessionID: sid, Source: TitleFromPrompt}
		if err := GenerateSessionTitle(context.Background(), job, model); err != nil {
			t.Fatal(err)
		}
		if got := takePendingGeneratedTitle(projectDir, sid); got != want {
			t.Errorf("model said %q: pending title %q, want %q", title, got, want)
		}
	}
}

func TestATitleThatHoldsAWholePromptRepeatsIt(t *testing.T) {
	for title, want := range map[string]bool{
		"Review the confidential roadmap today": true,
		"Confidential roadmap":                  true,
		"Yesterday's failures":                  false, // holds "yes"
	} {
		transcript := &ingest.ParseResult{Messages: []models.Message{
			{Role: "user", Content: "Review the confidential roadmap"}, {Role: "user", Content: "yes"}}}
		if got := repeatsPrompt(title, transcript); got != want {
			t.Errorf("%q: %v, want %v", title, got, want)
		}
	}
}

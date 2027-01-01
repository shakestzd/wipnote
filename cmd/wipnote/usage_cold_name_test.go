package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

// claimTitled gives session handoffSID an open claim on a bug called title.
func claimTitled(t *testing.T, dir, title string) {
	t.Helper()
	const id = "bug-0a1b2c3d"
	bugs := filepath.Join(dir, ".wipnote", "bugs")
	if err := os.MkdirAll(bugs, 0o755); err != nil {
		t.Fatal(err)
	}
	html := `<!DOCTYPE html><html><head><title>x</title></head><body><article id="` + id + `" data-type="bug" data-status="in-progress" data-node-props='{"progress_notes":[{"kind":"next","text":"Check the draft","time":"2026-01-01T01:00:00Z"}]}'><header><h1>` + title + `</h1></header></article></body></html>`
	if err := os.WriteFile(filepath.Join(bugs, id+".html"), []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err := claimledger.NewStore(filepath.Join(dir, ".wipnote")).Open(handoffSID, claimledger.Episode{WorkItemID: id,
		SessionID: handoffSID, RootSessionID: handoffSID, AgentID: db.AgentRootSentinel, StartedAt: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
}

// tabFor is the tab a fresh start of handoffSID opens.
func tabFor(t *testing.T, dir, transcript string) herdr.TabSpec {
	t.Helper()
	var spec herdr.TabSpec
	newSessionStart(t, dir, transcript, func(s herdr.TabSpec) (string, error) { spec = s; return "t9", nil })
	i := slices.Index(spec.Argv, "--name")
	if i < 0 || i+1 >= len(spec.Argv) || spec.Argv[i+1] != spec.Name {
		t.Errorf("the tab is %q, the session starts with %q", spec.Name, spec.Argv)
	}
	return spec
}

func nameTranscript(t *testing.T, transcript, name string) {
	t.Helper()
	f, err := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(`{"type":"agent-name","agentName":"` + name + `","sessionId":"` + handoffSID + `"}` + "\n"); err != nil {
		t.Fatal(err)
	}
}

func TestFreshStartName_IsTheClaimedItemsTitle(t *testing.T) {
	for title, want := range map[string]string{
		"Carry the draft":                         "Carry the draft",
		`Fix the "login" page's $HOME`:            `Fix the "login" page's $HOME`,
		"Bell\u0007 and \u001b[31mred\u0085 line": "Bell and [31mred line",
		strings.Repeat("é", 60):                   strings.Repeat("é", 47) + "…",
	} {
		dir, transcript := handoffProject(t, "")
		nameTranscript(t, transcript, "Older session title")
		claimTitled(t, dir, title)
		if got := tabFor(t, dir, transcript).Name; got != want {
			t.Errorf("title %q: name = %q, want %q", title, got, want)
		}
	}
}

func TestFreshStartName_WithoutAClaimIsTheOldSessionsTitle(t *testing.T) {
	dir, transcript := handoffProject(t, "")
	nameTranscript(t, transcript, "Plan the\\u001b release")
	if got := tabFor(t, dir, transcript).Name; got != "Plan the release" {
		t.Errorf("name = %q", got)
	}
}

func TestFreshStartName_ElseIsADefaultName(t *testing.T) {
	stamp := regexp.MustCompile(`^(.*-)?\d{8}-\d{2}\.\d{2}\.\d{2}$`)
	const old = "wipnote-20200101-00.00.00"
	for _, title := range []string{"", old} { // the old session's own default name says nothing about its work
		dir, transcript := handoffProject(t, "")
		if title != "" {
			nameTranscript(t, transcript, title)
		}
		if got := tabFor(t, dir, transcript).Name; !stamp.MatchString(got) || got == old {
			t.Errorf("old title %q: name = %q, want a new default name", title, got)
		}
	}
}

// Two fresh starts of sessions on one item share a name, never a key.
func TestFreshStartName_KeyStaysUnique(t *testing.T) {
	dir, transcript := handoffProject(t, "")
	claimTitled(t, dir, "Carry the draft")
	var keys []string
	replaceOpenTab(t, func(s herdr.TabSpec) (string, error) { keys = append(keys, s.Key); return "t9", nil })
	t.Chdir(dir)
	now := time.Now()
	for range 2 { // in the same second
		startNewSession(dir, handoffSID, transcript, "", now)
	}
	if len(keys) != 2 || keys[0] == keys[1] || !strings.HasPrefix(keys[0], handoffSID) {
		t.Errorf("keys = %q", keys)
	}
	if item := hooks.HandoffItem(dir, handoffSID); item != "bug-0a1b2c3d" {
		t.Errorf("handoff item = %q", item)
	}
}

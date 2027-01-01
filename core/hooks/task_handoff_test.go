package hooks

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/sessionledger"
)

func TestHandoffClaimTrack(t *testing.T) {
	const id = "trk-example"
	dir := claimProject(t)
	writeCanonicalItem(t, dir, "tracks", id, "track", "in-progress", "Track")
	holdRoot(t, dir, "old", id, time.Minute)
	got := planClaimHandover(dir, "new", handoffRecord{Session: "old"}, true).move()
	if !strings.Contains(got, "wipnote track start trk-example --force") {
		t.Fatal(got)
	}
	wantHeld(t, dir, "new", id)
}

func TestPromptPrefersRootClaim(t *testing.T) {
	dir := claimProject(t)
	holdRoot(t, dir, "parent", "first", time.Hour)
	holdRoot(t, dir, "parent", "second", time.Minute)
	holdClaim(t, dir, "parent", "parent", "helper", "third", time.Second)
	if got := canonicalFamilyActiveWorkItem(dir, "parent"); got != "second" {
		t.Fatal(got)
	}
}

func TestLauncherHandoff(t *testing.T) {
	for _, name := range []string{"codex", "antigravity"} {
		t.Run(name, func(t *testing.T) {
			const item = "feat-example"
			const source = "11111111-aaaa-bbbb-cccc-123456789012"
			dir := claimProject(t, item, "feat-other")
			_, err := sessionledger.NewStore(filepath.Join(dir, ".wipnote")).Open(sessionledger.Record{
				SessionID: source, Harness: name, StartedAt: time.Now().Add(-time.Hour),
			})
			if err != nil {
				t.Fatal(err)
			}
			holdClaim(t, dir, source, source, name, item, time.Minute)
			holdClaim(t, dir, source, source, "gemini", "feat-other", time.Second)
			if got := canonicalFamilyActiveWorkItem(dir, source); got != item {
				t.Errorf("prompt item = %q", got)
			}
			planClaimHandover(dir, "new", handoffRecord{Session: source}, true).move()
			if rows := shardOf(t, dir, "new"); len(rows) != 1 || rows[0].AgentID != db.AgentRootSentinel || rows[0].WorkItemID != item || !rows[0].IsOpen() {
				t.Fatalf("handoff = %+v", rows)
			}
		})
	}
}

// A claim handed to a Codex session is held as the root agent, and an item that
// session starts later as codex. The prompt must name the later one, as the
// task commands do.
func TestPromptPrefersLauncherClaim(t *testing.T) {
	const source = "11111111-aaaa-bbbb-cccc-123456789012"
	dir := claimProject(t)
	_, err := sessionledger.NewStore(filepath.Join(dir, ".wipnote")).Open(sessionledger.Record{
		SessionID: source, Harness: "codex", StartedAt: time.Now().Add(-time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	holdRoot(t, dir, source, "handed-over", time.Hour)
	holdClaim(t, dir, source, source, "codex", "started-later", time.Minute)
	if got := canonicalFamilyActiveWorkItem(dir, source); got != "started-later" {
		t.Fatal(got)
	}
}

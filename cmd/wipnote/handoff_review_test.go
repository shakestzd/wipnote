package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

func TestReviewStartAfterRestore(t *testing.T) {
	dir := newDelegateClaimDir(t)
	p, err := workitem.Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := os.MkdirAll(p.FeaturesDir(), 0755); err != nil {
		t.Fatal(err)
	}
	html := `<article id="` + dgItem + `" data-type="feature" data-status="in-progress"><header><h1>Work</h1></header></article>`
	if err := os.WriteFile(filepath.Join(p.FeaturesDir(), dgItem+".html"), []byte(html), 0644); err != nil {
		t.Fatal(err)
	}
	if err := checkLiveCollisionGate(dir, dgItem, dgOther); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := claimledger.NewStore(dir).Open(dgCaller, claimledger.Episode{AgentID: "__root__", SessionID: dgCaller, WorkItemID: dgItem, StartedAt: time.Now()}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	tr := statusTransition{dir: dir, id: dgItem, sessionID: dgOther, col: p.Features.Collection}
	old := wiForceStart
	t.Cleanup(func() { wiForceStart = old })
	wiForceStart = false
	if _, err := tr.startInLane(); err == nil || !strings.Contains(err.Error(), dgCaller) || dgEpisodeOpen(t, dir, dgOther) {
		t.Errorf("ordinary start stole the claim: %v", err)
	}
	wiForceStart = true
	if _, err := tr.startInLane(); err != nil || !dgEpisodeOpen(t, dir, dgOther) {
		t.Fatalf("forced share failed: %v", err)
	}
}

func TestReviewManualSwitch(t *testing.T) {
	dir, transcript := handoffProject(t, "keep going")
	dgOpenEpisode(t, filepath.Join(dir, ".wipnote"), handoffSID)
	t.Setenv("WIPNOTE_PROJECT_DIR", dir)
	t.Chdir(dir)
	replaceOpenTab(t, func(herdr.TabSpec) (string, error) { t.Error("opened tab"); return "tab", nil })
	for _, tab := range []bool{false, true} {
		var out bytes.Buffer
		opts := usageColdOpts{session: handoffSID, transcript: transcript, fresh: true, newSession: tab, jsonOut: true}
		if err := runUsageCold(&out, opts, time.Now()); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "next action") || strings.Contains(out.String(), `"handoff":`) {
			t.Error(out.String())
		}
		if b, err := os.ReadFile(heldFile(dir)); err != nil || string(b) != "keep going" {
			t.Error("lost prompt", err)
		}
	}
	if usageColdCmd().Flags().Lookup("force") == nil {
		t.Error("missing explicit --force")
	}
}

func TestReviewManualOverride(t *testing.T) {
	dir, path := handoffProject(t, "keep going")
	dgOpenEpisode(t, filepath.Join(dir, ".wipnote"), handoffSID)
	t.Setenv("WIPNOTE_PROJECT_DIR", dir)
	t.Chdir(dir)
	cmd := usageColdCmd()
	cmd.SetArgs([]string{"--session", handoffSID, "--transcript", path, "--fresh-start", "--force"})
	out := captureStdout(t, func() {
		if err := cmd.Execute(); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "next action") || !strings.Contains(out, "handoff:") || !strings.Contains(out, "keep going") {
		t.Error(out)
	}
}

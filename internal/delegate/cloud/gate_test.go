package cloud

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/cloudgate"
)

// An adapter starts nothing and sends nothing for a caller without a pass.
func TestAdapters_NeedAPass(t *testing.T) {
	ctx, none := context.Background(), cloudgate.Pass{}
	e := newEnv(t, `echo started >"$here/reached"; created yes`)
	r := e.request()
	r.Pass = none
	if _, err := e.claude.Start(ctx, r); !errors.Is(err, cloudgate.ErrRefused) || len(e.herdr.panes) != 0 {
		t.Errorf("a Claude start without a pass = %v, with %d panes", err, len(e.herdr.panes))
	}
	reached := filepath.Join(t.TempDir(), "reached")
	fakeCodexCloud(t)(`if [ "$1" = --version ]; then echo codex-cli 0.180.0; exit; fi; echo "$@" >` + reached)
	c := &Codex{Store: e.claude.Store}
	r.RunID = "dlg-111111111111"
	if _, err := c.Start(ctx, r); !errors.Is(err, cloudgate.ErrRefused) {
		t.Errorf("a Codex start without a pass = %v", err)
	}
	c, _ = codexRun(t, Session{State: StateStarted, SessionID: "thread-1", URL: "https://chatgpt.com/codex"})
	if _, err := c.FollowUp(ctx, testRun, "go", none); !errors.Is(err, cloudgate.ErrRefused) {
		t.Errorf("a Codex follow-up without a pass = %v", err)
	}
	e = newEnv(t, "created abc123")
	e.mustStart(StateStarted)
	if _, err := e.claude.FollowUp(ctx, testRun, "go", none); !errors.Is(err, cloudgate.ErrRefused) {
		t.Errorf("a Claude follow-up without a pass = %v", err)
	}
	if _, err := os.Stat(reached); err == nil || e.read("reached") != "" {
		t.Error("a tool was reached")
	}
}

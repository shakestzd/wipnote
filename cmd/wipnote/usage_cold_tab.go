package main

import (
	"context"
	"errors"
	"os"
	"strconv"
	"time"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

// openTabBudget bounds opening the tab. The orchestra mod waits longer than
// this (FRESH_TIMEOUT_MS), so it always hears how the opening ended.
const openTabBudget = 20 * time.Second

// openTab is a test seam: no test opens a real tab.
var openTab = herdr.OpenTab

// newSessionStatus is ColdStatus plus how opening the new session went.
type newSessionStatus struct {
	hooks.ColdStatus
	// Opened is the new session's terminal or pane; "" when none was opened.
	Opened string `json:"opened"`
	// OpenError says why none was opened.
	OpenError string `json:"open_error,omitempty"`
	// Uncertain: the opening ended without an answer, so the tab may exist.
	Uncertain bool `json:"uncertain,omitempty"`
}

// startNewSession writes the handoff and opens a tab running `wipnote claude
// --handoff-from`. The held prompt stays on disk for that launch, also when it
// is uncertain whether the tab opened. When none did, the result is what
// --fresh-start gives: the prompt, taken.
func startNewSession(projectDir, sid, transcript string, now time.Time) newSessionStatus {
	st := newSessionStatus{ColdStatus: hooks.FreshStartHandoff(projectDir, sid, transcript, now)}
	if st.Handoff == "" {
		st.OpenError = "no handoff was written"
	} else if opened, err := openHandoffTab(sid, now); err != nil {
		st.OpenError = err.Error()
		if st.Uncertain = errors.Is(err, herdr.ErrTabUncertain); st.Uncertain {
			return st
		}
	} else {
		st.Opened = opened
		return st
	}
	hooks.DropReturnedPrompt(projectDir, st.ColdStatus)
	return st
}

// openHandoffTab opens the tab in the caller's folder.
func openHandoffTab(sid string, now time.Time) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	exe, err := os.Executable()
	if err != nil {
		exe = "wipnote"
	}
	ctx, cancel := context.WithTimeout(context.Background(), openTabBudget)
	defer cancel()
	return openTab(ctx, herdr.EnvFrom(os.Getenv), herdr.TabSpec{
		Name: "fresh-start",
		Key:  sid + "-" + strconv.FormatInt(now.Unix(), 10),
		Cwd:  cwd,
		Argv: []string{exe, "claude", "--handoff-from", sid},
	})
}

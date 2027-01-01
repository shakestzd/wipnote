package main

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/usage"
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
	// DraftSaved: the new session, if it opened, gets the prompt box's text.
	DraftSaved bool `json:"draft_saved,omitempty"`
	// DraftFile holds that text for this launch alone. "" when the text is the
	// held prompt, which the new session sends.
	DraftFile string `json:"draft_file,omitempty"`
}

// startNewSession writes the handoff and opens a tab running `wipnote claude
// --handoff-from`. The held prompt stays on disk for that launch, also when it
// is uncertain whether the tab opened. When none did, the result is what
// --fresh-start gives: the prompt, taken. draft, the unsent text of the prompt
// box, waits on disk the same way. When no tab opened it is deleted: the
// caller's box still holds it.
func startNewSession(projectDir, sid, transcript, draft string, now time.Time) newSessionStatus {
	st := newSessionStatus{ColdStatus: hooks.FreshStartHandoff(projectDir, sid, transcript, now)}
	if st.NotReady != "" {
		st.OpenError = st.NotReady
		return st
	}
	st.DraftFile, st.DraftSaved = saveDraft(projectDir, sid, draft, st.Prompt)
	if st.Handoff == "" {
		st.OpenError = "no handoff was written"
	} else if opened, err := openHandoffTab(projectDir, sid, transcript, st.DraftFile); err != nil {
		st.OpenError = err.Error()
		if st.Uncertain = errors.Is(err, herdr.ErrTabUncertain); st.Uncertain {
			st.Prompt = ""
			return st
		}
	} else {
		st.Prompt = ""
		st.Opened = opened
		return st
	}
	if st.Prompt != "" {
		st.Prompt = hooks.TakeHeldPrompt(projectDir, sid, transcript)
	}
	if st.DraftFile != "" {
		_ = hooks.DropDraft(projectDir, sid, st.DraftFile, false)
	}
	st.DraftFile, st.DraftSaved = "", false
	return st
}

// handoffTabDir is the folder the new session starts in: the caller's, unless
// that belongs to another project. The session's shell may have moved into a
// nested repo, whose store has no handoff. Then it is the linked worktree the
// session last worked in, by its transcript, or else the project's root.
func handoffTabDir(projectDir, transcript string) string {
	inProject := projectFolders(projectDir)
	if cwd, err := os.Getwd(); err == nil && inProject(cwd) {
		return cwd
	}
	if last := usage.LastFolder(transcript, inProject); last != "" {
		if worktree := handoffWorkDir(last); worktree != "" {
			return worktree
		}
	}
	return paths.CodeRoot(projectDir)
}

// projectFolders returns the test for a folder of projectDir's project. In git
// it must be in a checkout of the project's own repo: a bare repo kept inside
// the project's folder resolves to the same store. A linked worktree holds its
// own copy of a committed store, so that copy counts as the project's.
func projectFolders(projectDir string) func(dir string) bool {
	_, repo := checkoutAndRepo(paths.CodeRoot(projectDir))
	return func(dir string) bool {
		if !isDirPath(dir) { // a removed worktree would count as its parent's project
			return false
		}
		owner := paths.StoreOwnerFor(dir)
		if repo == "" {
			return sameFolder(owner, projectDir)
		}
		top, own := checkoutAndRepo(dir)
		return own == repo && (sameFolder(owner, projectDir) || sameFolder(owner, top))
	}
}

// checkoutAndRepo is the root of dir's checkout and the git dir all worktrees
// of its repo share, or "" for both outside a checkout.
func checkoutAndRepo(dir string) (top, repo string) {
	if top = paths.CheckoutRoot(dir); top == "" {
		return "", ""
	}
	repo, err := gitCommonDir(top)
	if err != nil {
		return "", ""
	}
	return top, repo
}

// openHandoffTab opens the tab that continues session sid of projectDir. The
// tab and its session get one name. Only the key tells two such tabs apart.
func openHandoffTab(projectDir, sid, transcript, draftFile string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		exe = "wipnote"
	}
	name := handoffSessionName(projectDir, sid, transcript)
	argv := []string{exe, "claude", "--handoff-from", sid, "--name", name}
	if draftFile != "" {
		argv = append(argv, "--handoff-draft", draftFile)
	}
	ctx, cancel := context.WithTimeout(context.Background(), openTabBudget)
	defer cancel()
	return openTab(ctx, herdr.EnvFrom(os.Getenv), herdr.TabSpec{
		Name: name,
		Key:  sid + "-" + uuid.New().String(),
		Cwd:  handoffTabDir(projectDir, transcript),
		Argv: argv,
	})
}

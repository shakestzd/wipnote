package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

// draftsOnDisk is the text of every draft kept for session handoffSID.
func draftsOnDisk(t *testing.T, dir string) (texts []string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, ".wipnote", "sessions", handoffSID, "draft-*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, string(data))
	}
	slices.Sort(texts)
	return texts
}

func wantDrafts(t *testing.T, dir string, want ...string) {
	t.Helper()
	if got := draftsOnDisk(t, dir); !slices.Equal(got, want) {
		t.Errorf("drafts on disk = %q, want %q", got, want)
	}
}

func opensTab(herdr.TabSpec) (string, error)   { return "t9", nil }
func refusesTab(herdr.TabSpec) (string, error) { return "", errors.New("no window is open") }

// draftStart is a fresh start with draft on stdin; open answers for the tab.
func draftStart(t *testing.T, dir, transcript, draft string, open func(herdr.TabSpec) (string, error)) (r struct {
	Opened     string `json:"opened"`
	Prompt     string `json:"prompt"`
	DraftSaved bool   `json:"draft_saved"`
	DraftFile  string `json:"draft_file"`
}) {
	t.Helper()
	replaceOpenTab(t, open)
	t.Setenv("WIPNOTE_PROJECT_DIR", dir)
	t.Chdir(dir)
	var out bytes.Buffer
	o := usageColdOpts{session: handoffSID, transcript: transcript, fresh: true, newSession: true, jsonOut: true,
		draftStdin: true, stdin: strings.NewReader(draft)}
	if err := runUsageCold(&out, o, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("json: %v: %s", err, out.String())
	}
	if draft != "" && strings.Contains(out.String(), draft) {
		t.Errorf("the draft is echoed: %s", out.String())
	}
	return r
}

func TestUsageCold_DraftWaitsForTheNewSession(t *testing.T) {
	const draft = "next: fix the 'login' page\nsecond line"
	dir, transcript := handoffProject(t, "keep going")
	var argv []string
	var early []string
	r := draftStart(t, dir, transcript, draft, func(s herdr.TabSpec) (string, error) {
		argv = s.Argv
		early = draftsOnDisk(t, dir) // the new session may look at once
		return "t9", nil
	})
	if r.Opened != "t9" || !r.DraftSaved || !slices.Equal(early, []string{draft}) {
		t.Errorf("reply = %+v, draft on disk when the tab opened = %q", r, early)
	}
	if strings.Contains(strings.Join(argv, "\n"), "login") {
		t.Errorf("the draft is on the command line: %q", argv)
	}
	if data, err := os.ReadFile(heldFile(dir)); err != nil || string(data) != "keep going" {
		t.Errorf("held prompt = %q, %v", data, err)
	}
}

func TestUsageCold_DraftIsDroppedWhenNoTabOpened(t *testing.T) {
	dir, transcript := handoffProject(t, "keep going")
	r := draftStart(t, dir, transcript, "next task", refusesTab)
	if r.DraftSaved || r.Prompt != "keep going" {
		t.Errorf("reply = %+v", r)
	}
	wantDrafts(t, dir) // the old box holds it
}

// The tab may exist, and its session may be about to take the draft.
func TestUsageCold_UncertainOpenLeavesTheDraft(t *testing.T) {
	dir, transcript := handoffProject(t, "")
	draftStart(t, dir, transcript, "next task", func(herdr.TabSpec) (string, error) {
		return "", fmt.Errorf("%w: herdr-app tab.new", herdr.ErrTabUncertain)
	})
	wantDrafts(t, dir, "next task")
}

// The box holds the prompt the guard held: it is sent first, not also filled in.
func TestUsageCold_HeldPromptInTheBoxIsNotCarriedTwice(t *testing.T) {
	dir, transcript := handoffProject(t, "keep going")
	r := draftStart(t, dir, transcript, "keep going\n", opensTab)
	if !r.DraftSaved {
		t.Errorf("reply = %+v, want the box to count as carried", r)
	}
	wantDrafts(t, dir)
}

func TestUsageCold_ADraftTooLongIsNotSaved(t *testing.T) {
	dir, transcript := handoffProject(t, "")
	r := draftStart(t, dir, transcript, strings.Repeat("x", 1<<20+1), opensTab)
	if r.Opened != "t9" || r.DraftSaved {
		t.Errorf("reply = %+v, want the tab without the draft", r)
	}
	wantDrafts(t, dir)
}

func TestUsageCold_DraftNeedsNewSession(t *testing.T) {
	cmd := usageColdCmd()
	cmd.SetArgs([]string{"--fresh-start", "--draft-stdin"})
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "--draft-stdin needs --new-session") {
		t.Errorf("err = %v", err)
	}
}

// The first tab has yet to take its draft when the button is pressed again.
func TestUsageCold_ALaterPressLeavesAnEarlierDraft(t *testing.T) {
	dir, transcript := handoffProject(t, "")
	var argv [][]string
	open := func(s herdr.TabSpec) (string, error) { argv = append(argv, s.Argv); return "t9", nil }
	first := draftStart(t, dir, transcript, "first", open)
	draftStart(t, dir, transcript, "", open) // the first press emptied the box
	wantDrafts(t, dir, "first")
	second := draftStart(t, dir, transcript, "second", open)
	draftStart(t, dir, transcript, "third", refusesTab)
	wantDrafts(t, dir, "first", "second")
	if first.DraftFile == "" || first.DraftFile == second.DraftFile {
		t.Errorf("files = %q and %q, want one for each launch", first.DraftFile, second.DraftFile)
	}
	for i, want := range []string{first.DraftFile, "", second.DraftFile} {
		got, at := "", slices.Index(argv[i], "--handoff-draft")
		if at >= 0 {
			got = argv[i][at+1]
		}
		if got != want {
			t.Errorf("launch %d is told of draft %q, want %q", i, got, want)
		}
	}
}

// runDraft runs `wipnote usage draft` for one file of session handoffSID.
func runDraft(t *testing.T, file string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	cmd := usageDraftCmd()
	cmd.SetOut(&out)
	cmd.SetArgs(append([]string{"--from", handoffSID, "--file", file}, args...))
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestUsageDraft_TakesOnceAndDropsWhenFilled(t *testing.T) {
	dir, transcript := handoffProject(t, "")
	mine := draftStart(t, dir, transcript, "next task", opensTab).DraftFile
	draftStart(t, dir, transcript, "of another tab", opensTab)
	take := func() string {
		var r struct{ Draft string }
		if out := runDraft(t, mine); json.Unmarshal([]byte(out), &r) != nil {
			t.Fatalf("no JSON: %q", out)
		}
		return r.Draft
	}
	if got := take(); got != "next task" {
		t.Fatalf("draft = %q", got)
	}
	if again := take(); again != "" {
		t.Errorf("the draft was given out twice: %q", again)
	}
	runDraft(t, mine, "--unclaimed") // too late: it is claimed
	wantDrafts(t, dir, "next task", "of another tab")
	runDraft(t, mine, "--filled")
	wantDrafts(t, dir, "of another tab")
}

func TestUsageDraft_DropsAnUnclaimedOne(t *testing.T) {
	dir, transcript := handoffProject(t, "")
	mine := draftStart(t, dir, transcript, "next task", opensTab).DraftFile
	runDraft(t, mine, "--unclaimed")
	wantDrafts(t, dir)
}

package session

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// bug-dbcf915b: agy boots with no first prompt, because -i runs it behind the
// folder-trust dialog. The launcher still carries the work item.
func TestBootArgv_AntigravityHasNoFirstPrompt(t *testing.T) {
	info := Info{Name: "w1", Harness: HarnessAntigravity, WorkItem: "feat-5b7d42f2", Flags: []string{"--model", "flash"}}
	got := BootArgv("wipnote", info, "the brief")
	want := []string{"wipnote", "antigravity", "--in-place", "--work-item", "feat-5b7d42f2", "--", "--model", "flash"}
	if !slices.Equal(got, want) {
		t.Fatalf("BootArgv = %q\nwant %q", got, want)
	}
	if got = BootArgv("wipnote", Info{Name: "w1", Harness: HarnessAntigravity}, "the brief"); !slices.Equal(got, want[:3]) {
		t.Fatalf("a brief alone: BootArgv = %q", got)
	}
	info.ResumeSession = "11111111-2222-3333-4444-555555555555"
	if got = BootArgv("wipnote", info, ""); slices.Contains(got, "--work-item") || slices.Contains(got, "-i") {
		t.Fatalf("a resume claims nothing and sends no prompt: %q", got)
	}
}

// The screen below is the agy 1.5.20 trust dialog. It holds Claude's two
// labels too, so the agy entry must win.
func TestTrustDialog_AntigravityScreen(t *testing.T) {
	screen := "Do you trust the contents of this project?\n" +
		"Antigravity CLI requires permission to read, edit, and execute files here.\n" +
		"> Yes, I trust this folder\n  No, exit\n"
	if got := TrustDialog(screen); !strings.HasPrefix(got, HarnessAntigravity) {
		t.Fatalf("TrustDialog = %q, want the antigravity dialog", got)
	}
}

func TestSpawn_AntigravityIsAHarness(t *testing.T) {
	if !ValidHarness(HarnessAntigravity) || ValidHarness("gemini") {
		t.Fatal("antigravity is a spawn harness and gemini is not")
	}
	e := newEnv(t)
	o := e.opts("w1")
	o.Harness, o.Profile = HarnessAntigravity, ""
	s, err := Spawn(context.Background(), e.deps, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Harness != HarnessAntigravity || s.Status != StatusStarting {
		t.Fatalf("%+v", s)
	}
}

func TestHarnessFlags_AntigravityReserved(t *testing.T) {
	for _, f := range []string{"-p", "--print", "-i", "--prompt-interactive", "--conversation", "-c", "--resume"} {
		o := SpawnOptions{Harness: HarnessAntigravity, Extra: []string{f}}
		if err := harnessFlags(context.Background(), &o); !errors.Is(err, ErrBadFlag) {
			t.Fatalf("%s: err = %v", f, err)
		}
	}
	o := SpawnOptions{Harness: HarnessAntigravity, Effort: "high", Extra: []string{"--model", "flash"}}
	if err := harnessFlags(context.Background(), &o); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(o.Flags, "--effort") || !slices.Contains(o.Flags, "flash") {
		t.Fatalf("flags = %q", o.Flags)
	}
}

func TestSpawn_AntigravityRefusesContainer(t *testing.T) {
	e, _, _ := containerEnv(t)
	o := e.containerOpts("w1", HarnessAntigravity)
	o.Profile = ""
	if _, err := Spawn(context.Background(), e.deps, o); err == nil || !strings.Contains(err.Error(), "Antigravity") {
		t.Fatalf("err = %v, want the container refusal", err)
	}
	if recs, _ := e.deps.Ledger.ReadAll(); len(recs) != 0 {
		t.Fatalf("the refusal wrote %d rows", len(recs))
	}
}

func TestHarnessFlags_AntigravityRefusesAProfile(t *testing.T) {
	o := SpawnOptions{Harness: HarnessAntigravity, Profile: ProfileReview}
	if err := harnessFlags(context.Background(), &o); !errors.Is(err, ErrBadSetup) {
		t.Fatalf("review profile: err = %v", err)
	}
}

func agyScreen(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/agy-1.5.20-screen-" + name + ".ansi")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The three screens are hc attach --observe paints of an agy 1.5.20 worker.
func TestParseAntigravityInput_RecordedScreens(t *testing.T) {
	if in := ParseAntigravityInput(agyScreen(t, "idle")); !in.Read || in.Draft() {
		t.Fatalf("the grey placeholder read as a draft: %+v", in)
	}
	if in := ParseAntigravityInput(agyScreen(t, "draft")); !in.Read || !in.Draft() || in.Text != "hi x" {
		t.Fatalf("typed text did not read as a draft: %+v", in)
	}
	survey := agyScreen(t, "survey")
	if !agySurvey(survey) || agySurvey(agyScreen(t, "idle")) {
		t.Fatal("the survey is on the survey screen only")
	}
	if in := ParseAntigravityInput(survey); in.Read {
		t.Fatalf("a screen with no input box read as one: %+v", in)
	}
}

// The echo of a sent prompt starts with ">" too. It sits in the scrollback,
// with output below it, and must not read as the input line.
func TestParseAntigravityInput_IgnoresTheEchoedPrompt(t *testing.T) {
	rule := strings.Repeat("─", 40)
	echo := rule + "\n> First claim your work item\n  ## Worker rules\n\n● Ran (x)\n\n  Replied.\n\n"
	if in := ParseAntigravityInput(echo + " How's the CLI experience so far?\n [1] Good  [0] Skip\n\n? for shortcuts"); in.Read {
		t.Fatalf("the echo read as the input line: %+v", in)
	}
	if in := ParseAntigravityInput(echo + rule + "\n> \n" + rule + "\n? for shortcuts"); !in.Read || in.Draft() {
		t.Fatalf("an empty box below the echo: %+v", in)
	}
}

// surveyPane shows the survey until something types the skip key.
type surveyPane struct {
	*fakeHerdr
	t     *testing.T
	typed []string
}

func (p *surveyPane) PaneReadStyled(context.Context, herdr.PaneID, int) (string, error) {
	if len(p.typed) == 0 {
		return agyScreen(p.t, "survey"), nil
	}
	return agyScreen(p.t, "idle"), nil
}

func (p *surveyPane) SendText(_ context.Context, _ herdr.PaneID, text string) error {
	p.typed = append(p.typed, text)
	return nil
}

func TestReadWorkerInput_SkipsTheAgySurvey(t *testing.T) {
	agySurveySettle = 0
	p := &surveyPane{fakeHerdr: newEnv(t).herdr, t: t}
	in := ReadWorkerInput(context.Background(), p, HarnessAntigravity, "p1")
	if !in.Read || in.Draft() || !slices.Equal(p.typed, []string{"0"}) {
		t.Fatalf("in = %+v, typed %q", in, p.typed)
	}
	// A Claude worker's read types nothing, whatever the screen holds.
	p.typed = nil
	ReadWorkerInput(context.Background(), p, HarnessClaude, "p1")
	if len(p.typed) != 0 {
		t.Fatalf("a Claude read typed %q", p.typed)
	}
}

// agy runs its first prompt behind the trust dialog, so a bound worker can
// still sit at the dialog. The state is blocked until the dialog leaves the
// end of the screen.
func TestList_BoundAgyWorkerAtTheTrustDialogIsBlocked(t *testing.T) {
	e := newEnv(t)
	o := e.opts("w1")
	o.Harness, o.Profile = HarnessAntigravity, ""
	s, err := Spawn(context.Background(), e.deps, o)
	if err != nil {
		t.Fatal(err)
	}
	e.event(s.Run, "sid-1", runstore.KindSessionStart)
	e.event(s.Run, "sid-1", runstore.KindPrompt)
	dialog := "Do you trust the contents of this project?\n\n" +
		"Antigravity CLI requires permission to read, edit, and execute files here.\n\n" +
		"> Yes, I trust this folder\n  No, exit\n\n  enter Confirm\n"
	e.herdr.pane(PaneOf(s)).screen = dialog
	rows, _ := List(context.Background(), e.deps, false)
	if rows[0].State != StateBlocked || !strings.Contains(rows[0].Detail, "antigravity folder-trust dialog") {
		t.Fatalf("row %+v, want blocked at the agy dialog", rows[0])
	}
	e.herdr.pane(PaneOf(s)).screen = dialog + strings.Repeat("● Ran (x)\n", 15)
	if rows, _ = List(context.Background(), e.deps, false); rows[0].State != StateWorking {
		t.Fatalf("an answered dialog in scrollback: row %+v, want working", rows[0])
	}
}

// stop at the trust dialog names the dialog, types nothing, leaves the pane
// and keeps the run open, so a later stop can still close it.
func TestStop_AgyWorkerAtTheTrustDialogStaysOpen(t *testing.T) {
	e := newEnv(t)
	o := e.opts("w1")
	o.Harness, o.Profile = HarnessAntigravity, ""
	s, err := Spawn(context.Background(), e.deps, o)
	if err != nil {
		t.Fatal(err)
	}
	e.event(s.Run, "sid-1", runstore.KindSessionStart)
	e.herdr.pane(PaneOf(s)).screen = "Antigravity CLI requires permission to read, edit, and execute files here.\n" +
		"> Yes, I trust this folder\n  No, exit\n"
	res, err := Stop(context.Background(), e.deps, "w1", StopOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.PaneClosed || !strings.Contains(res.Why, "antigravity folder-trust dialog") || res.Ended != "" {
		t.Fatalf("%+v", res)
	}
	if hasCall(e.herdr.Calls(), "send-text") || hasCall(e.herdr.Calls(), "send-keys") {
		t.Fatalf("stop typed at the dialog: %v", e.herdr.Calls())
	}
	if r := e.row(s.Run); !r.IsOpen() {
		t.Fatalf("the run was closed: %+v", r)
	}
}

// latePane shows a bare screen first, then the survey: agy draws the survey
// a moment after the turn ends.
type latePane struct {
	*surveyPane
	reads int
}

func (p *latePane) PaneReadStyled(ctx context.Context, pane herdr.PaneID, n int) (string, error) {
	if p.reads++; p.reads == 1 {
		return "  Replied.\n\n? for shortcuts", nil
	}
	return p.surveyPane.PaneReadStyled(ctx, pane, n)
}

func TestReadWorkerInput_LooksAgainWhenTheBoxIsMissing(t *testing.T) {
	old := agySurveySettle
	agySurveySettle = 0
	t.Cleanup(func() { agySurveySettle = old })
	p := &latePane{surveyPane: &surveyPane{fakeHerdr: newEnv(t).herdr, t: t}}
	in := ReadWorkerInput(context.Background(), p, HarnessAntigravity, "p1")
	if !in.Read || in.Draft() || !slices.Equal(p.typed, []string{"0"}) {
		t.Fatalf("in = %+v, typed %q", in, p.typed)
	}
}

const agyDialogScreen = "Antigravity CLI requires permission to read, edit, and execute files here.\n" +
	"> Yes, I trust this folder\n  No, exit\n"

// agyHeld spawns an agy worker. The fake panics on a Prompt, so the spawn
// itself proves that nothing was typed.
func agyHeld(t *testing.T) (*env, Spawned) {
	t.Helper()
	e := newEnv(t)
	o := e.opts("w1")
	o.Harness, o.Profile = HarnessAntigravity, ""
	s, err := Spawn(context.Background(), e.deps, o)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.Warning, "the brief is held") {
		t.Fatalf("spawn did not say the brief is held: %+v", s)
	}
	return e, s
}

// bug-dbcf915b: at the trust dialog the brief stays in the inbox and wait
// reports blocked. Nothing is typed.
func TestWait_AgyBriefIsHeldAtTheTrustDialog(t *testing.T) {
	e, s := agyHeld(t)
	e.herdr.pane(PaneOf(s)).screen = agyDialogScreen
	if res := e.wait("w1", time.Second); res.Outcome != OutcomeBlocked {
		t.Fatalf("wait = %+v", res)
	}
	if hasCall(e.herdr.Calls(), "prompt") || hasCall(e.herdr.Calls(), "send-text") || hasCall(e.herdr.Calls(), "send-keys") {
		t.Fatalf("typed at the dialog: %v", e.herdr.Calls())
	}
}

// Once agy shows its empty input box, a wait types the brief with its
// preamble, once, and marks the task hinted.
func TestWait_AgyBriefIsTypedAtTheInputBox(t *testing.T) {
	e, s := agyHeld(t)
	p := e.herdr.pane(PaneOf(s))
	p.screen, p.styled = "? for shortcuts\n", agyScreen(t, "idle")
	e.herdr.prompts = true
	if res := e.wait("w1", 60*time.Millisecond); res.Outcome != OutcomeTimeout {
		t.Fatalf("wait = %+v", res)
	}
	var typed []string
	for _, c := range e.herdr.Calls() {
		if strings.HasPrefix(c, "prompt ") {
			typed = append(typed, c)
		}
	}
	if len(typed) != 1 || !strings.Contains(typed[0], "wipnote delegate reply --task "+e.task("w1")) || !strings.Contains(typed[0], "Do the thing.") {
		t.Fatalf("typed %q", typed)
	}
	if tk, ok := newestTask(e.deps.Store, "w1", s.Run); !ok || !tk.msg.Hinted {
		t.Fatalf("the brief task is not marked hinted: %+v", tk.msg)
	}
}

// A draft on the input line holds the brief: a person's text is never
// typed over.
func TestWait_AgyBriefWaitsForAnEmptyInputBox(t *testing.T) {
	e, s := agyHeld(t)
	p := e.herdr.pane(PaneOf(s))
	p.screen, p.styled = "? for shortcuts\n", agyScreen(t, "draft")
	if res := e.wait("w1", 40*time.Millisecond); res.Outcome != OutcomeTimeout {
		t.Fatalf("wait = %+v", res)
	}
}

// bug-dbcf915b: boot trusts the worker's folder for the session with
// --settings, and a caller cannot pass a second --settings.
func TestBootArgv_AntigravityTrustsItsFolderForTheSession(t *testing.T) {
	info := Info{Name: "w1", Harness: HarnessAntigravity, Cwd: "/work/my \"dir\"", Flags: []string{"--model", "flash"}}
	got := BootArgv("wipnote", info, "the brief")
	want := []string{"wipnote", "antigravity", "--in-place", "--", "--settings", `{"trustedWorkspaces":["/work/my \"dir\""]}`, "--model", "flash"}
	if !slices.Equal(got, want) {
		t.Fatalf("BootArgv = %q\nwant %q", got, want)
	}
	if got = BootArgv("wipnote", Info{Name: "w1", Harness: HarnessClaude, Cwd: "/work"}, ""); slices.Contains(got, "--settings") {
		t.Fatalf("a Claude worker got --settings: %q", got)
	}
	e := newEnv(t)
	o := e.opts("w1")
	o.Harness, o.Profile, o.Extra = HarnessAntigravity, "", []string{"--settings", "{}"}
	if _, err := Spawn(context.Background(), e.deps, o); err == nil || !strings.Contains(err.Error(), "--settings") {
		t.Fatalf("a caller's --settings: err = %v", err)
	}
}

// Spawn seeds agy trust for the caller's folder before the boot line, and a
// failed seed is a warning, never a refusal.
func TestSpawn_AntigravitySeedsTrustBeforeBoot(t *testing.T) {
	e := newEnv(t)
	var seeded []string
	e.deps.PreseedAgyTrust = func(dir string) error {
		if hasCall(e.herdr.Calls(), "run") {
			t.Error("the seed ran after the boot line")
		}
		seeded = append(seeded, dir)
		return nil
	}
	e.deps.PreseedTrust = func(string) error { t.Error("the Claude seed ran for an agy worker"); return nil }
	o := e.opts("w1")
	o.Harness, o.Profile = HarnessAntigravity, ""
	if _, err := Spawn(context.Background(), e.deps, o); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seeded, []string{e.dir}) {
		t.Fatalf("seeded %q, want %q", seeded, e.dir)
	}
	e.deps.PreseedAgyTrust = func(string) error { return errors.New("settings.json is not a JSON object") }
	o = e.opts("w2")
	o.Harness, o.Profile = HarnessAntigravity, ""
	s, err := Spawn(context.Background(), e.deps, o)
	if err != nil || !strings.Contains(s.Warning, "workspace trust was not pre-seeded") {
		t.Fatalf("spawn = %+v, %v", s, err)
	}
}

// A resumed agy worker has no first prompt, and agy binds at its first prompt
// hook, so the run stays unbound. send must still reach it at its empty input
// box, or a resumed agy worker can never take a task (bug-9fc6f136).
func TestSend_ResumedAgyWorkerAtTheInputBox(t *testing.T) {
	e := newEnv(t)
	e.herdr.exitOnEnter = true
	e.herdr.prompts = true
	o := e.opts("w1")
	o.Harness, o.Profile = HarnessAntigravity, ""
	s, err := Spawn(context.Background(), e.deps, o)
	if err != nil {
		t.Fatal(err)
	}
	e.event(s.Run, "conv-1", "session_start")
	e.herdr.setRunning(PaneOf(s), herdr.Proc{PID: 4242, Name: "agy"})
	p := e.herdr.pane(PaneOf(s))
	p.screen, p.styled = "? for shortcuts\n", agyScreen(t, "idle")
	if res := stop(t, e, "w1"); !res.PaneClosed {
		t.Fatalf("stop: %+v", res)
	}
	ro := e.resumeOpts("w2")
	ro.Brief = "" // an agy resume takes no brief
	r, _ := resume(t, e, ro, "w1")
	p = e.herdr.pane(PaneOf(r))
	e.herdr.setRunning(PaneOf(r), herdr.Proc{PID: 4243, Name: "agy"})

	// At the trust dialog, with a draft, or with no box read, send refuses.
	p.screen = agyDialogScreen
	if _, err := Send(context.Background(), e.deps, "w2", "Next."); err == nil {
		t.Fatal("send typed at the trust dialog")
	}
	p.screen, p.styled = "? for shortcuts\n", agyScreen(t, "draft")
	if _, err := Send(context.Background(), e.deps, "w2", "Next."); err == nil {
		t.Fatal("send typed over a draft")
	}
	p.styled = agyScreen(t, "idle")
	sent, err := Send(context.Background(), e.deps, "w2", "Next.")
	if err != nil || !sent.Hinted || sent.Turn != 1 {
		t.Fatalf("send = %+v, %v", sent, err)
	}
}

// A fresh agy worker that is not bound still refuses a send: its held brief
// is its first prompt (bug-9fc6f136).
func TestSend_FreshUnboundAgyWorkerRefuses(t *testing.T) {
	e := newEnv(t)
	o := e.opts("w3")
	o.Harness, o.Profile = HarnessAntigravity, ""
	f, err := Spawn(context.Background(), e.deps, o)
	if err != nil {
		t.Fatal(err)
	}
	fp := e.herdr.pane(PaneOf(f))
	fp.screen, fp.styled = "? for shortcuts\n", agyScreen(t, "draft")
	if _, err := Send(context.Background(), e.deps, "w3", "Next."); !errors.Is(err, ErrNotAccepting) && !errors.Is(err, ErrDraft) {
		t.Fatalf("send to an unbound fresh worker = %v", err)
	}
}

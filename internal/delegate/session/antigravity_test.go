package session

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// feat-5b7d42f2: agy takes its first prompt only with -i, and the launcher
// carries the work item so the first prompt hook can claim it.
func TestBootArgv_AntigravityBriefAndWorkItem(t *testing.T) {
	info := Info{Name: "w1", Harness: HarnessAntigravity, WorkItem: "feat-5b7d42f2", Flags: []string{"--model", "flash"}}
	got := BootArgv("wipnote", info, "the brief")
	want := []string{"wipnote", "antigravity", "--in-place", "--work-item", "feat-5b7d42f2", "--", "-i", "the brief", "--model", "flash"}
	if !slices.Equal(got, want) {
		t.Fatalf("BootArgv = %q\nwant %q", got, want)
	}
	if got = BootArgv("wipnote", Info{Name: "w1", Harness: HarnessAntigravity}, ""); !slices.Equal(got, want[:3]) {
		t.Fatalf("no brief and no item: BootArgv = %q", got)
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

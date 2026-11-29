package session

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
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

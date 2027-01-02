package claimledger

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
)

func sessionsOn(t *testing.T, s *Store, item string) []string {
	t.Helper()
	var out []string
	for _, e := range activeRows(t, s) {
		if e.WorkItemID == item {
			out = append(out, e.SessionID)
		}
	}
	slices.Sort(out)
	return out
}

// start opens item for session with the rules of an ordinary start.
func start(t *testing.T, s *Store, session string, p ...Sharing) Episode {
	t.Helper()
	e, _, err := s.Open(session, Episode{WorkItemID: "item", SessionID: session, AgentID: "root"}, p...)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func fold(t *testing.T, s *Store, run string, p Sharing) {
	t.Helper()
	if _, _, err := s.FoldProposals(run, p); err != nil {
		t.Fatal(err)
	}
}

// A worker sees its own claim as pending, and a repeated start writes nothing.
func TestWorkerSeesItsPendingClaim(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	inWorker(t, func() {
		first := start(t, s, "w")
		for range 4 {
			if e, wrote, err := s.Open("w", Episode{WorkItemID: "item", SessionID: "w", AgentID: "root"}); err != nil || wrote || e.ID != first.ID {
				t.Fatalf("repeated start: wrote=%v %v %v", wrote, e, err)
			}
		}
		rows, _ := readRows(s.ShardPath("w"))
		if len(rows) != 1 {
			t.Errorf("%d audit rows, want 1", len(rows))
		}
		rows = activeRows(t, s)
		i := slices.IndexFunc(rows, func(e Episode) bool { return e.SessionID == "w" })
		if i < 0 || !rows[i].Pending {
			t.Fatalf("own claim not visible as pending: %+v", rows)
		}
		if owner := OpenOwners(rows)["item"]; owner != "" {
			t.Errorf("a pending claim decided the owner: %q", owner)
		}
	})
	if got := sessionsOn(t, s, "item"); got != nil {
		t.Fatalf("host sees an unfolded claim: %v", got)
	}
	fold(t, s, run, Sharing{})
	inWorker(t, func() {
		rows := activeRows(t, s)
		if OpenOwners(rows)["item"] != "w" || slices.ContainsFunc(rows, func(e Episode) bool { return e.Pending }) {
			t.Fatalf("accepted claim still pending: %+v", rows)
		}
		if _, err := s.Close("w", "w", "root", "item", OutcomeReleased, time.Now()); err != nil {
			t.Fatal(err)
		}
		if got := sessionsOn(t, s, "item"); got != nil {
			t.Fatalf("worker still sees the claim it gave up: %v", got)
		}
	})
}

// The worker and its family both hold the item when the worker completes it.
func TestProposalRebasesAfterHostWrite(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	family := Sharing{Delegates: map[string]bool{"host": true, "w": true}}
	inWorker(t, func() { start(t, s, "w") })
	fold(t, s, run, family)
	start(t, s, "host", family)
	inWorker(t, func() {
		if _, err := s.CloseWorkItem("item", OutcomeCompleted, time.Now(), time.Time{}); err != nil {
			t.Fatal(err)
		}
	})
	fold(t, s, run, family)
	if got := sessionsOn(t, s, "item"); got != nil {
		t.Fatalf("completed item still held by %v", got)
	}
}

// Nothing new to fold is never stale, whatever other runs folded since.
func TestAppliedProposalStaysApplied(t *testing.T) {
	dir, runA, _ := claimProject(t)
	s := NewStore(dir)
	family := Sharing{Delegates: map[string]bool{"a": true, "b": true}}
	runB := filepath.Join(filepath.Dir(runA), "dlg-bbbbbbbbbbbb")
	if err := os.MkdirAll(runB, 0o700); err != nil {
		t.Fatal(err)
	}
	inWorker(t, func() { start(t, s, "a") })
	fold(t, s, runA, family)
	inWorker(t, func() {
		t.Setenv(containerwrite.RunEnv, filepath.Base(runB))
		start(t, s, "b", family)
	})
	for _, run := range []string{runB, runA, runB, runA} {
		fold(t, s, run, family)
	}
	if got := sessionsOn(t, s, "item"); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatal(got)
	}
}

// A refused proposal names its reason to the host and to the worker. The
// worker then proposes again from the version the host is at.
func TestRefusedProposalReportedThenProposedAgain(t *testing.T) {
	for _, kind := range []string{"stale", "sharing"} {
		t.Run(kind, func(t *testing.T) {
			dir, run, _ := claimProject(t)
			s := NewStore(dir)
			if kind == "sharing" {
				start(t, s, "stranger")
			}
			inWorker(t, func() { start(t, s, "w", Sharing{Forced: true}) })
			if kind == "stale" {
				start(t, s, "stranger")
			}
			before, _ := os.ReadFile(holderPath(s.dir, "item"))
			for range 2 {
				_, _, err := s.FoldProposals(run, Sharing{})
				var r *Refusal
				if !errors.As(err, &r) || r.Item != "item" || !strings.Contains(r.Reason, kind) || !OnlyRefusals(err) {
					t.Fatalf("refusal not reported: %v", err)
				}
			}
			if after, _ := os.ReadFile(holderPath(s.dir, "item")); string(after) != string(before) {
				t.Error("a refusal changed the host holder")
			}
			inWorker(t, func() {
				if r := s.Refused(); len(r) != 1 || r[0].Item != "item" || !strings.Contains(r[0].Reason, kind) {
					t.Fatalf("worker not told: %v", r)
				}
				if got := sessionsOn(t, s, "item"); !slices.Equal(got, []string{"stranger"}) {
					t.Fatalf("worker still counts a refused claim: %v", got)
				}
				if _, _, err := s.Open("w", Episode{WorkItemID: "item", SessionID: "w", AgentID: "root"}); !errors.Is(err, ErrHeld) {
					t.Fatalf("start beside a stranger: %v", err)
				}
			})
			if _, err := s.CloseAllForSession("stranger", "", OutcomeReleased, time.Now()); err != nil {
				t.Fatal(err)
			}
			inWorker(t, func() {
				start(t, s, "w")
				if r := s.Refused(); r != nil {
					t.Fatalf("new proposal still reported refused: %v", r)
				}
			})
			fold(t, s, run, Sharing{})
			if got := sessionsOn(t, s, "item"); !slices.Equal(got, []string{"w"}) {
				t.Fatalf("new proposal not applied: %v", got)
			}
		})
	}
}

// An unfolded start whose host version moved is renewed at the new version.
func TestRepeatedStartRefreshesStaleVersion(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	inWorker(t, func() { start(t, s, "w") })
	start(t, s, "host")
	if _, err := s.CloseAllForSession("host", "", OutcomeReleased, time.Now()); err != nil {
		t.Fatal(err)
	}
	inWorker(t, func() { start(t, s, "w") })
	fold(t, s, run, Sharing{})
	if got := sessionsOn(t, s, "item"); !slices.Equal(got, []string{"w"}) {
		t.Fatal(got)
	}
}

// The host can fold one proposal while the worker replaces it. The
// replacement repeats the folded one, so it is not stale.
func TestProposalReplacedDuringFold(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	own := holderPath(filepath.Join(run, DirName), "item")
	inWorker(t, func() { start(t, s, "w") })
	first, _ := os.ReadFile(own)
	inWorker(t, func() {
		if _, err := s.Close("w", "w", "root", "item", OutcomeCompleted, time.Now()); err != nil {
			t.Fatal(err)
		}
	})
	second, _ := os.ReadFile(own)
	for _, data := range [][]byte{first, second} {
		if err := os.WriteFile(own, data, 0o600); err != nil {
			t.Fatal(err)
		}
		fold(t, s, run, Sharing{})
	}
	if got := sessionsOn(t, s, "item"); got != nil {
		t.Fatalf("lost the release: %v", got)
	}
}

// A claim the host ended stays ended: a later worker write neither revives it
// nor moves its end.
func TestHostEndSurvivesWorkerRebase(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	var e Episode
	inWorker(t, func() { e = start(t, s, "w") })
	fold(t, s, run, Sharing{})
	closed, err := s.Close("w", "w", "root", "item", OutcomeExpired, e.StartedAt.Add(time.Nanosecond))
	if err != nil {
		t.Fatal(err)
	}
	start(t, s, "next")
	inWorker(t, func() {
		if _, err := s.CloseAllForSession("w", "w", OutcomeAbandoned, time.Now()); err != nil {
			t.Fatal(err)
		}
	})
	fold(t, s, run, Sharing{})
	rows, err := s.ReadShard("w")
	if err != nil || len(rows) != 1 || rows[0].Outcome != OutcomeExpired || !rows[0].EndedAt.Equal(closed.EndedAt) {
		t.Fatal(rows, err)
	}
	if got := sessionsOn(t, s, "item"); !slices.Equal(got, []string{"next"}) {
		t.Fatal(got)
	}
}

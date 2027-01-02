package container

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// rebaseProject has one host session, the workers wa and wb of its family and
// a run folder for each worker.
type rebaseProject struct {
	t          *testing.T
	dir        string
	runA, runB string
	s          *claimledger.Store
	family     claimledger.Sharing
}

func newRebaseProject(t *testing.T) *rebaseProject {
	t.Helper()
	dir, a := foldProject(t)
	p := &rebaseProject{t: t, dir: dir, runA: a, runB: filepath.Join(filepath.Dir(a), "dlg-bbbbbbbbbbbb"), s: claimledger.NewStore(dir)}
	if err := os.MkdirAll(p.runB, 0o700); err != nil {
		t.Fatal(err)
	}
	p.family.Families = map[string]string{"wa": "host", "wb": "host", "host2": "host"}
	for sid := range p.family.Families {
		if err := agent.RegisterSessionFamily(filepath.Dir(dir), sid, "host"); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(containerwrite.PlaceEnv, "")
	return p
}

// in runs fn as the container worker of run.
func (p *rebaseProject) in(run string, fn func()) {
	p.t.Helper()
	p.t.Setenv(containerwrite.RunEnv, filepath.Base(run))
	p.t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	defer p.t.Setenv(containerwrite.PlaceEnv, "")
	fn()
}

func (p *rebaseProject) open(sid string, sharing ...claimledger.Sharing) claimledger.Episode {
	p.t.Helper()
	e, _, err := p.s.Open(sid, claimledger.Episode{SessionID: sid, AgentID: "root", WorkItemID: "item"}, sharing...)
	if err != nil {
		p.t.Fatal(err)
	}
	return e
}

func (p *rebaseProject) release(sid string) {
	p.t.Helper()
	if _, err := p.s.CloseAllForSession(sid, sid, claimledger.OutcomeReleased, time.Now()); err != nil {
		p.t.Fatal(err)
	}
}

func (p *rebaseProject) complete() {
	p.t.Helper()
	if _, err := p.s.CloseWorkItem("item", claimledger.OutcomeCompleted, time.Now(), time.Time{}); err != nil {
		p.t.Fatal(err)
	}
}

func (p *rebaseProject) fold(run string) {
	p.t.Helper()
	if _, err := Fold(p.dir, run); err != nil {
		p.t.Errorf("fold %s: %v", filepath.Base(run), err)
	}
}

func (p *rebaseProject) wantOwners(want ...string) {
	p.t.Helper()
	rows, err := p.s.ReadActiveShards()
	var got []string
	for _, e := range rows {
		got = append(got, e.SessionID)
	}
	slices.Sort(got)
	if err != nil || !slices.Equal(got, want) {
		p.t.Errorf("owners %v, %v; want %v", got, err, want)
	}
}

// wantHistory checks the one ended episode the host holds for sid.
func (p *rebaseProject) wantHistory(sid string, want claimledger.Outcome) {
	p.t.Helper()
	all, err := p.s.ReadAll()
	rows := slices.DeleteFunc(all, func(e claimledger.Episode) bool { return e.SessionID != sid })
	if err != nil || len(rows) != 1 || rows[0].Outcome != want {
		p.t.Errorf("history of %s: %+v, %v; want one %s episode", sid, rows, err, want)
	}
}

func (p *rebaseProject) runs() *runstore.Store {
	p.t.Helper()
	s, err := runstore.New(filepath.Dir(p.dir))
	if err != nil {
		p.t.Fatal(err)
	}
	return s
}

func (p *rebaseProject) finish(run string) {
	p.t.Helper()
	rf, err := p.runs().Run(filepath.Base(run))
	if err == nil {
		err = rf.Finish(0, time.Now().Add(-8*24*time.Hour))
	}
	if err != nil {
		p.t.Fatal(err)
	}
}

// swept runs the sweep alone, and reports whether it deleted run.
func (p *rebaseProject) swept(run string) bool {
	p.t.Helper()
	removed, err := p.runs().SweepExcept(time.Now(), runstore.DefaultSweepAge, Unfolded)
	if err != nil {
		p.t.Fatal(err)
	}
	return slices.Contains(removed, filepath.Base(run))
}

// later moves the fold's clock past the mtime slack.
func (p *rebaseProject) later() {
	clock := time.Now().Add(time.Hour)
	foldNow = func() time.Time { return clock }
	p.t.Cleanup(func() { foldNow = time.Now })
}

// Two workers of one caller finish one item. Folding the first moves the
// version that the second one's last proposal names.
func TestFoldBothFinishedSiblings(t *testing.T) {
	p := newRebaseProject(t)
	p.open("host")
	for run, sid := range map[string]string{p.runA: "wa", p.runB: "wb"} {
		p.in(run, func() { p.open(sid, p.family); p.release(sid) })
		p.finish(run)
	}
	p.later()
	p.fold(p.runA)
	p.fold(p.runB)
	if !p.swept(p.runB) {
		t.Error("a folded run was kept")
	}
	p.wantHistory("wa", claimledger.OutcomeReleased)
	p.wantHistory("wb", claimledger.OutcomeReleased)
	p.wantOwners("host")
}

// The completion ends the sibling's claim too: it began before the completion.
func TestFoldCompletionAfterSibling(t *testing.T) {
	p := newRebaseProject(t)
	p.open("host")
	p.in(p.runA, func() { p.open("wa", p.family) })
	p.in(p.runB, func() { p.open("wb", p.family); p.complete() })
	p.fold(p.runA)
	p.fold(p.runB)
	p.wantOwners()
	p.wantHistory("wb", claimledger.OutcomeCompleted)
}

func TestFoldAfterHostSwitch(t *testing.T) {
	p := newRebaseProject(t)
	h := p.open("host")
	p.in(p.runA, func() { p.open("wa", p.family); p.release("wa") })
	p.open("host2", claimledger.Sharing{Transfer: h.ID})
	p.fold(p.runA)
	p.wantOwners("host2")
	p.wantHistory("wa", claimledger.OutcomeReleased)
}

// The last proposal is refused and its worker ends with the claim still open.
// No sweep deletes the folder before the host holds that claim's history.
func TestSweepAfterRefusedLastProposal(t *testing.T) {
	for _, kind := range []string{"stale", "sharing"} {
		t.Run(kind, func(t *testing.T) {
			p := newRebaseProject(t)
			if kind == "sharing" {
				p.open("stranger")
			}
			p.in(p.runA, func() { p.open("w", claimledger.Sharing{Forced: true}) })
			if kind == "stale" {
				p.open("stranger")
			}
			p.later()
			if _, err := Fold(p.dir, p.runA); err == nil || !claimledger.OnlyRefusals(err) {
				t.Fatalf("not refused: %v", err)
			}
			p.finish(p.runA)
			if p.swept(p.runA) {
				t.Fatal("the sweep deleted an unrecorded proposal")
			}
			if n, err := FoldPending(p.dir); n != 1 || err == nil || !strings.Contains(err.Error(), "history") {
				t.Errorf("host did not say it kept the history: %d, %v", n, err)
			}
			p.wantOwners("stranger")
			if !p.swept(p.runA) {
				t.Error("a settled folder was kept")
			}
			p.wantHistory("w", claimledger.OutcomeExpired)
			p.wantOwners("stranger")
		})
	}
}

// A refused start never holds back the same worker's ended claims.
func TestRefusedStartKeepsEndedClaims(t *testing.T) {
	p := newRebaseProject(t)
	p.in(p.runA, func() { p.open("w"); p.release("w"); p.open("w") })
	p.open("stranger")
	if _, err := Fold(p.dir, p.runA); err == nil {
		t.Error("start beside a stranger not refused")
	}
	p.wantHistory("w", claimledger.OutcomeReleased)
	p.wantOwners("stranger")
}

// Folding one working sibling does not stop the other one.
func TestFoldBothWorkingSiblings(t *testing.T) {
	p := newRebaseProject(t)
	p.open("host")
	p.in(p.runA, func() { p.open("wa", p.family) })
	p.in(p.runB, func() { p.open("wb", p.family) })
	p.fold(p.runA)
	p.fold(p.runB)
	p.wantOwners("host", "wa", "wb")
}

// A session resumed in a new run folder holds its item once, whichever folder
// the host folds last.
func TestResumedRunHoldsItemOnce(t *testing.T) {
	for _, newestFirst := range []bool{false, true} {
		p := newRebaseProject(t)
		p.in(p.runA, func() { p.open("wa") })
		if !newestFirst {
			p.fold(p.runA)
		}
		p.in(p.runB, func() { p.open("wa") })
		p.fold(p.runB)
		if newestFirst {
			p.fold(p.runA)
		}
		p.wantOwners("wa")
		p.in(p.runB, func() { p.release("wa") })
		p.fold(p.runB)
		p.wantOwners()
	}
}

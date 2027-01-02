package session

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// A close ends the run, then the worker's claims. A resume of the same session
// that lands between the two must not lose its claim to that close
// (bug-d0c4cc4e).

// watchNames replaces the names lock with one that also reports a caller that
// found it held, so a test can wait for "blocked" without a sleep.
func watchNames(t *testing.T) (blocked chan struct{}) {
	t.Helper()
	blocked = make(chan struct{}, 8)
	var mu sync.Mutex
	real := lockNames
	lockNames = func(s *runstore.Store) func() {
		if !mu.TryLock() {
			blocked <- struct{}{}
			mu.Lock()
		}
		release := real(s)
		return func() { release(); mu.Unlock() }
	}
	t.Cleanup(func() { lockNames = real })
	return blocked
}

// resumeBeforeClaimsClose starts a resume of w1 as w2 when the first claim
// close is about to run, which is after the run's row closed. The close goes on
// once the resume either finished and claimed the item, or is held at the names
// lock. The returned channel closes when the resumed worker has claimed.
func resumeBeforeClaimsClose(t *testing.T, e *env, claims *claimledger.Store, sid, item string) <-chan struct{} {
	t.Helper()
	blocked, done := watchNames(t), make(chan struct{})
	var started atomic.Bool
	closeClaims := e.deps.CloseClaims
	d, o := e.deps, e.resumeOpts("w2")
	o.Brief = ""
	e.deps.CloseClaims = func(s string, outcome claimledger.Outcome) {
		if started.CompareAndSwap(false, true) {
			go func() {
				defer close(done)
				if _, err := Resume(context.Background(), d, o, "w1"); err != nil {
					t.Errorf("resume: %v", err)
					return
				}
				// The resumed worker's `start`: it reuses an episode still open.
				if _, _, err := claims.Open(sid, claimledger.Episode{WorkItemID: item, SessionID: sid,
					RootSessionID: sid, AgentID: "__root__"}, claimledger.Sharing{Delegates: map[string]bool{"sess-caller": true}}); err != nil {
					t.Errorf("resumed claim: %v", err)
				}
			}()
			select {
			case <-done:
			case <-blocked:
			}
		}
		closeClaims(s, outcome)
	}
	return done
}

// splitEpisodes returns sid's episodes: all, the open ones and the ended ones.
func splitEpisodes(t *testing.T, claims *claimledger.Store, sid string) (all, open, ended []claimledger.Episode) {
	t.Helper()
	all, err := claims.ReadShard(sid)
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range all {
		if ep.IsOpen() {
			open = append(open, ep)
		} else {
			ended = append(ended, ep)
		}
	}
	return all, open, ended
}

// wipnote:size-ok: one table of the closing paths and the one check they share
func TestResumeDuringClose_KeepsResumedClaim(t *testing.T) {
	const sid, item = "sid-w1", "feat-0a1b2c3d"
	stopIt := func(t *testing.T, e *env, _ Spawned) { stop(t, e, "w1") }
	cases := map[string]struct {
		lose    func(e *env, s Spawned) // what the worker looks like at the close
		close   func(t *testing.T, e *env, s Spawned)
		reason  string
		outcome claimledger.Outcome
	}{
		"clean stop": {func(*env, Spawned) {}, stopIt, delegationledger.EndStop, claimledger.OutcomeAbandoned},
		"stop of an exited harness": {func(e *env, s Spawned) { e.herdr.setRunning(PaneOf(s)) },
			stopIt, delegationledger.EndGone, claimledger.OutcomeExpired},
		"stop of a gone pane": {func(e *env, s Spawned) { _ = e.herdr.Close(context.Background(), PaneOf(s)) },
			stopIt, delegationledger.EndGone, claimledger.OutcomeExpired},
		"stop of a reused pane": {func(e *env, s Spawned) { e.herdr.pane(PaneOf(s)).terminal = "term-someone-else" },
			stopIt, delegationledger.EndGone, claimledger.OutcomeExpired},
		"list of a gone pane": {func(e *env, s Spawned) { _ = e.herdr.Close(context.Background(), PaneOf(s)) },
			func(t *testing.T, e *env, _ Spawned) {
				if _, err := List(context.Background(), e.deps, false); err != nil {
					t.Error(err)
				}
			}, delegationledger.EndGone, claimledger.OutcomeExpired},
	}
	for name, c := range cases {
		for _, held := range []bool{true, false} {
			sub := name + ", claim still open"
			if !held {
				sub = name + ", claim released before"
			}
			t.Run(sub, func(t *testing.T) {
				e := newEnv(t)
				claims := withClaims(e)
				s := agyWorker(t, e, claims, "w1", sid)
				if !held {
					if _, err := claims.CloseAllForSession(sid, sid, claimledger.OutcomeReleased, e.deps.now()); err != nil {
						t.Fatal(err)
					}
				}
				claim(t, claims, "sess-caller", item)
				c.lose(e, s)
				done := resumeBeforeClaimsClose(t, e, claims, sid, item)
				c.close(t, e, s)
				<-done

				if r := e.row(s.Run); r.IsOpen() || r.EndReason != c.reason {
					t.Errorf("old run %+v, want closed as %s", r, c.reason)
				}
				eps, open, ended := splitEpisodes(t, claims, sid)
				if len(open) != 1 {
					t.Errorf("the close took the resumed worker's claim: episodes %+v", eps)
				}
				want := c.outcome
				if !held {
					want = claimledger.OutcomeReleased
				}
				if len(ended) != 1 || ended[0].Outcome != want {
					t.Errorf("stopped worker's episodes %+v, want one closed as %s", ended, want)
				}
				if !episodeOf(t, claims, "sess-caller", item).IsOpen() {
					t.Error("the close ended the caller's claim")
				}
			})
		}
	}
}

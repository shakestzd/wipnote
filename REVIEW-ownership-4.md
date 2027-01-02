# Fourth review: claim ownership

Reviewed commit `73dcedc70` on `delegate/claims-tasks-workers-and-watches-move`, in the context of `ed44fa98f`.
"Before" below means `ed44fa98f`. Nothing on the reviewed branch was changed.

## Verdict: request changes

The host side holds. In the corrected loop run, no reader saw zero or two owners. Every kill point recovered, and two processes migrated a legacy store correctly.

The container side does not. This commit introduced two regressions there, and the report it promises for a stale proposal never reaches anyone.

**Fix before merge**

1. A container worker that starts its item is then denied every file write (D1, regression).
2. One stale claim proposal stops that run's gate results from ever reaching the host (D2, regression).
3. A stale proposal can never become current again (D3), and every production caller discards the error (D4).

**Fix soon:** D5 to D8.

## The five edges

| # | Edge | Result |
|---|---|---|
| 1 | End of a switch | **Closed** for the successor. One older gap remains on the source side (D7) |
| 2 | Projections | **Closed** on the host. The worker's view of its own claim broke (D1) |
| 3 | Containers | **Not closed.** Stale proposals are refused, but the report is discarded and the worker cannot recover (D2, D3, D4) |
| 4 | Fold and transfer | **Closed** |
| 5 | Notices | **Closed** for workers that have a task. Two small gaps (D9) |

### 1. End of a switch: closed for the successor

Code: `WithVerifiedItems` (`core/claimledger/resume.go:54`) keeps the item locks while `ownershipSwitch.finish` (`core/hooks/ownership.go`) validates, writes the brief, validates again and appends the receipt.
Existing tests: `TestReviewDuringBrief`, `TestChangedHolderBlocksReceipt`.

I ended the successor at seven steps:

| Successor ends at | End finished first | Offer consumed | Owners after both finish |
|---|---|---|---|
| intent, state | yes | yes | `fresh` |
| holder, open, release, brief, consumed | no, it waited for the lock | yes | none |

- In the second row the receipt is written while `fresh` is the owner. The session end then releases the claim. That is an ordinary end after a completed switch, so I do not count it as a defect.
- In the first row the claim belongs to a session that has already ended. Reconcile or a dead-session takeover has to clear it.

### 2. Projections: closed on the host

`Store.history` (`core/claimledger/read.go`) is the one overlay. It drops open shard rows and adds holder rows. `Projection`, `ReadAll`, `ForSession`, `ReadShard` and `ReadActiveShards` all go through it.

**I found no CLI or database reader that answers "who owns X" from open shard rows.** These places still read raw rows:

| Reader | What it uses them for | Decides an owner? |
|---|---|---|
| `legacyHolders` (`holder.go`) | Migration, and a worker's view of an unmigrated host | Yes, by design, before migration only |
| `CollectArchiveCandidates` (`archive.go`) | Skips a shard with an open row | No. It decides what to archive, not who owns (see D5) |
| `resumeTime`, `audit` (`audit.go`) | Start time ordering and row repair | No |
| `mergeIntoArchive` (`archive.go`) | Merging history | No |
| `ReadFile`, `visibleShard`, `visibleClaims` (`ledger.go`, `read.go`) | Exported reader of one shard | Could, but `ReadFile` has no caller outside tests. Remove or unexport it |

Checked as overlay users: `claims`, `who` and claim reports, `statusline`, `task`, `feature start` collision gate, `mcp_overview`, `mcp_workitems`, `lineage_delegate`, `session show`, work item provenance, `core/projection`, `statusall`, `internal/gate`, the write guards, resume briefs, `claim_episodes`, `active_work_items` and the projected `claims` table.

`active_work_items` keeps one item per session and agent. A session that holds two items shows only the newer one there. That predates this commit. Use `claim_episodes` or `claims` to ask who holds an item.

### 3. Containers: not closed

- Claim locally, then on the host, without sharing: the fold returned `stale claim proposal for item at version 0, host version 1` and the host stayed the only owner. The ownership rule itself works.
- The rest of the edge fails. See D1 to D4.

### 4. Fold and transfer: closed

- A worker completion plus its replacement moved the holder from version 1 to version 2 in one write, with one owner. This needs a sharing reason such as a delegate. Without one the worker's reopen is refused and only the completion is folded, which correctly frees the item.
- `MergeOwnShard` has no production caller. `TestReviewFold` and `TestProjectionDuringFold` exercise it, not `FoldProposals`. Point them at `FoldProposals` and delete the unused path.

### 5. Notices: closed for workers with a task

- Output fails, the worker is closed, and the next watch prints the notice once and then never again. This held for finished and stopped workers.
- A follow-up task sent after the first receipt was also delivered once after the worker closed.

## Defects

### D1. High, regression: a container worker cannot write code after starting its item

`history` reads host holders only (`read.go`, through `holders()`), so a worker no longer sees its own pending claim. The write guard, the gate's work item lookup and the active item lookup all use that view.

I ran both builds in a scratch project with the container variables set: session start hook, `wipnote feature start`, then the `Write` hook.

| Build | Result of the `Write` hook |
|---|---|
| `ed44fa98f` | `{}` (allowed) |
| `73dcedc70` | `"permissionDecision":"deny"`, "An active work item is required before writing code" |

- The denial tells the worker to run the command it has just run.
- The guard also accepts a claim held by the worker's family root. A worker whose family root holds the item on the host is not blocked.
- `openLocked` uses the same view to detect a renewal. Five identical starts wrote 1 row before and **5 rows** now.

Fix: give the worker's own process a view of host holders plus its own proposals, labelled as pending. Keep `OpenOwners` and the fold on host holders only. `TestReviewLocal` currently asserts that the worker sees nothing, so it must change too.

### D2. High, regression: a stale claim blocks the run's gate results

`foldLocked` (`internal/delegate/container/fold.go:87-95`) runs `foldGates` only when `foldClaims` returned no error. A stale proposal is now an error, and it never clears (D3).

| Build | Gate rows on the host after 3 folds |
|---|---|
| `ed44fa98f` | 1 |
| `73dcedc70` | **0** |

`FoldedAt` does not advance either, so the run folder counts as unfolded and the sweep keeps it forever.

Fix: run each part independently and join the errors. Record a refused proposal as settled.

### D3. High: a stale proposal never rebases

`baseProposal` (`core/claimledger/container.go:37`) takes a new base only if the host still sits exactly one version after the applied proposal. Any other host write leaves the old base in place permanently.

Sequence: the worker starts the item, the host folds it, a family session on the host starts the same item, and the worker completes it.

- Three attempts by the worker all failed with `stale ... at version 0, host version 2`.
- The host still listed both `w` and `host` as owners after the worker had completed the item.

The same rule rejects work that was already applied. Two runs share an item, A folds, B folds, then A folds again with nothing new: A now gets a stale error, which triggers D2. The holder remembers only the last applied proposal (`Applied`).

Fix: when the host has moved past a proposal that was applied or refused, start a new proposal from the current version. Keep the applied IDs per run.

### D4. High: nobody sees the report

All five production calls discard the error with `_, _ =`:

- `internal/delegate/session/containerboot.go:201`
- `internal/delegate/oneshot/run.go:118` and `:280`
- `internal/delegate/oneshot/pane.go:194`
- `cmd/wipnote/delegate_tree.go:73`

A proposal refused for lack of a sharing reason produces no error at all (`container.go:234`, `continue`). The probe returned `folded=0 closed=0 err=<nil>`. `TestFoldSharesOnlyRegisteredFamily` asserts that silence.

Fix: return an error for a refused share, and print or log fold errors in every caller.

### D5. Medium, older: archive removal has no recheck

`Archive` selects shards, merges the rows it read earlier, then calls `os.Remove` (`archive.go:175-184`). It never takes the shard lock or reads the shard again.

- I wrote 3 closed episodes between selection and removal. **2 were lost permanently.** The third survived only because the holder's repair journal still held it.
- It needs a session that counts as ended and then writes again, such as a resumed session.
- It also deletes the shard's `.lock` file. Another process can then hold a lock on the deleted file while a third locks a new one.

Current ownership is not affected, because holders decide it. History is. Before this commit: same result.

Fix: for each shard, take its lock, read it again, merge, remove. Leave the lock file.

### D6. Medium, older: one unreadable holder stops every claim reader

`holdersIn` returns on the first bad file. With one damaged holder for item `bad`:

- Reading current claims failed for the whole project.
- Renewing and closing an unrelated session's claim on `good` failed.
- A first claim on a third item still worked.
- The write guards and the collision gate fail open on that error, so protection is off until someone repairs the file.

Holder files go through the same commit queue as shards, so a git merge conflict inside one is a plausible cause. I did not reproduce a merge conflict.

Fix: skip and report the bad item, and treat only that item as unavailable.

### D7. Medium, older: a source that ends just before a switch leaves no owner

If the source session's end is stamped before the switch time and finishes before the claims are collected, the offer is consumed with zero owners and no message. Cause: `abandonedDuringMove` (`usage_handoff_claim.go:128`) ignores that end, and `moveClaims` (`:163`) still writes the receipt for an empty set.

It happened at 1 of 14 points I tried (source end at `intent`). The same happens before this commit. If a named launch is meant to skip a source that already ended, say so in the brief instead of consuming silently.

### D8. Medium, older: a power cut can undo a published decision

`filelock.WriteFileAtomic` (`core/filelock/atomic.go:38`) syncs the file but not its parent directory. The same applies to `htmlledger.WriteAll`. Holders, the switch index and the migration marker all depend on it.

The switch has a weaker link. The brief (`compact.go:49`) and the receipt (`usage_session.go:67`) are not synced at all. A receipt can survive a power cut that loses the holder or the brief. `observe/otel/retention/publish.go:48` already has a `syncDir` helper to copy.

I found this by reading. I did not simulate a power cut. A killed process is not affected.

### D9. Low: notices

- A closed worker with no task and no switch is skipped (`watchall.go:83`). If its first print fails, its end is never reported.
- `delegate wait` leaves no receipt. A later `delegate watch` prints the same result again. Before this commit, closed unswitched workers were skipped, so the first watch after an upgrade can print old results for that session.

## Loop test

25 seconds, three processes, one item. Two transfer writers, two foreign openers, a session-end writer, a container worker process with a host fold, a holder reader, a database reader and a reader process in container mode.

| Reader | Reads | Zero owners | Two owners | Errors |
|---|---|---|---|---|
| Holders on the host | 34,376 | 0 | 0 | 0 |
| Database projection | 440 | 0 | 0 | 0 |
| Holders from a container process | 41,386 | 0 | 0 | 0 |

| Writer | Count |
|---|---|
| Transfers applied | 1,012 |
| Transfers that lost the race | 263 |
| Foreign opens refused | 4,157 |
| Foreign opens wrongly granted | 0 |
| Ends of former owners | 1,404 |
| Late ends aimed at the current owner | 2,287 |
| Folds applied | 412 |
| Folds refused as stale | 389 |
| Folds skipped by the test | 253 |

**An earlier run did report zero owners** (389 container reads, 3 host reads) and 59 granted foreign opens. That was my test's mistake. It folded a worker's completion even when the worker's replacement claim had been refused, which correctly frees the item. The corrected test skips that fold, and those are the 253 skipped folds.

The container reader reads host holders from inside container mode. It does not fold. The fold runs in the writer, and the readers watch its effect.

## Kill at each write and retry

The child process was stopped with `SIGKILL` right after each ledger write, then the operation was retried.

| Operation | Kill points | Wrong owner count after kill or retry |
|---|---|---|
| Transfer | 3 | 0 |
| Session end | 2 | 0 |
| Fold of a completion plus replacement | 3 | 0 |
| Migration | 9 | 0 |

- After every retry the open shard rows also matched the holder.
- The branch's own `TestSwitchProcessExit` covers the ten steps of a full switch with `os.Exit`. It passed.
- I did not kill between the temporary file and the rename. The old holder is still in place at that point.

## Migration with two processes

- 12 rounds of 45 items, both processes released together: 540 items checked, **0 wrong**.
- The legacy store mixed closed history, staged transfers and plain open claims. Every holder had version 1 and exactly one owner.
- In 6 rounds one of the two processes was also killed partway.

**Upgrade risk, from reading only:** an older binary still running after migration writes only shards. New readers ignore those open rows. Stop old sessions before upgrading, or document it.

## Lock order

From outermost to innermost:

- Switch: handoff log, then the route index, queue and worker ledger one at a time, then items in sorted order, then shard.
- Start: lane, then item, then work item file, then shard.
- Fold: fold lock, then session ledger (released), then item, then shard.
- Migration: marker, then item. It finishes before a writer takes its own item lock.

**I found no cycle.** One cost to note: brief rendering now runs inside the item locks, and a waiting session end has a 1.5 second budget in Claude Code. If the harness cancels it, the catch-up pass finishes the close.

## Size limits

Compared with the merge base with `main` (`261422fc3`), 120 Go files that exist at the reviewed commit:

- New files over 500 lines: **none**. No existing file crossed 500.
- New functions over 50 lines: **none**. No existing function crossed 50.
- Two functions that were already over the limit grew: `claimsWhoCmd` (62 to 65) and the test `TestHandoffClaim_WorkersThatShareTheItem` (56 to 65, which has a `size-ok` comment).

## Build, vet and tests

```
root build rc=0
root vet rc=0
core build rc=0
core vet rc=0
```

`scripts/go-test-streaming.sh` on the seven packages exited 1 in this environment:

```
pass github.com/shakestzd/wipnote/core/claimledger 0.541
pass github.com/shakestzd/wipnote/core/sessionmove 0.019
pass github.com/shakestzd/wipnote/core/delegationledger 0.215
pass github.com/shakestzd/wipnote/internal/delegate/container 0.262
pass github.com/shakestzd/wipnote/core/hooks 30.634
fail github.com/shakestzd/wipnote/internal/delegate/session 62.293
fail github.com/shakestzd/wipnote/cmd/wipnote 111.527
```

5,120 tests and subtests passed, 18 were skipped and 5 failed. **All five come from my environment, and all five also fail on `ed44fa98f` here:**

| Test | Cause |
|---|---|
| `TestRouteCanChangeDuringPrint`, `TestOwnershipClosedDuringSwitch`, `TestOwnershipOldWatchStopsBeforeQueue` | The review ran inside Claude Code, and `CLAUDE_CODE_SESSION_ID` leaks into the tests. They pass with it unset |
| `TestNoteReadOnlyLock`, `TestTaskClaimWarning` | The review ran as root, which ignores read-only file modes. They pass without that privilege |

I ran the two failing packages in full again, with the session variables unset and that privilege dropped:

```
pass github.com/shakestzd/wipnote/internal/delegate/session 58.163
pass github.com/shakestzd/wipnote/cmd/wipnote 111.381
rc=0
```

The three session tests should clear the variable themselves, as `watchAs` already does. Anyone who runs the suite inside Claude Code will see them fail.

## What I did not check

- A real container, a bind mount, or a live Claude Code, Codex or Antigravity session. Container mode was simulated with its environment variables.
- Windows and macOS. File locks differ on Windows.
- Power loss, a full disk, or a read-only store.
- A git merge conflict in a holder file, and an old binary running beside a new one.
- The other packages' test suites, and `wipnote check --gate`.
- Commits before `ed44fa98f`, except where a finding needed them.

## Throwaway tests

None of these are on the reviewed branch. Each file goes in the package directory named above it. Run with `-run TestR4 -v` and read the `RESULT` lines. Most of them report behaviour and do not fail on a defect.

### core/claimledger/r4_probe_test.go

```go
package claimledger

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
)

func r4own(t *testing.T, s *Store, item string) []string {
	t.Helper()
	rows, err := s.ReadActiveShards()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range rows {
		if e.WorkItemID == item {
			out = append(out, e.SessionID)
		}
	}
	return out
}

// Archive candidates are read, then live() runs: write in that gap.
func TestR4ArchiveLosesRowsWrittenAfterSelection(t *testing.T) {
	s := testStore(t)
	old := time.Now().Add(-48 * time.Hour)
	for _, it := range []string{"i1", "i2"} {
		mustOpen(t, s, "r", "r", "root", it, old)
		if _, err := s.Close("r", "r", "root", it, OutcomeReleased, old.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	var made []string
	_, err := s.Archive(time.Now().Add(-time.Hour), func(string) bool {
		for range 3 { // resumed session works on i1 three times
			e := mustOpen(t, s, "r", "r", "root", "i1", time.Now())
			made = append(made, e.ID)
			if _, err := s.Close("r", "r", "root", "i1", OutcomeReleased, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		return false
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := s.ReadAll()
	have := map[string]bool{}
	for _, e := range all {
		have[e.ID] = true
	}
	lost := 0
	for _, id := range made {
		if !have[id] {
			lost++
		}
	}
	t.Logf("RESULT archive race: wrote %d episodes after selection, lost %d", len(made), lost)
}

func TestR4CorruptHolderBlastRadius(t *testing.T) {
	s := testStore(t)
	mustOpen(t, s, "a", "a", "root", "good", time.Now())
	mustOpen(t, s, "b", "b", "root", "bad", time.Now())
	os.WriteFile(holderPath(s.dir, "bad"), []byte("<<<<<<< HEAD\n"), 0600)
	_, e1 := s.ReadActiveShards()
	_, _, e2 := s.Open("a", Episode{WorkItemID: "good", SessionID: "a", AgentID: "root"})
	_, e3 := s.CloseAllForSession("a", "a", OutcomeReleased, time.Now())
	_, _, e4 := s.Open("z", Episode{WorkItemID: "third", SessionID: "z", AgentID: "root"})
	t.Logf("RESULT one bad holder: read=%v | renew good=%v | close session a=%v | open third=%v", e1, e2, e3, e4)
}

func r4place(t *testing.T, c bool) {
	if c {
		t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	} else {
		t.Setenv(containerwrite.PlaceEnv, "")
	}
}

func TestR4WorkerRenewalAndOwnView(t *testing.T) {
	dir, _, _ := claimProject(t)
	s := NewStore(dir)
	r4place(t, true)
	n := 0
	for range 5 {
		_, ch, err := s.Open("w", Episode{WorkItemID: "item", SessionID: "w", AgentID: "root"})
		if err != nil {
			t.Fatal(err)
		}
		if ch {
			n++
		}
	}
	rows, _ := readRows(s.ShardPath("w"))
	t.Logf("RESULT worker renewal: 5 identical opens wrote %d times, %d audit rows; worker sees own claim=%v", n, len(rows), r4own(t, s, "item"))
}

// Worker opens, fold applies, host touches the item, worker releases.
func TestR4StaleProposalNeverRebases(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	fam := Sharing{Delegates: map[string]bool{"host": true, "w": true}}
	r4place(t, true)
	if _, _, err := s.Open("w", Episode{WorkItemID: "item", SessionID: "w", AgentID: "root"}); err != nil {
		t.Fatal(err)
	}
	r4place(t, false)
	if n, _, err := s.FoldProposals(run, fam); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if _, _, err := s.Open("host", Episode{WorkItemID: "item", SessionID: "host", AgentID: "root"}, fam); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		r4place(t, true)
		n, cerr := s.CloseWorkItem("item", OutcomeCompleted, time.Now(), time.Time{})
		if i > 1 {
			_, _, oerr := s.Open("w", Episode{WorkItemID: "item", SessionID: "w", AgentID: "root"}, fam)
			cerr = fmt.Errorf("%v/%v", cerr, oerr)
		}
		r4place(t, false)
		_, _, err := s.FoldProposals(run, fam)
		t.Logf("RESULT attempt %d: worker op n=%d err=%v; fold err=%v; host owners=%v", i, n, cerr, err, r4own(t, s, "item"))
	}
}

// Reapply of an already applied proposal after another run folded.
func TestR4AppliedProposalBecomesStale(t *testing.T) {
	dir, runA, _ := claimProject(t)
	s := NewStore(dir)
	fam := Sharing{Delegates: map[string]bool{"a": true, "b": true}}
	runB := filepath.Join(filepath.Dir(runA), "dlg-bbbbbbbbbbbb")
	os.MkdirAll(runB, 0o700)
	open := func(run, sid string) {
		t.Setenv(containerwrite.RunEnv, filepath.Base(run))
		r4place(t, true)
		if _, _, err := s.Open(sid, Episode{WorkItemID: "item", SessionID: sid, AgentID: "root"}, fam); err != nil {
			t.Fatal(err)
		}
		r4place(t, false)
	}
	open(runA, "a")
	_, _, e1 := s.FoldProposals(runA, fam)
	open(runB, "b")
	_, _, e2 := s.FoldProposals(runB, fam)
	_, _, e3 := s.FoldProposals(runA, fam)
	t.Logf("RESULT fold A=%v, fold B=%v, refold A (nothing new)=%v owners=%v", e1, e2, e3, r4own(t, s, "item"))
}

func TestR4RefusedSharingIsSilent(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	r4place(t, true)
	if _, _, err := s.Open("w", Episode{WorkItemID: "feat-x", SessionID: "w", AgentID: "root"}, Sharing{Forced: true}); err != nil {
		t.Fatal(err)
	}
	r4place(t, false)
	n, c, err := s.FoldProposals(run, Sharing{})
	t.Logf("RESULT refused share: folded=%d closed=%d err=%v owners=%v", n, c, err, r4own(t, s, "feat-x"))
}

func TestR4LocalThenHostNoSharing(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	r4place(t, true)
	mustOpen(t, s, "w", "w", "root", "item", time.Now())
	r4place(t, false)
	if _, _, err := s.Open("h", Episode{WorkItemID: "item", SessionID: "h", AgentID: "root"}); err != nil {
		t.Fatal(err)
	}
	n, _, err := s.FoldProposals(run, Sharing{})
	t.Logf("RESULT local then host: folded=%d err=%v owners=%v", n, err, r4own(t, s, "item"))
}

// Close plus replacement in one proposal: owner count after every fold.
func TestR4CloseReplaceOneWrite(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	r4place(t, true)
	if _, err := s.CloseWorkItem("feat-x", OutcomeCompleted, time.Now(), time.Time{}); err != nil {
		t.Fatal(err)
	}
	_, _, oerr := s.Open("w", Episode{WorkItemID: "feat-x", SessionID: "w", AgentID: "root"})
	if oerr != nil {
		_, _, err := s.Open("w", Episode{WorkItemID: "feat-x", SessionID: "w", AgentID: "root"}, Sharing{Delegates: map[string]bool{"host-root": true}})
		t.Logf("with family sharing: %v", err)
	}
	r4place(t, false)
	before, _ := s.loadHolder("feat-x")
	n, c, err := s.FoldProposals(run, Sharing{})
	after, _ := s.loadHolder("feat-x")
	t.Logf("RESULT close+replace: worker open err=%v fold=%d/%d err=%v owners=%v version %d->%d", oerr, n, c, err, r4own(t, s, "feat-x"), before.Version, after.Version)
}

// ---- child processes -----
func r4child(t *testing.T) {
	s := NewStore(os.Getenv("R4_DIR"))
	kill, _ := strconv.Atoi(os.Getenv("R4_KILL"))
	n := 0
	OnCommit = func(_, _, _ string) {
		n++
		if n == kill {
			syscall.Kill(os.Getpid(), syscall.SIGKILL)
			select {}
		}
	}
	if b := os.Getenv("R4_BARRIER"); b != "" {
		os.WriteFile(b+"."+strconv.Itoa(os.Getpid()), nil, 0600)
		for {
			if _, err := os.Stat(b); err == nil {
				break
			}
		}
	}
	err := r4op(s, os.Getenv("R4_OP"))
	fmt.Printf("CHILD writes=%d err=%v\n", n, err)
}

var r4t0 = time.Now().Add(-time.Hour)

func r4op(s *Store, op string) error {
	var err error
	switch op {
	case "transfer":
		rows, e := s.ReadActiveShards()
		if e != nil {
			return e
		}
		sh := Sharing{}
		for _, r := range rows {
			if r.WorkItemID == "item" && r.SessionID != "b" {
				sh.Transfer = r.ID
			}
		}
		_, _, err = s.Open("b", Episode{WorkItemID: "item", SessionID: "b", AgentID: "root", SwitchID: "sw"}, sh)
	case "end":
		_, err = s.CloseAllForSession("a", "a", OutcomeAbandoned, time.Now())
	case "fold":
		_, _, err = s.FoldProposals(os.Getenv("R4_RUN"), Sharing{})
	case "migrate":
		_, err = s.ReadActiveShards()
	}
	return err
}

func TestR4Child(t *testing.T) {
	if os.Getenv("R4_DIR") != "" {
		r4child(t)
	}
}

func r4cmd(dir, op string, kill int, extra ...string) *exec.Cmd {
	c := exec.Command(os.Args[0], "-test.run=^TestR4Child$", "-test.v")
	c.Env = append(append(os.Environ(), "R4_DIR="+dir, "R4_OP="+op, "R4_KILL="+strconv.Itoa(kill), containerwrite.PlaceEnv+"="), extra...)
	return c
}

func TestR4KillAtEachWrite(t *testing.T) {
	for _, op := range []string{"transfer", "end", "fold"} {
		for k := 1; k < 8; k++ {
			dir, run, _ := claimProject(t)
			s := NewStore(dir)
			mustOpen(t, s, "a", "a", "root", "item", r4t0)
			if op == "fold" {
				r4place(t, true)
				s.CloseWorkItem("item", OutcomeCompleted, time.Now(), time.Time{})
				if _, _, err := s.Open("b", Episode{WorkItemID: "item", SessionID: "b", AgentID: "root"}, Sharing{Delegates: map[string]bool{"a": true}}); err != nil {
					t.Fatal(err)
				}
				r4place(t, false)
			}
			out, err := r4cmd(dir, op, k, "R4_RUN="+run).CombinedOutput()
			if err == nil {
				t.Logf("RESULT kill %s: %d write boundaries covered", op, k-1)
				break
			}
			ws := err.(*exec.ExitError).Sys().(syscall.WaitStatus)
			if ws.Signal() != syscall.SIGKILL {
				t.Fatalf("%v %s", err, out)
			}
			mid := r4own(t, s, "item")
			rerr := r4op2(s, op, run)
			end := r4own(t, s, "item")
			wantMid, wantEnd := 1, 1
			if op == "end" {
				wantMid, wantEnd = 0, 0
			}
			raw := 0
			for _, sid := range []string{"a", "b"} {
				rr, _ := readRows(s.ShardPath(sid))
				for _, e := range rr {
					if e.IsOpen() && e.WorkItemID == "item" {
						raw++
					}
				}
			}
			if len(mid) != wantMid || len(end) != wantEnd || rerr != nil || raw != wantEnd {
				t.Errorf("FAIL %s kill %d mid=%v retry=%v end=%v open audit rows=%d", op, k, mid, rerr, end, raw)
			}
		}
	}
}

func r4op2(s *Store, op, run string) error {
	if op == "fold" {
		_, _, err := s.FoldProposals(run, Sharing{})
		return err
	}
	return r4op(s, op)
}

func r4legacy(t *testing.T, items int) *Store {
	s := testStore(t)
	os.MkdirAll(s.dir, 0o755)
	var a, b []Episode
	for i := range items {
		it := fmt.Sprintf("m-%d", i)
		e := Episode{ID: "a" + it, WorkItemID: it, SessionID: "a", RootSessionID: "a", AgentID: "root", StartedAt: r4t0}
		if i%3 == 0 { // closed history plus successor
			c := e
			c.EndedAt, c.Outcome = r4t0.Add(time.Minute), OutcomeReleased
			a = append(a, c)
			n := e
			n.ID, n.SessionID, n.RootSessionID = "b"+it, "b", "b"
			b = append(b, n)
		} else if i%3 == 1 { // staged transfer: source still open
			a = append(a, e)
			n := e
			n.ID, n.SessionID, n.RootSessionID, n.PreviousID, n.PreviousRoot = "b"+it, "b", "b", e.ID, "a"
			b = append(b, n)
		} else {
			a = append(a, e)
		}
	}
	if writeAllLocked(s.ShardPath("a"), a) != nil || writeAllLocked(s.ShardPath("b"), b) != nil {
		t.Fatal("seed")
	}
	return s
}

func r4checkMigrated(t *testing.T, s *Store, items int) (bad int) {
	hs, err := holdersIn(s.dir)
	if err != nil || len(hs) != items {
		t.Errorf("FAIL holders=%d err=%v", len(hs), err)
		return items
	}
	for _, h := range hs {
		var i int
		fmt.Sscanf(h.Item, "m-%d", &i)
		want := "a"
		if i%3 == 0 {
			want = "b"
		}
		if h.Version != 1 || len(h.Active) != 1 || h.Root != want {
			bad++
			b, _ := json.Marshal(h)
			t.Errorf("FAIL %s", b)
		}
	}
	return
}

func TestR4MigrateTwoProcesses(t *testing.T) {
	const rounds, items = 12, 45
	var mu sync.Mutex
	total, bad := 0, 0
	for r := range rounds {
		s := r4legacy(t, items)
		dir := s.wipnoteDir
		b := filepath.Join(t.TempDir(), "go")
		var wg sync.WaitGroup
		for p := range 2 {
			kill := 0
			if r%2 == 1 && p == 0 {
				kill = 1 + r*3 // one migrator dies part way
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				out, err := r4cmd(dir, "migrate", kill, "R4_BARRIER="+b).CombinedOutput()
				if err != nil && kill == 0 {
					mu.Lock()
					t.Errorf("FAIL %v %s", err, out)
					mu.Unlock()
				}
			}()
		}
		for {
			m, _ := filepath.Glob(b + ".*")
			if len(m) == 2 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		os.WriteFile(b, nil, 0600)
		wg.Wait()
		if _, err := os.Stat(filepath.Join(s.dir, ".holders-ready")); err != nil {
			t.Errorf("FAIL no marker %v", err)
		}
		total += items
		bad += r4checkMigrated(t, s, items)
	}
	t.Logf("RESULT migration: %d rounds, 2 processes, %d items checked, %d wrong", rounds, total, bad)
}

func TestR4MigrateKillEverywhere(t *testing.T) {
	const items = 9
	for k := 1; k <= items; k++ {
		s := r4legacy(t, items)
		if err := r4cmd(s.wipnoteDir, "migrate", k).Run(); err == nil {
			t.Fatal("not killed")
		}
		if err := r4cmd(s.wipnoteDir, "migrate", 0).Run(); err != nil {
			t.Fatal(err)
		}
		r4checkMigrated(t, s, items)
	}
	t.Logf("RESULT migration kill+retry at %d boundaries", items)
}
```

### cmd/wipnote/r4_loop_test.go

```go
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/db/dbtest"
)

func r4count(s *claimledger.Store) (int, claimledger.Episode, error) {
	rows, err := s.ReadActiveShards()
	n, last := 0, claimledger.Episode{}
	for _, e := range rows {
		if e.WorkItemID == "item" {
			n++
			last = e
		}
	}
	return n, last, err
}

func TestR4LoopChild(t *testing.T) {
	dir, role := os.Getenv("R4_DIR"), os.Getenv("R4_ROLE")
	if dir == "" {
		return
	}
	os.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	s := claimledger.NewStore(dir)
	in := bufio.NewScanner(os.Stdin)
	if role == "reader" {
		os.Setenv(containerwrite.RunEnv, os.Getenv("R4_RUN"))
		stop := make(chan struct{})
		go func() { in.Scan(); close(stop) }()
		var reads, zero, two, bad int
		for {
			select {
			case <-stop:
				fmt.Printf("R4 container reads=%d zero=%d two=%d errors=%d\n", reads, zero, two, bad)
				return
			default:
			}
			n, _, err := r4count(s)
			reads++
			switch {
			case err != nil:
				bad++
			case n == 0:
				zero++
			case n > 1:
				two++
			}
		}
	}
	for in.Scan() {
		run := in.Text()
		os.Setenv(containerwrite.RunEnv, run)
		_, cur, err := r4count(s)
		if err == nil {
			_, err = s.CloseWorkItem("item", claimledger.OutcomeCompleted, time.Now(), time.Time{})
		}
		if err == nil {
			_, _, err = s.Open("w"+run, claimledger.Episode{SessionID: "w" + run, AgentID: "root", WorkItemID: "item"}, claimledger.Sharing{Delegates: map[string]bool{cur.RootSessionID: true}})
		}
		fmt.Printf("R4 proposed %v\n", err)
	}
}

func r4start(t *testing.T, dir, role, run string) (io.WriteCloser, *bufio.Scanner, *exec.Cmd) {
	c := exec.Command(os.Args[0], "-test.run=^TestR4LoopChild$")
	c.Env = append(os.Environ(), "R4_DIR="+dir, "R4_ROLE="+role, "R4_RUN="+run)
	in, _ := c.StdinPipe()
	out, _ := c.StdoutPipe()
	c.Stderr = os.Stderr
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	return in, bufio.NewScanner(out), c
}

func r4line(sc *bufio.Scanner) string {
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "R4 ") {
			return sc.Text()
		}
	}
	return "eof"
}

func TestR4Loop(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".wipnote")
	runs := filepath.Join(dir, "delegate", "runs")
	os.MkdirAll(filepath.Join(runs, "dlg-000000000000"), 0o700)
	s := claimledger.NewStore(dir)
	if _, _, err := s.Open("s0", claimledger.Episode{SessionID: "s0", AgentID: "root", WorkItemID: "item"}); err != nil {
		t.Fatal(err)
	}
	pdb, err := dbtest.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer pdb.Close()
	rin, rout, rcmd := r4start(t, dir, "reader", "dlg-000000000000")
	win, wout, wcmd := r4start(t, dir, "worker", "")
	var c struct{ transfers, lostRace, openRefused, openWrong, ends, staleEnds, folds, foldStale, foldErr, reads, zero, two, dbReads, dbZero, dbTwo, dbErr, noReplacement atomic.Int64 }
	stop := make(chan struct{})
	var wg sync.WaitGroup
	loop := func(pause int, f func(i int)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				f(i)
				if pause > 0 {
					time.Sleep(time.Duration(rand.Intn(pause)) * time.Millisecond)
				}
			}
		}()
	}
	var past sync.Map
	for g := range 2 {
		loop(40, func(i int) {
			_, cur, err := r4count(s)
			if err != nil {
				t.Error(err)
				return
			}
			sid := fmt.Sprintf("t%d-%d", g, i)
			_, _, err = s.Open(sid, claimledger.Episode{SessionID: sid, AgentID: "root", WorkItemID: "item"}, claimledger.Sharing{Transfer: cur.ID})
			switch {
			case err == nil:
				c.transfers.Add(1)
				past.Store(cur.SessionID, true)
			case errors.Is(err, claimledger.ErrHeld):
				c.lostRace.Add(1)
			default:
				t.Error(err)
			}
		})
		loop(10, func(i int) {
			sid := fmt.Sprintf("o%d-%d", g, i)
			_, _, err := s.Open(sid, claimledger.Episode{SessionID: sid, AgentID: "root", WorkItemID: "item"})
			if errors.Is(err, claimledger.ErrHeld) {
				c.openRefused.Add(1)
			} else {
				c.openWrong.Add(1)
			}
		})
	}
	loop(10, func(int) { // real end of departed owners, and a late end of the current one
		past.Range(func(k, _ any) bool {
			if _, err := s.CloseAllForSession(k.(string), k.(string), claimledger.OutcomeAbandoned, time.Now()); err != nil {
				t.Error(err)
			}
			c.ends.Add(1)
			past.Delete(k)
			return true
		})
		_, cur, _ := r4count(s)
		if n, err := s.CloseAllForSession(cur.SessionID, cur.SessionID, claimledger.OutcomeAbandoned, cur.StartedAt.Add(-time.Nanosecond)); err != nil || n != 0 {
			t.Error(n, err)
		}
		c.staleEnds.Add(1)
	})
	loop(5, func(i int) {
		run := fmt.Sprintf("dlg-%012x", i+1)
		os.Mkdir(filepath.Join(runs, run), 0o700)
		_, cur, _ := r4count(s)
		fmt.Fprintln(win, run)
		if l := r4line(wout); strings.Contains(l, "held by") {
			c.noReplacement.Add(1) // only a completion was proposed: folding it would rightly free the item
			return
		} else if l != "R4 proposed <nil>" {
			t.Error(l)
		}
		_, _, err := s.FoldProposals(filepath.Join(runs, run), claimledger.Sharing{Delegates: map[string]bool{"w" + run: true}})
		switch {
		case err == nil:
			c.folds.Add(1)
			past.Store(cur.SessionID, true)
		case strings.Contains(err.Error(), "stale"):
			c.foldStale.Add(1)
		default:
			c.foldErr.Add(1)
			t.Error(err)
		}
	})
	loop(0, func(int) {
		n, _, err := r4count(s)
		c.reads.Add(1)
		if err != nil {
			t.Error(err)
		} else if n == 0 {
			c.zero.Add(1)
		} else if n > 1 {
			c.two.Add(1)
		}
	})
	loop(0, func(int) {
		var n int
		if _, _, bad := reindexClaimEpisodes(pdb, dir, false); bad != 0 {
			c.dbErr.Add(1)
		}
		reindexActiveWorkItems(pdb, false)
		for _, q := range []string{"SELECT count(*) FROM active_work_items WHERE work_item_id='item'", "SELECT count(*) FROM claim_episodes WHERE work_item_id='item' AND ended_at=''"} {
			if err := pdb.QueryRow(q).Scan(&n); err != nil {
				c.dbErr.Add(1)
			} else if n == 0 {
				c.dbZero.Add(1)
			} else if n > 1 {
				c.dbTwo.Add(1)
			}
		}
		c.dbReads.Add(1)
	})
	time.Sleep(25 * time.Second)
	close(stop)
	wg.Wait()
	fmt.Fprintln(rin, "stop")
	t.Log("RESULT", r4line(rout))
	rin.Close()
	win.Close()
	rcmd.Wait()
	wcmd.Wait()
	g := func(a *atomic.Int64) int64 { return a.Load() }
	t.Logf("RESULT writers: transfers=%d lost-race=%d opens refused=%d opens wrongly granted=%d ends=%d late ends=%d folds applied=%d stale=%d other=%d unfolded=%d", g(&c.transfers), g(&c.lostRace), g(&c.openRefused), g(&c.openWrong), g(&c.ends), g(&c.staleEnds), g(&c.folds), g(&c.foldStale), g(&c.foldErr), g(&c.noReplacement))
	t.Logf("RESULT holders: reads=%d zero=%d two=%d | database: reads=%d zero=%d two=%d errors=%d", g(&c.reads), g(&c.zero), g(&c.two), g(&c.dbReads), g(&c.dbZero), g(&c.dbTwo), g(&c.dbErr))
}
```

### core/hooks/r4_probe_test.go

```go
package hooks

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
)

func r4owners(t *testing.T, dir string) []string {
	rows, err := claimledger.NewStore(filepath.Join(dir, ".wipnote")).ReadActiveShards()
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range rows {
		if e.WorkItemID == briefItemID {
			out = append(out, e.SessionID)
		}
	}
	return out
}

// The SOURCE ends while the successor is part way through the switch.
func TestR4SourceEndsDuringSwitch(t *testing.T) {
	for _, when := range []string{"before-end-time", "after-end-time"} {
		for _, step := range []string{"intent", "queue", "workers", "family", "state", "holder", "brief"} {
			dir := resumeWorkProject(t)
			writeUsageHandoff(dir, ledgerTestSessionID, 100)
			newest, _ := readHandoffLog(dir)
			now := time.Now()
			end := now.Add(-time.Millisecond) // note stamped just before the switch
			if when == "after-end-time" {
				end = now.Add(time.Millisecond)
			}
			tx := ownershipSwitch{dir: dir, rec: newest[ledgerTestSessionID], to: "fresh", named: true, now: now}
			done := make(chan struct{})
			started := false
			tx.after = func(s string) error {
				if s == step && !started {
					started = true
					go func() {
						closeClaimEpisodesCheap(dir, ledgerTestSessionID, claimledger.OutcomeAbandoned, end)
						close(done)
					}()
					select {
					case <-done:
					case <-time.After(100 * time.Millisecond):
					}
				}
				return nil
			}
			msg, _, err := tx.run()
			<-done
			_, used := readHandoffLog(dir)
			t.Logf("RESULT source end %s at %-7s: consumed=%v owners=%v err=%v announced=%v", when, step, !used[ledgerTestSessionID].IsZero(), r4owners(t, dir), err, msg != "")
		}
	}
}

// The SUCCESSOR ends at each step.
func TestR4SuccessorEndsDuringSwitch(t *testing.T) {
	for _, step := range []string{"intent", "state", "holder", "open", "release", "brief", "consumed"} {
		dir := resumeWorkProject(t)
		writeUsageHandoff(dir, ledgerTestSessionID, 100)
		newest, _ := readHandoffLog(dir)
		tx := ownershipSwitch{dir: dir, rec: newest[ledgerTestSessionID], to: "fresh", named: true, now: time.Now()}
		done := make(chan struct{})
		overtook := false
		tx.after = func(s string) error {
			if s == step {
				go func() {
					closeClaimEpisodesCheap(dir, "fresh", claimledger.OutcomeAbandoned, time.Now())
					close(done)
				}()
				select {
				case <-done:
					overtook = true
				case <-time.After(150 * time.Millisecond):
				}
			}
			return nil
		}
		_, _, err := tx.run()
		<-done
		_, used := readHandoffLog(dir)
		t.Logf("RESULT successor end at %-8s: end finished first=%v consumed=%v owners after both=%v err=%v", step, overtook, !used[ledgerTestSessionID].IsZero(), r4owners(t, dir), err)
	}
}

// A container worker claims its item, then writes code.
func TestR4ContainerWorkerWriteGuard(t *testing.T) {
	dir := claimProject(t, briefItemID)
	run := "dlg-0123456789ab"
	if err := os.MkdirAll(filepath.Join(dir, ".wipnote", "delegate", "runs", run), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(containerwrite.RunEnv, run)
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	_, _, err := claimledger.NewStore(filepath.Join(dir, ".wipnote")).Open("w", claimledger.Episode{SessionID: "w", AgentID: "__root__", WorkItemID: briefItemID})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("RESULT worker write guard after its own start: %q; active item=%q", checkYoloWorkItemGuard("Write", "", true, "w", filepath.Join(dir, "x.go"), dir), canonicalFamilyActiveWorkItem(dir, "w"))
}
```

### internal/delegate/container/r4_probe_test.go

```go
package container

import (
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/gateledger"
)

// A stale claim proposal must not keep the run's gate results off the host.
func TestR4StaleClaimBlocksGates(t *testing.T) {
	dir, run := foldProject(t)
	t0 := time.Now().Add(-2 * time.Hour)
	workerWrites(t, dir, "ffffffff-1111-2222-3333-444444444444", t0)
	s := claimledger.NewStore(dir)
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	if _, _, err := s.Open("w", claimledger.Episode{SessionID: "w", AgentID: "root", WorkItemID: "item"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(containerwrite.PlaceEnv, "")
	if _, _, err := s.Open("h", claimledger.Episode{SessionID: "h", AgentID: "root", WorkItemID: "item"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		f, err := Fold(dir, run)
		g, _ := gateledger.NewStore(dir).ReadAll()
		n, perr := FoldPending(dir)
		t.Logf("RESULT fold %d: gates folded=%d host gate rows=%d err=%v; FoldPending=%d,%v; still unfolded=%v", i+1, f.Gates, len(g), err, n, perr, Unfolded(run))
	}
}
```

### internal/delegate/session/r4_probe_test.go

```go
package session

import (
	"context"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func TestR4NoticeCases(t *testing.T) {
	t.Run("waited then closed then watch", func(t *testing.T) {
		e := newEnv(t)
		watchAs(t, "sess-caller")
		s := e.worker("w1", "brief")
		e.startTurn(s, "sid-1")
		e.writeResult("w1", e.task("w1"), "done")
		res, err := Wait(context.Background(), e.deps, "w1", WaitOptions{Timeout: time.Second})
		if err != nil {
			t.Fatal(err)
		}
		e.closeRun(s.Run)
		t.Logf("RESULT wait=%s; later watch replays=%d", res.Outcome, countWatch(t, e, "sess-caller", false))
	})
	for _, brief := range []string{"brief", ""} {
		t.Run("stopped unacked brief="+brief, func(t *testing.T) {
			e := newEnv(t)
			watchAs(t, "sess-caller")
			s := e.worker("w1", brief)
			e.closeRun(s.Run)
			fail := func(string) error { return context.Canceled }
			_, err1 := WatchTo(context.Background(), e.deps, "", WaitOptions{Timeout: time.Second}, fail)
			var got [][]string
			for range 2 {
				var l []string
				_, _ = WatchTo(context.Background(), e.deps, "", WaitOptions{Timeout: time.Second}, func(s string) error { l = append(l, s); return nil })
				got = append(got, l)
			}
			t.Logf("RESULT first(failed)=%v then=%q", err1, got)
		})
	}
	t.Run("follow-up after receipt", func(t *testing.T) {
		e := newEnv(t)
		watchAs(t, "sess-caller")
		s := e.worker("w1", "brief")
		e.startTurn(s, "sid-1")
		e.writeResult("w1", e.task("w1"), "done")
		a := countWatch(t, e, "sess-caller", false)
		e.event(s.Run, "sid-1", runstore.KindStop)
		e.send("w1", "more")
		e.startTurn(s, "sid-1")
		e.writeResult("w1", e.task("w1"), "done2")
		e.closeRun(s.Run)
		t.Logf("RESULT first=%d follow-up after close=%d repeat=%d", a, countWatch(t, e, "sess-caller", false), countWatch(t, e, "sess-caller", false))
	})
}
```

### e2e.sh (arguments: a built wipnote binary, a scratch folder)

```bash
set -u
BIN=$1; W=$(mktemp -d $2/e2e.XXXX); export HOME=$W/home; mkdir -p $HOME $W/p; cd $W/p
for v in $(env | grep -oE '^(CLAUDE|WIPNOTE|CODEX)[A-Z_0-9]*'); do unset $v; done
export WIPNOTE_NO_AUTO_WRITER=1
git init -q . ; git config user.email t@example.com; git config user.name t; echo 'module x' > go.mod; git add -A; git commit -qm i
$BIN init --in-repo >/dev/null 2>&1
T=$($BIN track create "T" 2>&1 | grep -oE 'trk-[0-9a-f]+' | head -1)
F=$($BIN feature create "F" --track $T --why w --done-when d --standalone test 2>&1 | tee $W/create.log | grep -oE 'feat-[0-9a-f]+' | head -1)
R=dlg-0123456789ab; mkdir -p .wipnote/delegate/runs/$R
echo "item $F"
C="env WIPNOTE_DELEGATE_PLACE=container WIPNOTE_DELEGATE_RUN=$R CLAUDE_SESSION_ID=work-1 CLAUDE_CODE_SESSION_ID=work-1 WIPNOTE_SESSION_ID=work-1 CLAUDE_PROJECT_DIR=$W/p"
echo "{\"session_id\":\"work-1\",\"hook_event_name\":\"SessionStart\",\"source\":\"startup\",\"cwd\":\"$W/p\"}" | $C $BIN hook session-start >/dev/null 2>&1
echo "-- worker start:"; $C $BIN feature start $F 2>&1 | tail -3
ls .wipnote/delegate/runs/$R/claims 2>/dev/null
echo "-- worker Write hook:"; echo "{\"session_id\":\"work-1\",\"hook_event_name\":\"PreToolUse\",\"tool_name\":\"Write\",\"tool_input\":{\"file_path\":\"$W/p/a.go\",\"content\":\"x\"},\"cwd\":\"$W/p\"}" | $C $BIN hook pretooluse 2>&1 | head -c 500; echo
H="env CLAUDE_CODE_SESSION_ID=host-1 CLAUDE_SESSION_ID=host-1 WIPNOTE_SESSION_ID=host-1"
echo "-- host start without sharing:"; $H $BIN feature start $F --force 2>&1 | tail -2
echo "-- host delegate list (folds):"; $H $BIN delegate list 2>&1 | tail -4; echo "rc=$?"
echo "-- owners:"; $H $BIN claims list --work-item $F 2>&1 | tail -4
```

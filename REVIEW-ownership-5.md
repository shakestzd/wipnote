# Fifth review: claim ownership

Reviewed commit `5f52ba6` on `fix/ownership-review-4`, four commits on top of `73dcedc70` ("base").
`ed44fa9` is the commit before base. Nothing on the reviewed branch was changed.

## Verdict: request changes

**D1, D2 and D4 to D9 are fixed. D3 is only partly fixed, and that is the one thing that blocks a merge.**

**Blocks the merge**

- **E1.** A permitted container worker that has finished can lose its claim history and its completion. Its last proposal is refused as stale, and the worker is no longer there to propose again. The run folder then counts as settled, so a sweep can delete the only copy.

**Can follow later**

- E2: a permitted sibling that is still working is blocked from writing until it starts its item again.
- E3: a blocked `Write` hook is about 27 ms slower with 1,400 items.
- E4: a resumed session in a new run folder can hold an item twice (older).
- E5: archiving is about 3 to 4 times slower. It is not in any hook.
- E6: two small notes on folder sync and on one test's margin.

The host side did not regress: no reader saw zero or two owners, and no kill point left a wrong owner.

## 1. D1 to D9

"Fails on base" means the branch's own test, copied onto base, fails there.

| # | Status | Code | Test that proves it | Fails on base |
|---|---|---|---|---|
| D1 worker cannot write after its start | **Fixed** | `overlayPending`, `core/claimledger/proposal.go:127` | `TestWriteGuardFollowsWorkerClaim`, `TestWorkerSeesItsPendingClaim` | yes, both |
| D2 stale claim blocks gate results | **Fixed** | `foldLocked`, `internal/delegate/container/fold.go:90` | `TestFold_RefusedClaimStillFoldsGates` | yes |
| D3 stale proposal never rebases | **Partly** | `baseProposal`, `proposal.go:46`; `AppliedRuns`, `fold.go:135` | `TestProposalRebasesAfterHostWrite`, `TestAppliedProposalStaysApplied`, `TestRepeatedStartRefreshesStaleVersion` | yes, all |
| D4 nobody sees the report | **Fixed** | `refuse`, `fold.go:53`; `Report`, `internal/delegate/container/report.go`; all five callers | `TestRefusedProposalReportedThenProposedAgain`, `TestFoldContainer_ReportsRefusedClaim`, `TestReport_PrintsEveryFoldError` | yes, all |
| D5 archive has no recheck | **Fixed** | `archiveShards`, `core/claimledger/archive.go:202` | `TestArchiveKeepsRowsWrittenAfterSelection` | yes |
| D6 one bad holder stops all readers | **Fixed** | `scanHolders`, `core/claimledger/damage.go:30` | `TestDamagedHolderAffectsOnlyItsItem`, `TestMigrationSkipsDamagedHolder`, `TestStartRefusesItemWithDamagedHolder` | yes, all |
| D7 source ends just before a switch | **Fixed** by a message, as the review allowed | `unowned`, `core/hooks/usage_handoff_claim.go:205` | `TestSourceEndedJustBeforeSwitch` | yes |
| D8 power cut | **Fixed**, by reading and sync points | `Replace` and `SyncDir`, `core/filelock/atomic.go:53` | `TestWriteFileAtomic_SyncsTheFolder`, `TestSwitchSyncsEachStep` | yes, both |
| D9 notices | **Fixed** | `watchall.go:81`, `AckWait` in `wait.go:106` | `TestClosedWorkerWithoutTaskIsReportedOnce`, `TestWatchSkipsWhatWaitReported`, `TestDelegateWait_LeavesReceipt` | yes, all |

D3 works while the worker is alive to write again. It fails for the worker's last proposal (E1).

### The fourth review's reproductions, on both commits

| Reproduction | Base | This branch |
|---|---|---|
| `Write` hook after the worker's own start, real binary | denied | `{}` (allowed) |
| Five identical starts | 5 rows | 1 row |
| Gate rows on the host beside a stale claim | 0 | 1 |
| Worker completes after a host write | stale three times, owners `[w host]` | applied, owners `[]` |
| A folds, B folds, A folds again | stale | no error |
| Refused share | no error | error with owner and reason |
| Three episodes written during an archive | 2 lost | 0 lost |
| One damaged holder: read, renew, end, open another item | the first three fail | all four work |
| Source ends before the switch, at `intent` | no owner, no message | no owner, and the message names the item |
| Other 13 source-end points and 7 successor-end points | one owner or an ordinary end | the same |
| First print fails for a closed worker with no task | never reported | reported once |

The fourth review's `wait` probe still prints "later watch replays=1". It calls `Wait` directly. The receipt is now written by the command, after it prints, and `TestDelegateWait_LeavesReceipt` covers that.

### The branch's new tests on base

I added empty stubs for the names that base lacks, so that the tests compile. 29 test functions were added (one is a helper process).

- **24 fail on base.**
- **4 pass on base**, so they guard behaviour and do not prove a fix: `TestProjectionDuringFold`, `TestEndedSourceNamesOnlyFreeWork`, `TestBlockedWaitKeepsTheResultNotice` and `TestFoldProposals_AppliesOnceBesideHostRows`. The last one replaces an older test.
- **The helper** is skipped.
- Some edited tests also fail on base: `TestReviewLocal`, `TestFoldSharesOnlyRegisteredFamily`, `TestActiveWorkItem`.
- I did not run every edited test on base. Not run there: the edits in `reindex_delegation_ledger_test.go`, `session_end_cancel_test.go`, `ledger_test.go` and `ownership_gate_test.go`.

## 2. Container side

| Attempt | Result |
|---|---|
| Worker starts, writes, folds | Works with the real binary |
| Proposal goes stale, worker starts again | Works. The new proposal uses the host's current version |
| Refusal reported to the host | Yes. `delegate list` prints the run, item and reason on standard error |
| Refusal reported to the worker | Yes. The next `Write` is denied with the reason, and the next claim command prints it |
| Refused claim beside gate results | Gate results fold |
| Worker writes while the host folds without pause | 3,922 folds over 25 worker processes, 0 refusals, the right owner after every round, no lost episode |
| Worker without permission completes an item | The host closes the owner's claim. A host session can do the same, so this is existing policy |
| **Permitted worker finishes, then the host version moves before its fold** | **Fails, see E1** |

### E1. High, blocks the merge: a finished worker's last proposal is lost

`foldItem` (`core/claimledger/fold.go:104`) refuses a whole proposal when the host version differs, even if every session involved has a sharing reason. Only another worker write can refresh it. A finished worker never writes again.

Any host write between the worker's last write and its fold causes this. **The simplest case is two workers of one caller on the same item: folding the first makes the second stale.**

I ran the same tests on three commits:

| Case | `ed44fa9` | Base | This branch |
|---|---|---|---|
| A and B both finish, then A and B fold: history rows for B | 1 | 0 | **0** |
| Can a sweep delete B's run folder afterwards? | yes, already folded | no, kept | **yes, and B's history is lost** |
| B completes the item, A folds first: owners of the completed item | none | `host`, `wa` | **`host`, `wa`** |
| The host session switches before the worker's fold: history rows for the worker | 1 | 0 | **0** |

- The refusal itself came with base. **This branch adds the permanent loss**, because a refusal now advances `FoldedAt` (`internal/delegate/container/fold.go:94`).
- The host caller sees one line that says "stale". It does not say that history was dropped, and no command can apply it.
- `claim-ledger.md` says an unapplied proposal keeps its rows "so the worker's history survives". That holds only if the worker writes again.
- Stopping a worker still closes the claims of that worker's own sessions, so a dead worker does not stay an owner on that path. Its siblings and the host session do.

**Suggested fix**, in the host's fold, so that the worker still only proposes:

1. Apply closed rows by episode ID at any version. They are history and cannot make an owner.
2. Apply the end of the worker's own episode at any version, also by ID.
3. When the version moved, check an open row against the current holder and its sharing reasons. Refuse only when there is no reason.
4. Record which episode IDs a whole-item completion saw. At a newer version, close only those. This keeps `TestFoldStaleCompletion` correct.
5. Do not let a sweep delete a run folder whose rows were refused and not recorded.

Steps 1, 2, 4 and 5 are enough to unblock the merge. Step 3 fixes E2.

### E2. Medium: a permitted sibling is blocked while it works

Same cause. Two siblings start one item, the host folds A, then B is refused as stale although it may share.

- B's next `Write` is denied until B runs the start command again. The message says so, and the restart works.
- It happens when B's only claim is its own, which is how a delegate worker starts: `delegate` removes the session family from its environment. A worker whose family root holds the item is not blocked.
- On base B is blocked too, already from its first write. On `ed44fa9` both folded.

## 3. Host side

### Loop

The fourth review's loop, 25 seconds, unchanged:

| Reader | Reads | Zero owners | Two owners | Errors |
|---|---|---|---|---|
| Holders on the host | 33,189 | 0 | 0 | 0 |
| Database projection | 507 | 0 | 0 | 0 |
| Holders from a container process | 39,449 | 0 | 0 | 0 |

| Writer | Count |
|---|---|
| Transfers applied | 930 |
| Transfers that lost the race | 333 |
| Foreign opens refused | 3,768 |
| Foreign opens wrongly granted | 0 |
| Ends of former owners | 1,298 |
| Late ends aimed at the current owner | 2,045 |
| Folds applied | 392 |
| Folds refused as stale | 400 |
| Folds skipped by the test | 188 |

The branch's own `TestOwnershipLoop`, whose worker also writes a file through the real hook, passed 28 of 28 runs.

### Kill and retry

`SIGKILL` at each commit notice, as in the fourth review, and also at each write and folder-sync point that `fsprobe` reports:

| Operation | Points, fourth review's test | Points, wider test | Wrong owner after kill or retry |
|---|---|---|---|
| Transfer | 3 | 7 | 0 |
| Session end | 2 | 5 | 0 |
| Fold of a completion plus replacement | 3 | 7 | 0 |
| Fold that is refused | not run | 1 | 0 |
| Archive | not run | 3 | 0, no row lost |
| Migration | 9 | not run | 0 |

Two processes migrating together: 12 rounds, 540 items, 0 wrong.

I did not kill between two shard removals inside one archive. By reading, a repeat is safe, because rows merge by ID.

## 4. Power cut and archive

**Is the parent directory synced? Yes.**

- `WriteFileAtomic` and `htmlledger.WriteAll` both rename through `Replace`, which syncs the folder. `AppendRow` syncs it when the file is new.
- The brief and the handoff log are now synced, and the brief comes before the receipt.
- I did not simulate a power cut. This is from reading and from the sync points.

**Does archive removal recheck under the lock? Yes.**

- It locks up to 64 shards, reads each again, merges, removes, then releases. It leaves the lock files.
- Six writers against two archivers for six seconds: **0 of 2,027 episodes lost**. On base the same test lost **827 of 2,632**.

### Cost with 1,400 items

Whole hook process, 25 runs each, builds alternating:

| Hook | Base median | Branch median | Base p90 | Branch p90 |
|---|---|---|---|---|
| `Write`, session holds the item | 46.3 ms | 46.8 ms | 53.2 | 52.9 |
| `Write`, session holds nothing (blocked) | 45.3 ms | **71.9 ms** | 50.1 | 83.9 |
| Session start | 36.3 ms | 37.6 ms | 70.1 | 66.9 |
| Session end | 58.6 ms | 56.3 ms | 65.0 | 65.7 |

Inside the ledger, second of two runs, 100 repeats:

| Operation | Base | Branch |
|---|---|---|
| Start an item | 4.33 ms | 4.22 ms |
| End a session with one claim | 16.77 ms | 16.84 ms |
| Archive 1,400 shards (two runs) | 122 and 164 ms | 488 and 473 ms |

- **The power-cut change does not show in hook time here.** One full switch has 9 reported sync points and took 10.6 ms in total.
- This is a Linux virtual disk. macOS flushes cost more, and I did not measure them.

### E3. Low: a blocked write reads every holder three times

The claim scan reads all holders, then `holderUnread` (`core/hooks/yolo_guard_claims.go:165`) and `unusableClaims` (`:59`) each scan them again. Keep the damaged list from the first read.

### E5. Low: archive is slower

The archive file is rewritten once per 64 shards, so 22 times for 1,400. `claims archive` is the only caller, so no hook pays for it.

## 5. Other findings

**E4. Low, older: one session can hold an item twice.** If a worker session resumes in a new run folder and starts the item that the host still lists for it, the host ends up with owners `[wa wa]`. Releasing it once leaves one. `openLocked` (`core/claimledger/audit.go:100`) looks for a renewal only in the worker's own file. The same happens on base and on `ed44fa9`. By reading, an ordinary resume closes the old claims first, so this needs an old run that was never closed.

**E6. Low: two notes.**

- `SyncDir` ignores `EINVAL` and "unsupported" errors. Any other sync error makes `WriteFileAtomic` report failure after the new file is already in place. Some shared mounts may do this. A retry is safe.
- `TestOwnershipLoop` needs at least one applied fold in five seconds. In 28 passing runs it got exactly one fold in six of them, so a slow machine may fail it. Run it until the first fold, with a longer limit.

### Lock order

**I found no cycle.**

- Archive is new: several shards in sorted order, then the archive file. No other path holds two shards, or takes a shard while it holds the archive lock.
- Fold is unchanged: fold lock, session ledger (released), item, shard. The refusal file is written under the item lock and takes no lock.
- The wait receipt takes only the delegation ledger's lock, after printing.

### Size limits, compared with base

- New files over 500 lines: **none**. No file crossed 500.
- New functions over 50 lines: **none**. No function crossed 50 or grew past it.
- `internal/gate/check.go` was already over and grew from 775 to 782 lines.

## Build, vet and tests

```
root build rc=0
root vet rc=0
core build rc=0
core vet rc=0
```

`scripts/go-test-streaming.sh` on the seven packages, with the session variables unset:

```
ok  	github.com/shakestzd/wipnote/core/claimledger	0.752s
ok  	github.com/shakestzd/wipnote/core/sessionmove	0.030s
ok  	github.com/shakestzd/wipnote/core/delegationledger	0.289s
ok  	github.com/shakestzd/wipnote/internal/delegate/container	0.329s
ok  	github.com/shakestzd/wipnote/core/hooks	29.430s
ok  	github.com/shakestzd/wipnote/internal/delegate/session	64.168s
--- FAIL: TestNoteReadOnlyLock (0.00s)
--- FAIL: TestTaskClaimWarning (0.02s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	127.163s
rc=1
```

5,149 tests and subtests passed, 19 were skipped and 2 failed. **Both failures come from my environment:** I ran as root, which ignores read-only file modes. The fourth review found the same two. Both pass with that privilege dropped:

```
--- PASS: TestNoteReadOnlyLock (0.00s)
--- PASS: TestTaskClaimWarning (0.01s)
PASS
```

I reran those two tests that way, not the whole package. The three session tests that failed inside Claude Code last time now pass with `CLAUDE_CODE_SESSION_ID` set.

## What I did not check

- A real container, a bind mount, or a live Claude Code, Codex or Antigravity session. Container mode was simulated with its environment variables.
- A real power cut, a full disk, or a read-only store.
- Windows and macOS, including the cost of a folder sync there.
- E1 through a live `delegate spawn`. I reproduced it through the real `Fold` and the check that a sweep uses, and I did not run the sweep itself.
- An old and a new binary side by side. The host's applied-proposal field changed its name and shape since base, so a run folded by a base build can be refused once after an upgrade.
- Other packages' tests, and `wipnote check --gate`.

## Throwaway tests

None of these are on the reviewed branch. The fourth review's files were used unchanged, from its appendix.
Put each file in the folder named above it, run with `-run TestR5 -v`, and read the `RESULT` lines. They report behaviour and do not fail on a defect.

In the kill test, `workerstart` prints `WRONG` three times. That is E4, not a kill fault: the owner is doubled on the retry.

### internal/delegate/container/r5b_fold_test.go

```go
package container

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
)

type r5p struct {
	t   *testing.T
	dir string
	s   *claimledger.Store
}

func (p r5p) host() { p.t.Setenv(containerwrite.PlaceEnv, "") }
func (p r5p) in(run string) {
	p.t.Setenv(containerwrite.RunEnv, filepath.Base(run))
	p.t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
}
func (p r5p) open(sid string, sh ...claimledger.Sharing) claimledger.Episode {
	e, _, err := p.s.Open(sid, claimledger.Episode{SessionID: sid, AgentID: "root", WorkItemID: "item"}, sh...)
	if err != nil {
		p.t.Fatal(err)
	}
	return e
}
func (p r5p) own() (out []string) {
	rows, _ := p.s.ReadActiveShards()
	for _, e := range rows {
		out = append(out, e.SessionID)
	}
	return
}
func (p r5p) hist(sid string) (n int) {
	rows, _ := p.s.ReadAll()
	for _, e := range rows {
		if e.SessionID == sid {
			n++
		}
	}
	return
}
func r5new(t *testing.T) (r5p, string, string, claimledger.Sharing) {
	dir, a := foldProject(t)
	b := filepath.Join(filepath.Dir(a), "dlg-bbbbbbbbbbbb")
	os.MkdirAll(b, 0o700)
	p := r5p{t, dir, claimledger.NewStore(dir)}
	fam := map[string]string{"wa": "host", "wb": "host", "host2": "host"}
	for x := range fam {
		if err := agent.RegisterSessionFamily(filepath.Dir(dir), x, "host"); err != nil {
			t.Fatal(err)
		}
	}
	return p, a, b, claimledger.Sharing{Families: fam}
}

// Both siblings are still working when the host folds them.
func TestR5bLiveSiblingBlocked(t *testing.T) {
	p, a, b, sh := r5new(t)
	p.host()
	p.open("host")
	p.in(a)
	p.open("wa", sh)
	p.in(b)
	p.open("wb", sh)
	p.host()
	_, ea := Fold(p.dir, a)
	_, eb := Fold(p.dir, b)
	p.in(b)
	t.Logf("RESULT live siblings: A=%v B=%v; claims B sees=%v", ea, eb, p.own())
}

// One worker finishes; the host session switches before the fold.
func TestR5bHostSwitchBeforeFold(t *testing.T) {
	p, a, _, sh := r5new(t)
	p.host()
	h := p.open("host")
	p.in(a)
	p.open("wa", sh)
	p.s.CloseAllForSession("wa", "wa", claimledger.OutcomeReleased, time.Now())
	p.host()
	p.open("host2", claimledger.Sharing{Transfer: h.ID})
	_, ea := Fold(p.dir, a)
	t.Logf("RESULT switch before fold: %v; worker history rows=%d owners=%v", ea, p.hist("wa"), p.own())
}

// Worker completes the item; a permitted sibling was folded in between.
func TestR5bCompletionLost(t *testing.T) {
	p, a, b, sh := r5new(t)
	p.host()
	p.open("host")
	p.in(a)
	p.open("wa", sh)
	p.in(b)
	p.open("wb", sh)
	p.s.CloseWorkItem("item", claimledger.OutcomeCompleted, time.Now(), time.Time{})
	p.host()
	_, ea := Fold(p.dir, a)
	_, eb := Fold(p.dir, b)
	t.Logf("RESULT completion by B after A folds: A=%v B=%v; owners of the completed item=%v", ea, eb, p.own())
}

func TestR5bResumedRun(t *testing.T) {
	p, a, b, _ := r5new(t)
	p.in(a)
	p.open("wa")
	p.host()
	Fold(p.dir, a)
	p.in(b)
	p.open("wa")
	p.host()
	Fold(p.dir, b)
	t.Logf("RESULT resumed session, new run folder: owners=%v", p.own())
}
```

### internal/delegate/container/r5_probe_test.go

```go
package container

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
)

// Two workers of one caller hold one item and both finish before a fold.
func TestR5SiblingsRealFold(t *testing.T) {
	dir, runA := foldProject(t)
	runB := filepath.Join(filepath.Dir(runA), "dlg-bbbbbbbbbbbb")
	os.MkdirAll(runB, 0o700)
	s := claimledger.NewStore(dir)
	t.Setenv(containerwrite.PlaceEnv, "")
	if _, _, err := s.Open("host", claimledger.Episode{SessionID: "host", AgentID: "root", WorkItemID: "item"}); err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{"wa", "wb"} {
		if err := agent.RegisterSessionFamily(filepath.Dir(dir), x, "host"); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range [][2]string{{runA, "wa"}, {runB, "wb"}} {
		t.Setenv(containerwrite.RunEnv, filepath.Base(x[0]))
		t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
		if _, _, err := s.Open(x[1], claimledger.Episode{SessionID: x[1], AgentID: "root", WorkItemID: "item"}, claimledger.Sharing{Families: map[string]string{"wa": "host", "wb": "host"}}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CloseAllForSession(x[1], x[1], claimledger.OutcomeReleased, time.Now()); err != nil {
			t.Fatal(err)
		}
		t.Setenv(containerwrite.PlaceEnv, "")
	}
	old := time.Now().Add(-time.Minute)
	for _, r := range []string{runA, runB} {
		for _, f := range ownFiles(r) {
			os.Chtimes(f, old, old)
		}
	}
	_, ea := Fold(dir, runA)
	_, eb := Fold(dir, runB)
	rows, _ := s.ReadAll()
	n := map[string]int{}
	for _, e := range rows {
		n[e.SessionID]++
	}
	t.Logf("RESULT A err=%v | B err=%v | host history rows wa=%d wb=%d | sweep may delete A=%v B=%v", ea, eb, n["wa"], n["wb"], !Unfolded(runA), !Unfolded(runB))
}
```

### core/claimledger/r5_probe_test.go

```go
package claimledger

import (
	"errors"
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
	"github.com/shakestzd/wipnote/core/fsprobe"
)

func r5own(t *testing.T, s *Store, item string) []string {
	rows, err := s.ReadActiveShards()
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range rows {
		if e.WorkItemID == item {
			out = append(out, e.SessionID)
		}
	}
	return out
}
func r5place(t *testing.T, run string) {
	if run == "" {
		t.Setenv(containerwrite.PlaceEnv, "")
		return
	}
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	t.Setenv(containerwrite.RunEnv, filepath.Base(run))
}
func r5hist(t *testing.T, s *Store, session string) (n int) {
	rows, err := s.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range rows {
		if e.SessionID == session {
			n++
		}
	}
	return
}

// A worker with no sharing reason completes somebody else's item.
func TestR5StrangerCompletes(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	s.Open("host", Episode{WorkItemID: "item", SessionID: "host", AgentID: "root"})
	r5place(t, run)
	_, _, oerr := s.Open("w", Episode{WorkItemID: "item", SessionID: "w", AgentID: "root"})
	n, err := s.CloseWorkItem("item", OutcomeCompleted, time.Now(), time.Time{})
	r5place(t, "")
	a, b, ferr := s.FoldProposals(run, Sharing{})
	t.Logf("RESULT stranger: start=%v complete=%d/%v fold=%d/%d err=%v owners=%v", oerr, n, err, a, b, ferr, r5own(t, s, "item"))
	// host stranger parity
	s.Open("host2", Episode{WorkItemID: "item2", SessionID: "host2", AgentID: "root"})
	n, err = s.CloseWorkItem("item2", OutcomeCompleted, time.Now(), time.Time{})
	t.Logf("RESULT host process completes a foreign item at ledger level: n=%d err=%v owners=%v", n, err, r5own(t, s, "item2"))
}

// Two permitted workers share an item. Both finish before the host folds.
func TestR5SiblingLastWord(t *testing.T) {
	dir, runA, _ := claimProject(t)
	s := NewStore(dir)
	runB := filepath.Join(filepath.Dir(runA), "dlg-bbbbbbbbbbbb")
	os.MkdirAll(runB, 0o700)
	fam := Sharing{Delegates: map[string]bool{"host": true, "a": true, "b": true}}
	s.Open("host", Episode{WorkItemID: "item", SessionID: "host", AgentID: "root"})
	for r, sid := range map[string]string{runA: "a", runB: "b"} {
		r5place(t, r)
		if _, _, err := s.Open(sid, Episode{WorkItemID: "item", SessionID: sid, AgentID: "root"}, fam); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CloseAllForSession(sid, sid, OutcomeReleased, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	r5place(t, "")
	_, _, ea := s.FoldProposals(runA, fam)
	_, _, eb := s.FoldProposals(runB, fam)
	_, _, eb2 := s.FoldProposals(runB, fam)
	t.Logf("RESULT siblings: A=%v B=%v B again=%v; history rows on host a=%d b=%d owners=%v", ea, eb, eb2, r5hist(t, s, "a"), r5hist(t, s, "b"), r5own(t, s, "item"))
}

// A folded worker ends after another writer moved the item, and a further
// host write lands between its end and the fold.
func TestR5EndRefusedLeavesDeadOwner(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	fam := Sharing{Delegates: map[string]bool{"host": true, "h2": true, "w": true}}
	s.Open("host", Episode{WorkItemID: "item", SessionID: "host", AgentID: "root"})
	r5place(t, run)
	s.Open("w", Episode{WorkItemID: "item", SessionID: "w", AgentID: "root"}, fam)
	r5place(t, "")
	_, _, e1 := s.FoldProposals(run, fam)
	r5place(t, run)
	n, err := s.CloseAllForSession("w", "w", OutcomeAbandoned, time.Now())
	r5place(t, "")
	_, _, e2 := s.Open("h2", Episode{WorkItemID: "item", SessionID: "h2", AgentID: "root"}, fam)
	_, _, e3 := s.FoldProposals(run, fam)
	t.Logf("RESULT worker end: first fold=%v end=%d/%v host write=%v last fold=%v owners=%v", e1, n, err, e2, e3, r5own(t, s, "item"))
	res, _ := s.Reconcile(func(r string) bool { return r != "w" }, time.Now())
	t.Logf("RESULT reconcile after that: closed=%d owners=%v", res.Episodes, r5own(t, s, "item"))
}

// Archive against live writers.
func TestR5ArchiveRace(t *testing.T) {
	s := testStore(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	made := map[string]bool{}
	stop := make(chan struct{})
	archived := 0
	for w := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sid, it := fmt.Sprintf("s%d", w), fmt.Sprintf("i%d", w)
			for {
				select {
				case <-stop:
					return
				default:
				}
				e, _, err := s.Open(sid, Episode{WorkItemID: it, SessionID: sid, AgentID: "root"})
				if err == nil {
					_, err = s.Close(sid, sid, "root", it, OutcomeReleased, time.Now())
				}
				if err != nil {
					t.Error(err)
				}
				mu.Lock()
				made[e.ID] = true
				mu.Unlock()
			}
		}()
	}
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				r, err := s.Archive(time.Now().Add(time.Hour), func(string) bool { return false }, true)
				if err != nil {
					t.Error(err)
				}
				mu.Lock()
				archived += len(r.Candidates)
				mu.Unlock()
			}
		}()
	}
	time.Sleep(6 * time.Second)
	close(stop)
	wg.Wait()
	rows, _ := s.ReadAll()
	lost := 0
	have := map[string]bool{}
	for _, e := range rows {
		have[e.ID] = true
	}
	for id := range made {
		if !have[id] {
			lost++
		}
	}
	t.Logf("RESULT archive race: %d episodes, %d shards archived, lost=%d", len(made), archived, lost)
}

// ---- SIGKILL before every write, sync or rename that fsprobe reports
func TestR5Child(t *testing.T) {
	dir := os.Getenv("R5_DIR")
	if dir == "" {
		return
	}
	kill, _ := strconv.Atoi(os.Getenv("R5_KILL"))
	n := 0
	fsprobe.Set(func(op fsprobe.Op, p string) {
		if op == fsprobe.OpRead {
			return
		}
		if n++; n == kill {
			syscall.Kill(os.Getpid(), syscall.SIGKILL)
			select {}
		}
	})
	OnCommit = func(_, _, p string) { // after each ledger write too
		if n++; n == kill {
			syscall.Kill(os.Getpid(), syscall.SIGKILL)
			select {}
		}
	}
	err := r5op(NewStore(dir), os.Getenv("R5_OP"), os.Getenv("R5_RUN"))
	fmt.Println("CHILD", n, err)
}

func r5op(s *Store, op, run string) error {
	var err error
	switch op {
	case "transfer":
		rows, _ := s.ReadActiveShards()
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
		_, _, err = s.FoldProposals(run, Sharing{})
	case "refuse":
		_, _, err = s.FoldProposals(run, Sharing{})
		var r *Refusal
		if errors.As(err, &r) {
			err = nil
		} else {
			err = fmt.Errorf("not refused: %v", err)
		}
	case "archive":
		_, err = s.Archive(time.Now().Add(time.Hour), func(string) bool { return false }, true)
	case "workerstart":
		os.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
		os.Setenv(containerwrite.RunEnv, filepath.Base(run))
		_, _, err = s.Open("a", Episode{WorkItemID: "item", SessionID: "a", AgentID: "root"})
		os.Setenv(containerwrite.PlaceEnv, "")
		if err == nil && os.Getenv("R5_DIR") == "" {
			_, _, err = s.FoldProposals(run, Sharing{})
		}
	}
	return err
}

func TestR5KillEverywhere(t *testing.T) {
	for _, op := range []string{"transfer", "end", "fold", "refuse", "archive", "workerstart"} {
		points, wrong := 0, 0
		for k := 1; k < 60; k++ {
			dir, run, _ := claimProject(t)
			s := NewStore(dir)
			r5place(t, "")
			mustOpen(t, s, "a", "a", "root", "item", time.Now().Add(-time.Hour))
			wantMid, wantEnd := "[a]", "[a]"
			switch op {
			case "transfer", "fold":
				wantEnd = "[b]"
			case "end":
				wantEnd = "[]"
			}
			if op == "fold" || op == "refuse" {
				r5place(t, run)
				if op == "fold" {
					s.CloseWorkItem("item", OutcomeCompleted, time.Now(), time.Time{})
				}
				if _, _, err := s.Open("b", Episode{WorkItemID: "item", SessionID: "b", AgentID: "root"}, Sharing{Delegates: map[string]bool{"a": true}}); err != nil {
					t.Fatal(err)
				}
				r5place(t, "")
			}
			if op == "archive" {
				for _, x := range []string{"x1", "x2", "x3"} {
					mustOpen(t, s, x, x, "root", "i"+x, time.Now().Add(-time.Hour))
					s.Close(x, x, "root", "i"+x, OutcomeReleased, time.Now())
				}
			}
			h0, _ := s.ReadAll()
			c := exec.Command(os.Args[0], "-test.run=^TestR5Child$", "-test.v")
			c.Env = append(os.Environ(), "R5_DIR="+dir, "R5_OP="+op, "R5_KILL="+strconv.Itoa(k), "R5_RUN="+run)
			out, err := c.CombinedOutput()
			if err == nil {
				break
			}
			if ws, ok := err.(*exec.ExitError).Sys().(syscall.WaitStatus); !ok || ws.Signal() != syscall.SIGKILL {
				t.Fatalf("%s", out)
			}
			points++
			mid := fmt.Sprint(r5own(t, s, "item"))
			rerr := r5op(s, op, run)
			end := fmt.Sprint(r5own(t, s, "item"))
			h1, _ := s.ReadAll()
			if mid != wantMid && mid != wantEnd || end != wantEnd || rerr != nil || len(h1) < len(h0) {
				wrong++
				t.Logf("WRONG %s kill %d mid=%s end=%s retry=%v rows %d->%d", op, k, mid, end, rerr, len(h0), len(h1))
			}
		}
		t.Logf("RESULT kill %s: points=%d wrong=%d", op, points, wrong)
	}
}

// One worker process-like actor races constant folds. Its last word must win.
func TestR5WorkerVersusFolds(t *testing.T) {
	dir, run, _ := claimProject(t)
	exe := os.Args[0]
	s := NewStore(dir)
	refused, folds := 0, 0
	for i := range 25 {
		c := exec.Command(exe, "-test.run=^TestR5WorkerProc$", "-test.v")
		c.Env = append(os.Environ(), "R5W_DIR="+dir, containerwrite.PlaceEnv+"="+containerwrite.PlaceContainer, containerwrite.RunEnv+"="+filepath.Base(run), "R5W_END="+strconv.Itoa(i%2))
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- c.Wait() }()
		for alive := true; alive; {
			select {
			case err := <-done:
				alive = false
				if err != nil {
					t.Error("worker", err)
				}
			default:
			}
			_, _, err := s.FoldProposals(run, Sharing{})
			folds++
			if err != nil {
				refused++
				t.Logf("round %d %v", i, err)
			}
		}
		want := "[w]"
		if i%2 == 1 {
			want = "[]"
		}
		if got := fmt.Sprint(r5own(t, s, "zz")); got != want {
			t.Errorf("WRONG round %d: owners %s want %s", i, got, want)
		}
	}
	all, _ := s.ReadAll()
	seen := map[string]bool{}
	open := 0
	for _, e := range all {
		if e.WorkItemID == "zz" {
			seen[e.ID] = true
			if e.IsOpen() {
				open++
			}
		}
	}
	t.Logf("RESULT worker vs folds: folds=%d refusals=%d episodes on host=%d (written %d) open=%d", folds, refused, len(seen), 25*8, open)
}

func TestR5WorkerProc(t *testing.T) {
	if os.Getenv("R5W_DIR") == "" {
		return
	}
	s := NewStore(os.Getenv("R5W_DIR"))
	for i := range 8 {
		if _, _, err := s.Open("w", Episode{WorkItemID: "zz", SessionID: "w", AgentID: "root"}); err != nil {
			t.Fatal(err)
		}
		if i == 7 && os.Getenv("R5W_END") == "0" {
			return
		}
		if _, err := s.Close("w", "w", "root", "zz", OutcomeReleased, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

// A resumed worker session, in a new run folder, starts the item it still holds.
func TestR5ResumedRunStartsAgain(t *testing.T) { r5resumed(t) }
func r5resumed(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	r5place(t, run)
	s.Open("w", Episode{WorkItemID: "item", SessionID: "w", AgentID: "root"})
	r5place(t, "")
	_, _, e1 := s.FoldProposals(run, Sharing{})
	run2 := filepath.Join(filepath.Dir(run), "dlg-cccccccccccc")
	os.MkdirAll(run2, 0o700)
	r5place(t, run2)
	_, wrote, e2 := s.Open("w", Episode{WorkItemID: "item", SessionID: "w", AgentID: "root"})
	r5place(t, "")
	_, _, e3 := s.FoldProposals(run2, Sharing{})
	t.Logf("RESULT resumed run: %v %v %v wrote=%v owners=%v", e1, e2, e3, wrote, r5own(t, s, "item"))
	r5place(t, run2)
	s.Close("w", "w", "root", "item", OutcomeReleased, time.Now())
	r5place(t, "")
	_, _, e4 := s.FoldProposals(run2, Sharing{})
	t.Logf("RESULT resumed run releases its item: %v owners=%v", e4, r5own(t, s, "item"))
}
```

### core/claimledger/r5_bench_test.go

```go
package claimledger

import (
	"fmt"
	"os"
	"sort"
	"testing"
	"time"
)

func r5med(v []time.Duration) string {
	sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	return fmt.Sprintf("median %.2f ms p90 %.2f ms max %.2f ms", float64(v[len(v)/2].Microseconds())/1e3, float64(v[len(v)*9/10].Microseconds())/1e3, float64(v[len(v)-1].Microseconds())/1e3)
}

func TestR5Cost(t *testing.T) {
	if os.Getenv("R5_COST") == "" {
		t.Skip()
	}
	s := testStore(t)
	old := time.Now().Add(-48 * time.Hour)
	for i := range 1400 {
		id := fmt.Sprintf("x%d", i)
		e := Episode{ID: NewEpisodeID(), SessionID: id, RootSessionID: id, AgentID: "root", WorkItemID: id, StartedAt: old, EndedAt: old.Add(time.Minute), Outcome: OutcomeReleased}
		if i == 0 {
			mustOpen(t, s, "seed", "seed", "root", "seed", old)
		}
		if err := writeAllLocked(s.ShardPath(id), []Episode{e}); err != nil {
			t.Fatal(err)
		}
		h := holder{Item: id, Sharers: map[string]string{}, Closed: []Episode{e}}
		if err := s.publish(&h); err != nil {
			t.Fatal(err)
		}
	}
	var open, cl, read []time.Duration
	for range 100 {
		a := time.Now()
		_, _, err := s.Open("me", Episode{SessionID: "me", AgentID: "root", WorkItemID: "mine"})
		b := time.Now()
		_, err2 := s.CloseAllForSession("me", "me", OutcomeReleased, time.Now())
		c := time.Now()
		s.ReadActiveShards()
		d := time.Now()
		if err != nil || err2 != nil {
			t.Fatal(err, err2)
		}
		open, cl, read = append(open, b.Sub(a)), append(cl, c.Sub(b)), append(read, d.Sub(c))
	}
	t.Logf("RESULT start: %s", r5med(open))
	t.Logf("RESULT session end, one claim: %s", r5med(cl))
	t.Logf("RESULT read current claims: %s", r5med(read))
	a := time.Now()
	r, err := s.Archive(time.Now().Add(-time.Hour), func(string) bool { return false }, true)
	t.Logf("RESULT archive %d shards: %v err=%v", len(r.Candidates), time.Since(a).Round(time.Millisecond), err)
}
```

### core/hooks/r5_sync_test.go

```go
package hooks

import (
	"github.com/shakestzd/wipnote/core/fsprobe"
	"testing"
	"time"
)

func TestR5SwitchSyncs(t *testing.T) {
	dir := resumeWorkProject(t)
	writeUsageHandoff(dir, ledgerTestSessionID, 100)
	newest, _ := readHandoffLog(dir)
	n := 0
	var spent time.Duration
	var at time.Time
	fsprobe.Set(func(op fsprobe.Op, p string) {
		if op == fsprobe.OpSync {
			n++
		}
	})
	defer fsprobe.Set(nil)
	at = time.Now()
	tx := ownershipSwitch{dir: dir, rec: newest[ledgerTestSessionID], to: "fresh", named: true, now: time.Now()}
	_, _, err := tx.run()
	spent = time.Since(at)
	t.Logf("RESULT one switch: %d added sync points, %v err=%v", n, spent, err)
}
```

### e2e5.sh (arguments: a built wipnote binary, a scratch folder)

```bash
set -u
BIN=$1; W=$(mktemp -d $2/e2e.XXXX); export HOME=$W/home; mkdir -p $HOME $W/p; cd $W/p
for v in $(env | grep -oE '^(CLAUDE|WIPNOTE|CODEX)[A-Z_0-9]*'); do unset $v; done
export WIPNOTE_NO_AUTO_WRITER=1
git init -q . ; git config user.email t@example.com; git config user.name t; echo 'module x' > go.mod; git add -A; git commit -qm i
$BIN init --in-repo >/dev/null 2>&1
T=$($BIN track create "T" 2>&1 | grep -oE 'trk-[0-9a-f]+' | head -1)
F=$($BIN feature create "F" --track $T --why w --done-when d --standalone test 2>&1 | grep -oE 'feat-[0-9a-f]+' | head -1)
R=dlg-0123456789ab; mkdir -p .wipnote/delegate/runs/$R; echo "item $F"
C="env WIPNOTE_DELEGATE_PLACE=container WIPNOTE_DELEGATE_RUN=$R CLAUDE_SESSION_ID=work-1 CLAUDE_CODE_SESSION_ID=work-1 WIPNOTE_SESSION_ID=work-1 CLAUDE_PROJECT_DIR=$W/p"
H="env CLAUDE_CODE_SESSION_ID=host-1 CLAUDE_SESSION_ID=host-1 WIPNOTE_SESSION_ID=host-1"
w(){ echo "{\"session_id\":\"work-1\",\"hook_event_name\":\"PreToolUse\",\"tool_name\":\"Write\",\"tool_input\":{\"file_path\":\"$W/p/a.go\",\"content\":\"x\"},\"cwd\":\"$W/p\"}" | $C $BIN hook pretooluse 2>&1 | head -c 900; echo; }
echo "{\"session_id\":\"work-1\",\"hook_event_name\":\"SessionStart\",\"source\":\"startup\",\"cwd\":\"$W/p\"}" | $C $BIN hook session-start >/dev/null 2>&1
echo "1 worker start:"; $C $BIN feature start $F 2>&1 | tail -3
echo "2 worker Write:"; w
echo "3 host start --force:"; $H $BIN feature start $F --force 2>&1 | tail -2
echo "4 host delegate list stderr:"; $H $BIN delegate list 2>&1 >/dev/null| tail -4
echo "5 worker Write after refusal:"; w
echo "6 worker start again:"; $C $BIN feature start $F 2>&1 | tail -4
echo "7 owners:"; $H $BIN claims list --work-item $F 2>&1 | tail -4
echo "8 worker completes the item it does not hold:"; $C $BIN feature complete $F 2>&1 | tail -4
$H $BIN delegate list 2>&1 | tail -3
echo "9 owners:"; $H $BIN claims list --work-item $F 2>&1 | tail -4
```

### perf.sh (argument: a folder that holds wn-base and wn-fix)

```bash
set -u
# args: outdir ; builds one project with 1400 items + holders
S=$1; W=$S/perf; mkdir -p $W/p $W/home; export HOME=$W/home; cd $W/p
for v in $(env | grep -oE '^(CLAUDE|WIPNOTE|CODEX)[A-Z_0-9]*'); do unset $v; done
export WIPNOTE_NO_AUTO_WRITER=1
git init -q .; git config user.email t@example.com; git config user.name t; echo 'module x' > go.mod; git add -A; git commit -qm i
$S/wn-fix init --in-repo >/dev/null 2>&1
T=$($S/wn-fix track create T 2>&1 | grep -oE 'trk-[0-9a-f]+' | head -1)
F=$($S/wn-fix feature create F --track $T --why w --done-when d --standalone test 2>&1 | grep -oE 'feat-[0-9a-f]+' | head -1)
CLAUDE_CODE_SESSION_ID=own-1 CLAUDE_SESSION_ID=own-1 WIPNOTE_SESSION_ID=own-1 $S/wn-fix feature start $F 2>&1 | tail -2
echo $F > $W/item
python3 - $F <<'P'
import sys,glob,json,os
F=sys.argv[1]; src=open(f'.wipnote/features/{F}.html').read().replace('data-status="in-progress"','data-status="done"')
h=json.load(open(glob.glob('.wipnote/claims/holder-*.json')[0]))
for i in range(1399):
    n=f'feat-{i+0x10000000:08x}'
    open(f'.wipnote/features/{n}.html','w').write(src.replace(F,n))
    d=json.loads(json.dumps(h).replace(F,n)); a=d['Active'][0]; a['ID']=f'ep-{i:016x}'; a['SessionID']=a['RootSessionID']=f's-{i%200}'
    a['EndedAt']=a['StartedAt']; a['Outcome']='released'; d['Closed']=[a]; d['Active']=[]; d['Root']='' ; d['Version']=2
    json.dump(d,open(f'.wipnote/claims/holder-{n}.json','w'))
P
ls .wipnote/features | wc -l; ls .wipnote/claims/holder-* | wc -l
```

### perf.py (same argument)

```python
import subprocess,time,json,os,statistics as st,sys
S=sys.argv[1]; P=S+'/perf/p'; F=open(S+'/perf/item').read().strip()
env={k:v for k,v in os.environ.items() if not k.startswith(('CLAUDE','WIPNOTE','CODEX'))}; env.update(HOME=S+'/perf/home',WIPNOTE_NO_AUTO_WRITER='1',CLAUDE_PROJECT_DIR=P)
def ev(name,sid,**k): return json.dumps(dict(session_id=sid,hook_event_name=name,cwd=P,**k))
W=lambda sid: (['hook','pretooluse'],ev('PreToolUse',sid,tool_name='Write',tool_input=dict(file_path=P+'/a.go',content='x')),sid)
n=[0]
def sess():
    n[0]+=1; sid=f'new-{os.getpid()}-{n[0]}'; return (['hook','session-start'],ev('SessionStart',sid,source='startup'),sid)
cases={'Write, session holds the item':lambda:W('own-1'),'Write, session holds nothing (blocked)':lambda:W('nobody-1'),'session-start':sess,
 'session-end':lambda:(['hook','session-end'],ev('SessionEnd',f'new-{os.getpid()}-{n[0]}',reason='other'),'x')}
res={}
for r in range(25):
    for c,f in cases.items():
        for b in (('wn-base','wn-fix') if r%2 else ('wn-fix','wn-base')):
            a,i,sid=f(); e=dict(env,CLAUDE_CODE_SESSION_ID=sid,CLAUDE_SESSION_ID=sid)
            t=time.perf_counter(); subprocess.run([S+'/'+b]+a,input=i.encode(),env=e,cwd=P,capture_output=True); res.setdefault((c,b),[]).append((time.perf_counter()-t)*1e3)
for c in cases:
    for b in('wn-base','wn-fix'):
        v=sorted(res[c,b]); print(f'{c:42} {b:8} median {st.median(v):6.1f} ms  p90 {v[int(len(v)*.9)]:6.1f}')
```

### core/hooks/r5_guard_test.go

```go
package hooks

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
)

// A permitted sibling is refused as stale while it still works.
func TestR5SiblingWriteGuard(t *testing.T) {
	for _, family := range []bool{true, false} {
		dir := claimProject(t, briefItemID)
		s := claimledger.NewStore(filepath.Join(dir, ".wipnote"))
		run := filepath.Join(dir, ".wipnote", "delegate", "runs", "dlg-0123456789ab")
		if err := os.MkdirAll(run, 0o700); err != nil {
			t.Fatal(err)
		}
		share := claimledger.Sharing{Delegates: map[string]bool{"host": true, "wa": true, "wb": true}}
		open := func(sid string) {
			if _, _, err := s.Open(sid, claimledger.Episode{SessionID: sid, AgentID: "__root__", WorkItemID: briefItemID}, share); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv(containerwrite.PlaceEnv, "")
		open("host")
		if family {
			if err := agent.RegisterSessionFamily(dir, "wb", "host"); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv(containerwrite.RunEnv, filepath.Base(run))
		t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
		open("wb")
		t.Setenv(containerwrite.PlaceEnv, "")
		open("wa") // stands for the fold of sibling A
		_, _, err := s.FoldProposals(run, share)
		t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
		t.Logf("RESULT family root holds item=%v fold=%v blocked=%v", family, err, checkYoloWorkItemGuard("Write", "", true, "wb", filepath.Join(dir, "x.go"), dir) != "")
	}
}
```

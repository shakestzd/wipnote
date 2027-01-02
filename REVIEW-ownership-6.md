# Sixth review: claim ownership

Reviewed commit `9a4b0e35a` on `fix/ownership-review-5`, two commits on top of `5f52ba60e` ("base", the tip of `fix/ownership-review-4`).
Nothing on the reviewed branch was changed.

## Verdict: approve

**E1, E2 as reported, and E4 are fixed. I found nothing that blocks a merge.**

- **E1 is fixed.** The host finishes the last proposal of a finished worker, and no sweep deleted a run folder before its rows were on the host.
- **The host side did not regress.** No reader saw zero or two owners. No kill point left a wrong owner.

**Can follow later**

| # | Severity | What | New here? |
|---|---|---|---|
| F1 | Medium | A worker that was killed with its claim open still becomes the owner when the host version did **not** move | no, older |
| F2 | Low | A working sibling is still refused when nobody holds the item at its fold | no, the rest of E2 |
| F3 | Low | A crash in the last rebase can lose the refusal message | yes |
| F4 | Low | The pass over settled run folders is slower: 105 ms instead of 6 ms for 300 folders | yes |
| F5 | Low | A sweep that meets a second fold can report a file error or leave an almost empty folder | no, older |

## 1. E1: the last proposal of a finished worker

**Code:** `itemFold` in `core/claimledger/rebase.go`, `foldItem` and `Unsettled` in `core/claimledger/fold.go`, `RunEnded` in `internal/delegate/container/fold.go:140`, `Unfolded` in `internal/delegate/container/pending.go:35`.

### The fifth review's reproductions, unchanged, on both commits

| Case | Base | This branch |
|---|---|---|
| A and B both finish, A folds, B folds: history rows for B | 0 | **1** |
| B completes the item, A folds first: owners afterwards | `host`, `wa` | **none** |
| The host session switches before the fold: worker's history rows | 0 | **1** |
| The worker's own end after another host write: is the worker still an owner? | yes | **no** |

The real binary gives the same answer. Two container workers start and end one item, then `delegate list` folds them. Base shows only `wa` in `claims list` and prints "stale". This branch shows `wa` and `wb`.

### New attempts

**Another session holds the item.** A host session kept the item lock for 300 ms and moved the item to a stranger while the fold waited. The fold never finished early, and the stranger was the only owner each time.

| Worker's last word | Worker's history on the host | Folder settled |
|---|---|---|
| ended | released | yes |
| completed the item | completed, with a refusal that names the newer claim | yes |
| claim left open, run ended | expired, with a refusal | yes |
| claim left open, run still live | not yet, refused | no, so it is kept |

**A rebase that would create a second owner.** Random host and worker steps in two families that may never share an item, 45 seconds per run:

| | Base | Branch, run 1 | Branch, run 2 |
|---|---|---|---|
| Steps | 26,280 | 21,780 | 24,360 |
| Folds | 5,968 | 4,996 | 5,580 |
| Owners from two families | 0 | **0** | **0** |
| One session holds an item twice | 34 | **0** | **0** |
| Episodes missing after the last fold | 1,686 | **0** | **0** |
| A fold ended a claim newer than the completion | 0 | 0 | 0 |
| Finished worker became owner by a moved (rebased) fold | 0 | 0 | 0 |
| Finished worker became owner by an unmoved fold (F1) | 140 | 43 | 60 |

**A crash in the middle of the rebase.** `SIGKILL` after each rename that a fold makes and at each commit notice, then a retry. "Then moved" means that all owners left after the crash, and a stranger took the item or nobody did, before the retry.

| Fold | Points | Wrong after retry | Wrong when the host then moved |
|---|---|---|---|
| Ends only | 5 | 0 | 0 |
| Completion beside a newer claim | 8 | 0 | 0 |
| Completion that also ends a sibling | 11 | 0 | 0 |
| Live start beside a sibling | 5 | 0 | 0 |
| Live start refused, ends recorded | 6 | 0 | 0 |
| Open claim of an ended run | 6 | 0 | 0 |
| The same after a live refusal | 4 or 5 | 0 | 0 |
| Resumed session | 7 | 0 | 0 |

"Wrong" covers the owners, the history, and a folder that counts as settled while the host lacks a row.

**A sweep racing the fold.** 240 finished runs with 320 episodes, two fold loops, two sweep loops and one host writer:

| | Base | Branch (3 runs) |
|---|---|---|
| Episodes deleted before the host had them | 235 | **0, 0, 0** |
| Episodes lost at the end | 240 | **0, 0, 0** |

### The branch's tests on base

Six of the seven new tests in `fold_rebase_test.go` are for E1 and E2, and one is for E4. **All seven fail on base.**

## 2. E2 and E4

| # | Status | Code | Test | Fails on base |
|---|---|---|---|---|
| E2 working sibling blocked | **Fixed for the reported case**: an item that somebody permitted holds. F2 is what is left | `apply` and `start`, `rebase.go:30` and `:134` | `TestFoldBothWorkingSiblings` | yes |
| E4 one session holds an item twice | **Fixed** | `start`, `rebase.go:134` | `TestResumedRunHoldsItemOnce`, both fold orders | yes |

- E2: the fifth review's write-guard probe goes from `blocked=true` to `blocked=false`.
- E4: owners go from `[wa wa]` to `[wa]`, and one release now frees the item. The three `WRONG` lines in the fifth review's kill test are gone.
- E6, the test that could fail on a slow machine, is also fixed: the loop now runs until it covers every case, for at most 30 seconds.
- E3 and E5 were not claimed, and I did not recheck them.

## 3. Host side

### The fourth review's loop, unchanged, 25 seconds

Both commits ran at the same time, so the counts are lower than in the fifth review.

| Reader | Reads | Zero owners | Two owners | Errors |
|---|---|---|---|---|
| Holders on the host | 27,851 | 0 | 0 | 0 |
| Database projection | 452 | 0 | 0 | 0 |
| Holders from a container process | 34,465 | 0 | 0 | 0 |

| Writer | Branch | Base |
|---|---|---|
| Transfers applied | 591 | 616 |
| Transfers that lost the race | 288 | 293 |
| Foreign opens refused | 2,284 | 2,346 |
| Foreign opens wrongly granted | 0 | 0 |
| Ends of former owners | 775 | 799 |
| Late ends aimed at the current owner | 1,641 | 1,617 |
| Folds applied | 211 | 195 |
| Folds refused as stale | 231 | 281 |
| Folds skipped by the test | 128 | 140 |

### The branch's own `TestOwnershipLoop`

It passed 12 of 12 runs, in two processes at once: 315,007 reads, 1,510 transfers, 7,131 foreign starts refused, 818 folds applied, 114 refused, and 53 finished by the host. Every read found one owner.

### Kill and retry, the fifth review's test

| Operation | Points | Wrong owner |
|---|---|---|
| Transfer | 7 | 0 |
| Session end | 5 | 0 |
| Fold of a completion plus replacement | 7 | 0 |
| Refused fold | 1 | 0 |
| Archive | 3 | 0 |
| Worker start | 3 | 0 (base: 3, which was E4) |
| Migration, fourth review's test | 9 | 0 |

- Two processes migrating together: 12 rounds, 540 items, 0 wrong.
- Archive against live writers: 0 of 1,872 episodes lost.
- Worker against constant folds: 2,371 folds, 0 refusals.

## 4. Findings

### F1. Medium, older: a dead worker can still become the owner

A finished run's open claim is recorded as expired only when the host version moved (`case moved && ended`, `rebase.go:55`). When it did not move, `default` opens the claim, although the run has ended.

- **Reproduction with the real binary:** a worker starts a free item, is killed without a session end, and its exit file is written. `delegate list` folds it. `claims list` shows the claim as open, and another session's `feature start` is refused until it uses `--force`.
- Base does the same. The design text promises only that a rebase never does this, so the text is correct, but the result depends on whether an unrelated write came first.
- By reading, this affects one-shot container runs most: `Execute` writes the exit file before the fold, and closing a one-shot row closes no claims. A session worker is folded before its exit file is written, and its stop or loss then closes its claims in most cases.
- **Suggested fix:** record the starts as expired whenever the run has ended, moved or not. Add a test for the unmoved case.

### F2. Low: a working sibling is refused on a free item

A ends its claim on an item that no host session holds, and B is still working on it. Folding A moves the version. B's fold is then refused with "the item was claimed and released since" (`case moved && !held`, `rebase.go:57`), and B must start the item again.

- This is a deliberate rule in the design text: the item may be finished. Base refuses B too.
- **Suggested fix, if wanted:** refuse only when the host recorded a completion after B's start.

### F3. Low, new: a crash can lose the refusal message

The last rebase publishes the expired rows first and saves the refusal second. After a crash between the two, the retry finds every row on the host, marks the proposal as applied and reports nothing. This happened at 4 of 6 and 3 of 4 kill points for an ended run's open claim.

The ownership and the history are correct. Only the line "the worker ended, so the host kept its claim as history" is missing.

### F4. Low, new: the pass over settled folders is slower

`Unfolded` now reads every proposal and its host holder before it looks at file times. One `FoldPending` pass over 300 settled folders with one item each took a median of 104.6 ms, against 5.9 ms on base.

It runs in `delegate list` and at the end of a one-shot run, not in a hook. A sweep removes folders after seven days, which limits the number.

### F5. Low, older: a sweep that meets a second fold

Two processes can both decide to fold one folder. The first settles it, a sweep starts to delete it, and the second then writes `folded.json` there.

- The fold can report "no such file or directory", or the sweep stops for that pass with "directory not empty".
- On base this left 12 folders with little more than `folded.json`, which no later sweep removes because the exit file is gone. On this branch I saw both errors, and no such folder in the one run that looked for them.
- No claim is lost. The fold can check again under the fold lock that the exit file or a proposal is still there.

### A damaged proposal stays for ever

If a worker's own claim file does not parse, its folder is never swept and every fold prints the error. The design text says so, and base keeps it too. No command clears it.

### Lock order

**I found no cycle, and the branch adds no lock.** A fold still takes the fold lock, then the item, then a shard. The rebase runs inside the item lock that the fold already held. The settled check and the exit-file read take no lock.

### Size limits

- Files over 500 lines: **none added**. The largest changed file is `cmd/wipnote/claim_loop_test.go` with 350.
- Functions over 50 lines: **none added**. The longest in a changed file is 49 lines, and it is not new.

## Build, vet and tests

```
. build rc=0
. vet rc=0
core build rc=0
core vet rc=0
```

`scripts/go-test-streaming.sh` on the five packages, in a clean checkout:

```
ok  	github.com/shakestzd/wipnote/core/claimledger	0.794s
ok  	github.com/shakestzd/wipnote/internal/delegate/container	0.658s
ok  	github.com/shakestzd/wipnote/core/hooks	31.802s
ok  	github.com/shakestzd/wipnote/internal/delegate/session	65.110s
ok  	github.com/shakestzd/wipnote/cmd/wipnote	116.690s
suite rc=0
```

5,136 tests and subtests passed, 16 were skipped and **none failed**. I ran as root without the privilege to ignore file modes, and with the Claude, Codex and wipnote session variables unset. The two tests that failed for root in earlier reviews pass this way.

## What I did not check

- A real container, a bind mount, clock differences between container and host, or a live Claude Code, Codex or Antigravity session. Container mode was simulated with its environment variables. Whether a completion ends a claim at a newer version depends on comparing the two clocks.
- A live `delegate spawn`, `delegate run` or `delegate stop`. The statements about them in F1 come from reading.
- The sweep race and the lock test between separate processes. They used goroutines. The loops and kill tests did use processes.
- A kill between a temporary file and its rename. Only the rename changes what a reader sees, so I killed after each one.
- A real power cut, a full disk, or a read-only store.
- Windows and macOS.
- An old and a new binary side by side.
- Other packages' tests, and `wipnote check --gate`.

## Throwaway tests

None of these are on the reviewed branch. The fourth and fifth reviews' files were used unchanged, from their appendices.
Put each file in the folder named above it, run with `-run TestR6 -v`, and read the `RESULT` lines. They report behaviour and do not fail on a defect.

On base, `Unsettled` does not exist. Replace `!p.s.Unsettled(a)` with `true` and the other calls with `false`. Run only `TestR6Finished`, `TestR6Free`, `TestR6Random`, `TestR6SweepRace` and `TestR6x` there, without `r6b_test.go`. They also use helpers from the branch's own test files.

### internal/delegate/container/r6_test.go

```go
package container

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/fsprobe"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

type r6 struct {
	t   *testing.T
	dir string
	s   *claimledger.Store
	fam claimledger.Sharing
}

func r6new(t *testing.T) r6 {
	dir, _ := foldProject(t)
	p := r6{t, dir, claimledger.NewStore(dir), claimledger.Sharing{Families: map[string]string{"wa": "host", "wb": "host", "host2": "host"}}}
	for x := range p.fam.Families {
		if err := agent.RegisterSessionFamily(filepath.Dir(dir), x, "host"); err != nil {
			t.Fatal(err)
		}
	}
	return p
}
func r6run(dir string, i int) string {
	r := filepath.Join(dir, "delegate", "runs", fmt.Sprintf("dlg-%012x", i))
	os.MkdirAll(r, 0o700)
	return r
}
func r6in(run string, f func()) {
	os.Setenv(containerwrite.RunEnv, filepath.Base(run))
	os.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	f()
	os.Setenv(containerwrite.PlaceEnv, "")
}
func (p r6) open(sid string, sh ...claimledger.Sharing) (claimledger.Episode, error) {
	e, _, err := p.s.Open(sid, claimledger.Episode{SessionID: sid, AgentID: "root", WorkItemID: "item"}, sh...)
	return e, err
}
func (p r6) must(sid string, sh ...claimledger.Sharing) claimledger.Episode {
	e, err := p.open(sid, sh...)
	if err != nil {
		p.t.Fatal(sid, err)
	}
	return e
}
func (p r6) rel(sid string) {
	if _, err := p.s.CloseAllForSession(sid, sid, claimledger.OutcomeReleased, time.Now()); err != nil {
		p.t.Fatal(err)
	}
}
func (p r6) done() {
	if _, err := p.s.CloseWorkItem("item", claimledger.OutcomeCompleted, time.Now(), time.Time{}); err != nil {
		p.t.Fatal(err)
	}
}
func (p r6) own() []string {
	rows, err := p.s.ReadActiveShards()
	if err != nil {
		p.t.Error(err)
	}
	out := []string{}
	for _, e := range rows {
		out = append(out, e.SessionID)
	}
	slices.Sort(out)
	return out
}
func (p r6) hist() string {
	rows, err := p.s.ReadAll()
	if err != nil {
		p.t.Error(err)
	}
	out := []string{}
	for _, e := range rows {
		out = append(out, e.SessionID+":"+string(e.Outcome))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}
func r6finish(run string) {
	old := time.Now().Add(-8 * 24 * time.Hour)
	os.WriteFile(filepath.Join(run, runstore.FileEnd), []byte(strconv.FormatInt(old.Unix(), 10)+"\n"), 0o600)
	os.WriteFile(filepath.Join(run, runstore.FileExit), []byte("0\n"), 0o600)
}

// A worker that was killed with its claim open, folded after its exit file.
func TestR6FinishedUnmoved(t *testing.T) {
	for _, moved := range []bool{false, true} {
		p := r6new(t)
		a := r6run(p.dir, 1)
		r6in(a, func() { p.must("wa") })
		if moved {
			p.must("host")
		}
		r6finish(a)
		_, err := Fold(p.dir, a)
		t.Logf("RESULT finished worker, claim left open, host moved=%v: err=%v owners=%v history=%s", moved, err, p.own(), p.hist())
		_, serr := p.open("stranger")
		t.Logf("RESULT   then another session starts it: %v", serr)
	}
}

// A finished on a free item. B still works on it. No host session holds it.
func TestR6FreeItemSibling(t *testing.T) {
	p := r6new(t)
	a, b := r6run(p.dir, 1), r6run(p.dir, 2)
	r6in(a, func() { p.must("wa"); p.rel("wa") })
	r6in(b, func() { p.must("wb") })
	_, ea := Fold(p.dir, a)
	_, eb := Fold(p.dir, b)
	t.Logf("RESULT free item, A ended, B works: A=%v B=%v owners=%v", ea, eb, p.own())
}

// Another session holds the item's lock, and takes the item, during the fold.
func TestR6LockHeld(t *testing.T) {
	for _, kind := range []string{"ended", "completed", "open", "live-open"} {
		p := r6new(t)
		h := p.must("host")
		a := r6run(p.dir, 1)
		r6in(a, func() {
			p.must("wa", p.fam)
			switch kind {
			case "ended":
				p.rel("wa")
			case "completed":
				p.done()
			}
		})
		if kind != "live-open" {
			r6finish(a)
		}
		inside, res := make(chan struct{}), make(chan error, 1)
		go func() { <-inside; _, err := Fold(p.dir, a); res <- err }()
		var early bool
		if err := p.s.WithItems([]string{"item"}, func(open claimledger.OpenFunc) error {
			close(inside)
			time.Sleep(300 * time.Millisecond)
			select {
			case <-res:
				early = true
			default:
			}
			_, _, err := open("stranger", claimledger.Episode{SessionID: "stranger", AgentID: "root", WorkItemID: "item"}, claimledger.Sharing{Transfer: h.ID})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		err := <-res
		t.Logf("RESULT lock held, %s: fold finished early=%v owners=%v history=[%s] settled=%v err=%v", kind, early, p.own(), p.hist(), !p.s.Unsettled(a), err)
	}
}

// ---- SIGKILL at each write point of one fold, then a retry.
func TestR6Child(t *testing.T) {
	dir := os.Getenv("R6_DIR")
	if dir == "" {
		return
	}
	kill, _ := strconv.Atoi(os.Getenv("R6_KILL"))
	n := 0
	hit := func() {
		if n++; n == kill {
			syscall.Kill(os.Getpid(), syscall.SIGKILL)
			select {}
		}
	}
	fsprobe.Set(func(op fsprobe.Op, _ string) {
		if op != fsprobe.OpRead {
			hit()
		}
	})
	claimledger.OnCommit = func(_, _, _ string) { hit() }
	_, err := Fold(dir, os.Getenv("R6_RUN"))
	fmt.Println("CHILD", n, err)
}

func r6setup(t *testing.T, kind string) (r6, string) {
	p := r6new(t)
	a, b := r6run(p.dir, 1), r6run(p.dir, 2)
	p.must("host")
	sib := func() { r6in(b, func() { p.must("wb", p.fam) }); Fold(p.dir, b) }
	switch kind {
	case "ends":
		r6in(a, func() { p.must("wa", p.fam); p.rel("wa") })
		sib()
		r6finish(a)
	case "completion":
		r6in(a, func() { p.must("wa", p.fam); p.done() })
		p.must("host2", p.fam)
		r6finish(a)
	case "completion-older-sibling":
		r6in(b, func() { p.must("wb", p.fam) })
		r6in(a, func() { p.must("wa", p.fam); p.done() })
		Fold(p.dir, b)
		r6finish(a)
	case "live-start":
		r6in(a, func() { p.must("wa", p.fam) })
		sib()
	case "live-refused-with-ends":
		r6in(a, func() {
			p.must("x", claimledger.Sharing{Forced: true})
			p.rel("x")
			p.must("x", claimledger.Sharing{Forced: true})
		})
	case "expired":
		r6in(a, func() { p.must("wa", p.fam) })
		sib()
		r6finish(a)
	case "expired-after-live-refusal":
		r6in(a, func() {
			p.must("x", claimledger.Sharing{Forced: true})
			p.rel("x")
			p.must("x", claimledger.Sharing{Forced: true})
		})
		Fold(p.dir, a)
		r6finish(a)
	case "resumed":
		p.rel("host")
		r6in(b, func() { p.must("wa") })
		Fold(p.dir, b)
		r6in(a, func() { p.must("wa") })
	}
	return p, a
}

func TestR6Kill(t *testing.T) {
	later := time.Now().Add(time.Hour)
	foldNow = func() time.Time { return later }
	defer func() { foldNow = time.Now }()
	for _, kind := range []string{"ends", "completion", "completion-older-sibling", "live-start", "live-refused-with-ends", "expired", "expired-after-live-refusal", "resumed"} {
		p, a := r6setup(t, kind)
		before := fmt.Sprint(p.own())
		_, err := Fold(p.dir, a)
		wantOwn, wantHist, wantErr, wantUns := fmt.Sprint(p.own()), p.hist(), err != nil, p.s.Unsettled(a)
		points, wrong, silent := 0, 0, 0
		for k := 1; k < 80; k++ {
			p, a := r6setup(t, kind)
			c := exec.Command(os.Args[0], "-test.run=^TestR6Child$", "-test.v")
			c.Env = append(os.Environ(), "R6_DIR="+p.dir, "R6_RUN="+a, "R6_KILL="+strconv.Itoa(k))
			out, cerr := c.CombinedOutput()
			if cerr == nil {
				break
			}
			if ws, ok := cerr.(*exec.ExitError).Sys().(syscall.WaitStatus); !ok || ws.Signal() != syscall.SIGKILL {
				t.Fatalf("%s", out)
			}
			points++
			mid := fmt.Sprint(p.own())
			swept := false
			if !Unfolded(a) { // a sweep here must find every row on the host
				os.RemoveAll(a)
				swept = true
			}
			var rerr error
			if !swept {
				_, rerr = Fold(p.dir, a)
				if (rerr != nil) != wantErr {
					silent++
				}
			}
			own, hist := fmt.Sprint(p.own()), p.hist()
			if mid != before && mid != wantOwn || own != wantOwn || hist != wantHist || !swept && p.s.Unsettled(a) != wantUns || !claimledger.OnlyRefusals(rerr) {
				wrong++
				t.Logf("WRONG %s kill %d mid=%s own=%s hist=%s (want %s %s) retry=%v swept=%v", kind, k, mid, own, hist, wantOwn, wantHist, rerr, swept)
			}
		}
		t.Logf("RESULT kill %-26s points=%d wrong=%d retry lost the refusal message=%d | %s -> %s [%s] err=%v", kind, points, wrong, silent, before, wantOwn, wantHist, err)
	}
}

// Sweeps race folds and host writes. Each finished run must reach the host
// before its folder goes.
func TestR6SweepRace(t *testing.T) {
	p := r6new(t)
	p.must("host")
	const N = 240
	ids := map[string]string{}
	kinds := map[string]int{}
	for i := range N {
		run, sid := r6run(p.dir, i+10), fmt.Sprintf("s%d", i)
		sh := claimledger.Sharing{Forced: true}
		if i%2 == 0 {
			agent.RegisterSessionFamily(filepath.Dir(p.dir), sid, "host")
		}
		r6in(run, func() {
			ids[p.must(sid, sh).ID] = run
			switch i % 3 {
			case 0:
				p.rel(sid)
				kinds["ended"]++
			case 1:
				p.rel(sid)
				ids[p.must(sid, sh).ID] = run
				kinds["ended+open"]++
			default:
				kinds["open"]++
			}
		})
		if i%4 == 0 {
			Fold(p.dir, run) // some were refused or applied while alive
		}
		r6finish(run)
	}
	old := time.Now().Add(-time.Hour)
	for _, run := range ids {
		for _, f := range ownFiles(run) {
			os.Chtimes(f, old, old)
		}
	}
	rs, err := runstore.New(filepath.Dir(p.dir))
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var swept, sweeps, early, folds, odd atomic.Int64
	loop := func(f func(i int)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
					f(i)
				}
			}
		}()
	}
	byRun := map[string][]string{}
	for id, run := range ids {
		byRun[filepath.Base(run)] = append(byRun[filepath.Base(run)], id)
	}
	for range 2 {
		loop(func(int) {
			_, err := FoldPending(p.dir)
			folds.Add(1)
			if !claimledger.OnlyRefusals(err) {
				if odd.Add(1) < 4 {
					t.Logf("NOTE fold: %v", err)
				}
			}
		})
		loop(func(int) {
			gone, err := rs.SweepExcept(time.Now(), runstore.DefaultSweepAge, Unfolded)
			sweeps.Add(1)
			if err != nil && odd.Add(1) < 4 {
				t.Logf("NOTE sweep: %v", err)
			}
			if len(gone) == 0 {
				return
			}
			rows, _ := p.s.ReadAll()
			have := map[string]bool{}
			for _, e := range rows {
				have[e.ID] = true
			}
			for _, r := range gone {
				swept.Add(1)
				for _, id := range byRun[r] {
					if !have[id] {
						early.Add(1)
					}
				}
			}
		})
	}
	loop(func(i int) { sid := fmt.Sprintf("h%d", i); p.open(sid, claimledger.Sharing{Forced: true}); p.rel(sid) })
	for limit := time.Now().Add(40 * time.Second); swept.Load() < N && time.Now().Before(limit); {
		time.Sleep(50 * time.Millisecond)
	}
	close(stop)
	wg.Wait()
	left, _ := os.ReadDir(filepath.Join(p.dir, "delegate", "runs"))
	FoldPending(p.dir)
	rs.SweepExcept(time.Now(), runstore.DefaultSweepAge, Unfolded)
	after, _ := os.ReadDir(filepath.Join(p.dir, "delegate", "runs"))
	for _, d := range after {
		if d.Name() == foldRun {
			continue
		}
		fs, _ := os.ReadDir(filepath.Join(p.dir, "delegate", "runs", d.Name()))
		t.Logf("RESULT leftover after a quiet sweep: %s %v", d.Name(), fs)
	}
	rows, _ := p.s.ReadAll()
	have := map[string]bool{}
	for _, e := range rows {
		have[e.ID] = true
	}
	lost := 0
	for id := range ids {
		if !have[id] {
			lost++
		}
	}
	t.Logf("RESULT sweep race: runs=%d %v swept=%d sweeps=%d fold passes=%d deleted before recorded=%d episodes=%d lost=%d other errors=%d owners=%v folders left=%d", N, kinds, swept.Load(), sweeps.Load(), folds.Load(), early.Load(), len(ids), lost, odd.Load(), p.own(), len(left))
}

// Random host and worker steps in two families that may never share an item.
func TestR6Random(t *testing.T) {
	seed := time.Now().UnixNano()
	r := rand.New(rand.NewSource(seed))
	var steps, folds, refused, two, dup, dead, deadUnmoved, lost, unsettled, wrongEnd, finished, rebasedIn int
	end := time.Now().Add(45 * time.Second)
	rounds := 0
	for ; time.Now().Before(end); rounds++ {
		dir, _ := foldProject(t)
		p := r6{t: t, dir: dir, s: claimledger.NewStore(dir)}
		fams := map[string]string{}
		for f := range 2 {
			for k := range 3 {
				fams[fmt.Sprintf("h%d%d", f, k)] = fmt.Sprintf("h%d0", f)
			}
		}
		type w struct {
			sid, run string
			ended    bool
			done     time.Time
			ids      []string
		}
		var ws []*w
		for i := range 6 {
			x := &w{sid: fmt.Sprintf("w%d%d", i%2, i), run: r6run(dir, i+1)}
			fams[x.sid] = fmt.Sprintf("h%d0", i%2)
			ws = append(ws, x)
		}
		ws = append(ws, &w{sid: ws[0].sid, run: r6run(dir, 20)}) // resumed session
		for s, f := range fams {
			agent.RegisterSessionFamily(filepath.Dir(dir), s, f)
		}
		sh := claimledger.Sharing{Families: fams}
		check := func(what string) {
			rows, err := p.s.ReadActiveShards()
			if err != nil {
				t.Fatal(err)
			}
			fam, seen := map[string]bool{}, map[string]bool{}
			for _, e := range rows {
				fam[fams[e.RootSessionID]] = true
				if seen[e.SessionID] {
					dup++
					t.Logf("DUP after %s %+v", what, rows)
				}
				seen[e.SessionID] = true
			}
			if len(fam) > 1 {
				two++
				t.Logf("TWO after %s %+v", what, rows)
			}
		}
		fold := func(x *w) {
			before, _ := p.s.ReadActiveShards()
			hadOwn := slices.ContainsFunc(before, func(e claimledger.Episode) bool { return e.SessionID == x.sid })
			_, err := Fold(dir, x.run)
			folds++
			if err != nil {
				refused++
				if !claimledger.OnlyRefusals(err) {
					t.Fatal(err)
				}
			}
			after, _ := p.s.ReadActiveShards()
			now := slices.ContainsFunc(after, func(e claimledger.Episode) bool { return slices.Contains(x.ids, e.ID) })
			if now && !hadOwn {
				if x.ended {
					if err == nil {
						deadUnmoved++
					} else {
						dead++
					}
				} else {
					rebasedIn++
				}
			}
			for _, e := range before {
				gone := !slices.ContainsFunc(after, func(a claimledger.Episode) bool { return a.ID == e.ID })
				if gone && e.SessionID != x.sid && (x.done.IsZero() || e.StartedAt.After(x.done)) {
					wrongEnd++
					t.Logf("WRONGEND %+v by %s done=%v", e, x.sid, x.done)
				}
			}
			check("fold " + x.sid)
		}
		for range 60 {
			steps++
			if r.Intn(2) == 0 {
				sid := fmt.Sprintf("h%d%d", r.Intn(2), r.Intn(3))
				switch r.Intn(5) {
				case 0, 1:
					p.open(sid, sh)
				case 2:
					if rows, _ := p.s.ReadActiveShards(); len(rows) == 1 {
						p.open(sid, claimledger.Sharing{Families: fams, Transfer: rows[0].ID})
					}
				case 3:
					p.rel(sid)
				case 4:
					if r.Intn(3) == 0 {
						p.done()
					}
				}
				check("host " + sid)
				continue
			}
			x := ws[r.Intn(len(ws))]
			if x.ended {
				fold(x)
				continue
			}
			switch r.Intn(7) {
			case 0, 1, 2:
				r6in(x.run, func() {
					if e, err := p.open(x.sid, sh); err == nil && !slices.Contains(x.ids, e.ID) {
						x.ids = append(x.ids, e.ID)
					}
				})
			case 3:
				r6in(x.run, func() { p.rel(x.sid) })
			case 4:
				if r.Intn(2) == 0 {
					r6in(x.run, func() { p.done(); x.done = time.Now() })
				}
			case 5:
				fold(x)
			case 6:
				if r.Intn(3) == 0 {
					r6finish(x.run)
					x.ended = true
					finished++
				}
			}
			check("worker " + x.sid)
		}
		for _, x := range ws {
			if !x.ended {
				r6finish(x.run)
				x.ended = true
				finished++
			}
			fold(x)
			if p.s.Unsettled(x.run) {
				unsettled++
			}
		}
		rows, _ := p.s.ReadAll()
		for _, x := range ws {
			for _, id := range x.ids {
				if !slices.ContainsFunc(rows, func(e claimledger.Episode) bool { return e.ID == id }) {
					lost++
				}
			}
		}
		os.RemoveAll(dir)
	}
	t.Logf("RESULT random seed=%d rounds=%d steps=%d folds=%d refused=%d finished runs=%d live starts opened by a fold=%d | two families=%d same session twice=%d finished worker made owner (refused)=%d (accepted)=%d wrong end=%d episodes lost=%d unsettled after last fold=%d", seed, rounds, steps, folds, refused, finished, rebasedIn, two, dup, dead, deadUnmoved, wrongEnd, lost, unsettled)
}
```

### internal/delegate/container/r6b_test.go

```go
package container

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/claimledger"
)

// A crash in the rebase, then another family takes or frees the item, then a retry.
func TestR6KillThenMove(t *testing.T) {
	for _, kind := range []string{"ends", "completion", "completion-older-sibling", "live-start", "live-refused-with-ends", "expired", "expired-after-live-refusal", "resumed"} {
		for _, move := range []string{"stranger", "free"} {
			points, mixed, strangerLost, badSettled, lost := 0, 0, 0, 0, 0
			for k := 1; k < 80; k++ {
				p, a := r6setup(t, kind)
				var ids []string
				r6in(a, func() {
					rows, _ := p.s.ReadAll()
					for _, e := range rows {
						ids = append(ids, e.ID)
					}
				})
				c := exec.Command(os.Args[0], "-test.run=^TestR6Child$", "-test.v")
				c.Env = append(os.Environ(), "R6_DIR="+p.dir, "R6_RUN="+a, "R6_KILL="+strconv.Itoa(k))
				if c.Run() == nil {
					break
				}
				points++
				has := func() (n int) {
					rows, _ := p.s.ReadAll()
					for _, id := range ids {
						if slices.ContainsFunc(rows, func(e claimledger.Episode) bool { return e.ID == id }) {
							n++
						}
					}
					return
				}
				if !p.s.Unsettled(a) && has() != len(ids) {
					badSettled++
				}
				for _, sid := range p.own() {
					p.rel(sid)
				}
				if move == "stranger" {
					p.must("stranger")
				}
				Fold(p.dir, a)
				own := fmt.Sprint(p.own())
				if move == "stranger" && own != "[stranger]" {
					if strings.Contains(own, "stranger") {
						mixed++
					} else {
						strangerLost++
					}
				}
				if move == "free" && own != "[]" {
					mixed++
					t.Logf("WRONG %s free kill %d owners=%s", kind, k, own)
				}
				r6finish(a)
				Fold(p.dir, a)
				if p.s.Unsettled(a) || has() != len(ids) {
					lost++
				}
			}
			t.Logf("RESULT crash, then %-8s %-26s points=%d second owner=%d owner removed=%d settled without history=%d not finished=%d", move, kind, points, mixed, strangerLost, badSettled, lost)
		}
	}
}
```

### internal/delegate/container/r6c_test.go

```go
package container

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func TestR6xDamaged(t *testing.T) {
	p := r6new(t)
	a := r6run(p.dir, 1)
	r6in(a, func() { p.must("wa"); p.rel("wa") })
	h, _ := filepath.Glob(filepath.Join(a, "claims", "holder-*.json"))
	os.WriteFile(h[0], []byte("{"), 0o600)
	r6finish(a)
	rs, _ := runstore.New(filepath.Dir(p.dir))
	for i := range 2 {
		_, err := FoldPending(p.dir)
		gone, _ := rs.SweepExcept(time.Now(), runstore.DefaultSweepAge, Unfolded)
		t.Logf("RESULT damaged proposal, pass %d: fold=%v swept=%v", i, err, gone)
	}
}

func TestR6xCost(t *testing.T) {
	p := r6new(t)
	old := time.Now().Add(-time.Hour)
	for i := range 300 {
		run, sid := r6run(p.dir, i+1), fmt.Sprint("s", i)
		r6in(run, func() { p.must(sid); p.rel(sid) })
		r6finish(run)
		for _, f := range ownFiles(run) {
			os.Chtimes(f, old, old)
		}
		if _, err := Fold(p.dir, run); err != nil {
			t.Fatal(err)
		}
	}
	var d []time.Duration
	for range 21 {
		a := time.Now()
		if n, err := FoldPending(p.dir); n != 0 || err != nil {
			t.Fatal(n, err)
		}
		d = append(d, time.Since(a))
	}
	slices.Sort(d)
	t.Logf("RESULT pass over 300 settled run folders: median %v", d[10])
}
```

### e2e6.sh (arguments: a built wipnote binary, a scratch folder)

```bash
set -u
BIN=$1; W=$(mktemp -d $2/e2e.XXXX); export HOME=$W/home; mkdir -p $HOME $W/p; cd $W/p
for v in $(env | grep -oE '^(CLAUDE|WIPNOTE|CODEX)[A-Z_0-9]*'); do unset $v; done
export WIPNOTE_NO_AUTO_WRITER=1
git init -q . ; git config user.email t@example.com; git config user.name t; echo 'module x' > go.mod; git add -A; git commit -qm i
$BIN init --in-repo >/dev/null 2>&1
T=$($BIN track create "T" 2>&1 | grep -oE 'trk-[0-9a-f]+' | head -1)
new(){ $BIN feature create "$1" --track $T --why w --done-when d --standalone test 2>&1 | grep -oE 'feat-[0-9a-f]+' | head -1; }
ev(){ echo "{\"session_id\":\"$1\",\"hook_event_name\":\"$2\",\"source\":\"startup\",\"reason\":\"other\",\"cwd\":\"$W/p\"}"; }
w(){ s=$1; r=$2; shift 2; env WIPNOTE_DELEGATE_PLACE=container WIPNOTE_DELEGATE_RUN=$r CLAUDE_SESSION_ID=$s CLAUDE_CODE_SESSION_ID=$s WIPNOTE_SESSION_ID=$s CLAUDE_PROJECT_DIR=$W/p "$@"; }
h(){ s=$1; shift; env CLAUDE_CODE_SESSION_ID=$s CLAUDE_SESSION_ID=$s WIPNOTE_SESSION_ID=$s "$@"; }
A=dlg-00000000000a; B=dlg-00000000000b; C=dlg-00000000000c; mkdir -p .wipnote/delegate/runs/{$A,$B,$C}
fin(){ date +%s > .wipnote/delegate/runs/$1/end; echo 0 > .wipnote/delegate/runs/$1/exit; }
echo "== two finished workers on one item"; F=$(new one)
for x in "wa $A" "wb $B"; do set -- $x; ev $1 SessionStart | w $1 $2 $BIN hook session-start >/dev/null 2>&1; w $1 $2 $BIN feature start $F 2>&1 | tail -1; ev $1 SessionEnd | w $1 $2 $BIN hook session-end >/dev/null 2>&1; fin $2; done
h host $BIN delegate list 2>&1 | tail -3; h host $BIN claims list --work-item $F 2>&1 | tail -5
echo "== worker killed with its claim open, folded after its exit"; G=$(new two)
ev wc SessionStart | w wc $C $BIN hook session-start >/dev/null 2>&1; w wc $C $BIN feature start $G 2>&1 | tail -1; fin $C
h host $BIN delegate list 2>&1 | tail -2; h host $BIN claims list --work-item $G 2>&1 | tail -3
echo "-- another session starts it:"; h other $BIN feature start $G 2>&1 | tail -4
```

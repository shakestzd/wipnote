# Review: cloud delegation joined with the ownership stack

**Verdict: request changes.** Five problems block. All are in the code that the join added, or in old code that now has a new caller.

- Reviewed: `stack/fresh-start-restack` at `8b3c626af`, against `stack/fresh-start-premerge` at `7f8d6f3cd`. Line numbers refer to the restack tip.
- The join is the third commit, `163ca526c`.
- Findings marked **proved** have a throwaway test, quoted below. No branch under review was changed.

## Summary

| # | Problem | Kind | Blocks |
|---|---------|------|--------|
| B1 | `stop` can report success and leave the cloud claim open for ever | Holder never released | Yes |
| B2 | A crash or a write error at three points leaves a claim that nothing can release | Holder never released | Yes |
| B3 | A cloud start ignores a local worker that has not claimed yet | Two holders, or the wrong holder | Yes |
| B4 | A one-shot cloud review or probe counts as a worker | Refused review, extra notices | Yes |
| B5 | After a second turn, the end notice comes twice or never | Receipt | Yes |
| F1–F8 | See "Can follow later" | | No |

**What is right:** the release paths you listed all work when nothing interrupts them. Handoff, the start gate and the completion warning see the cloud claim. The code that local workers run through is unchanged.

## 1. What changed

`git range-diff` shows eight commits marked `=` and one marked `!`, the third. Hunks that matter:

- `record.go`: `IsWorker`, and `ClaimSessions`, which gives the run id for a cloud row.
- `family.go`, `store.go`: `Family`, `WorkersOf` and `InteractiveForItem` use both.
- `session/claims.go`: `ReserveCloud` claims and then writes the row. `EndCloud` is new. `checkLive` refuses a local start on an item that a cloud worker holds, except with its own checkout.
- `cloud/service.go`, `cloud/owner.go`: ends go through `session.EndCloud`.
- `wait.go`, `watchall.go`: a cloud turn after the first gets the task id `<run>-<turn>`, and closed cloud rows are announced.

## 2. Blocking findings

### B1. A stop can lose its release (proved)

`core/claimledger/close.go:73`. `CloseSession` reads all holders, then locks one. If another writer changed that holder in between, it returns `nil` and closes nothing.

That suits a local worker, because its session end, the dead-session takeover and `claims reconcile` all try again. A cloud claim has none of these: its id is a run id, and no session row with that id ever ends. `closeRowAndClaims` has already closed the row, so no later stop tries again.

Test: the caller's session ends once while the worker is stopped once. The session end was delayed by 0 to 1.9 ms.

```go
go func() { time.Sleep(time.Duration(i%20) * 100 * time.Microsecond)
    claims.CloseAllForSession(caller, caller, claimledger.OutcomeAbandoned, time.Now()) }()
if err := StopCloud(deps, r); err != nil { t.Fatal(err) }
```
```
cloud claim left open in 45 of 400
```

`StopCloud` returned no error in any round. The delays make the overlap likely, so the rate in real use is lower. Any write to the same item can cause it: a start, a completion, a handoff or a container fold.

### B2. Three points leave a claim that nothing releases (proved)

| Interrupted | State left | What a retry does |
|---|---|---|
| Killed after the claim, before the row (`claims.go:208` to `216`) | Claim, no row | `stop` has no row to find. A new start by the same caller is refused |
| Killed after the row closes, before the claim closes (`claims.go:159`) | Closed row, open claim | `stop` prints success and releases nothing |
| The holder is saved, then the history write fails (`claims.go:212`) | Claim, no row, and the start reports an error | As in the first case |

The tests crash at the ledgers' own `OnCommit` seams, so they run the real code:

```
after crash: row=false holders=[dlg-87c72de69d36]
same caller starts again: claim held by another session
StopCloud: delegationledger: no row for run

killed between row close and claim close: holders=[dlg-9d6c75ea31a6]
delegate stop again: err=<nil> holders=[dlg-9d6c75ea31a6]
claims reconcile: closed=0 err=<nil>
feature start by the caller itself: ... is actively claimed by session dlg-9d6c75ea31a6
feature start --force: holders=[dlg-9d6c75ea31a6 sess-gate-test]

reserve=claimledger: parse ... is a directory   row=false holders=[dlg-94b90ce33309]
```

- `claims reconcile` treats a session that is missing from the sessions ledger as live (`cmd/wipnote/claim_ledger.go`, `sessionsLedgerNotEnded`). A run id is always missing.
- `--force` adds a second holder and keeps the first. Completing the item cleared the claim. By reading, marking it stale does too.

**One fix for B1 and B2.** A run id is never reused, so the reason to release only when this call closed the row does not apply to cloud rows.

1. Let `StopCloud` and `EndCloud` always close the claims of the run id, also when the row was already closed. Retry when the holder changed.
2. Close the claim on every error path of `ReserveCloud`.
3. Before a cloud start and in `claims reconcile`, expire each claim whose session is a run id with no open row.

### B3. A cloud start does not look at open local workers (proved)

`ReserveCloud` checks claims, the name and the cap. It does not check rows. A local worker has an open row from its spawn, but it claims only when it runs `start` itself, some seconds later. `checkLive` checks rows for this reason.

```
same caller:   cloud reserve while the local worker boots: <nil>
               local worker's own `feature start`: <nil>
               holders=[dlg-073f21a10aae w1-sid]
other caller:  cloud reserve while the local worker boots: <nil>
               local worker's own `feature start`: claim held by another session
               holders=[dlg-a892fef96632]
```

- **Same caller:** two workers hold one item. In the other order the local start is refused, and so is the cloud start once the local worker has claimed. The result depends on boot time.
- **Other caller:** the local worker that came first is locked out of its own item.

The first case needs no special setup. The second needs a caller that does not hold the item itself.

**Fix:** under the same names lock, refuse when `InteractiveForItem` returns a live local row that is not in its own checkout.

### B4. One-shot cloud runs are treated as workers (proved)

`delegate run -- codex exec --cloud "..."` and `cloud probe` write rows with mode `cloud`. `IsWorker` is true for them, and nothing in the row tells them apart. Local one-shot runs never claim and are never watched.

**A review is refused when the caller's own local worker holds the item.** The item defaults to the caller's active claim, so this is the usual way to review a worker's result. `ReserveCloud` counts only the caller and its cloud workers as family, not its local workers.

```
claims=false (as on main): body="answer"
claims=true  (this join):  body=""  err=claim held by another session
```

While a review runs, a local start on the same item is refused too.

**Finished reviews and probes are announced as workers.** The command has already printed the answer, and nothing records that. A probe has no caller, so its notice goes to whichever session watches first.

```
watch of the caller:            ... name=cloud-b574685b002f state=stopped
watch of an unrelated session:  ... name=cloud-d2123f2e4fd4 state=stopped
```

On main a closed row was never announced.

**Fix:** record in the row that the run is one-shot, and make `IsWorker` false for it. Keep it in the name check and the cap. Then it takes no claim and sends no notice.

### B5. The end notice ignores the turn (proved)

`watchall.go:73` uses the run id as the task of a closed row. An open row uses `<run>-<turn>` from turn 2 on (`wait.go:197`). A cloud worker has no mailbox, so `newestTask` cannot correct it.

| Sequence | Expected | Result |
|---|---|---|
| Turn 1 reported, stop | No second notice | Correct |
| Turn 2 reported, stop | No second notice | `state=stopped` printed: **twice** |
| Turn 1 reported, turn 2 running, stop | `state=stopped` | Nothing printed: **never** |

```
turn 2:     task=dlg-5c6a034316c1-2 ... state=done
after stop: task=dlg-5c6a034316c1   ... state=stopped

turn 1 reported, turn 2 running:
after stop: "watch: no live delegate workers; ..."   notified=dlg-3f8b5eba10cd
```

A finished cloud worker keeps its slot until someone stops it, so the double notice is the normal path for a worker with two turns. By reading, the lost notice also covers a second turn that ended as `unknown` before the stop.

**Fix:** save the newest turn in the row, or read it from the run's cloud record, and use one function for the task id in both places.

## 3. The sequences you asked about

| Sequence | Result |
|---|---|
| Two cloud workers, one caller | Share. Stopping one leaves the other. Correct |
| Two cloud workers, two callers | The second is refused, and no row is left. Correct |
| Two cloud workers, no session id | They share, see F1 |
| Cloud first, then local | Refused, except with its own checkout. Correct |
| Local first, then cloud | **B3** before the local claim, refused after it |
| Caller's session ends | Its claim closes, the worker's stays. Correct |
| Caller switches to a fresh session | Row and claim move, also over two switches. Correct |
| Caller resumes | It does not get its claim back, see F4 |
| Process of a one-shot run killed | The next start, list, wait or watch releases the claim. Correct |
| Process of a plain spawn killed | `gone` is reported. The claim stays until `delegate stop`, which releases it |
| Turn unknown | The claim stays. Correct |
| Stopped | Released, except **B1** |
| Start fails after the claim | Released. Correct |
| Crash between claim and row, both orders | **B2** |

## 4. Who looks up a holder by session id

| Reader | With a run id |
|---|---|
| Start gate (`checkLiveCollisionGate`) | Correct through `Family`. It prints the run id as a session |
| Completion warning | Correct. It now names the cloud worker |
| Session end hooks | Correct. They match only the ending session |
| Handoff | Correct. `WorkersOf` gives the run id |
| Resume | Same as for a local worker, see F4 |
| Resume brief | Shows "held by session dlg-...", next to the line that lists the worker |
| Dead-session takeover, `claims reconcile` | **Never expire it**, which makes B1 and B2 permanent |
| Orphan report at the Stop hook | By reading: counts it as live, so a leak is not reported |
| `wipnote lineage` | **Misses it**, see F2 |

## 5. Local workers

**The code paths are the same for local rows, with one intended change.** For them `ClaimSessions` returns `WorkerSessions`, and `IsWorker` equals the old mode check.

| Moved place | Effect on local workers |
|---|---|
| `WorkersOf`, `Family` | None. The family can also hold cloud run ids |
| `InteractiveForItem` | None for the warning. `checkLive` now refuses when a cloud worker holds the item |
| `session/mail.go` | None. It accepted both modes before |
| `watchall.go` | None |
| `closeWorkerClaims` | None |

- Rows with mode `oneshot` stay out of all of these. Cloud one-shot runs do not, see B4.
- The claims, handoff, receipt and watch test files that cover local workers in `core` and `internal/delegate/session` are identical in the two branches, and they pass. The other test files that differ there cover different subjects or cloud rows.
- B3 and B4 still hurt local workers: one can be locked out, or refused during a review.

## 6. Watch and unknown

- `unknown` ends the watch for that worker, as the help says. It is **not** recorded as final. A later watch prints it again, and then prints `done` when the report arrives (proved).
- A failed print leaves the notice due. By reading, a crash between the print and the record repeats it, as documented.

## 7. One place for each rule

| Rule | One place? |
|---|---|
| Modes that count as a worker | Yes, `IsWorker` |
| Exit codes | Yes, `WaitResult.ExitCode`, with one shared help text. `delegate.md` repeats the table by hand |
| No holder write in the cloud service | Yes. Only its tests import `claimledger` |
| Who is family | **No.** `ReserveCloud` has its own sibling rule (`claims.go:201`) beside `WorkersOf` and `Family` |
| Task id of a notice | **No**, see B5 |

## 8. Can follow later

- **F1. Commands with no session id share one item (proved).** Two empty caller lists count as equal. Everywhere else an empty caller matches nobody: `Family` says these two are not related. A comment says it is intended, so please confirm.
- **F2. `wipnote lineage` shows no claim for a cloud run (proved: 1 run, 0 claims, 1 holder).** `lineage_delegate.go:164` should use `ClaimSessions`.
- **F3. A closed claim never comes back (proved).** When the item is completed and reopened, the cloud worker runs on without a claim, and a stranger may start the item. A local worker claims again with each task. `Send` could do the same.
- **F4. A resumed caller does not get its claim back while its worker runs (proved).** It must run `start` again. Local workers behave the same, but for cloud this is new against main.
- **F5. The refusal does not help.** A cloud start says "claim held by another session". The local one names the worker and the next step.
- **F6. The sibling rule compares whole caller lists.** A row that an older version moved can hold two callers, so a new sibling would be refused. Using `WorkersOf` would fix this and the duplicate rule.
- **F7. Cloud rows that were open before the upgrade have no claim (by reading).** Others can take their item until they are stopped.
- **F8. Names and comments.** `InteractiveForItem` returns cloud rows too, and the comment on `delegationFamily` still says "interactive".

## 9. Checks run

| Check | Result |
|---|---|
| `go build ./...` and `go vet ./...`, root and `core` | Pass |
| `go test ./internal/delegate/...` | Pass |
| `go test ./delegationledger/... ./claimledger/... ./hooks/...` in `core` | Pass |
| Ownership, claim, cloud, delegate and watch tests in `cmd/wipnote` | Pass, except `TestTaskClaimWarning` |
| `TestNoteReadOnlyLock`, `TestTaskClaimWarning` as root | Fail, as you said. Root ignores read-only files |

### `TestRecoveryCrash`

**I could not make it fail.** It passed 20 of 20 runs, two at a time, with the `core` packages testing alongside. It then passed 40 of 40 runs at ten at a time on 4 CPUs.

**It still has a real race, which may be your failure.** The child calls `p.Kill()` and then `select {}` (`usage_crash_test.go:56` to `60`). The parent accepts only exit code -1. The child starts without `-test.timeout`, so it has no timer. If the signal lands late, Go sees only sleeping goroutines and exits with status 2 first. A copy of the pattern with a signal 20 ms late:

```
args []:                   exit 2: "fatal error: all goroutines are asleep - deadlock!"
args [-test.timeout=10m]:  exit -1 (signal: killed)
```

Linux normally kills the process before `Kill` returns, which fits the 60 clean runs. The comment in the test says that `Kill` can return early.

- **To confirm:** look for "all goroutines are asleep" in the log of your failure.
- **Fix:** replace `select {}` with a long sleep.
- It is a fault in the test, not in the product, and the join did not add it.

## 10. Not checked

- Real Codex or Claude cloud sessions, Herdr and GitHub. All cloud tests used fakes.
- macOS and Windows.
- The full `cmd/wipnote` suite. I ran the tests chosen by name.
- The eight commits that did not change, except where the join calls them.
- A container worker and a cloud worker on one item. I read that code and did not test it.
- The cause of your one `TestRecoveryCrash` failure. I had no log.

# Review, second round: the smallest join of cloud and ownership

**Verdict: request changes.** Two small problems block. Both are in how a notice is printed, and a few lines fix both. The ownership side of the join is right.

- Reviewed: `stack/fresh-start-restack-2` at `6087b9cad`, against `main` at `8807f3122` and `stack/fresh-start-premerge` at `7f8d6f3cd`. Line numbers refer to the first.
- Findings marked **proved** come from throwaway tests. The same test file ran on both sides of each comparison. No branch under review was changed.

## Summary

| # | Problem | Kind | Blocks |
|---|---------|------|--------|
| C1 | A watch says nothing when the cloud row it looks at is closed. A killed cloud review loses its only `gone` line | Cloud differs from main | Yes |
| C2 | A closed local worker that had answered prints `result="end_reason=stop"` as its result | Local differs from premerge | Yes, small |
| F1–F4 | See "Can follow later" | | No |

**B1 to B5 are gone, because their code is gone.**

## 1. B1 to B5

`git grep` finds no `EndCloud`, `ClaimSessions` or `IsWorker`. `internal/delegate/cloud` does not use the claim ledger. `ReserveCloud` writes one row and no claim.

| Was | Now | How checked |
|---|---|---|
| B1: a stop leaves the claim open | No claim exists to leave | Old test no longer applies. After spawn, two turns and stop: 0 claims |
| B2: a crash between claim and row | One write only, the row | Old crash points no longer exist. By reading |
| B3: a cloud start beside a local worker | No claim is taken or checked | Rerun in a new form, see below |
| B4: a review is refused, or announced as a worker | It runs, and no closed row is announced by a watch without a name | Rerun in a new form, see below |
| B5: the end notice comes twice or never | A cloud row has no receipt | Two turns, then stop: same as main, except C1 |

For B3 and B4, I ran a review, two spawns and a stop on one item. An open local worker row was on the same item. The claim holder was in turn a stranger, the caller and the worker. All commands gave the same result as on main, and **the one claim was open and untouched afterwards** each time.

## 2. Blocking findings

### C1. A closed cloud row is silent in a watch that is looking at it (proved)

`core/delegationledger/notice.go:25`. `DeliverNotice` reads the row again just before it prints. If the cloud row is closed by then, `Watchable` is false and nothing is printed.

On main, a watch **without** a name skips closed cloud rows, but it always prints the look it has just made. A watch **with** a name always prints the end.

| Input | main | this branch |
|---|---|---|
| Cloud review killed, then `watch` | `name=cloud-… state=gone` | **Only** `watch: no live delegate workers; …` |
| Cloud review killed, then `watch cloud-…` | `state=gone`, exit 3 | **Empty output**, exit 3 |
| `watch remote` runs, and the worker is stopped | `state=working`, `state=stopped` | `state=working`, then it **ends with no reason** |
| `watch remote` after the stop | `state=stopped` | **Empty output**, exit 0 |

- **The first two rows matter most.** The look itself closes the row of a killed review (`releaseDead` in `cloud/owner.go`). That look is the only one that can report it, so the `gone` line is lost for good.
- By reading, the same gap is a race for a review that ends normally: the row can close between the look and the print, and then `state=done` is lost.
- `wait` is not affected. It prints before it records.

**The branch's own test requires the silence.** `TestCloudWatchWithoutReceipts` fails on any line from a named watch of a closed cloud worker. That contradicts the intent "cloud keeps exactly what main does".

**Fix:** delete the `Watchable` check from `DeliverNotice` and keep `if r.Mode == ModeCloud { return print() }`. `watchRound` already skips closed cloud rows before it looks. Then turn that last check of the test around: a named watch must print `state=stopped`.

I tried this in a scratch copy. All four rows then match main, apart from the `task=` field (section 3). Only that one assertion failed in the cloud, notice and watch tests that I reran.

### C2. The result field shows the end reason for a local worker (proved)

`internal/delegate/session/watch.go:77` and `:139`. Two lines from different sides meet here:

- `withNewestTask`, from ownership, turns a closed worker with an answer into `done`. It leaves `Detail` as `end_reason=…`.
- `WatchLine`, from main, prints `Detail` of a `done` worker as `result="…"`.

```
premerge:     task=msg-… run=dlg-… name=w1 state=done
this branch:  task=msg-… run=dlg-… name=w1 state=done result="end_reason=stop"
```

It happens with and without a name, and for the end reasons `stop`, `gone` and `exit`. This is the usual notice for a worker that answered and was stopped before anyone watched. An agent that reads the line sees a wrong answer.

**Fix:** clear `Detail` where `withNewestTask` sets `done`. In my scratch copy, local output was then identical to premerge in all 32 watch cases.

## 3. Cloud against main

**The files are identical.** `git diff` is empty for `internal/delegate/cloud`, `internal/delegate/cloudgate`, `session/mail.go` and `session/claims.go`. It is also empty for `session/list.go` and for the cloud, spawn, run and stop files in `cmd/wipnote`, apart from the new test file.

| Command | Same as main? |
|---|---|
| spawn, one-shot run, probe | Yes. No claim, also on an item that someone else holds |
| list, wait, send, result, stop | Yes, also after the stop and for a second stop |
| watch, row open | Same lines, with `task=<run id>` in front. Repeats for every session, as on main |
| watch, row closed | **No, see C1** |

Three smaller differences come from the ownership commit itself, not from the join:

- **`task=` on cloud lines.** The task is the run id in every turn, so it does not tell turns apart. The help names the new field.
- **After a switch to a fresh session,** the old session's watch stops in silence. The fresh one gets the cloud lines (proved). This matches local workers.
- **An item left out of `--work-item`** comes from the new holder records. By reading, this differs only if a holder file is damaged or the item has changed hands.

**main's tests, unchanged, on this branch:**

- `cloud`, `cloudgate` and the cloud tests in `cmd/wipnote` pass. Their files did not change.
- I also put all of main's `session` tests on this code. 404 pass and 15 fail. **None of the 15 is about cloud.** They test local claims and local watch lines: 11 stop at "claim held by another session", and 4 expect the old watch rules. The ownership commit changed both, and its own version of these tests passes.
- main has no `session` test of a cloud row under `watch`. That is why C1 passed unseen.

## 4. Local against premerge

I compared 32 watch cases: open, stopped, gone and exited, each with and without an answer, with and without a name, and each watched twice. **C2 is the only difference.**

### Who calls `DeliverNotice`

There are three callers: a watch line, the `wait` receipt, and lines about no run (timeout, queue, none).

| Row | Before | Now |
|---|---|---|
| No run id, or a missing row | Prints | Prints. Both checks come before `Watchable` |
| Interactive, open or closed | Receipt rules | The same |
| One-shot | Never reached | Never reached. A watch skips it, and a name lookup finds only interactive and cloud rows |
| Unknown mode | Never reached | Never reached, for the same reason |
| Cloud | Did not exist | C1 |

**So the early return changes nothing for local rows.** Its only effect is C1.

### `NoticeDue`

- One-shot rows still get it at close, as before. Nothing reads it for them. It is harmless.
- Interactive rows are the same. Cloud rows never get it.

### Differences that main brings on purpose

- A local spawn is refused when an open cloud worker has the same name.
- Flags and answer texts that could reach a vendor cloud are refused.
- The "at cap" and load messages mention `--cloud`.
- Container workers: only a new helper that unwraps a command for the cloud check. The fold code is the same as premerge.

## 5. Is `Watchable` the one rule?

**Not yet.** It decides which rows a watch should **look at**. `DeliverNotice` uses it to decide whether a finished look may be **printed**, and that is C1. With the fix, `watchRound` is its only user.

**The closed interactive case is right for older versions.** `Watchable` says yes, and `watchRound` then skips a closed row that has no notice mark, no receipt and no switch. `TestFirstWatchAfterUpgradeSkipsOldResults` covers it. Two cases to know, both the same as premerge:

- A named watch of such a row prints its end once. The person asked for it.
- By reading, an older binary that rewrites the ledger drops the new fields from **all** rows. Pending ends are then never announced, and an open worker's receipt is lost. This matters only while both versions run.

## 6. The crash test commit

**Confirmed: the `hooks` commit has one change,** `select {}` to `time.Sleep(time.Hour)` in `core/hooks/usage_crash_test.go`. It is also the only difference in `core/hooks` between the two stacks.

**It is right.** I copied the pattern with a signal that is 200 ms late:

```
select: exit status 2
sleep:  signal: killed
```

The parent accepts only the second. The kill cannot be ignored, so the hour is never used. `TestRecoveryCrash` passed 8 of 8 runs, two at a time.

**The next commit changed too** (`feat(mods)`): a README blank line, two template strings in test names, and `check && check.ok` to `check?.ok`. All three keep the behavior. A type in `cold.tsx` left the diff because main already has it in that form. The other five commits are unchanged.

## 7. Can follow later

- **F1.** The comment on `findRow` (`session/mail.go`) still says "interactive row". It also finds cloud rows, as on main.
- **F2.** A named watch of a local worker that is already reported ends with no line. Premerge does the same. One line such as "already reported" would help a reader.
- **F3.** A named watch of a worker that answered and was lost prints `state=done` and exits 3. Premerge does the same.
- **F4.** Add tests for a killed review under `watch`, and for the full text of a closed worker's `done` line. Neither C1 nor C2 was caught by a test.

## 8. Checks run

| Check | Result |
|---|---|
| `go build ./...` and `go vet ./...`, root and `core` | Pass |
| `go test ./internal/delegate/...` | Pass |
| `go test ./delegationledger/... ./claimledger/... ./hooks/...` in `core` | Pass |
| Delegate, watch, ownership, claim, switch and cloud tests in `cmd/wipnote` | Pass, except `TestTaskClaimWarning` |
| `TestNoteReadOnlyLock`, `TestTaskClaimWarning` as root | Fail, as you said |

My first run of the `cmd/wipnote` tests had four more failures. I had started the test binary by a relative path, so its child processes were not found. They pass with the full path.

## 9. Not checked

- Real Codex or Claude cloud sessions, Herdr and GitHub. All cloud tests used fakes, and my watch and wait comparisons used the Codex fake only.
- A real container worker. I ran its tests and read the diff.
- The mod's own tests (`claude plugin test`). I read that diff only.
- macOS and Windows.
- The full `cmd/wipnote` suite. I chose tests by name.
- The ownership design itself. I compared it with premerge and did not review it again.
- Two versions of wipnote that run at the same time. I read that code only.

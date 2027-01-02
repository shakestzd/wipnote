# Second review: fix/measure-review-1

Reviewed: `9fc0e99`, six commits on `feat/measure-fresh-start` (`7c7bd55`). Date: 2027-01-02 UTC.

## Verdict: approve

Both blockers of the first review are fixed. I found no new defect that blocks the merge.

| Point | Result |
|---|---|
| B1. A warm prompt opens no other transcript | **Fixed**. 0 opened with 500 fresh sessions, and the time no longer grows |
| B2. One meaning of root session | **Fixed**. The report names two of the three things that it cannot tell apart |
| Switch date from the store | Works, with one function. Two cases can mislead, see F1 and F2 |
| Small fixes | All done |
| New tests | Each fails on the base for a real reason. One loses most of its value, see F3 |
| Hygiene | Clean |

**Blocks the merge:** nothing.

**Do first afterwards:** F1 and F3. F1 can print a wrong conclusion. F3 is a one-line change to a test.

## Can follow later

### F1. In a new store, the comparison can measure no switch at all

The switch time belongs to one store, but the calls come from **all projects** unless `--this-project` is given. A project that starts months after the default changed still gets a "before and after". Both weeks then ran with the same default.

My test had a new store and another project with cheaper calls in the week before:

```
Units per call, 7 days before and after 2026-12-25 05:20 UTC: 50k before (1 calls), 100k after (1 calls), change +100%
```

The same transcripts also give a different switch date in each project. The design page says that the version can be older than the switch time. The printed report does not.

**Fix:** compare this project's calls only, or say below the figure that the date is this store's first threshold event and that the calls are from all projects.

`fresh_start: ask` also records events, so a store that never switches by default gets a comparison too. With `off` no event is recorded and no comparison is shown, which is right.

### F2. A clock that was once wrong in the past fixes the switch date for good

The earliest time wins, and the log never shrinks. One event with a 2020 clock gives this until someone edits the log:

```
Units per call, 7 days before and after 2020-01-01 00:00 UTC: not shown, --days does not reach back to 2019-12-25 00:00 UTC
```

It shows no false number. A clock that was ahead repairs itself at the next correct event.

### F3. The cache age test checks one of its two cases in each run

`TestEstimateFresh_ReusesTheMeasuredValueForAWhile` loops over a map with two cases. The transcripts are already deleted there. The first case measures again and saves "0 sessions", so the second case passes whatever the code does. Go's map order decides which case counts.

| Broken on purpose | Runs that failed, of 40 |
|---|---|
| Maximum age 48 hours in place of 1 | 33 |
| A time stamp in the future is accepted | **1** |

The code is right in both cases. Only the test is weak. It also never checks the one-hour limit: 2 hours passes. **Fix:** a new store for each case, and a check just before and just after one hour.

### F4. The note below the figure leaves out one case

The design page names three things that count as root by mistake. The report names two: headless runs and workers of another project. The third is a harness that a worker started, after its run folder is swept. That happens 7 days after the run ended, so it starts when the check is due. The page says "The report says so below the figure", which is not true for this case.

### F5. A crash can leave a file that git does not ignore

The cache is ignored through `*.jsonl`. Its temporary file is `fresh-estimate.jsonl.tmp.<pid>.<n>`, which no pattern covers. With the managed `.gitignore` in place, `git status` showed:

```
?? .wipnote/usage/fresh-estimate.jsonl.tmp.123.1
```

It needs a kill between the write and the rename. A normal error removes the file.

### F6. Behaviours that no test covers

I broke each of these, and all tests that I ran stayed green:

- The switch date counts events from worker sessions.
- A record without a time is no switch date.
- The cache is written atomically.
- A container worker does not write the cache, and no `usage` folder is made for it.
- An unreadable run folder is reported.
- The band of a warm session asks for no estimate (`priced` returns early).

## 1. B1: hook time

Median of 25 runs of the built binary, in ms. The session was warm with 40k tokens. Each fresh transcript had 30 KB before its first call. "Before" is `stack/fresh-start-final`, "base" is `feat/measure-fresh-start`. This machine is faster than the one of the first review, so compare within the table only.

| Fresh sessions | `user-prompt` before | base | branch | `stop` before | base | branch |
|---|---|---|---|---|---|---|
| 0 | 19.5 | 19.6 | 19.5 | 22.7 | 22.9 | 23.1 |
| 100 | 19.6 | 24.1 | **19.6** | 22.8 | 23.0 | 22.7 |
| 500 | 18.9 | 35.2 | **19.4** | 23.0 | 23.1 | 22.9 |

`strace` counted the fresh transcripts that one warm prompt opened:

| Fresh sessions | Base | Branch |
|---|---|---|
| 100 | 100 | 0 |
| 500 | 500 | 0 |

The counts are the same at 40k and at 260k tokens. A warm prompt does not open the cache file either.

A cold prompt with 500 fresh sessions took 35.0 ms when it had to measure and 19.6 ms after that.

### The saved estimate

| Question | Result |
|---|---|
| Maximum age | 1 hour (`estimateMaxAge`). 54 minutes old was used, 61 minutes old was measured again |
| Written atomically | Yes: temporary file, sync, rename |
| Hooks at the same time | 96 cold prompts, up to 8 at once, in 8 rounds that each began without a cache. All gave the same notice. No torn read and no file left behind |
| Torn, empty, binary, a JSON list, no time stamp | Measured again and repaired. Exit 0 |
| A folder in its place, or a dangling link | Measured. Exit 0 |
| An old file that cannot be replaced | Measured each time. The old value was not used |
| A time stamp in the future | Measured again |
| Another transcript folder | Measured again |

So a stale value cannot stay longer than an hour. Two small effects follow from the design:

- A correct-looking but wrong value is shown for up to an hour.
- "Fewer than 10 sessions" is saved too, so the change to "measured" can come an hour late. The page says so.

## 2. B2: root sessions

`isRoot` in `core/usage/rootsession.go` is the only rule. The pick-up rate, the delegate count, units per call, first-call cost and Reads all use it.

One person's session cost 200k units per call before and after. The other session made three calls of 10k after the switch.

| Other session | Change shown | Right? |
|---|---|---|
| Worker in the delegation ledger | +0% | Yes (their test, which gives -71% on the base) |
| Worker known from its run folder, written by the real `session-start` hook | +0% | Yes |
| The same, folder swept and no ledger row | -71% | No. Named on the page, not in the report (F4) |
| Subagent | +0% | Yes |
| `claude -p` started by a person | -71% | Cannot be told apart. **The report says so** |
| Worker of another project | not run | The report says so |

A normal delegate has a ledger row that stays, so the swept case affects only a harness that a worker started.

## 3. Switch date

`FreshLog.SwitchedAt` is the only function, and the constant is gone. The due date is the switch time plus 7 days, printed with its time. I ran each case with the real binary, except the copied store, which follows from the merged one.

| Store | Result |
|---|---|
| No event | "no comparison, no switch was seen in this store" |
| One event, 2 days ago | Due in 5 days, at the same time of day. No change shown |
| Events only from workers | Counts as the switch. Reasonable, since it marks the version |
| Merged, older event later in the file | The older one wins. With no calls around that date it prints "no calls before, no calls after" |
| Copied from another machine | Keeps that machine's date, so the calls of this machine may be missing around it |
| Clock in the past, or ahead | See F2 |

The page's "within 23 days of the switch" is right: 30 days of look-back less the 7 days before.

The first event opens also when the handoff is not ready. So the "switch" can come before any session has really switched.

## 4. Small fixes

| Fix | Result |
|---|---|
| Source Reads after the hand-over | No longer count. A file read before and after still counts |
| Band label | `fresh start ~61k (measured)` or `(configured)` |
| Dropped error in `EstimateFresh` | Reported, and the failure is not saved |
| Symlinks | Both sides are resolved. A file that is gone is compared by its path |
| Copy in a worktree | Still another file, now stated on the page |
| Several events per session | Both cases are on the page, with the effect on the rate |
| Due date without a time of day | Now with time and UTC |

Reports from hooks still need `WIPNOTE_DEBUG=1`, as before. The branch does not claim to change that.

## 5. Tests

I applied the branch's test files to `feat/measure-fresh-start`. Everything compiled, so no failure is a missing name. All 11 new tests failed there on behaviour, and so did 5 existing tests that the branch changed. Examples:

```
--- FAIL: TestUnitsPerCall_LeavesEveryKnownWorkerOut/delegation_ledger
    before {Calls:1 UnitsPerCall:200000} after {Calls:4 UnitsPerCall:57500} change -71%, want no change
--- FAIL: TestPromptThatShowsNoEstimateOpensNoOtherTranscript/warm_and_small
    opened another transcript: true, want false
--- FAIL: TestFreshReads_RepeatIsTheSameFileReadBefore
    through a symlink: Repeats:0, want 1 repeat(s)
```

I then broke 34 behaviours of the branch, one at a time:

| Result | Count |
|---|---|
| Caught, including the future time stamp that is caught by luck (F3) | 23 |
| Not caught, no effect alone | 2 |
| Not caught, real gaps (F3, F6) | 9 |

The two without effect:

- `ColdResumeStatus` in the switch check, because `priced` guards it as well. With both guards removed, B1 is back and its test fails.
- The saved `enough` field, which is computed from the same number.

The 9 gaps are seven behind F6, where the container point is two, and two on the cache age: 2 hours, and 48 hours in an unlucky order (F3). For each break I ran all of `core/usage`, and the matching tests of `core/hooks` and `cmd/wipnote`.

## 6. New defects and hygiene

- No changed file is over 500 lines. The longest is `core/usage/freshstart.go` with 338.
- No function in a changed file is over 50 lines. The longest is `MaySwitch` with 41. Test functions are included.
- In the whole diff against `main`, six files are over 500 lines and seven functions are over 50. This branch changed none of them, and I did not check whether the stack below made them larger.
- The diff against `main` has no file under `.wipnote/`.
- No work item id in code, comments or the six commit messages. One test uses a made-up run id, `dlg-0123456789ab`.

## Build and test output

| Command | Result |
|---|---|
| `go build ./...` in the root | exit 0 |
| `go vet ./...` in the root | exit 0 |
| `go build ./...` in core | exit 0 |
| `go vet ./...` in core | exit 0 |

`go test ./usage ./hooks` in core:

```
ok  	github.com/shakestzd/wipnote/core/usage	0.837s
ok  	github.com/shakestzd/wipnote/core/hooks	41.880s
```

`go test -race ./usage` in core also passed.

`scripts/go-test-streaming.sh ./cmd/wipnote` in the root:

```
--- FAIL: TestNoteReadOnlyLock (0.00s)
--- FAIL: TestTaskClaimWarning (0.01s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	99.496s
exit 1
```

These are the two known failures as root. No other test failed.

`claude plugin test mods/wipnote-orchestra`:

```
 276 pass
 0 fail
```

## Not checked

- A live Claude Code session, the desktop app, and real transcripts. All data was made up.
- A full delegate run. I ran the real `session-start` hook with the worker's environment, and used a ledger row that a test wrote.
- macOS, Windows, a slow disk, a full disk, and a store on a network folder.
- A kill in the middle of a cache write. I only checked how git treats the file it would leave.
- `wipnote check --gate`, and packages outside the commands above.
- The stack below `feat/measure-fresh-start`.

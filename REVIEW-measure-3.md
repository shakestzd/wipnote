# Third review: fix/measure-review-2

Reviewed: `2161506`, six commits on `fix/measure-review-1` (`9fc0e99`). Date: 2027-01-02 UTC.

## Verdict: request changes

One point blocks: **N1**. F2 to F6 are fixed. F1 is fixed for another project's calls, but the new filter also drops this project's own worktree sessions.

| Point | Result |
|---|---|
| F1. Only this project's calls | Another project no longer counts, with or without `--this-project`. **Sessions in a worktree no longer count either, see N1** |
| F2. Wrong clock | Fixed. The floor is right, and no real first event can be before it |
| F3. Cache age test | Fixed. Both breaks failed 40 of 40 runs |
| F4. The note names all three cases | Fixed |
| F5. Leftover temporary file | Fixed. Ignored by git and removed later |
| F6. Behaviours without a test | Fixed. Each break now fails a test |
| Hygiene, build, tests | Clean, apart from the two known failures |

**Blocks the merge:** N1.

**Can follow later:** N2 to N5.

## Blocks the merge

### N1. The comparison leaves out the sessions that run in a worktree of the project

The code takes a transcript as this project's when its folder name equals the encoded path of the main checkout (`ProjectFolder` in `core/usage/scan.go`, compared in `switchCost`). Claude Code files a session in a worktree under the worktree's own path, so that session never matches.

`wipnote claude --work-item <id>` starts in `.claude/worktrees/<id>` unless `--in-place` is given. So this is a normal way to work with wipnote, not a rare one.

I ran the built binary on made-up transcripts. "Base" is `fix/measure-review-1`:

| Calls of this project | Base, default report | This branch |
|---|---|---|
| Worktree 200k, then 80k | change -60% | **no calls before, no calls after** |
| The same, plus checkout 50k, then 60k | change -44% | **change +20%** |

The second row is the problem: the sign is wrong, and nothing in the report warns about it.

The store and the filter also disagree. I ran the real `user-prompt` hook for a session in a worktree, with 260k tokens:

1. The event went into the main store and became the switch date.
2. `wipnote usage` then said "no calls before, no calls after". **It did not count the session that made the switch.**

The design page says that such sessions are left out. The report does not. It says "in this project" and "Counts root sessions: every session that this store does not know as a delegate", which is not true here. The pick-up rate, first-call cost and Reads above and below it do count worktree sessions, because they go by session id.

**Fix:** use the rule that `latestClaudeTranscriptSession` in `cmd/wipnote/claude_transcripts.go` already has: the folder name has the project's prefix, and the `cwd` in the transcript is the root or a folder under it. Resolve symlinks on both sides first. That also fixes N2, except for a linked worktree outside the project folder. For that one, compare the store that the `cwd` belongs to, or name the gap in the report.

**Smallest fix that would unblock:** say below the figure that sessions in worktrees and subfolders are left out. The number would still be wrong for people who work in worktrees.

## Can follow later

### N2. Other paths that do not match

| Case | Result on this branch | Base, default report |
|---|---|---|
| Store in the project, asked from a symlinked path, in git or not | no calls at all | -60% |
| The same with `--project-dir <link>` | no calls at all | not run |
| App-owned store made through a symlink | -60%, right | -60% |
| Session started in a subfolder | no calls at all | -60% |
| Renamed folder, store in the project | no calls before, 80k after | -60% |
| Renamed folder, app-owned store | a new store, so no switch was seen | the same |
| Another project that encodes alike (`/x/proj` and `/x-proj`) | **still counted: change +100%** | +100% |

- I checked the symlink case with Claude Code 2.1.358: started through a link, it filed the transcript under the real path.
- The renamed folder gives no false change, only no comparison. That is acceptable.
- A path with an emoji encodes differently too. Claude Code writes two dashes, `ProjectFolderName` writes one. `claudeProjectDirName` in `cmd/wipnote` handles it. That function is on `main` as well, but the default report now depends on it.

The `cwd` check of N1 also fixes the project that encodes alike.

### N3. A wrong clock after the floor still fixes the date

An event with a time between the floor and the real start still wins for good. With one from 2027-01-05 in a store that really began on 2027-02-10, the report says "not shown, --days does not reach back to 2026-12-29". It shows no false number. The gap grows as the floor gets older.

### N4. The `off` setting is not named

A store that is now `off` still shows its old comparison without a remark. `ask` has one.

### N5. Two small test gaps

- No usage test covers an app-owned store. I took `CodeRoot` out of `ProjectFolder`, and all of `core/usage` and the usage tests of `cmd/wipnote` stayed green.
- No test fails when the floor is moved back to 2026. The tests use the constant itself.

## F1. This project's calls only

I repeated the test of the second review: a new store, and another project with cheaper calls in the week before.

| | Default | `--this-project` |
|---|---|---|
| Base | 50k before, 100k after, change +100% | no calls before, 100k after |
| Branch | no calls before, 100k after | no calls before, 100k after |

The line now says "after this store's first threshold event". With `fresh_start: ask` it adds "(this store asks, it does not switch by default)".

## F2. Wrong clock

| Question | Result |
|---|---|
| Value | `firstEventPossible` is 2027-01-01 05:11:15 UTC. GitHub gives the same publication time for v0.109.0 |
| Reason | Right. The v0.109.0 tag has no threshold log. The first commit with it is from 2027-01-02 04:38 UTC |
| Can a real first event be ignored? | Not with a right clock: the floor is about 23 hours before the first code that could write one. Only a clock that is itself behind the floor loses its events |

| Events in the store | Base | Branch |
|---|---|---|
| 2020, then the real one | not shown, 2019-12-25 | the real date, change -60% |
| Only 2020 | not shown, 2019-12-25 | no switch was seen |
| One second before the floor, then the real one | the early one wins | the real one wins |
| Exactly at the floor | counts | counts |

## F3. Cache age test

Each break ran 40 times, each time in a new process:

| Broken on purpose | Failed, second review | Failed now |
|---|---|---|
| Maximum age 48 hours | 33 of 40 | **40 of 40** |
| A time stamp in the future is accepted | 1 of 40 | **40 of 40** |
| Maximum age 2 hours | not caught | **40 of 40** |
| Exactly one hour still counts | not run | **40 of 40** |

## F4, F5 and F6

**F4.** The report prints all three cases from `RootExceptions`. A test compares the list with the design page. It failed when I removed the third case. The 7 days match `DefaultSweepAge`.

**F5.** In a real repository with an old managed `.gitignore`, `git status` listed `fresh-estimate.jsonl.tmp.123.1`. After one `session-start` hook it did not. The removal works by age: over one hour goes, younger stays. Files of other paths stay.

**F6.** Every break fails at least one test:

| Broken on purpose | Test that failed |
|---|---|
| A worker's event does not count for the switch date | `TestSwitchedAt_IsTheFirstPossibleEventTime` |
| A record without a time counts | `TestSwitchedAt_IsTheFirstPossibleEventTime` |
| The cache is written in place | `TestEstimateFresh_ReplacesTheSavedValueInOneStep` |
| A container worker writes the cache | `TestEstimateFresh_ContainerWorkerSavesNothing` |
| A `usage` folder is made | `TestEstimateFresh_MakesNoUsageFolder` |
| An unreadable run folder is not reported | `TestUnreadableRunFolderIsReported` |
| `priced` has no early return | `TestBandOfAWarmSessionAsksForNoEstimate/warm` |

I made 14 more breaks in F1, F2, F4, F5 and the `ask` remark. Tests caught 12. The other two are N5.

## Hygiene

- No file that this branch changed is over 500 lines. The longest is `core/usage/freshstart.go` with 351.
- No function that it added or changed is over 50 lines. `core/worktree/gitignore_test.go` has two test functions of 55 and 68 lines, both unchanged from the base.
- In the whole diff against `main`, six source files are over 500 lines. I did not check whether the stack below made them larger.
- The diff against `main` has no file under `.wipnote/`.
- No work item id in the code, comments or commit messages of the six commits. Two tests use the made-up run id `dlg-0123456789ab`. In the diff against `main` the other ids look made up too, such as `feat-00000001`.
- `gofmt` has no complaint about the changed files.

## Build and test output

| Command | Root | core |
|---|---|---|
| `go build ./...` | exit 0 | exit 0 |
| `go vet ./...` | exit 0 | exit 0 |

`go test ./usage ./hooks ./worktree` in core:

```
ok  	github.com/shakestzd/wipnote/core/usage	0.740s
ok  	github.com/shakestzd/wipnote/core/hooks	44.174s
ok  	github.com/shakestzd/wipnote/core/worktree	10.183s
```

`go test ./filelock` and the `core/usage` tests with `-race` also passed.

`scripts/go-test-streaming.sh ./cmd/wipnote` in the root:

```
--- FAIL: TestNoteReadOnlyLock (0.00s)
--- FAIL: TestTaskClaimWarning (0.05s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	154.283s
exit 1
```

These are the two known failures as root. No other test failed.

## How I ran the reports

The comparison needs 7 days after a switch, and the floor is one day old. So the report runs used a build whose clock I set to 2027-02-18, for both the base and the branch. Nothing else in it differed. The hook test used the unchanged build and the real clock.

## Not checked

- Real transcripts, the desktop app, and a real week before and after a switch. All report data was made up.
- A full `wipnote claude --work-item` launch. I read the launch code and made the worktree with git.
- A linked worktree outside the project folder. I expect the same result as in N1.
- A kill in the middle of a cache write. I placed the leftover file by hand.
- macOS and Windows, and file systems that ignore upper and lower case.
- A path so long that Claude Code may shorten its folder name.
- `wipnote check --gate`, the mod tests, and packages outside the commands above.
- The stack below `fix/measure-review-1`.

# Review of feat/measure-fresh-start

Reviewed: `7c7bd55`, six commits on `stack/fresh-start-final` (`9cf8427`). Date: 2027-01-02 UTC.

## Verdict: request changes

The event ids, the outcome records and the failure handling are sound. Two defects block the merge:

1. **Every typed prompt now reads the transcript of every recent fresh session.** The cost grows with use, on the path that must stay fast.
2. **Worker sessions count in "units per call".** The figure is defined as root sessions only. One worker run turned an unchanged cost into "-71%" in my test.

Both fixes look small.

| Condition | Result |
|---|---|
| 1. Event ids and outcomes | Met |
| 2. Pick-up rate | Met |
| 3. Units per call, first-call cost | **Not met**: workers are counted. The switch date needs a decision |
| 4. Reads and repeats | Partly met: symlink and worktree paths do not match |
| 5. Estimate | Met, with one wording gap. It is also the source of blocker 1 |
| 6. Images | Met |
| 7. Pure figures, unreadable records | Met in the report. Hooks stay silent unless debug is on |
| Hook speed | **Not met** on prompt submission |
| A failed write cannot break the switch | Met for the threshold log |

## Blocks the merge

### B1. Prompt submission reads all fresh transcripts

`core/hooks/usage_cold.go:64` computes `FreshCost` before it knows whether the session is cold. `decideSwitch` (`core/hooks/usage_switch.go:84`) calls that function for each typed prompt that can switch, also in a small, warm session. `EstimateFresh` then opens the first part of every fresh transcript of the last 30 days. It reads up to 8 MB of a transcript that has no call.

Median time of the built binary, 25 runs each. The session was warm with 40k tokens of context. Each fresh transcript had 30 KB before its first call.

| Fresh sessions in 30 days | `user-prompt` base | `user-prompt` branch | `stop` base | `stop` branch |
|---|---|---|---|---|
| 0 | 27.1 ms | 27.6 ms | 31.5 ms | 31.0 ms |
| 100 | 26.5 ms | 38.5 ms | 31.3 ms | 33.1 ms |
| 500 | 26.1 ms | 74.1 ms | 31.1 ms | 33.4 ms |

Inside the process, the prompt handler went from about 1.7 ms to 11 ms (100) and 44 to 48 ms (500). The files were in the disk cache, so a cold disk is slower. The orchestra band runs the same function every 30 seconds.

**Fix:** compute the estimate only when the session is cold, or only when `FreshStart` is true. Add a test that a warm prompt opens no other transcript.

### B2. Worker sessions count as root sessions in "units per call"

`isRootCall` (`core/usage/freshstart.go:256`) leaves out subagent transcripts and sidechains only. A `claude -p` or interactive delegate writes its own top-level transcript, so the scan treats it as a root session. The pick-up rate does leave these out, through the `root` field of the event. The two figures therefore use different meanings of "root".

My test: a person's session costs 200k units per call before and after the switch. One worker makes three calls of 10k after it.

```
before {Calls:1 UnitsPerCall:200000} after {Calls:4 UnitsPerCall:57500} change -71%
```

More delegation in the second week would look like a saving from the switch. The design page says "root sessions" and does not name this limit.

**Fix:** leave out sessions that the delegation ledger or the session records know as workers. Headless `claude -p` runs that a person starts need a decision too. If this cannot be told apart, the report must say so next to the figure.

## Needs a decision before 2027-01-08

### D1. The switch date is a commit time, not the day that users got the default

`SwitchDefaultAt` is a constant: 2027-01-01 23:37:47 UTC. It is the time of commit `9818fc6`, which did add `FreshStart: "auto"` to `DefaultConfig`. I checked that in git.

That commit is not on `main` and no tag contains it. A person who installs a later release gets a second week of old behaviour, and the report still prints a finished comparison. The design page mentions this, but the printed report does not.

**Suggestion:** use the first time this store saw the new default, or the first threshold record. At least set the constant to the release time.

## Can follow later

1. **Path spelling in repeated Reads.** Only `filepath.Clean` is applied (`core/usage/scan.go:186`).

   | Spelling in the fresh session | Counted as a repeat |
   |---|---|
   | Same, `/r/./x/../a.go`, `/r//a.go` | Yes |
   | Through a symlink | No |
   | Same file in a worktree | No |
   | Other letter case, relative path | No |
   | Read without a path, in both sessions | Yes, as `.` |

   The repeat count is too low for work that moves between a checkout and a worktree.
2. **Reads after the hand-over count as source reads.** A source session that opened a file 3 hours after the fresh session took over still made it a repeat.
3. **One session, two thresholds, one pick-up gives 1 of 2.** A session that passes 250k, then 500k, then moves has two ready events and one taken. That follows from the id rule. The page should say it, because it lowers the rate.
4. **No margin around the threshold.** A context that moved between 250.2k and 249.9k opened three events for one session. Only the first was ready, so the rate stayed right, but the event count did not.
5. **A torn last line swallows the next record.** The next record is appended to the torn line and both are lost. The report names the line. In my test the handoff saved at that Stop had no event id. The next prompt repaired the event.
6. **Hooks report unreadable records only with `WIPNOTE_DEBUG=1`.** `LogError` does nothing otherwise. The `wipnote usage` report does name them. `EstimateFresh` also drops the error when it cannot list the transcript folder (`core/usage/estimate.go:41`), and then shows the configured value.
7. **The band label does not name its source.** It shows `fresh start ~61k` without "measured" or "configured". The design page says that each notice names it.
8. **`thresholds.jsonl` never shrinks and is read several times per check.** A held prompt took 6 ms with an empty log, 12 ms with 1,000 records and 78 ms with 10,000. This is far off in normal use.
9. **Early due date.** The report says "due on 2027-01-08", but the comparison appears only after 23:37 UTC that day.

## Checks for each condition

### 1. Events and outcomes

The id is `<session>:<threshold>:<ordinal>`, made only in `EventID`. The reader rejects a record whose id does not match its fields.

| Case | Result |
|---|---|
| Stop and prompt, 8 at once | One event, held |
| The same prompt three times | One event (their test) |
| Two sessions at 250k | Two events, no mixing |
| Stop, end, resume, Stop, prompt | One event |
| Crash after the prompt was held, before its record | Event stays "ready", still one. The next prompt corrects it to "held" |
| Compaction, then a second crossing | Second event with ordinal 2 (their test) |

The pick-up record and the handoff share one log, so a taken handoff does not depend on the threshold log after it has its id. Two processes that both open an event write the same id, and the join counts it once.

### 2. Pick-up rate

- The denominator is defined once, in `countEvents`: root events with a ready handoff that opened in the window.
- The window is 30 days or `--days`. The minimum is `MinSample = 10`. Below it the report prints "not shown, 4 ready is below the minimum of 10".
- Subagents never open an event (`mainSessionTranscript`). Delegates open one with `root: false`, and the rate leaves it out.
- The outcome line does include delegate events and says how many.
- A new session that only gets the one-line pointer to a handoff does not count as taken.

### 3. Units per call and first-call cost

Before 7 days have passed the report prints both sides so far, the due date and no change. This is the real binary today, on a made-up store:

```
Fresh start at the context threshold, last 30 days
  Threshold events by outcome: none recorded
  Pick-up rate of ready handoffs: not shown, 0 ready is below the minimum of 10
  Units per call, 7 days before and after 2027-01-01: no calls before, 46k after (4 calls), the check is due on 2027-01-08
  First-call cost of fresh sessions, median: 61k units (3 sessions, below the minimum of 10: notices use the configured value)
```

With a short `--days` it says that the look-back does not reach the first week. The transcripts cover all projects unless `--this-project` is given, but the events cover this project only.

### 4. Reads

The source is the `session` field of the handoff record that the fresh session consumed. Nothing is guessed from times or folders. A missing source transcript is counted and named. Calls 1 to 20 are counted per API call, not per transcript line.

### 5. Estimate

The notices and the report share one function, `firstCallCost`. In the same 30-day window they gave the same value, so they are within 25 percent. With another `--days` the report can differ from the notice.

I searched the Go code, the mods, the plugin and the guides for fixed numbers:

- `FreshSessionTokens: 30_000` in `core/usage/config.go:131` remains as the fallback, as intended.
- The threshold notice, both cold messages and the band use the estimate.
- `~38k` remains only in a comment in `mods/wipnote-orchestra/types/index.d.ts:78` and in test fixtures.

### 6. Images

`TestScan_ImageResultsApartFromText` holds one result with only an image and one with text and an image. Turning off the image case makes it fail. PDF blocks still count by raw size, as before.

### 7. Figures and time

The format file only rounds and words values. `FreshStart` and `EstimateFresh` take the time as input. The report lists unreadable files and lines with their path, in text and in JSON.

### Hook output

| Case | Base | Branch |
|---|---|---|
| Warm, small session | No notice | The same |
| Threshold, not ready | Same text | Same text |
| Threshold, handoff saved | No cost | Adds "and its first call costs ~61k units (measured median of 10 fresh sessions)" |
| Cold, prompt held | "costs ~38k" | "costs ~61k units (measured median of 12 fresh sessions)" |

Recording alone changes no output. The estimate commit changes the two notices, by design. With a 1-hour cache the configured value now uses the 1-hour rate.

### Writes and failures

- Below the threshold a prompt writes nothing new. It reads the threshold log.
- At the threshold a prompt adds at most a few short lines, and only when something changed.
- With a folder in place of `thresholds.jsonl`, Stop still saved the handoff, the prompt was held, the fresh session received it, and `wipnote usage keep` worked.

### Tests

All new tests fail on `stack/fresh-start-final`, because they do not compile there:

```
vet: usage/threshold_test.go:13:67: undefined: ThresholdRecord
vet: hooks/usage_threshold_test.go:13:56: undefined: usage.ThresholdEvent
vet: cmd/wipnote/usage_fresh_test.go:52:25: undefined: usage.SwitchDefaultAt
```

That proves little, so I also broke 18 behaviours one at a time in a copy. Each break made at least one new test fail. No test covers B1 or B2.

### Hygiene

- No changed file is over 500 lines. The longest is `core/hooks/usage_session.go` with 379.
- No function in a changed file is over 50 lines.
- The diff against `main` has no file under `.wipnote/`. The new log is ignored by git.
- No work item id in the added lines or in the six commit messages.

## Build and test output

| Command | Result |
|---|---|
| `go build ./...` in the root | exit 0 |
| `go vet ./...` in the root | exit 0 |
| `go build ./...` in core | exit 0 |
| `go vet ./...` in core | exit 0 |

`go test ./usage ./hooks` in core:

```
ok  	github.com/shakestzd/wipnote/core/usage	0.370s
ok  	github.com/shakestzd/wipnote/core/hooks	39.368s
```

`scripts/go-test-streaming.sh ./cmd/wipnote` in the root:

```
--- FAIL: TestNoteReadOnlyLock (0.00s)
--- FAIL: TestTaskClaimWarning (0.01s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	133.696s
exit 1
```

These are the two known failures as root. No other test failed.

## Not checked

- A live Claude Code session, the desktop app, Herdr, and the mod tests.
- Real transcripts and real figures. All data was made up.
- macOS, Windows, a slow or cold disk, and a full disk.
- `wipnote check --gate`, and packages outside the commands above.
- The stack below this branch, apart from the base of the comparison.
- That a real worker transcript looks like my fixture. The code shows no filter for one.

# Maintainability review: fix/measure-review-3

Reviewed: the diff from `origin/stack/fresh-start-final` (`9cf8427`) to `origin/fix/measure-review-3` (`88ca861`). 47 files, +3600 -250. Date: 2027-01-02 UTC.

The question was only: can the next person follow and change this?

## Verdict

**Mostly yes.** The project rule, the root-session rule and the record types each have one owner. The constants have names, and a test ties both exception lists to the design page.

**Seven points are worth fixing before a pull request.** All are small. In W1 and W2 the program can already print a false statement, because a text repeats a rule that lives somewhere else.

| | Point | Copies disagree today? |
|---|---|---|
| W1 | The report says what the notices use, but grades another window | **Yes** |
| W2 | "7 days after the run ended" is a setting, not a fact | **Yes**, when `delegate.keepDays` is set |
| W3 | "First call of a session" is written twice | **Yes**, in a rare case |
| W4 | `FreshLog.Delegates` and `FreshLog.delegates()` are different sets | By design. The name is a trap |
| W5 | `fresh_start: off` is tested in two styles | No |
| W6 | The order of outcomes is written twice, and a gap is silent | No |
| W7 | Design page: one contradiction, two sentences that will age | **Yes**, one sentence |

## Worth fixing before a pull request

### W1. The report says what the notices do, from a different window

`cmd/wipnote/usage_fresh_format.go:112` prints "below the minimum of 10: notices use the configured value". It goes by `FirstCallCost.Enough`, whose comment says "a notice may use it" (`core/usage/freshstart.go:102`).

Two checks grade the same thing by different rules:

- The report counts fresh sessions in the `--days` window.
- The notices always count 30 days (`core/usage/estimate.go:141`).

I ran both on one store, with 4 fresh sessions in the last 7 days and 12 in the last 30:

| Asked | Answer |
|---|---|
| `wipnote usage --days 7` | `61k units (4 sessions, below the minimum of 10: notices use the configured value)` |
| The notice, at the same moment | `~61k units (measured median of 12 fresh sessions)` |

The opposite also happens. With a 60-day window the report shows a median without a remark, while the notice uses the configured value.

**Fix:** end the text at "below the minimum of 10". Change the comment on `Enough` to "Sessions reaches MinSample".

### W2. "7 days after the run ended" is a setting

`RootExceptions` (`core/usage/rootsession.go:24`) says that a run folder is swept "7 days after the run ended". The sweep goes by `delegate.keepDays` (`internal/delegate/oneshot/settings.go:149`), and 7 is only its default. With `keepDays: 2` the report names the wrong time.

- The number is on the design page twice (lines 185 and 228). The test compares the page with the list, not with the sweep.
- The comment at `rootsession.go:47` already words it safely: "after some days".

**Fix:** drop the number: "once its run folder is swept". The page can add "after `delegate.keepDays`, 7 by default".

### W3. "First call of a session" is written twice

The report takes it from the scan (`sessionHead.add`, `core/usage/freshstart.go:339`). The notices take it from `firstCall` (`core/usage/estimate.go:164`), which has its own read loop. Both share `isOwnCall`, but the limits differ:

- `firstCall` stops after 8 MB (`transcriptHead`).
- The scan has no limit, and it skips a line that is not whole JSON. `firstCall` has no such check.

I made 10 fresh sessions, one with 9 MB of attachments before its first call. The report gave a median of 90k from 10 sessions. The notice gave `~38k units (configured estimate)`. That size is rare. The problem is that nothing says the two can differ: the header of `freshstart.go` says that each figure is "defined here and nowhere else", and the design page says that the notices use "the same first-call median".

A second read path is right, because a hook must not scan everything.

**Fix:** say at `firstCall` that it is the bounded version of the scan's rule, and name the 8 MB. Correct the header comment. Let `firstCall` and `TranscriptCwd` (`core/usage/project.go:130`) share one "read the head, stop when found" helper, since they are the same loop.

### W4. `Delegates` and `delegates()` differ by one letter and by content

In `core/usage`, three things have nearly one name:

| Name | Holds |
|---|---|
| `FreshLog.Delegates` (`freshstart.go:40`) | Ledger and run folders only |
| `FreshLog.delegates()` (`rootsession.go:34`) | The same, plus events recorded with `root: false` |
| `type delegates` (`rootsession.go:28`) | The set with `isRoot` |

The exported field has the comment "the sessions that run inside a delegate worker", but it is the incomplete one. The next figure that reads `log.Delegates[id]` compiles, looks right and misses the third source. `ThresholdRecord.Root` is the same kind of trap: it is one input to the rule, not the answer. Nothing outside `rootsession.go` reads the field today.

**Fix:** build the complete set once in `ReadFreshLog`, or make the field private with a name such as `recordedWorkers`. Say at `ThresholdRecord.Root` that `isRoot` decides.

### W5. `fresh_start: off` is tested in two styles

The diff adds `FreshMode.Off()` and `FreshMode.Asks()` and uses them in the report. It changed only one of three checks in the hooks:

- `core/hooks/usage_switch.go:78`: `cfg.FreshStart == "off"`
- `core/hooks/usage_switch.go:92`: `!cfg.FreshStart.Asks()`
- `core/hooks/handoff_ready.go:27`: `cfg.FreshStart == "off"`

They agree now. If `Off()` later accepts another spelling, the report says "off" while the hooks still switch.

**Fix:** use `cfg.FreshStart.Off()` in both places. The `"ask"` check at line 96 is different: it finds an invalid value, and can stay.

### W6. The order of outcomes is written twice, and a gap is silent

A new outcome needs an edit in four places: the constant, `Outcomes` (`core/usage/threshold.go:33`), `rank()` (line 35) and the table on the design page. Both lists in the code order the same steps. Nothing connects them:

- Not in `Outcomes`: the report drops the events from the breakdown, but still counts them in the total. I removed `OutcomeFailed` from the list, and the tests I ran for usage, the hooks and the command all passed.
- Not in `rank()`: it gets 0, so the outcome never replaces a later step.

The page numbers the steps 1 to 5, and the code ranks them 0 to 4.

**Fix:** add one test that the counts in `Outcomes` add up to `Events` for every outcome, and that the list is in rank order. Or keep one table of outcome and rank, and derive both from it.

### W7. Design page: one contradiction and two sentences that will age

In `docs/design/fresh-start.md`:

- **Line 293 contradicts itself.** It rejects the rule "an event no later than the first call of its session". It says that a right event always comes after that call, and then that the rule would drop almost every right event. It would drop none of them. The rule meant is probably "an event *later* than the first call". The fourth review named this as P5, and it is still there.
- **Line 274**, "Until this change the notices always showed 30,000 tokens", is a changelog line. Delete it.
- **Line 299**, "Events are recorded from this version on", names no version. The page elsewhere says "after v0.109.0". Use that.

One wording in the same spirit: the help text (`cmd/wipnote/usage.go:34`) promises what the fresh start "saves". The page says that the comparison shows what changed, not why. "Measures" would be true.

## Fine to leave

| Point | Where | Why it can wait |
|---|---|---|
| Unused parameter `now`, and a comment with "sessions sessions" that still describes it | `cmd/wipnote/usage_fresh_test.go:19,60` | Leftover of an earlier fixture. Delete when next there |
| The last loop of `TestNotes_NameEveryExceptionOfThePage` looks for three substrings | `usage_fresh_test.go:229` | Leftover. The comparison above it covers the page |
| Hand-written folder encoders in tests, four with `NewReplacer` | `usage_project_test.go:25,42,73,86` | They know only `/`, `.` and `_`. A temp path with another character would fail them. One test helper would do |
| `eventT0` is before `firstEventPossible` | `core/usage/threshold_test.go:10` | A new test that uses it for the switch time gets "no switch". A comment would help |
| `fresh-estimate.jsonl` holds one value, not a log | `core/usage/estimate.go:74` | The comment gives the reason: the ignore rule |
| `.tmp.` is a constant, but the ignore rule repeats it | `core/filelock/atomic.go`, `core/worktree/gitignore.go:64` | I changed the constant, and the ignore test stayed green. Two other tests failed, so someone will look |
| The layout `delegate/runs/*/events-*.ndjson` is read once more | `core/usage/rootsession.go:69-76` | `core/hooks` and `internal/delegate/runstore` also spell it out. Their check wants a regular file, this one does not. Move it to one place in `core` when it next changes |
| Two writers for shared logs | `appendRecord` in `core/usage/jsonl.go:93`, `appendHandoffRecord` in `core/hooks/usage_session.go:37` | The second also syncs to disk, on purpose. It could call the first with a sync option |
| Two readers for shared logs | `readRecords` in `jsonl.go:41`, `ReadActions` in `core/usage/actions.go` | `ReadActions` still drops bad lines silently, the other two logs report them. Older code |
| Two functions find the transcripts folder | `claudeProjectsDir` in `cmd/wipnote/claude_transcripts.go:33`, `usage.DefaultProjectsRoot` | Only the first trims spaces. The file now imports `usage`, so the first can go |
| 8 MB is written twice, with the same reason | `claudeTranscriptScanLimit`, `transcriptHead` | One reads a label, one a `cwd`. They may differ |
| `root` has three meanings in `core/usage` | transcripts folder, project checkout, not a delegate | `originOf(root, ...)` is in the same file as `Project.root`. `savedCost.Transcripts` has the better name |
| `ReadFreshLog` also loads the config and the project | `core/usage/freshstart.go:45` | The estimate needs neither. Small cost |
| The old band label without a source | `mods/wipnote-orchestra/tests/cold.test.ts:11,15` | The mod does not parse the label |
| Exported, but used only in `core/usage` or in tests | `CompareSpan`, `CompareDone`, `FreshReadCalls`, `Window`, `SwitchedAt` | They read as a set with names that `cmd` uses. I found no dead export |

## Every rule, limit, text and definition, and its copies

"Tied" means that a test fails, or the code cannot compile, when one copy changes alone.

### Limits

| Rule | Owner | Other copies | Can they disagree? |
|---|---|---|---|
| Look-back of 30 days | `WindowDays` | `--days` default uses it. Page: lines 177, 268, 280 | The page can. "23 days" on line 280 is 30 minus 7, worked out by hand |
| Minimum sample of 10 | `MinSample` | Compared in `freshstart.go:210,243` and `estimate.go:112,142`. Page: 257, 268. Guide: line 24 | Code no, docs yes. One number serves two rules, pick-up rate and median. The comment says so |
| Which window the minimum applies to | none | Report: `--days`. Notices: 30 days | **Yes, W1** |
| 7 days on each side | `CompareDays` | Heading uses it. Page: 183, 258, 278 | The page can |
| First 20 calls | `FreshReadCalls` | Report uses it. Page: 187, 260 | The page can |
| Estimate used for an hour | `estimateMaxAge` | Also the age for removing temp files. Page: 270, 272. Guide: line 24. Tests use `time.Hour` | Tests tie the code. The docs can |
| Earliest event time | `firstEventPossible` | Exact time in `project_test.go`. Page names v0.109.0 | Tied on purpose, and the test says why |
| First 8 MB of a transcript | `transcriptHead` | `claudeTranscriptScanLimit`. Not in the scan, not on the page | **Yes, W3** |
| 20 candidates in the picker | `claudeTranscriptCandidates` | Test uses the constant | No |
| Run folder swept after 7 days | `delegate.keepDays` | `RootExceptions`, page lines 185 and 228 | **Yes, W2** |
| Configured size of 30,000 tokens | `DefaultConfig` | Page line 274, and "38k" in test texts | The page can, W7 |

### Definitions

| Rule | Owner | Other copies | Can they disagree? |
|---|---|---|---|
| Threshold event, open and closed | `CurrentThreshold` | Comment in `threshold.go:11`, page line 194 | Only the words |
| Event id | `EventID` | Checked on reading, made in tests through the function. Page line 196 | No |
| Furthest step wins | `rank()` | `Outcomes`, page table at line 203 | **Yes, W6** |
| Root session | `isRoot` with `delegates()` | `FreshLog.Delegates`, `ThresholdRecord.Root`, page line 216 | **W4** |
| How a hook knows a delegate | `DelegateRunEnv` in `usage_threshold.go:38` | One input to the rule above | No |
| Exceptions to both rules | `RootExceptions`, `ProjectExceptions` | Report text, page lists, page sample | Tied by `TestNotes_NameEveryExceptionOfThePage` |
| Session of this project | `Project.Owns` | Report, `--this-project` and picker ask it. Comment, `projectNote` and page table restate it | Code no. The note in the sample is tied, the table is not |
| Transcript folder name | `ProjectFolderName` | The copy in `cmd` is gone. `encodeProjectPath` in `core/paths` names shadow roots | No. The second is another name for another folder |
| Switch time | `SwitchedAt` | Page lines 258 and 278 | Only the words |
| A session's own call | `isOwnCall` | Scan and estimate use it | No |
| First call | none | Scan, and `firstCall` | **Yes, W3** |
| Fresh session | `freshSessions` | Report and estimate use it | No |
| Repeated Read | `FreshReads.add`, `realPath` | Page lines 260 and 264 | Only the words |
| Mode: auto, ask, off | `FreshMode.Asks`, `Off` | Plain strings in two hook files | **Could, W5** |
| A container worker leaves shared files alone | `containerwrite.Active` | Asked in `appendRecord`, `saveCost` and `appendHandoffRecord` | A new writer can forget it |
| Cost is only worked out when shown | `priced` | Comment, page line 270 | Tied by two tests |

### Texts

| Text | Owner | Other copies | Can they disagree? |
|---|---|---|---|
| The report section | `usage_fresh_format.go` | Literal in `TestUsageFreshStartReport`, sample on the page | The test ties the code. On the page only the two notes are tied. I compared the whole sample with the output, and **it matches today**. The test could read the sample from the page |
| "measured" and "configured" | `FreshEstimate.Source` | `String()` has its own longer words | One hook test ties both |
| Cost in the three notices | `FreshEstimate.String` | None | No |
| Band label | `priced` | Recorded mod replies, comment in `index.d.ts` | The replies are recorded from Go and checked by `TestModReplies`. The comment can |
| "the prompt waits for the switch" | `heldReason` | Literal in `usage_fresh_test.go:67` | Harmless, no test compares it |
| "this store asks", "is off in this store now" | `switchCostText` | Tests, page line 284 | Tests tie the code |

## Size

- **Files over 500 lines:** none. The longest that this diff touches is `core/hooks/usage_session.go` with 379.
- **Functions over 50 lines:** none added or grown. Two tests in `core/worktree/gitignore_test.go` have 68 and 55 lines, unchanged by this diff. `usageCmd` has 49, so the next flag crosses the trigger.
- **Most reasons to change:** `core/usage/freshstart.go`, 354 lines. It holds the constants, reading the store, the switch time, the pick-up rate, the before-and-after comparison, the Reads, and what the scan collects for each session. It is under the trigger and reads in order, so leave it now. When it grows, move the comparison out first (`SwitchCost`, `SpanCost`, `switchCost`, `SwitchedAt`, `firstEventPossible`). It has the least in common with the rest.

## Do the docs match the code?

Yes, apart from W1, W2, W3 and W7. I checked the sample, the two exception lists, the outcome table, the table of sessions by folder, the figures table, the estimate section and the row in the usage guard.

Paths such as `.wipnote/usage/thresholds.jsonl` are right for a store in the project. For an app-owned store the file is under `~/.wipnote/projects/`.

## How I checked

- I read the whole diff, and looked for each rule in the rest of the repository at the tip.
- W1 and W3 come from temporary tests that are not committed. For W6 and the `.tmp.` row I changed one line in a build overlay and ran the related tests.
- W2, W4, W5 and W7 come from reading both places.
- `go build ./...` passed in both modules. `go vet` passed for the packages with changes. The tests of `core/usage`, `core/filelock` and `core/worktree` passed at the tip.
- **Not run:** the full test suite, the mod tests and `wipnote check --gate`. I did not look for bugs.

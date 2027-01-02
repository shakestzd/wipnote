# Maintainability review: cloud delegate workers

- **Range:** `origin/main` (261422fc) to `origin/fix/cloud-delegate-review-4` (67fea816). All lines refer to that tip.
- **Question:** can the next person follow and change this? Bugs were out of scope.
- **Method:** I read the full diff. To test "can the copies disagree", I changed one copy in a scratch worktree and ran the tests of the packages that could notice. "Tried" marks those cases. The unchanged tip builds, and its tests pass in `cloud`, `cloudgate`, `session` and `oneshot`, and for the `Cloud|Delegate|Load` tests of `cmd/wipnote`. I did not run the full suite.

## Verdict

**Yes, with eight fixes first.** The structure is good: one gate, one service, one way to change a record, and comments that say why. The weak spot is rules written twice where no test links the copies. Most fixes are a few lines.

| # | Fix before the pull request | Where |
|---|---|---|
| 1 | The doc gives a git time limit that the last commit changed | `docs/design/delegate.md:49` |
| 2 | A new launcher flag makes the gate refuse every worker, and only an unrelated test may fail | `cloudgate/flags.go:67` |
| 3 | A cloud review is told to write tests and to change nothing | `delegate_cloud.go:44`, `service.go:98` |
| 4 | `--cloud` lists by hand the flags it refuses, so a new flag is dropped in silence | `delegate_spawn.go:59`, `delegate_run.go:100` |
| 5 | Small rules with two copies: status 125, the session id pattern, a valid proof, the report branch, the Codex version | section 1.1 |
| 6 | Code for a Claude worker without a turn number, which no command can start | `claude.go:67`, `followup.go:56` |
| 7 | Two different locks are both called `locked` | `service.go:191`, `cloud.go:231` |
| 8 | The changelog edit removes a line from the released 0.106.0 notes | `CHANGELOG.md`, 0.106.0 |

---

## 1. Every rule and its copies

Paths without a folder are in `internal/delegate/cloud/`.

### 1.1 Copies that can disagree without a failing test

| Rule | Copies | Can they disagree? | Rank |
|---|---|---|---|
| Exit status of an unsent turn, 125 | `codex_turn.go:23` (`unsentStatus`); `codex_turn.go:29` (`code=125` in the shell line); literal in `service_test.go` | **Yes.** Tried 126 in the shell line: `cloud` and all `TestCloud` tests pass. The test writes its own 125 and never runs the line. Build the line from the constant. | Fix |
| What a cloud session id looks like | `cloudgate/cloudgate.go:115` (`cloudSession`); `text.go:20` (`attachPattern`) | **Yes.** Tried without `cse_` in `text.go`: both packages pass. Export one prefix pattern from `cloudgate`, which `cloud` already imports. | Fix |
| What a passed proof is (`Passed`, no `Failure`, same hash) | `proof.go:68-70` when read; `proof.go:98` when made | **Yes**, by reading. A new condition in one place accepts proofs that the other refuses. Give `proof` one method. | Fix |
| Name of the first report branch | `branches.go:88` (`reportBranch`); `cloud.go:294` (`branch+"-result"`) | **Yes**, by reading. `begin` should call `reportBranch(r.RunID, 1)`. Tests spell the name out, which is a good independent check. | Fix |
| Lowest Codex version, 0.175.0 | `codex.go:33` (check); `codex.go:34` (message); `docs/design/delegate.md:17`; `codex_test.go` | **Yes.** Tried 0.174.5 in the check: the tests pass and the message still says 0.175.0. Claude has `MinClaudeVersion` for this (`binary.go:30`). Do the same. | Fix |
| Flags that wipnote's launchers get | `cloudgate/flags.go:67-71` (`launcherFlags`); `session/boot.go` (`BootArgv`, `claudeDirArgs`) | **Yes.** See finding 2. | Fix |
| Flags that `--cloud` refuses | `delegate_spawn.go:59` (the condition); `:60` (the message, as an allowlist); the flags themselves | **Yes.** See finding 4. | Fix |
| Instructions in a cloud brief | `delegate_cloud.go:44`; `service.go:98`; `collect.go:21`; `branches.go:116`; `proof.go:87` | **They do already.** See finding 3. | Fix |
| How many words a tool's flag takes | `cloudgate/flags.go` (tables); `cloudgate/testdata/*.list` (second column) | **Yes, in part.** Tried `--debug` and `--add-dir` as `one` instead of `optional` and `many`: passes. Moving `--agent` to `none` fails. The test uses the column only to choose spellings (`cloudgate_test.go:49`). Compare the two directly. | Leave, but cheap |
| Web page of each vendor | `codex.go:122` and `follow.go:227` (chatgpt.com/codex); `follow.go:225`, `cloud.go:115`, `screen.go:64`, `followup.go:18` (claude.ai/code) | Yes. Two constants would do. | Leave |
| Refspec for all branches | `collect.go:98`; `clone.go:176` | Yes, but it is standard git text and will not change. | Leave |
| Folder of a Codex run's clone | `codex.go:52`; `codex.go:92` | Yes: a follow-up would run in another folder than the start. One small function. | Leave |

### 1.2 Numbers that the docs and help repeat

Nothing links these. Tried 45 minutes and nine slots in code: `cloud` and all `TestCloud` tests pass, as expected.

| Limit | Code | Also stated in | State now |
|---|---|---|---|
| A send stays unknown for 15 minutes | `cloud.go:185` (`PendingAge`) | `delegate_mail.go:99` (help), `delegate.md:42`, `CHANGELOG.md:15` | Agree. Build the help from the constant. |
| Six cloud slots | `service.go:19` (`MaxWorkers`) | `delegate.md:26`. The message uses the constant. | Agree. `herdr.MaxWorkers` is also 6, and the two are rightly separate. |
| **One git call 30 s, slow calls 10 min** | `git.go:20-21` | `git.go:16` (comment), `delegate.md:49` | **Doc is wrong.** Finding 1. |
| Poll after 2 s, then up to 30 s | `follow.go:18-19` | `delegate.md:37` | Agree. |
| 30 s to collect after Ctrl-C | `oneshot.go:25` | `delegate.md:56` | Agree. |
| `wait` exits 6 for unknown | `session/wait.go:43` (`UnknownExit`) | help in `delegate_mail.go:112` and `delegate_watch.go:40`; `delegate.md:42` and its exit table; `CHANGELOG.md:15`; two tests | Agree. The code is tested, the texts are not. It follows the older exit codes. |

### 1.3 Copies that fail loudly, or are meant to be separate

| Rule | Copies | Can they disagree? |
|---|---|---|
| Flags of a tool that reach a cloud | `cloudgate_test.go:17` (`away`); `cmd/wipnote/delegate_cloud_gate_test.go:70` (`cloudWords`) | Only with a failing test: the second suite sends every other recorded flag to a fake tool and expects it to arrive. Still two lists to edit, and `delegate.md:58` names neither. Say so there, or mark the flags in `testdata`. |
| Recorded versions, 2.1.358 and 0.180.0 | `cloudgate/flags.go:30,47`; headers in `testdata` | Yes, but only in comments. Name them only in `testdata`. |
| `codex exec`, `e` and `review` are runs | `cloudgate.go:74`; `oneshot/recipes.go:68-74`; `cloud/gate.go:13` (no `review`) | A subcommand that is only in `recipes.go` is refused by the gate, so it fails closed. |
| claude's own command names | `cloudgate.go:112` only. `recipes.go:114` reads it. | No. The diff removed the old copy. |
| Slash commands | `cloudgate.go:117` (`cloudSlash`, for prompts); `:168` (`liveCommand`, for typed text) | On purpose. The comment at `:170` says why typed text is stricter. |
| How a command is wrapped for a container | `devcontainer.go` (`ExecArgv`, `InDir`) and its reverse `Inner` | The `sh` script is now one constant, and the gate test goes through both directions. |
| Text that may not leave the computer | `text.go:25` (`CheckText`) only | One rule, but asked up to four times per start. See section 2. |
| Work item id pattern | `text.go:17` beside more than a dozen others in the repository | Yes, on purpose: this one is wider, to catch more. The problem is older than this diff. |
| The gate refusal's advice | `cloudgate.go:27`; `cloudgate_test.go` checks parts; `delegate run` help | The test holds the two command names. |
| Places that start a process | `sites_test.go` (`starters`, `helpers`, `typists`) | A new place fails the test. Its pattern `RunInOwnPane\(ctx, [cd]` depends on variable names, so a caller with another name escapes it. |
| The gate is asked | `delegate_spawn.go:301`, `delegate_queue.go:311`, `session/spawn.go:270`, `oneshot/run.go:89`, then again at the start in `exec.go:167` and `delegate_boot.go:43` | No: all call the same `Check`. The early calls save a run folder, the last ones decide. |
| Newest run with a name | `service.go:78` (`Find`, any mode); `session/mail.go:228` (`findRow`, two modes) | Same answer today, because `record.go` allows a name only in those two modes. |
| A worker name is taken | `service.go:170` (`room`); `session/claims.go` (`checkLive` with `OpenRuns.CloudName`) | Both use `ErrLiveName` and the same lock. Fine. |

---

## 2. Worth fixing before a pull request

**1. The doc states the old git limit.**
`docs/design/delegate.md:49` says "Only the first fetch and the checkout of a clone may take longer" than 30 seconds. `fetch` (`git.go:49`) now gives **every** fetch 10 minutes, and collection uses it (`collect.go:91`). Commit 67fea81 changed the code and not the doc. This matters because it is what a person waits for in `delegate result`.
*Fix:* "A fetch and the checkout of a clone may take 10 minutes."

**2. Nothing links `launcherFlags` to `BootArgv`.**
The comment at `cloudgate/flags.go:67` says the table is what `BootArgv` gives. I added a flag to `claudeDirArgs`. Then `cloudgate.Check(BootArgv(...))` refused an ordinary worker, while the `cloudgate` tests and the `Delegate|Spawn|Boot|Launch|TestCloudGate` tests of `cmd/wipnote` passed. One `session` test failed, because it compares a whole argv. Its author would update that text and ship a wipnote that starts no worker.
*Fix:* one test in `session` that passes `BootArgv` for each harness, with every optional field set, to `cloudgate.Check`.

**3. A cloud review gets opposite instructions.**
`cloudBrief` (`delegate_cloud.go:44`) ends every brief with "Write failing tests first. Report changes". `reviewCloud` uses it too, and `launch` then adds "Review only. Do not change files or push commits." (`service.go:98`). The next person who edits one will not see the other. A Claude probe has the same shape: "Return only JSON" (`proof.go:87`), then "commit your public summary" (`branches.go:116`).
The package comment says commands only "parse, call it and print" (`service.go:22`, also `delegate.md:59`), but this rule lives in the command.
*Fix:* let `cloudBrief` return only the task. Put all fixed sentences in one file of `cloud`, chosen by kind: worker, review or probe.

**4. `--cloud` refuses flags by a hand-written list.**
`delegate_spawn.go:59` tests 14 things in one condition, while its message is an allowlist. A flag added to `spawn` later will be ignored without a word. `delegate_run.go:100` has the same form, and there it happens already: `--label` is dropped for a cloud review.
*Fix:* walk the flags that were set (`cmd.Flags().Visit`) and refuse each one that is not in a short allowed list. Build the message from that list.

**5. Link the small pairs in section 1.1.** They are the five rows marked "Fix" that have no finding of their own: 125, the session id pattern, a passed proof, the report branch and the Codex version.

**6. Leftover: a Claude worker without a turn number.**
`StartRequest.Managed` is false only for a review (`service.go:140`), and the only caller of `Review` always asks for Codex (`delegate_cloud.go:85`). So every Claude start is managed and has `ReportTurn` 1. These lines still serve the other case, which now exists only in tests: `claude.go:67`, `followup.go:56` (`if turn > 0`) and the "record without one" in `cloud.go:160`. A reader has to work out a state that cannot occur. In the same way, every start has a proved environment id, so the empty case in `codex.go:65`, `screen.go:282` and `${6:+"$6"}` in `paneScript` is for tests only.
*Fix:* always set turn 1, drop the branch in `FollowUp`, and give the test request a turn and an environment. Tried: with turn 1 always set, one test fails (`TestFollowUp_ReachesTheStoredSession`), because it expects the message without the report sentence.
`Managed` also has no comment and is the opposite of `WorkerRequest.Review`. Use one name for both.

**7. Two locks with one name.**
`svc.locked` (`service.go:191`) takes the `turns` lock, which is held while a message goes out. `locked` (`cloud.go:231`) takes the record lock, where nothing may wait for the network. Mixing them up would make `list` hang, and the call sites look alike.
*Fix:* rename them, for example `withTurnLock` and `withRecord`.
The package has more such pairs: `launch`, `finish` and `await` each exist on both `Claude` and `Service`, and `fetch` is a function and a method of `clone`. Those are fine to leave.

**8. The changelog rewrites a released version.**
The diff deletes "Groundwork for delegate workers in a Claude cloud session" from the 0.106.0 section. That text was true for 0.106.0.
*Fix:* restore it. The new "Added" entry already covers the change.

---

## 3. Fine to leave

**Checks and responsibility**
- `CheckText` runs in `cloudBrief` (twice), in `launch` (`service.go:129`) and in both adapters' `Start`. Only `FollowUp` needs its own, since `Send` has none. If you touch this, keep it in `Service`.
- `Grant`'s comment (`cloudgate.go:34`) says the text was checked and a slot taken. `Send` grants before the adapter checks the text (`service.go:231`).
- `launch` uses `CheckText` on the base branch too (`service.go:129`). `prepare` then checks the same name as a branch name (`clone.go:116`). Two rules grade one input, and the first answers "this text is not sent" about a branch.
- Comparisons with `"claude"` in `follow.go:90,141,224,232`, `oneshot.go:61` and `proof.go:51` all stand for facts about an adapter, mostly "the reply comes from a report branch". Two harnesses do not need more. Before a third, make it a method of `Adapter`.
- `Stop` (`follow.go:179`, 40 lines) ends the run and writes the instructions for the person. Moving the text into a function would make both parts easy to read.
- Saving a new session id on the row is written twice, in `follow.go:66` and `follow.go:190`, in two ways.

**Names and comments**
- `settleStale` (`follow.go:111`) settles nothing. It returns a text.
- `service.go:24` says reading never closes a row, but `Look` closes the row of a killed one-shot run through `releaseDead` (`owner.go`). `Look`'s own comment is right.
- `branches.go` holds the report names and `reportInstruction`, while `collect.go` holds `WorkBranch` and the brief's text. Swapping them would match the file names.
- These have no comment though their rules are not obvious: `begin` (`cloud.go:278`), `StartRequest.prompt` (`collect.go:16`), `StateRunning` (`cloud.go:53`, Codex only) and `Deps.CloudLook` (`session.go:93`, what its bool means).
- `slowGitOnPath` (`recovery_test.go:16`) says it sleeps while a file exists. It always sleeps 20 seconds.
- `cloud` in the command list does not mention `probe` (`cloud_env.go:27`).

**Exported names that nothing outside the package uses**
- `Collect` has no caller except tests. Production uses `collect` through `Gather`.
- `ReportReady`, `OpenReports`, `Gather`, `CurrentBranch`, `PendingAge`, `MaxWorkers`, `ErrPending` and `ErrBusy` are used only inside `cloud`.

**Test overlap**
- Refused spellings are in three tables: `cloudgate_test.go:101`, `delegate_cloud_gate_test.go:98` and `TestCloudGate_RefusesEveryOtherSpelling` in `delegate_cloud_turns_test.go`. The last two could be one.
- `TestCloudClosedSend` repeats the end of `TestCloudWorkerCommands`. `TestCloudListLeavesReport` builds by hand what `newCloudReader` makes.

---

## 4. Size

| Trigger | Result |
|---|---|
| Go file over 500 lines | **None** added or grown past it. The largest new one is `delegate_cloud_turns_test.go` (377). Close: `session/spawn.go` at 498 and `delegate_spawn.go` at 475. |
| Function over 50 lines | **None.** `delegateSendCmd` has 48, and two new tests have 47 and 48. |
| Docs | `docs/design/delegate.md` grew from 875 to 928 lines. The cloud section mixes how to use it with lock and crash rules. It could be its own page. |

The next flag or check in `session/spawn.go` will cross the trigger.

`collect.go` (318 lines) has the most reasons to change: the brief's text, reading reports, keeping them on disk, and finding strays. `cloud.go` (303) holds the types and the record's storage. Neither needs a split now.

## 5. Docs against the code

Checked: the cloud section, group table and exit table of `docs/design/delegate.md`, the changed command help and the changelog.

- **Wrong:** the git limit at `delegate.md:49` (finding 1).
- **Inaccurate:** `delegate.md:59`, "Commands only parse and print": `cloudBrief` composes the brief (finding 3).
- **Incomplete:** `delegate.md:58` explains a new local flag. It does not say what to do with a new cloud flag (section 1.3).
- **Too narrow:** `delegate.md:56` says the next `list` or cloud start releases a killed review. `wait`, `watch` and `result` of that run do too, through the same `Look`.
- The other statements that I compared match, including the limits in section 1.2.

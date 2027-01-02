# Third review: cloud delegate workers

Reviewed `fix/cloud-delegate-review-2` at `99fc7e456`, four commits on top of `1b17cc44b`.

## Verdict: request changes

**Seven of the eight High and Medium findings are fixed. Finding 4, the cloud gate, is only partly fixed.** The turn design holds for Claude. For Codex, one crash point leaves the worker unusable.

Fix these before merging:

1. **The gate has three bypasses.** `--environment` is not checked at all. `--container -- --cloud ...` is missed. `delegate spawn` misses `--remote` when `--harness` is left out.
2. **A crash between the save and the send blocks a Codex worker for good.** It shows `running` and keeps its slot until `stop`.
3. **Collection can block other commands and ignore Ctrl-C.** One Git call may take 10 minutes.

"Reproduced" means I ran throwaway tests with fake `codex`, `claude`, `gh`, `git` and `devcontainer` programs and a local Git remote. They are not committed. No cloud session was started.

## Earlier findings

I copied this branch's new tests onto the old tip `1b17cc44b`. Every test marked † fails there and passes here.

| # | Finding | Status | Code | Proof |
|---|---|---|---|---|
| 1 | Claude replies unreadable between turns | **Fixed** | `Service.Result` (`internal/delegate/cloud/follow.go:110`), `takeReports` (`collect.go:84`) | `TestCloudResult_KeepsTheWorkerOpenBetweenTurns`†, `TestCloudResult_CollectsUnreadTurns`† |
| 2 | Ambiguous follow-up returns the old report | **Fixed** for Claude. Codex has a new problem (N2) | `Claude.FollowUp` (`followup.go:32`), `nextTurn` (`:69`), `ReportReady` (`branches.go:108`) | `TestCloudSend_AnUnknownOutcomeIsAState`†, `TestCloudSend_RetriesAfterAnUnknownOutcome`† |
| 3 | Failed Codex run never collected | **Fixed** | `Service.Result`, `finish` (`oneshot.go:25`) | `TestCloudResult_CollectsAFailedRun`†, `TestCloudReview_ReportsStrays`† |
| 4 | Unchecked routes to the cloud | **Partly** | `gate.go:13` and `:27`, `cmd/wipnote/delegate_spawn.go:64` | `TestCloudGate_RefusesEveryOtherSpelling`† passes. It misses the routes in N1 |
| 5 | One network error ends a Claude `wait` | **Fixed** | `reportReady` (`follow.go:33`): after 2 s, then doubling to 30 s | `TestCloudWait_RetriesATransientError`†, `TestCloudWait_AsksTheRemoteRarely`† |
| 6 | Rewound default branch not reported | **Fixed** | `checkDefault` (`branches.go:37`) | `TestCollect_ReportsARewoundDefaultBranch`† |
| 7 | `send` races with the close | **Fixed** | `locked` (`service.go:161`). `Send` reads the row again under the lock | `TestService_SendAndStopShareOneLock`. It needs the new `Service`, so it cannot run on the old tip |
| 8 | `stop` leaves the local Codex process | **Fixed**, except when the process id was not saved (N2) | `Codex.Halt` (`codex.go:184`) | `TestCloudStop_EndsTheLocalCodexProcess`† |

The Low findings were not part of the claim. **None of them is fixed:**

- **Symlinked folder:** still refused with `path escapes from parent`. Reproduced. `cmd/wipnote/delegate_cloud.go:110`.
- **Probe at the cap:** still erases a valid proof. Reproduced: the file became `{}`, and then `send` to an open worker failed with `cloud environment is unproved`. `proof.go:88`.
- **CI limits:** `internal/gitwatch` did not change.

The older claims 2, 3, 7 and 8 still hold. Their tests pass.

## New findings

### High

**N1. Three ways around the gate.** All reproduced. None gets the environment proof, text check, slot or cloud ledger row.

| Call | What happened |
|---|---|
| `delegate run -- claude -p "Review /home/bob/secret" --environment ccpool_x` (also `--environment=`) | Reached `claude`, with the home path |
| `delegate run --container -- --cloud "Review /home/bob/secret"` (also `--cloud=session_x`) | Ran `claude -p --cloud ...` in the container |
| `delegate run --container -- "Review" --remote x` and `--environment ccpool_x` | Reached `claude` in the container |
| `delegate spawn w --profile deep -- --remote "Review"` and `--tool WebFetch -- --remote=Review` | Worker started. The flag is in its saved start arguments |
| `delegate spawn w --harness claude -- --environment ccpool_x` | Worker started, flag saved |

Causes:

- **`--environment` starts a cloud session by itself.** Claude Code 2.1.358 `--help` says "Create a new cloud session that runs on the given self-hosted environment". Its own text gives `claude -p "task" --environment <ccpool_...>` as an example. `NamesCloud` does not know the flag.
- **The first word is never checked.** `ReviewPrompt` passes `argv[1:]`. With `--container`, the words may be only the arguments for `claude -p`.
- **`--remote` is checked only when the tool name is `claude` or `ccx`.** `spawn` passes the raw `--harness` value, which is empty when wipnote picks Claude later. With `--container`, the tool name is the first argument.

`--remote` is hidden from `--help`, but the 2.1.358 program still contains `--remote [description|session_id|url]`.

Fix: check the final command, after wipnote has picked the harness and the container form. Add `--environment`. Call the same check where a saved worker's flags are read, so a resume cannot replay an old flag.

### Medium

**N2. A Codex crash between save and send has no way back.**

- The record says `running` and `pending: sending`, with no process id. `Codex.Look` (`codex.go:129`) needs a process id or an exit status to settle it, and neither will come.
- Reproduced from that saved state: `list` says `running`, `wait` times out, and `send` fails with `the run has no started cloud session`. The session id is in the record, so that message is wrong.
- Only `stop` helps, which gives up the worker. It then tells you to end a local process that never existed.
- The docs say "You can send again". That is true only for Claude.
- `TestCodex_ACrashBeforeTheSendLeavesAPendingTurn` asserts this stuck state as correct.
- A Codex turn that fails for any reason, such as a dropped local connection, also makes `send` impossible for good.
- Fix: let a pending Codex turn with no process, and a failed turn with a session id, be sent again under a new number.

**N3. Collection holds locks that other commands wait for.**

- `Gather` (`collect.go:146`) keeps the record locked during every Git call. `Codex.Look` waits for that lock and ignores its deadline.
- Reproduced with an 8 second fetch: `delegate list` took 8 s, and `delegate wait --timeout 1s` took 8 s. The Git limit is 10 minutes per call (`git.go:18`).
- Fix: collect without the lock, then lock only to save.

**N4. Ctrl-C does not stop a review or probe while it collects.**

- `finish` (`oneshot.go:27`) removes the cancellation and sets no time limit.
- Reproduced with a 10 second fetch: the first Ctrl-C started collection. A second Ctrl-C and a SIGTERM did nothing. The command ended after 12 s and printed only `context canceled`.
- With a dead network the limit is 10 minutes per Git call. The likely next step is `kill -9`, which leaks the slot (N5).
- Fix: give collection after a cancel a short limit, such as 30 s, and let a second signal stop it.

**N5. A killed review or probe keeps its slot.**

- Only SIGINT and SIGTERM are handled. Reproduced with SIGHUP (closing the terminal) and SIGKILL: the row stayed open as `cloud-<id>`, later showing `done`.
- It closes only if someone runs `delegate stop cloud-<id>`. Nothing tells the user.
- Fix: mark one-shot rows, and let `list` or the cap check close those that have ended.

### Low

- **Report branch without `result.md`:** `wait` says `done`, but `result` says `none` and fails every time. The branch stays public after `stop`, and `stop` suggests running `result` again. Reproduced.
- **Busy worker:** `send` during a running Codex turn says `the run has no started cloud session`. It should say that the turn is still running. Reproduced.
- **Repeated strays:** the default-branch baseline never moves. A long-lived worker lists every normal merge again on each `result`. Found by reading.
- **Failed save after a Codex start:** if the second save fails, `launch` closes the row while the local process runs on. Found by reading (`codex.go:84`, `service.go:105`).

## The five attacks

### 1. Killing the process around a send

| Kill point | What the next command sees | What it does |
|---|---|---|
| Claude, after the save, before the send | `running`. `result` is `none` with the reason. Turn 1 is still returned | `wait` times out. `send` works, as turn 3 |
| Claude, after the send, before the resolve | The same, until the report arrives | `wait` says `done` and `result` returns turn 2. Sending again earlier can give the worker the task twice |
| Codex, after the save, before the process starts | `running` for good | **Stuck, see N2** |
| Codex, process started and then lost | `gone`. `result` is `failed`, with turn 1 kept | `send` refused. Only `stop` |
| Codex, after the process starts, before its id is saved | The process finishes alone and the turn settles | Works. If that process dies before it writes its exit status, this becomes the stuck case |

The old reply was never returned as the new one. I killed the real command in every row but the third. There I wrote the saved state by hand, because the window is too short to hit.

### 2. Rows that stay open

**Yes, a row can stay open for good.** Only `delegate stop` closes a named worker. A review or probe closes its own row, unless it is killed (N5).

- There is no timeout or cleanup, and completing the work item does not help. Reproduced: six workers were finished and read, the item was completed, and six rows stayed open.
- The seventh start was refused. The message names `delegate stop`, so the user can recover.
- This is the documented design. It still needs a hint: `result` should say that the slot is held.

### 3. Collection hiding the original failure

**No, when collection fails.** With a failed worker and GitHub unreachable, `result` printed `"result": "failed"` with the worker's reason. It then printed both errors and exited 1. `finish` also joins the errors.

**Yes in practice, when collection hangs.** Nothing is printed until it ends (N3, N4).

### 4. Every cloud spelling

Flag names were checked with `--help` of Claude Code 2.1.358 and Codex 0.180.0.

| Spelling | Result |
|---|---|
| `delegate spawn NAME --cloud` | Gate: proof, text, slot |
| `delegate send NAME` to a cloud worker | Gate: proof and text |
| `cloud probe` | Text and slot. No proof, by design |
| `run -- codex exec` or `e`, with `--cloud` and optional `--json` | Routed to the gate |
| Other `codex` calls with `--cloud`: `--env`, `--cloud=true`, `exec resume`, `review`, before `exec`, after `--`, by full path | Refused |
| `codex cloud exec`, `claude ultrareview` | Refused, not a supported call |
| `claude -p` with `--cloud`, `--cloud=ID` or `--remote`, and `ccx task --cloud` | Refused |
| `spawn NAME -- --cloud` with any harness | Refused |
| `spawn NAME --harness claude -- --remote` | Refused |
| **`claude -p --environment ID`, in `run` and `spawn`** | **Bypass** |
| **`run --container -- --cloud ...`** | **Bypass** |
| **`run --container -- TEXT --remote`** | **Bypass** |
| **`spawn -- --remote` without `--harness`** | **Bypass** |
| Cloud session id or link as the whole text | Refused by `CheckText` |
| `spawn NEW --resume CLOUD_WORKER` | Refused. Only local workers can be resumed (found by reading) |
| `codex exec --env ID` without `--cloud` | Passed. By the help text it has no effect alone |

- **Aliases:** a full path to `codex` is caught, and an unknown program name is refused. A program named `claude` that adds its own flags cannot be detected.
- **Config and environment variables:** I found no wipnote setting or variable that adds free flags. Claude profiles hold only fixed fields. I did not prove the same for the vendors' own config files.
- **Passed through, effect not checked:** `claude -p --teleport ID`, `claude -p "/ultrareview"`, and `codex exec --remote ADDR`, which connects to another app server.

### 5. Secrets, home paths and outside files

**The routes in N1 have no text check, so they can send anything.** On the gated routes:

- `CheckText` refused `/home/bob/x`, `/mnt/c/Users/bob/x` and an AWS key.
- It still accepts `~/private/notes`, `$HOME/.aws`, `/root/.ssh/id` when root is not the home, `C:\Users\bob\x`, `bob@example.com` and `plan-28b4a7f6`. This is unchanged since the last review.
- A Git-ignored file inside the repository is accepted. Reproduced: a `.env` file with an internal host name and an email address went out as the brief. Refuse ignored files.
- `--brief-file -` and `--file -` accept any standard input. It is text-checked.
- Files outside the repository and symlinks out of it are refused. `TestCloudPaths` passes.

## Lifecycle logic and size

- **The move is done.** Slots, turns, collection, proof and stop are in `cloud.Service`. Its `Start` enforces the proof. Command files parse, build the brief, link commits and print.
- **One exception:** the gate decision is split between `delegate run` and `delegate spawn`. That is why `spawn` misses a case.
- **Files over 500 lines:** none in the Go files this branch changed. The largest is `cmd/wipnote/delegate_spawn.go`, at 475.
- **Functions over 50 lines:** none. The longest are `delegateSpawnCmd` and `delegateSendCmd`, at 48.

## Build and test output

```
== root build
exit 0
== root vet
exit 0
== core build
exit 0
== core vet
exit 0
```

`scripts/go-test-streaming.sh` with the five requested packages:

```
ok  	github.com/shakestzd/wipnote/internal/delegate/cloud	7.031s
ok  	github.com/shakestzd/wipnote/internal/cloudenv/definition	0.024s
ok  	github.com/shakestzd/wipnote/internal/gitwatch	4.378s
ok  	github.com/shakestzd/wipnote/internal/delegate/session	57.926s
    note_test.go:135: want sidecar error, got <nil>
--- FAIL: TestNoteReadOnlyLock (0.03s)
    task_selection_test.go:228: 
--- FAIL: TestTaskClaimWarning (0.01s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	124.286s
exit 1
```

**The run failed, but not because of this branch.** I ran both tests on `origin/main` here and they fail with the same messages. The container runs as root, which ignores read-only permissions. That is the likely cause, not a confirmed one.

The cloud tests in `cmd/wipnote` and `internal/delegate/cloud` also pass with the race detector.

## Not checked

- Any real cloud session. For the real programs I read only `--help`, the version and, for Claude, text inside the program file.
- Real Herdr and real GitHub.
- What the vendor programs send besides the brief, such as the folder name of the clone.
- macOS. Process lookup and signals were tested on Linux only.
- `wipnote check --gate`, the full test suite, and the race detector outside the cloud tests.
- Each of the four commits alone. I built and tested only the tip.

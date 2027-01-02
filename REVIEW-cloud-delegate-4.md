# Fourth review: cloud delegate workers

Reviewed `fix/cloud-delegate-review-3` at `10884de0d`, three commits on top of `99fc7e456`.

## Verdict: request changes

**The code fixes every finding, N1 to N5 and all the Lows.** Two small things block the merge.

**Blocks the merge**

1. **The branch does not pass its own tests (B1).** The two flag lists that prove the gate were never committed, because `.gitignore` drops them. Three tests fail on a clean checkout.
2. **A fetch that needs more than 30 seconds can never finish (B2).** `delegate result` then fails every time and returns no report. This branch introduced the limit.

**Can follow later:** F1 to F9 below. Start with F1, `delegate answer`, which can type a cloud slash command into a live worker.

"Reproduced" means I ran throwaway tests with fake `codex`, `claude`, `gh`, `git`, `herdr` and `devcontainer` programs and a local Git remote. They are not committed. No cloud session was started.

## Earlier findings

I copied the new tests onto the base tip `99fc7e456`. Tests marked † fail there and pass here. Tests marked ‡ use new functions, so they cannot compile there.

| Finding | Status | Code | Proof |
|---|---|---|---|
| N1 Ways around the gate | **Fixed.** Part of its proof is missing (B1) | `cloudgate.Admit` (`internal/delegate/cloudgate/cloudgate.go:40`), `Check` (`:57`), called at each process start | `TestCloudGate_RefusesWhatReachesTheTool`†, `TestCloudGate_SavedStartsAreCheckedAgain`†, `TestCloudGate_EveryFlagOfEveryCommand`† (needs the missing lists), `TestEveryProcessStartIsKnown`‡, `TestAdapters_NeedAPass`‡ |
| N2 Codex crash between save and send | **Fixed** | `startTurn` (`internal/delegate/cloud/codex_turn.go:36`), `sendHeld` (`:59`), `Codex.Look` (`codex.go:96`) | `TestCloudCodex_ACutSendIsRecoverable`†, `_ACutStartReleasesItsSlot`†, `_AFailedTurnCanBeSentAgain`†, `TestCodex_AHeldTurnRunsNothing`‡ |
| N3 Collection blocks other commands | **Fixed**, but see B2 | `Gather` (`collect.go:194`), `gitTimeout` (`git.go:19`) | `TestGather_LeavesTheRecordFreeAndStopsWhenAsked`†, `TestGit_ACallHasAShortLimit`‡ |
| N4 Ctrl-C during collection | **Fixed** | `cleanup` (`oneshot.go:29`), `watchSignals` (`cmd/wipnote/cloud_service.go:45`) | `TestCloudReview_ASecondSignalStopsTheCollection`† |
| N5 Killed review keeps its slot | **Fixed** | `releaseDead` (`owner.go:78`), `releaseAllDead` (`:102`), `lookAtStart` (`:121`) | `TestCloudReview_AKilledOneReleasesItsSlot`†, `TestLook_AStartThatWasKilled`†, `TestReleaseDead_OnlyAKilledCommandOfThisComputer`‡ |
| Low: report branch without `result.md` | **Fixed** | `readReport` (`collect.go:127`) | `TestCloudResult_AReportBranchWithoutAReport`† |
| Low: wrong text for a busy worker | **Fixed** | `ErrBusy` (`cloud.go`) | `TestCloudCodex_ABusyWorkerSaysSo`† |
| Low: strays named again | **Fixed** | `Gather` (`collect.go:215`) | `TestCloudResult_NamesAStrayOnce`† |
| Low: failed save after a Codex start | **Fixed**, by reading only | `sendHeld` (`codex_turn.go:59`) | No test of its own |
| Old Low: symlinked project folder | **Fixed**, reproduced | `readWorkerBrief` (`cmd/wipnote/delegate_cloud.go:100`) | `TestCloudPaths`† |
| Old Low: probe at the cap erases the proof | **Fixed** | `Probe` (`proof.go:82`) | `TestProbe_AStartThatFailsKeepsTheProof`† |
| Old Low: CI limits | **Fixed** | `internal/gitwatch/commit.go` | `TestBranchSnapshot_ReadsEveryPageOfChecks`†, `_ReadsCommitStatuses`†, `_TellsNoCIFromNoneYet`† |

**19 of the new tests fail on the base tip.** The table names 18. The other is `TestCloudClaude_AStaleSendIsSettled`, which covers a Claude send with an unknown outcome.

Three new tests pass on both tips, so they prove no fix: `TestCloudGate_LocalFlagsPass`, `TestCloudGate_KnowsEveryCommandWithToolWords` and `TestFollowUp_LeavesTheRecordFree`.

To run the two gate tests that need the lists, I rebuilt the lists from the code's own flag tables.

## Blocks the merge

### B1. The gate's evidence is not in the branch

- `.gitignore:165` says `*.txt`. It hides `internal/delegate/cloudgate/testdata/claude-flags.txt` and `codex-flags.txt`. They are in no commit.
- These fail on a clean checkout: `TestCheck_EveryRecordedFlag`, `TestCloudGate_EveryFlagOfEveryCommand` and `TestCloudGate_LocalFlagsPass`. The first two are the proof that every vendor flag is known.
- The repository's commit gate runs `go test ./...`, so it fails too. I found no CI run for this commit.
- **Fix:** add an exception to `.gitignore` and commit both files, or give them another extension.
- With rebuilt lists, all gate tests pass. I also compared them with the real `--help` of Claude Code 2.1.358 and Codex 0.180.0. No flag was missing.

### B2. Every fetch has a 30-second limit

- Reproduced with a 33-second fetch: `delegate result` failed after 31.2 seconds on every call, with no report.
- `fetchBranches` (`collect.go:85`) fetches every branch first. Reports are read only after that, so one large branch also hides a small report. An interrupted fetch does not resume.
- The limit was 10 minutes before. That was a problem because the record was locked. It is no longer locked, so a longer limit is now safe.
- **Fix:** use `slowGitTimeout` for this one call. Ctrl-C still stops it. Better still, fetch the report branches first.

## The five questions

### 1. The gate

**Every place that starts a vendor tool for work passes through `Admit`:**

| Process start | Used by | Passes the gate |
|---|---|---|
| `cmd/wipnote/delegate_boot.go:43` | `spawn`, resume, queued starts, workers in a container | Yes, with no cloud pass |
| `internal/delegate/oneshot/exec.go:167` | `run`, in a pane, in a container | Yes, with no cloud pass |
| `internal/delegate/cloud/codex_turn.go:37` | Codex cloud start and `send` | Yes, needs a pass |
| `internal/delegate/cloud/claude.go:81` | Claude cloud start | Yes, needs a pass |
| `internal/delegate/cloud/followup.go:112` | Claude cloud `send` | Yes, needs a pass |

Only the cloud service gives a pass, after the proof, the text check and the slot.

These starts skip the gate and send no work: `claude mcp list`, `codex --version`, `claude --version`, `agy --help` and the container probes.

**Limits of the claim:**

- **The gate does not see the last command of a local worker.** It checks the `wipnote claude` or `wipnote codex` launcher. That launcher then adds its own fixed flags and starts the tool. By reading, none of those is a cloud flag.
- **`delegate review` is not a command.** Reviews go through `delegate run`.

**Attack:** 2,594 calls, with each cloud flag in every position, for `spawn`, `run` and the container forms. They included slash commands, session ids, URLs and wrappers such as `env`, `npx` and `sh -c`.

- **All the routes in N1 are refused.**
- 36 calls reached a fake tool. All have the form `claude -p "task" -- ... --resume session_01abc`. Words after `--` are prompt text to Claude, so this is not a cloud route.
- **Saved starts:** a saved `--cloud`, `--remote=` or `--resume session_` flag is refused at start. A cloud id in the saved `ResumeSession` field is not (F5).
- **`send`** to a local worker is safe, because wipnote puts its own text first. **`answer`** does not (F1).
- **Configuration and environment:** wipnote's configuration has no field that can add a flag. I found no Claude variable that turns a local run into a cloud run. The gate does not read the environment (see Not checked).

### 2. Pending turns

I killed the real program with SIGKILL at each point.

| Step | Points | Result |
|---|---|---|
| Codex start | 10 | Before the send: shows `gone`, no vendor call, no process left, `stop` releases the slot. After it: the turn finishes |
| Codex `send` | 5 | The worker recovers and the message can be sent again. No old reply is returned as new |
| Claude start | 7 | One point leaves no row. Three show `gone`. Three show `blocked`. `stop` closes every row, but see F4 |
| Claude `send` | 3 | `running` for 15 minutes, then `unknown`. It can be sent again or stopped |
| One-shot review | 6 | The next `list` shows `gone` and releases the slot |

**A worker with no saved process id can be stopped, and its slot is released.**

**One exception to "nothing stays running forever", by reading:** a Claude turn that was accepted but never writes a report stays `running` until `stop` (F6). A Codex process that hangs does the same.

### 3. Collection

| Check | Result |
|---|---|
| `list`, `wait`, `send`, `stop` during an 8-second fetch | 0.1 s each |
| One Ctrl-C during a review's 12-second fetch | Collects, then ends after 13.7 s. The limit is 30 s |
| A second signal | Ends after 1.4 s |
| Row and process left behind | None |
| `stop` during a 10-second `send` | Waits 8.6 s (F3) |
| `list` with four stale Claude sends and a remote that hangs | 44.2 s (F2) |

### 4. Text and files sent to the vendor

**Refused:** lines that look like credentials, common key formats, `/home/...`, `/Users/...`, `/workspaces/...`, the current home folder, files and links that lead outside the project.

**Still sent.** All of this is unchanged since the last review (F7):

- `.git/config`, or a file Git ignores such as `.env`, when no line looks like a credential.
- `~/private/notes`, `$HOME/.aws/credentials`, `/root/.ssh/id_rsa`, `C:\Users\bob\x`, `/Volumes/bob/x` and `/var/lib/app/secret`. This is the path as text, not the file.
- Email addresses and wipnote item ids.

### 5. Size

**No changed Go file is over 500 lines and no function is over 50.** The largest file is `internal/delegate/session/spawn.go` with 498 lines. The longest function is `delegateSendCmd` with 48. No `size-ok` comment was added.

## Can follow later

### Medium

**F1. `delegate answer` types raw text into a live worker.**

- Reproduced with a fake Herdr: `/ultrareview`, `/teleport session_01abc` and `/remote-control` were typed unchanged. See `internal/delegate/session/answer.go:52`.
- The gate refuses these same commands in a first prompt. I did not test what real Claude does with them in a live session.
- This is older than the branch. Fix: check the text with the same slash-command rule, or put wipnote's own text first.

**F2. `delegate list` can take a minute.** It asks the remote for each stale Claude send in turn, for up to 10 seconds each, on every call (`follow.go:21`). Fix: one shared limit, or ask at the same time.

### Low

- **F3. `stop` waits for a running `send`.** By reading, this can last about 90 seconds.
- **F4. A killed Claude start can block the next one after `stop`.** Reproduced at two of the seven points. The hold file stays, so the next start says `another start may still use the project's clone`. The message explains how to clear it (`holder.go:58`), but `stop` could do so once the pane is gone.
- **F5. The launcher's `--resume` value is not checked.** `checkLauncher` (`cloudgate.go:138`) parses the flag and ignores its value. Reproduced with `session_01abc` in a saved record. It needs an edited or damaged record.
- **F6. An accepted Claude turn with no report never times out.** `stale` (`cloud.go:188`) looks only at pending turns.
- **F7. Gaps in the text check,** listed under question 4. Refusing `.git/` and ignored files is the most useful step.
- **F8. Wrong advice after a killed first Codex turn.** It says `Use delegate send to send it again` (`cloud.go:121`). `send` then fails with `the run has no started cloud session`. Only `stop` works.
- **F9. Claude has a hidden `--forward-home-settings` flag.** Its text says it controls whether this computer's settings go into a cloud session. wipnote does not set it, so Claude's default applies. I could not check that default. Passing `false` would settle it.

## Build and test output

Linux container, Go 1.27.5, clean checkout of `10884de0d`.

```text
. build exit 0
. vet exit 0
core build exit 0
core vet exit 0
```

`scripts/go-test-streaming.sh ./internal/delegate/cloud ./internal/delegate/session ./internal/gitwatch ./internal/cloudenv/definition ./cmd/wipnote`, result lines only:

```text
ok  	github.com/shakestzd/wipnote/internal/cloudenv/definition	(cached)
ok  	github.com/shakestzd/wipnote/internal/gitwatch	2.535s
ok  	github.com/shakestzd/wipnote/internal/delegate/cloud	10.863s
    delegate_cloud_gate_test.go:159: open ../../internal/delegate/cloudgate/testdata/claude-flags.txt: no such file or directory
--- FAIL: TestCloudGate_EveryFlagOfEveryCommand (0.00s)
    delegate_cloud_gate_test.go:209: open ../../internal/delegate/cloudgate/testdata/codex-flags.txt: no such file or directory
--- FAIL: TestCloudGate_LocalFlagsPass (0.00s)
ok  	github.com/shakestzd/wipnote/internal/delegate/session	58.253s
--- FAIL: TestNoteReadOnlyLock (0.00s)
--- FAIL: TestTaskClaimWarning (0.01s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	132.813s
exit 1
```

- **The two `TestCloudGate` failures are B1.**
- **`TestNoteReadOnlyLock` and `TestTaskClaimWarning` are not from this branch.** They fail the same way on the base tip in this container, which runs as root.

The race detector, which you did not ask for, reported no race in `internal/delegate/cloud`, `internal/delegate/cloudgate` or `internal/gitwatch`. In `cloudgate`, the only failure was the missing list:

```text
ok  	github.com/shakestzd/wipnote/internal/delegate/cloud	12.193s
--- FAIL: TestCheck_EveryRecordedFlag (0.00s)
FAIL	github.com/shakestzd/wipnote/internal/delegate/cloudgate	1.039s
ok  	github.com/shakestzd/wipnote/internal/gitwatch	4.223s
```

## Not checked

- **No real cloud session.** Turn handling, report branches and session pages were tested only against fakes.
- **No logged-in tool.** I ran the real Claude and Codex programs only offline, for help text and flag handling.
- **Settings passed through to the tools.** `claude --settings`, `--agents` and `codex -c`, `--profile` are accepted without looking at their values. I did not prove that one can or cannot start a cloud run.
- **`CODEX_EXEC_SERVER_URL`.** Codex contains this variable for a remote server. The gate does not look at it, and I did not test its effect.
- **The original flag lists.** They are not in the branch, so I could not compare them with my rebuilt ones.
- **macOS, a real Herdr and a real dev container.**
- **Other packages.** I ran tests only for the packages named here.

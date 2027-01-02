# Second review: cloud delegate workers

Reviewed `bf36837ca` and `1b17cc44b` on `delegate/run-a-delegate-worker-in-a-claude-cloud`.

## Verdict: request changes

**Four of the eight claims hold (2, 3, 7, 8). Claim 5 holds for normal cases. Claims 1, 4 and 6 have gaps.**

Fix these first:

1. A Claude worker's reply can no longer be read before you send a follow-up. This is a regression from these commits.
2. After a follow-up that times out but was delivered, `result` returns the old report as the new answer.
3. When a Codex turn fails, its commits and default-branch pushes are never reported.
4. `delegate run` still sends work to the cloud unchecked when `--cloud` is not the first flag.

"Reproduced" below means I ran a throwaway test with fake `codex`, `claude` and `gh` programs and a local Git remote. Those tests are not committed.

## The eight claims

| # | Claim | Result | Code | Test |
|---|---|---|---|---|
| 1 | Unproved environment is refused | **Partly** | `cloudEnvironment` (`cmd/wipnote/cloud_probe.go:57`) refuses missing, unproved, stale and invalid, and names the probe. `spawn --cloud`, the exact review form and `send` all call it. Other `delegate run` spellings skip it (finding 4). | `TestCloudNamedEnvironment`, Codex spawn only. No test for `send` or Claude. |
| 2 | Files outside the repository are refused | **Holds** | `readWorkerBrief` (`cmd/wipnote/delegate_cloud.go:138`) opens through `os.OpenRoot`, so symlinks cannot escape. | `TestCloudPaths`: outside file and symlink, for spawn and send. |
| 3 | `send` on a closed row is refused | **Holds** | `cloud_service.go:185`. An open worker stays in `list`. There is a race with `result` (finding 7). | `TestCloudClosedSend` |
| 4 | Default-branch pushes are detected | **Partly** | `checkDefault` (`internal/delegate/cloud/branches.go:36`) reports each new SHA. It misses failed runs (finding 3) and rewinds (finding 6). | `TestCloudUnmarkedDefault`: two unmarked commits. |
| 5 | CI is read without a pull request | **Holds, with limits** | `BranchSnapshot` (`internal/gitwatch/snapshot.go:128`) reads check runs on the exact head. | `TestCloudCIWithoutPR`: one failing check. |
| 6 | Each turn has its own report identity | **Partly** | `reportBranch` adds the turn number. The number is lost when a send is ambiguous (finding 2). | `TestCloudTurnReport`: successful sends only. |
| 7 | `stop` releases claim and slot | **Holds** | `StopCloud` (`internal/delegate/session/claims.go:196`) closes the row and its sessions' claims. The command prints the manual step. | `TestCloudStopReleases` checks the message, list and name reuse. It never checks the claim or a full cap. |
| 8 | `list` does not fetch or delete | **Holds** | `list` passes `wait=false`, so it makes no Git call. | `TestCloudListLeavesReport` |

## Findings

### High

**1. Claude replies are unreadable between turns, and old reports stay public.**
- `look` (`cmd/wipnote/cloud_service.go:53-58`) now returns `done` with no text for Claude. Before these commits, `wait` and `watch` returned the reply.
- Only `result` reads the reply. It also closes the row, and `send` then refuses. So you must write the follow-up without seeing the answer.
- After a follow-up, `result` reads only the newest turn. Reproduced: turn 1 was never returned, and `delegate/<run>-result` stayed on the remote.
- Fix: let a caller read a turn without closing the row, and collect earlier turns' reports too.

**2. An ambiguous follow-up returns the wrong report.**
- `FollowUp` (`internal/delegate/cloud/followup.go:34-51`) saves the new turn number only after a confirmed send. Its own error says the message "may have been sent".
- Reproduced: the send timed out after delivery and the worker pushed the turn 2 report. `ReportReady` then said ready for turn 1, and `Receive` returned `TURN ONE`.
- A retry failed with `cloud: report branch already exists`, and every later retry will too.
- Fix: save the turn as pending before sending, then resolve it from the remote.

**3. A failed Codex run is never collected.**
- `result` returns an error at `cmd/wipnote/cloud_service.go:85`, before `cloud.Collect`.
- Reproduced: the worker failed, a commit was on the default branch, and `result` printed only `Codex failed or returned an incomplete JSON stream`.
- A failed run is where a stray push matters most. One-shot reviews and probes also never report strays.
- Fix: collect on failure too, and return the failure with the commits and strays.

**4. `delegate run` has unchecked routes to the cloud.**
- `cmd/wipnote/delegate_run.go:95` matches only `codex exec --cloud PROMPT`.
- Reproduced with no environment proof: `codex exec --json --cloud "Review /home/bob/secret"` and `codex exec --env unproved --cloud ...` both reached the fake `codex`. `claude -p ... --cloud <session>` reached the fake `claude`.
- These skip the environment proof, text check, cloud cap and cloud ledger mode. The pass-through is older than this branch, but claim 1 says no path continues.
- The fakes accept any flags. I did not check which spellings the real programs accept.
- Fix: refuse or route `--cloud` anywhere in the tool's own flags.

### Medium

**5. One network error ends a Claude `wait`.**
- A failed `git ls-remote` is reported as `blocked`, exit 4. Reproduced. A failed probe wait also closes the probe.
- `wait` polls every 500 ms, and each poll makes a remote call. That can mean thousands of calls in one wait.
- Fix: retry transient errors until the timeout, and poll the remote far less often.

**6. A rewound default branch is not reported.**
- `rev-list old..new` is empty when the branch moves back. Reproduced: a force-push to `HEAD~1` gave `strays=[] err=<nil>`.
- Fix: report when the old head is not an ancestor of the new one.

**7. `send` and `result` can race (found by reading, not reproduced).**
- `send` checks that the row is open without a lock. `result` can take a long time to fetch, then closes the row.
- A turn sent in that gap runs with a closed row: no slot, and hidden from `list`.
- Fix: change turn state and row state under one lock.

**8. `stop` leaves the local Codex process running.**
- Reproduced: the process continued and finished after `stop`. The message does not mention it.
- Fix: end that process, or name it in the manual steps.

### Low

- **Symlinked folder:** a valid file is refused when the shell is in a symlink to the repository. Reproduced. `filepath.Abs` keeps the symlink, while Git resolves it (`delegate_cloud.go:146`).
- **Probe at the cap:** the probe erases a valid proof before it reserves a slot (`cloud_probe.go:113`). Reproduced: a refused probe left the proof as `{}`.
- **CI limits:** only the first 100 check runs are read, and commit statuses are not read. No checks yet looks the same as no CI.

## Secrets and home paths in a brief

Every start and follow-up through the cloud adapters runs `CheckText`. It refuses known credential patterns, `/Users/...`, `/home/...`, `/workspaces/...`, the current user's home and `feat-`, `bug-`, `spk-` and `trk-` ids.

These passed `CheckText` in my test:

- `~/private/notes` and `$HOME/.aws`
- `/root/.ssh/id`, when root is not the current user
- `C:\Users\bob\x`
- an email address
- a `plan-` id

`--brief-file -` also accepts any text on standard input, and ignored files inside the repository are allowed. Both are still text-checked. The routes in finding 4 have no text check at all.

## Lifecycle logic still in command files

**The shared service is itself in the command package.** `cloudService` is in `cmd/wipnote/cloud_service.go`, so no other package can use it. It holds the cap, reservation, rollback, look, collect, send and stop rules.

Outside that service:

- `cloudSetup.probe` (`cloud_probe.go:105`) runs its own start, wait and end sequence.
- `printReview` (`delegate_cloud.go:166`) closes the row itself and skips collection.
- `startCloud` and `cloudRequest` (`delegate_cloud.go:52-119`) check the environment and build the ledger row. `start` itself does not enforce the proof, so a new caller can skip it.

Move the service to `internal/delegate`, and make its start method enforce the proof.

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
ok  	github.com/shakestzd/wipnote/internal/delegate/cloud	8.711s
ok  	github.com/shakestzd/wipnote/internal/cloudenv/definition	0.034s
ok  	github.com/shakestzd/wipnote/internal/gitwatch	6.180s
ok  	github.com/shakestzd/wipnote/internal/delegate/session	63.497s
    note_test.go:135: want sidecar error, got <nil>
--- FAIL: TestNoteReadOnlyLock (0.00s)
    task_selection_test.go:228: 
--- FAIL: TestTaskClaimWarning (0.06s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	155.407s
exit 1
```

**The test run failed, but not because of this branch.** Both tests fail with the same messages on `origin/main` in this container. A likely cause is that the container runs as root, which ignores read-only permissions. I did not confirm that. All the cloud tests passed.

## Not checked

- No real cloud session was started. Real `codex`, `claude`, Herdr and GitHub behaviour is untested.
- Whether the vendor receives anything beyond the brief, such as the local clone path.
- macOS and Windows.
- `wipnote check --gate`, the race detector and the full test suite.
- `bf36837ca` on its own. I built and tested only the branch tip.
- The first three commits, except where the last two depend on them.

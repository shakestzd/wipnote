# Maintainability review: one holder record per work item

- **Range:** `origin/delegate/switch-only-when-the-handoff-is-ready` (`d2569fb`) to `origin/fix/ownership-review-5` (`9a4b0e3`).
- **Question:** can the next person follow and change this?
- **Method:** I checked every finding against the code at the tip. "Shown" means that a throwaway test, not committed, printed the result.

## Verdict

**Mostly yes, with work to do first.** The core is sound. One file decides who holds an item, one function publishes it, and no new file or function crosses a size trigger.

The weak point is **rules written more than once**. In four places the copies already disagree (findings 1 to 4).
The second weak point is **text from the earlier per-session design**: names, comments and two design docs still describe it.

| | Findings |
|---|---|
| **Fix before a pull request** | 1 to 9 |
| **Fine to leave** | 10 to 17 |

---

## Fix before a pull request

### 1. "This result is final" has two definitions, and a result gets lost

| Copy | Final means |
|---|---|
| `AckWait`, `internal/delegate/session/wait.go:106` | `done`, `gone`, `stopped` |
| `watchOutput.worker`, `internal/delegate/session/watch.go:97` | any settled outcome except `asks`, so also `blocked`, `ready`, `idle_no_result` and `idle_shell` |

The comment on `AckWait` says that a ready, blocked or asking worker "still owes its caller a result". The watch records a receipt for the first two.

**Shown:** a watch printed `state=blocked` for a task. The worker then wrote its result. The next watch printed "no live delegate workers" and never `state=done`. `TestBlockedWaitKeepsTheResultNotice` pins the right rule, but only for `wait`.

**Do:** put one `func (w WaitResult) final() bool` beside the outcome constants and use it in both. Keep "the watch stops here" as a separate question. Add the watch case to that test.

### 2. Who may share an item is decided in several places

Each caller builds its own `claimledger.Sharing`, and the start command also has an older check in front of it.

| Place | Policy |
|---|---|
| `checkLiveCollisionGate` and `liveForeignClaims`, `cmd/wipnote/claim_ledger.go:279` and `:325` | not the caller's session or root, not delegate family, session not ended |
| Start, `cmd/wipnote/claim_ledger.go:166` | delegate family, forced, ended-session takeover |
| Fold, `internal/delegate/container/fold.go:135` | delegate family, **session families**, no forced, no takeover |
| Handoff, `core/hooks/usage_handoff_claim.go:140` | source session, both sessions' workers, takeover |
| Antigravity launch, `core/hooks/launch_claim.go:59` | launcher only |

Some differences are intended, but nothing says which. These copies disagree today:

- **The gate allows, the store refuses.** With an unreadable delegations ledger the gate fails open and the store does not. **Shown:** the start returned no error, the item became `in-progress`, and the other session still held it. The only sign was a warning. The same split exists for a claim held by the caller's session under another root.
- **The worker refuses, the host would allow.** A worker in the same session family gets `ErrHeld` at once, because only the fold knows `Families`. **Shown.**
- **The worker allows, the host always refuses.** `--force` works inside a container, but the fold never carries `Forced`. **Shown.** The refusal text at `claim_ledger.go:334` still tells that worker to use `--force`.

**Do:** build these policies in one file, one named constructor per caller, with one line on why each differs. Make the gate ask `Store.Available` with the same policy as the open, and keep only the message in the gate. Decide what `--force` means in a container.

### 3. "Session has ended" is written three times

- `cmd/wipnote/claim_ledger.go:247`, `sessionsLedgerNotEnded`. Its comment says that `who`, reconcile and archive share it.
- `cmd/wipnote/claim_ledger.go:288-295`, the same map built again inline.
- `core/claimledger/sharing.go:58-61`, through `Get`.

All three treat a missing session as live. They differ when the ledger cannot be read: the first says live, the second makes the gate fail open, the third refuses the takeover. Finding 2 removes the second copy. Move the rule to `sessionledger` so that the other two share it.

### 4. A proposal's state is worked out again at each reader

"Applied", "refused", "recorded" and "pending" come from comparing `AppliedRuns[run].ID` and `savedRefusal`. That is done in `fold.go:105-110`, `fold.go:144-153`, `proposal.go:54-57`, `proposal.go:139-142` and `proposal.go:170` (all in `core/claimledger`).

- Each copy treats a file without a proposal differently: a fold error, unsettled, or skipped.
- The next state, like the recent `Recorded` flag, must be added at every site.

A related pair already disagrees. Before migration, `holders()` (`holder.go:145-157`) and `hostHolder()` (`proposal.go:91-113`) both merge old rows with holders. **Shown:** for a damaged holder the first returns the old row as the owner and the second returns the damage error.

**Do:** add one `proposalState(host, runDir, h)` that returns a named state. Let both host readers use one function for the view before migration.

### 5. An unreadable holder gets a different answer in each command

| Reader | File does not parse | System cannot read the file |
|---|---|---|
| Write guard, `core/hooks/yolo_guard_claims.go:158-172` | block, name the file | allow |
| Start, `cmd/wipnote/workitem_set_status.go:330` | refuse | start with a warning and no claim |
| Tasks, `cmd/wipnote/task.go:141` | error if the session has no other claim | same error |
| Gate, `internal/gate/check.go:667` | error if the session has no other claim | same error |

The guard explains its choice and `claim-ledger.md` describes only that one. The tasks and gate code repeat the same block.

**Do:** have the store return one result, such as "no claim, but it cannot tell". Put this table in `claim-ledger.md` under "Damaged holders".

### 6. Two design docs still describe the old design

`docs/design/claim-ledger.md` is the only doc this change touches. These now contradict it or the code:

| Doc | It says | The code |
|---|---|---|
| `delegate.md:823-826` | a completion leaves `claim-close-<id>.json`, and the fold merges shards | closes live in the proposal inside `holder-<item>.json`; nothing writes or reads that file |
| `delegate.md:728` | `wait` has only two ledger writes, on open rows | it also records a receipt, on closed rows too |
| `delegate.md:588` | a queued line is `queue=Q name=N ...` | it now starts with `task=Q` (`watch.go:132-142`) |
| `delegate-history.md:86` | after a switch the old session stays a caller too | `Callers()` returns only the new one (`record.go:127`) |
| `delegate-history.md:88` | an unreadable delegations ledger fails open | only the gate does, see finding 2 |
| `delegate-history.md:154` | claims have an unchanged format and each session writes for itself | holders are per item, and the host writes for workers |

The `delegate watch` help (`cmd/wipnote/delegate_watch.go:22-39`) has the same problem. It omits `task=`, says that it writes no run state, and says that one watch covers every live worker. A session that is not the worker's caller now gets no worker lines.

**Do:** replace the claims paragraphs with a link to `claim-ledger.md`. Correct the rest in place.

### 7. Names and comments describe shards, but the code reads holders

These would send the next person the wrong way:

- **`ReadActiveShards`** (`core/claimledger/read.go:63`) opens no shard once migration is done. It is called in 14 places outside tests. `CurrentClaims` would be true.
- **`scanOpenClaims`** (`core/hooks/yolo_guard_claims.go:100-112`) has a cost note, "Two direct shard reads, never ReadAll", and a return contract about missing shards. It now reads every holder.
- **`session_end_window.go:14`** says that nothing there scans a claim shard. Each root in the loop reads every holder, then line 65 reads them all again. The first call may also migrate every shard.
- **`foundShard`** (`core/hooks/session_end_catchup.go:98`) now means "every claim of the session is closed".
- **`Open` and `Close`** (`core/claimledger/store.go:113-135`) and **`writeAllLocked`** (`ledger.go:183-187`) still explain the old row rewrite. Nothing there mentions the holder.
- **`PendingClose`** (`container.go:15`) talks about shards that the worker does not own.
- **Watch receipts** (`watch.go:30`, `watch.go:35`, `watchall.go:18`) are said to be for switched runs. Every run gets one.
- **`AddCaller`** (`core/delegationledger/store.go:219`) says that closed runs keep their history. `SwitchCaller` below it also changes runs that closed after the switch began, and has no comment.
- **`consumeHandoff`** (`core/hooks/usage_session.go:297`) lost its doc comment. The two return values and the "taken" case now have no explanation.

### 8. Three ways to close a session's claims, where one is enough

`closeClaimEpisodesCheap`, `closeClaimEpisodesByLedgerScan` and `CloseClaimEpisodesForSession` (all in `core/hooks`) each find candidate roots and then close by root. That was needed when a root named a file. Every path now reads all current claims, which already carry their root.

- The "cheap" path reads the full list at `session_end_window.go:65`, only to report whether the slow path is needed.
- The rule "a clear keeps inherited work" is in `close.go:49` and again in `session_end_window.go:67`. If one changes, catch-up closes the wrong set or repeats work.
- `reason == "clear"` is tested at `session_end_window.go:23`, `session_end_catchup.go:141` and `usage_handoff_claim.go:75`.
- `intentional ...bool` is a variadic that holds one optional flag.

**Do:** give the store one close by session ID. Drop `cheapClaimRoots`, `rootSessionForClaimLedger` and the scan fallback. Put the clear rule on `Episode` or `SessionEndNote`.

### 9. Leftovers of earlier designs

| Leftover | Evidence |
|---|---|
| `PreviousRoot`, `PreviousID`, their two HTML attributes and `visibleClaims` (`episode.go:78`, `ledger.go:74`, `read.go:137`) | Only an earlier commit of this branch (`8c899e6`) added them. The base never had them and nothing sets them now. The comment calls them legacy. `visibleClaims` also gets the same slice twice. |
| `claim-close-` filter, `internal/delegate/container/pending.go:57` | No writer or reader is left. A worker run started by the older binary and folded after the upgrade loses those closes without a message. |
| `ReadPendingCloses`, `container.go:45` | one test uses it |
| `session.Watch`, `session.WatchAll` | tests only; the command calls `WatchTo` |
| `delegationledger.Store.AddCaller`, `claimledger.Store.Restore` | tests only |
| `CloseForSwitch`, `close.go:8` | `Close` is the only caller and always passes an empty ID |
| `holder.Reason` | written at `audit.go:164`, read only by a test and **never cleared**, so a holder keeps saying "dead-session takeover" after later normal claims |
| `holder.SwitchID`, and `SwitchID` on queue requests, family index entries and handoff receipts | written, never read outside tests. Keep them only if a comment says that they are for a person who debugs a switch. |

Before you remove the `claim-close-` filter, decide whether an upgrade during a run matters. If it does, fold those files once.

---

## Fine to leave

10. **The switch order is only in code and tests.** The order is intent, queue, workers, family, state, holder, brief, receipt. It is spread over `run`, `reserve`, `moveOwnership` and `finish` in `core/hooks/ownership.go`. Two tests list the step names by hand (`ownership_test.go:134`, `ownership_crash_test.go:25`), so a new step is not covered until someone edits both. A numbered list in `claim-ledger.md` and one shared slice would fix it. Take this one first.
11. **`Sharing` holds four kinds of thing:** permission, the restart outcome, callbacks and the fold's `RunEnded`. That is why `foldable()` must reject some fields. `Open` takes `...Sharing` but uses only the first, while `Available` uses all. **Shown:** with two policies `Available` said yes and `Open` refused. Take one `Sharing`, and pass `RunEnded` to `FoldProposals`.
12. **Sharing reasons are bare strings** in `sharing.go`, `audit.go:160-163` and `holder.go:231`. A typo falls into `default`, which shares the item instead of transferring it. Use constants. `sharing.go:52-54` and `:65-67` also repeat checks from `reason`.
13. **"A completion ends only claims that began before it"** is in `close.go:107` and `rebase.go:86`. The copies agree. One `PendingClose.covers(e)` would keep them so. The abandoned-only time limit in `close.go:49` has no comment.
14. **File names in `core/claimledger` hide the main path.** The open and takeover logic is in `audit.go`, and the locks are in `resume.go`. `lock.go` and `open.go` would help.
15. **`claimHandover` carries 12 fields, three of them callbacks** (`usage_handoff_claim.go:35`), and serves resume and switch. `run` sets its callbacks and then reads back variables that they changed. It is readable now. Split it if another mode arrives. The test for "the source's own claim" is at lines 113 and 242.
16. **The compact brief is written in one file and parsed from text in two others.** `resume_brief.go:167` writes it. `handoff_ready.go:129` and `usage_session.go:133` recognise it by the sentence in `compactDetails` and by heading text. A reworded heading breaks the readiness check. A rendered structure would be safer.
17. **Small items.** `holder-<item>.json` is spelled again in `pending.go:63` and seven test files, and `.holders-ready` appears three times. The 90-day limit on switch records (`sessionmove/move.go:38`) is an unnamed number and is in no doc. Fallbacks for an empty root on current claims are dead (`claim_ledger.go:301`, `claim_episodes.go:41` and `:69`). `TestReview...` names and `*_review_test.go` files name a review round, not a behaviour.

---

## Inventory of rules, limits and texts

"Can disagree" means that one copy can change without a test or the compiler noticing.

| Rule, limit or text | Where | Can the copies disagree? |
|---|---|---|
| Final worker outcome | `wait.go:106`, `watch.go:97`, `claim-ledger.md` (wait only) | **They do** (1) |
| Who may share | gate, start, fold, handoff, launch, `claim-ledger.md`, `delegate-history.md` | **They do** (2) |
| Session has ended | `claim_ledger.go:247`, `:288`, `sharing.go:58` | **They do** on a read error (3) |
| Proposal state | five sites | **Yes**, and they differ on a missing proposal (4) |
| Host view before migration | `holder.go:145`, `proposal.go:91` | **They do** on a damaged file (4) |
| Unreadable holder | guard, start, tasks, gate, doc | **They do** (5) |
| A clear keeps inherited work | `close.go:49`, `session_end_window.go:67`, doc | Yes (8) |
| Notice already delivered, with the run ID when there is no task | `notice.go:15-25`, `watchall.go:79-91`, `watch.go:134` | Yes. The watch check is a filter in front of the real one. |
| Session was handed off | `Destination` in `ownership.go:35`, `notice.go:43`, `drain.go:237`; `routes[x].To` in `notice.go:9`, `watch.go:69`, `yolo_detect.go:174` | Yes, for a cycle in the index. `yolo_detect.go` also ignores a read error. |
| One claim per session, agent and item | `audit.go:100`, `rebase.go:144`, doc | Yes. They settle equal or older start times differently, on purpose, but neither mentions the other. |
| Completion time bound | `close.go:107`, `rebase.go:86`, `proposal.go:78`, doc | Yes, agree today (13) |
| A pending claim is never an owner | `resume.go:23`, doc | Yes. Only `OwnersFor` applies it. `Foreign` and the collision report in `mcp_overview.go` count pending rows inside a worker. |
| Fresh start within 10 minutes | `freshStartWindow`, `usage-guard.md:157` | Yes, agree today |
| Brief limit 2500 | `resumeBriefMaxChars`, a literal in `ownership_test.go:88` | Yes, agree today |
| 90-day switch records; 64 shards per archive batch | one place each | No. The first needs a name and a line in the doc. |
| Switch step names | `ownership.go`, `audit.go`, two hand lists in tests | Yes (10) |
| Damaged holder text | `holder.go:42`, with three prefixes in `claim_ledger.go:43`, `yolo_guard_claims.go:63`, `task.go:142` and `check.go:668` | The reason cannot, because it is one error. Only the prefixes vary. |
| Refusal text | `rebase.go` makes the reason; `fold.go:27`, `claim_ledger.go:139` and `yolo_guard_claims.go:66` print it | The reason cannot. Only the guard says what to do next. |
| "Took over from ended session" | `claim_ledger.go:112`, `ownership.go:87` | Wording only. The second does not name the item. |

## Sizes

- **New files over 500 lines:** none. The largest new code file is `core/claimledger/holder.go` (235). The largest new test is `cmd/wipnote/claim_loop_test.go` (350).
- **New functions over 50 lines:** none. `openLocked` is at the limit.
- **Already over and grown:**

| Unit | Size | More than one reason to change? |
|---|---|---|
| `internal/gate/check.go` | 775 to 782 | Yes: it finds the active item and it runs the gate. That was so before. Leave it. |
| `claimsWhoCmd`, `cmd/wipnote/claims.go` | 62 to 65 | No: flags and one query. Leave it. |
| `TestHandoffClaim_WorkersThatShareTheItem` | 56 to 65 | No: one table, with a `size-ok` reason. |

- **Shrunk below the trigger:** `reindexClaimEpisodes`, from 54.

## `claim-ledger.md` against the code

It matches the code for current ownership, the write order, migration, archiving, damaged holders in the guard, rebase, and the final refusal after a run ends. Four gaps:

1. "A start that the host's current owner does not permit fails at once" is not true for `--force` in a container (2).
2. It covers receipts for `wait`, but not that a watch records one for `blocked` or `ready` (1).
3. "Every fold reports the refusal on standard error" is not true for a one-shot pane, which prints to the pane (`oneshot/pane.go:204`).
4. It leaves out the switch step order (10), the 90-day limit (17) and the other readers of a damaged holder (5).

## What I ran

- All tests passed in `core/claimledger`, `core/sessionmove`, `core/delegationledger`, `core/hooks`, `internal/delegate/session` and `internal/delegate/container`.
- In `cmd/wipnote` I ran only the claim and watch tests. `TestTaskClaimWarning` failed, and it fails the same way on the base in this container.
- `staticcheck` (unused code) and `deadcode` support finding 9. They do not report unused exported methods, so I searched for those by name.
- I did not run the other packages' tests or `wipnote check --gate`.

# Maintainability review: switch only when the handoff is ready

- **Reviewed:** `origin/main` (261422f) to `origin/delegate/switch-only-when-the-handoff-is-ready` (d2569fb).
- **Line numbers** are at d2569fb.
- **Question:** can the next person follow and change this? Correctness was out of scope.
- **Checked by:** reading the tip, searching for callers, and running small throwaway tests and edits in a scratch worktree. "Probed" marks findings confirmed by running something.

## Verdict

The structure holds up. No file is over 500 lines and no function is over 50. The claim lock (`WithItems`) and the shared queue reader each have one owner.

The weak spot is the **readiness rule**. It is stated once in code, but other code, the orchestra mod and every doc still describe or apply the old rule. Fix W1 to W7 before a pull request. Most are deletions, comments or wording. W2 needs a decision.

## Worth fixing before a pull request

### W1. No doc mentions readiness, and the orchestra mod gives the wrong reason

The diff changes no file under `docs/`, `mods/` or `plugin/`, and not `README.md`. These statements are now incomplete or wrong:

| Place | Says | Code at the tip |
|---|---|---|
| `docs/guides/usage-guard.md:23` | Handoff: "first time context reaches 250k", a user-only note | Stop blocks once per threshold, and no handoff is saved until the check passes (`core/hooks/usage_session.go:165-176`) |
| `docs/guides/usage-guard.md:5-9` | "One lever holds a prompt", with no other interruption named | The handoff lever now blocks a Stop too |
| `docs/guides/usage-guard.md:25`, `README.md:15`, comment at `core/hooks/user_prompt.go:30-31` | The first prompt of an idle gap is held | It is not held when the threshold check finds something missing (`user_prompt.go:33-40`) |
| `docs/guides/usage-guard.md:111-114` | When no tab opened, the button runs `/clear` | When not ready, no handoff is written and the button does not clear |
| `mods/wipnote-orchestra/README.md:88-98` | Lists the outcomes of the button | "Not ready" is missing |
| `cmd/wipnote/usage_cold.go:38-55` (long help) | `--fresh-start` writes the handoff | It can refuse. `--force` appears only in the flag list |

The mod also drops the reason. `parseFresh` (`mods/wipnote-orchestra/hooks/cold.tsx`) does not read `not_ready` or `open_error`. The toast is "no handoff was written", and its comment in `register.tsx` `freshStart` gives only the old causes: "usage.handoff off, or the write failed". The person presses the button, gets refused and never sees what to record.

**Fix:** state the rule once in `usage-guard.md` (what blocks a switch, block once per threshold, `--force`) and link to it. Show `not_ready` in the toast.

### W2. Three paths to a switch grade the same session by different rules (probed)

| Path | Graded? |
|---|---|
| Threshold Stop and prompt, 250k and up (`handoff_ready.go:20`) | yes |
| Fresh start, any size (`usage_cold.go:112`) | yes |
| Cold resume, 100k and up (`usage_session.go:196-225`), also from SessionStart (`session_end.go:117`) | **no**: it saves through `writeUsageHandoff` and names the file |
| `ColdResumeStatus` (`usage_cold.go:62`), which shows the button | **no** |

With a stale next action and a cold 150k session, the hold message says "Press Fresh start … or type /clear: the new session picks up the handoff". `wipnote usage cold` then offers the button, and the button refuses. Typing `/clear` uses the ungraded file. At 260k, SessionStart still advertises an ungraded handoff, while the next prompt says "Handoff not ready".

This may be intended, but nothing says so, and the next person will assume one rule.

**Fix:** use `checkHandoff` on the cold path too, or write in the comment on `checkHandoff` which paths skip it and why.

### W3. The length limit on a next action is hidden from the person who must meet it (probed)

`currentAction` needs the full action text in the brief (`handoff_ready.go:166`). The brief clips each text at 400 bytes and shrinks that limit as the item grows (`resume_brief.go:142,151`). In the probe, a 400-character action passed and a 401-character one failed. It failed with the same message as a missing action: "Record a short, current next action". The limit is stated only as `text: 400` in `briefLimits`, where nothing says that readiness depends on it. Changing that number for layout reasons changes who can switch.

**Fix:** give "recorded but too long" its own message. Add a comment at `resume_brief.go:142` that readiness depends on the limit.

### W4. The readiness check parses the text that the renderer just wrote

`itemSection` (`handoff_ready.go:129-146`) finds items by `"\n# Resume: "`, `"\n"+id+" — "`, `"## State of work"` and `"- "`. It also relies on the active action coming before its heading. Those strings are written in three other places:

- `# Resume: ` at `resume_brief.go:183`
- `id — title` at `resume_brief.go:220`
- `## State of work` at `core/models/progress_notes.go:95`

The copies can disagree. Tests catch a changed `## State of work` heading (probed), but the failure reads as a missing action and does not point to the parser. `progress_notes.go` is in another package and does not mention that a hook parses it. `TestHandoffReadyClippedAction` holds a fourth, handwritten copy.

**Fix, preferred:** have the renderer report which items' actions it wrote in full, and delete `itemSection` and `fullAction`. **Smallest fix:** share constants for the headings and add a comment at each writer.

### W5. Leftovers from earlier fix rounds

| Leftover | Evidence | Action |
|---|---|---|
| `Store.Restore`, `core/claimledger/resume.go:70-80` | Only caller is `cmd/wipnote/handoff_review_test.go:33`. It restates the ownership rule of `moveClaims`, so that test exercises code production never runs | Delete. Use `Store.Open` in the test |
| `PrepareFreshStart`, `core/hooks/usage_cold.go:70-75` | Only tests call it. Production calls `ManualFreshStart`. Its comment gives "off or the write failed" as the only reasons for no handoff, and `FreshStartHandoff`'s comment refers to it | Delete and move the comment to `ManualFreshStart` |
| `writeHandoff(…, fresh)`, `core/hooks/usage_session.go:76-83` | Its one caller passes `false`. Fresh starts now call `saveHandoff` | Merge into `writeUsageHandoff` |
| `recordClaimEpisodeOpen`, `cmd/wipnote/claim_ledger.go:79-85` | Only tests call it now. Production uses `recordOpen`, which has no comment | Move to a test helper. Move its "non-fatal" comment to `recordOpen` |
| `h.sessionID != h.source` in `heldBySource`, `usage_handoff_claim.go:124` | `resumeClaims` now passes only ended rows. Returning `true` passes the claim, handoff and resume tests (probed) | Return `true` |
| `preCompactMaxChars = 4000`, `core/hooks/compact.go:11` | The brief is at most 2,499 bytes plus one sentence, so the clip never runs | Delete the constant and the clip |

### W6. "Abandoned at this exit" is defined twice, and two claim rules sit side by side unexplained

- `Store.Abandoned` (`resume.go:96`) and `heldBySource` (`usage_handoff_claim.go:120-126`) both test session, outcome and exact end time. `resumeClaims` runs both on each row. If one changes, for example to allow a time tolerance, the other silently wins. Replacing the second with only the agent test passes the same tests (probed). **Fix:** let `Abandoned` own the rule and have `resumeClaims` test only the agent.
- In `moveClaims` (`usage_handoff_claim.go:210-216`) a resume gives way to **any** open claim, even one from an ended session or the session's own worker. A handoff gives way only to a **live, unrelated** one (`heldElsewhere`). The branch does not say why. **Fix:** add one sentence. Without it, someone will "unify" them.

### W7. Two Stop nudges ask for conflicting notes (probed)

`stop_progress.go:49` asks for one `--kind state` note holding "what you verified, what failed, decisions and next action". Readiness accepts only `--kind next`, and rejects it when any later note exists (`handoff_ready.go:154-161`). A session that records its next action and then a state note becomes not ready.

Above the threshold, every later prompt then shows "Handoff not ready". Neither message says that order matters.

**Fix:** drop "and next action" from the progress nudge, and have `actionLine` say to record it last.

## Fine to leave

- **Comments that no longer fit.**
  - `compact.go:13` says PreCompact answers "when the session has active work". It now also answers with history only.
  - PreCompact now sends the sentence "Your context was compacted" before compaction happens. `handoffBody` swaps that sentence by exact text (`usage_session.go:116`), so a wording change at `resume_brief.go:188` breaks the swap silently.
  - `resume.go:83` describes a check the caller makes.
- **Names.**
  - `activeItem` (`resume_brief.go:100`) also loads history items. `historyItem` then resets `Claimed` and `Steps`. `readItem` would fit.
  - `coldNote` in `user_prompt.go:33` now also carries the readiness message.
  - `thresholdCheck` is also the result for fresh starts, which have no threshold.
- **Empty string as a mode.** `currentAction` reads session `""` as "any session", and `OwnersFor` reads `""` as "no preference". Both work. Neither is documented at the parameter.
- **Same collision gate twice in one start.** `workitem_set_status.go:265` and `:317` call the same function, so the rule cannot drift. Add "checked again under the lock" so nobody removes one.
- **`startInLane`** now opens the lane, locks, checks the gate, starts, falls back and rolls back in 40 lines. Extract the locked start when it next grows.
- **Tests named after review rounds.** `handoff_review_test.go` (in two packages), `resume_review_test.go` and `TestReview*` do not say what they protect. Resume tests are spread over three new files that borrow each other's helpers.
- **`core/spawnqueue` and `internal/delegate/spawnqueue`** share a name. The aliases keep one definition, so this costs only an import alias.

## Every rule, limit, message and definition

"Can disagree" means that changing one copy leaves another wrong. "Tests fail" means the drift would be noticed.

### Rules

| Rule | Places | Can the copies disagree? |
|---|---|---|
| What makes a handoff ready | `handoff_ready.go:55-164`; absent from docs, help and mod | **Yes** (W1) |
| Which paths must be ready | `usage_session.go:158`, `user_prompt.go:33`, `usage_cold.go:112`; not `usage_session.go:222` or `usage_cold.go:62` | **Yes, they do** (W2) |
| Which note counts as the next action | `handoff_ready.go:150`, `progress_notes.go` `Visible`, `resume_brief.go:173`; nudge at `stop_progress.go:49` | Code agrees (latest wins). **The nudge does not** (W7) |
| Action must appear in full | `handoff_ready.go:166`; limits at `resume_brief.go:142,151` | **Yes** (W3) |
| Block once per threshold | `usage_session.go:166`, key in `usage/advice.go:24` | No |
| Claim closed by this exit | `resume.go:96`, `usage_handoff_claim.go:126` | **Yes** (W6) |
| Open claim outside the caller's family | `claimledger.Foreign`, used by the start gate and the handover | No. The diff removed a copy |
| Foreign claim is live | `claim_ledger.go:246`, `usage_handoff_claim.go:140` | Yes, but it predates the diff, and the comment names the difference for an unreadable ledger |
| Who holds an item | `OpenOwners` (calls `OwnersFor`), `heldElsewhere` | By design, but unexplained (W6) |
| Keep claims opened after an abandoned exit | `store.go:254` | No |
| `--force` overrides the start gate | `workitem_set_status.go:265,317` | No, same function |
| `--force` needs `--fresh-start` without `--new-session` | check in `usage_cold.go:58`, flag text at `:73` | Yes, low risk |
| Abandoned, running and waiting work in the brief | `resume_history.go:38,59` | No. Docs do not state it |

### Limits

| Limit | Places | Can the copies disagree? |
|---|---|---|
| Brief 2,500 bytes | constant at `resume_brief.go:21`; literal at `resume_exit_test.go:74` and `resume_work_test.go:92` | Yes. Tests fail if it is raised enough, so use the constant |
| PreCompact 4,000 | `compact.go:11` | Never reached (W5) |
| 20 files touched | `handoff_ready.go:47`, `usage_session.go:104` | **Yes.** The saved file and the re-rendered one would differ. Make it a constant |
| 12 notes for the active item, 2 for history | `resume_brief.go:172,228` | No, two separate limits |
| Handoff 6,000 | constant at `usage_session.go:26` | No |
| 250k, 500k and 100k thresholds | config defaults; docs | Unchanged by this diff |

### Message text

| Text | Places | Can the copies disagree? |
|---|---|---|
| `wipnote note <id> --kind next "what to do next"` | `handoff_ready.go:124`; `testdata/handoff_ready/session.json` twice | Yes, tests fail |
| `# Resume: `, `<id> — `, `## State of work` | writers and parser (W4) | **Yes**, tests fail unclearly |
| "Your context was compacted." | `resume_brief.go:188`, `usage_session.go:116` | **Yes, silently** |
| "Handoff not ready…" and its parts | `handoff_ready.go:58-117` | No. Tests match short fragments |
| "No handoff was written" | `usage_cold_tab.go:53`, mod toast | **Yes, they do** (W1) |
| Startup and delegation text | source; `session_start.golden`, `session_resume.golden` | Yes, tests fail. That is their purpose |

### Definitions

| Definition | Places | Can the copies disagree? |
|---|---|---|
| Queue format and states | `core/spawnqueue`; aliases in `internal/delegate/spawnqueue/request.go` | No |
| Queue folder `delegate` | `resume_history.go:50`, run store root | Yes. The hook would read no queue and report nothing |
| Family task file stem | `paths.FamilyTaskID` | No |
| Family task folder `tasks` and key `task-destination` | `resume_brief.go:91-92`, `workitem/task_store.go:33,211,229,239` | Yes. `TestHandoffReadyReadOnly` writes through the real store, so tests fail. Put both beside `FamilyTaskID` |
| Item lock name | `resume.go:56` | No |

## Size

| File | Before | After | More than one reason to change? |
|---|---|---|---|
| `core/hooks/usage_handoff_claim_test.go` | 499 | 500 | No, but the next line crosses the trigger |
| `cmd/wipnote/workitem_set_status.go` | 476 | 494 | Yes: gates, commits and lane start. Close to the trigger |
| `core/claimledger/store.go` | 490 | 468 | No. Moving the readers to `read.go` is a clean split |
| `core/hooks/usage_session.go` | 356 | 368 | Yes: handoff log, rendering, Stop, cold resume and pickup. `usageHandoffOnStop` belongs in `handoff_ready.go` |

Nothing crosses 500 lines. The longest production function that the diff grows is `usageColdCmd`, at 46 lines. `writeActiveBrief` (44), `moveClaims` (41) and `history` (41) each do one job.

## Not checked

- The full quality gate. I ran the handoff, resume, claim, usage and queue tests in the packages concerned, and they pass at the tip.
- The mod's behaviour. I read its source and did not run it.

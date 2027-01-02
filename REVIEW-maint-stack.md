# Review: stack/fresh-start-maint against stack/fresh-start-premaint

## Verdict: request changes

**Two small changes block. Both break the rule that hooks far below the threshold print the same bytes as on old, and neither is on the list of intended changes.**

| # | Blocks | Where | Smallest fix |
|---|---|---|---|
| 1 | The Stop nudge has new wording | `core/hooks/stop_progress.go:49` | Restore the old sentence |
| 2 | PreCompact lost its 4,000-byte limit | `core/hooks/compact.go` (`PreCompact`) | Restore `clip(..., preCompactMaxChars)` |

If the owner wants either change, accept it by name. That also settles the block.

**Everything on the intended list is right.** One item, the cancel rule, has a small side effect that can follow later. Nothing that was removed is still needed.

Compared trees:

| | Branch | Commit |
|---|---|---|
| Old | `stack/fresh-start-premaint` | `b4c8f00d1f87` |
| New | `stack/fresh-start-maint` | `538eb053d864` |
| Merge base | `main` | `261422fc3c0b` |

---

## 1. The two blockers

### Blocker 1: the Stop nudge

A session gets this nudge when it holds a claim, has edited a file and has written no progress note since it started. Context size plays no part, so **ordinary small sessions see it**. I reproduced it at 20k tokens with both binaries.

```
old: "what you verified, what failed, decisions and next action"
new: "what you verified, what failed and what you decided"
```

It is more than wording. The nudge no longer asks for the next action, but `cmd/wipnote/prompts/system-prompt.md:11` still does:

> Record what you verified, what failed, what you decided, and the next action with `wipnote note` before stopping.

### Blocker 2: PreCompact has no limit

Old cut the text at 4,000 bytes. The removed comment gave the reason: "Keep summary instructions below the harness output limit." New prints the whole brief, and that brief keeps every open action.

| Open claims | Length of each next action | Old bytes | New bytes |
|---|---|---|---|
| 3 | 51 | 781 | 781 |
| 8 | 306 | 2,744 | 2,744 |
| 9 | 561 | 4,001 | 5,363 |
| 14 | 561 | 4,001 | 8,258 |
| 22 | 561 | 4,001 | 12,890 |

**Most sessions are unaffected.** It takes many open claims with long next actions. I did not test what Claude Code does with a PreCompact output this long.

---

## 2. Every hunk, sorted

107 files. I read the whole diff.

| Sort | Files | Lines |
|---|---|---|
| Docs | 7 | +82 -50 |
| Tests | 36 | +209 -62 |
| Code | 64 | +370 -362 |

### Inputs that now give a different result

| Input | Old → new | Intended? | Right? |
|---|---|---|---|
| Stop with a claim, an edit and no note | New nudge text | **No** | **No, blocker 1** |
| PreCompact brief over 4,000 bytes | Cut → whole | **No** | **No, blocker 2** |
| `delegate wait` or `watch` sees a state that is not final | Acknowledged → stays pending | Yes | Yes |
| Worker, damaged holder, older legacy claim | Legacy claim came back → stays damaged | Yes | Yes |
| Claim transfer after a dead-session takeover | Old reason stayed → reason cleared | Not listed | Yes, fixes a stale label |
| Transcript line that is `<synthetic>` | Turn stayed open → turn ends, no answer counted | Yes | Yes |
| `usage keep` in the destination or a middle session | Prompt still moved → prompt returned | Yes | Yes, with a side effect (section 3) |
| `usage switch --cancel` with another mode flag | Accepted → refused | Yes | Yes |
| `usage switch --manual` | Short reply → full held notice | Yes | Yes |
| Clipped next action in the brief | General advice → "Shorten the next action to fit the brief." | Yes | Yes, ready or not ready is unchanged |
| Threshold message in ask mode | Automatic wording → ask wording | Yes | Yes |
| Bounded reader meets incomplete JSON | Line read → line skipped | Yes | Yes, now agrees with the full scan |
| Mod toast after a cancel or a failed move | Mod text → the notice from Go | Yes | Yes, one wording loss (section 7) |
| Exception notes in the usage report | New wording | Yes | Yes, figures unchanged |

### Renames and moves, no behaviour change

- **Renamed:** `ReadActiveShards` → `CurrentClaims`, `heldNotice` → `HeldNotice`, `DropReturnedPrompt` (now private), `FreshLog.Delegates` → `recordedWorkers`, `foundShard` → `claimsClosed`.
- **Named constants** replace literals with the same values: heading and list markers, file limits, prompt life.
- **Merged copies with the same verdict:** `proposalState` in four readers, `Ended()` is exactly `!IsOpen()`, `MissingClaimError()` is the same join of damaged holders, `Close` is the old `CloseForSwitch` with an empty id.
- **Moved into tests, bodies the same:** `recordClaimEpisodeOpen`, `ReadPendingCloses`, `Watch`, `WatchAll`.
- **Moved in the mod:** the `Move` type, from `register.tsx` to `cold.tsx`, same fields.
- **`resumeClaims`** uses `rootClaim` now. The result is the same because `Abandoned()` already filters by session, outcome and end time.

### Docs

I checked these claims against the code and they hold: `--force` cannot go with `--new-session`, start refuses on a malformed holder, the write guard table, the collision gate fails open, seven days kept, the first follow-up skips attachments, thresholds of 250k and 500k.

Not checked: the sentence in the claim ledger doc that a one-shot pane shows the refusal.

---

## 3. The intended changes, one by one

"Covered" means a test fails when I undo the change.

| Change | Right? | Covered? | Can it break something that worked? |
|---|---|---|---|
| Wait and watch acknowledge only final results | Yes | Yes | No. A second watch shows a non-final state again, as intended |
| A blocked watch keeps the later result | Yes | Yes | No |
| Workers do not revive legacy claims | Yes | Yes | No. Same rule as host migration |
| One rule for "the session has ended" | Yes | By reading: same expression | No |
| Proposal readers share status checks | Yes | By reading: same verdicts | No |
| Tasks and gate share the missing-claim error | Yes | Yes | No |
| Synthetic failures and API errors | Yes | Yes | No |
| Notices separate manual, cancelled and held | Yes | Partly | No |
| Polling uses state instead of text | Yes | **No** | No. Poll answers were equal in every random run |
| Resend warning uses state | Yes | Yes | No |
| Explicit approval split | Yes | Yes | No |
| Cancellation flags exclusive | Yes | **No, not in Go** | Only old-stack mods sent `--may-switch --cancel` |
| Unused pin removed | Yes | Nothing to cover | No. Only a test ever wrote it |
| Clipped next action advice | Yes | Claimed item yes, **unclaimed item no** | No |
| Shared heading and list markers | Yes | Yes | No |
| Bounded readers skip incomplete JSON | Yes | Yes | No |
| `keep` honoured in the destination | Mostly | At claim yes, **at the final move no** | **Yes, see below** |

### The one side effect: keep, then resend

1. The prompt is held and the session is cleared, but the SessionStart hook of the fresh session is lost.
2. The person runs `wipnote usage keep` in the fresh session.
3. They send the same text again, as the notice asks.
4. **New blocks that first send once** with "Switch cancelled. Prompt returned." Old let it through.
5. The second send passes.

No text is lost, and the source session already behaves this way on old. **It can follow later.**

---

## 4. Proofs rerun on new

| Proof | Result |
|---|---|
| Crash cases, `TestRecoveryCrash` (13 states × 8 first hooks) | Pass, 104 of 104 |
| `TestOwnershipLoop`, `TestProjectionDuringFold`, `TestModReplies` | Pass, run once |
| `TestUsageFreshStartReport*`, `TestNotes_NameEveryExceptionOfThePage` | Pass |
| Random sequences, same 400 seeds on old and new, 24 steps each | 394 the same, 6 different |
| The same 400 seeds with the two intended rules undone on new | **400 of 400 the same as old** |
| Readiness, 20,000 random briefs | 0 different verdicts |
| Measurement report, 12 fresh sessions and 24 events | Same figures in text and in `--json` (only timestamps differ) |

**What the random runs show:** the six differences come only from the keep rule and the synthetic rule. In those 400 seeds no prompt was lost or stranded, and none was marked delivered without reaching the model.

**One open point, on both branches:** an earlier run of 1,200 seeds had one case where a returned prompt was never shown. Old and new both had it. I did not find out whether the cause is the code or my harness, which had a known fault at that time.

### Could not rebuild

- **The earlier random harness and review scripts.** They are not in the repository, so I wrote my own. My sequences are not the earlier ones.
- **A live Claude Code session, a Herdr tab and a real container worker.**
- **A power loss.** The crash cases kill the process but do not drop disk writes.

---

## 5. Anything deleted that is still needed: nothing found

I searched Go, the mods, `plugin/`, `port/`, `packages/`, `docs/` and `.claude/` for each removed name and message text.

| Removed | Result |
|---|---|
| `ReadActiveShards`, `CloseForSwitch`, `PrepareFreshStart`, `AddCaller`, `notReady`, `mayCancel`, `approveExplicit`, `writeHandoff` | No users left |
| `fresh-pin` file | Never written outside one test |
| `visibleClaims`, `PreviousRoot`, `PreviousID`, `data-previous-*` | Never on main or in v0.109.0. No file in `.wipnote/` has them |
| `claim-close-` sentence in the docs | The reader for older run folders is still there (`internal/delegate/container/pending.go:57`) |
| `PromptClaim.Restore` | A different function with a similar name, still present and used |
| Generated plugin trees | Not touched, and they hold none of the changed texts |

---

## 6. Hook outputs far below the threshold

Both real binaries at 20k tokens, 22 hook calls for each scenario. Times and ids were masked.

| Scenario | Same |
|---|---|
| One claim | 22 of 22 |
| Claim in another session | 22 of 22 |
| 3 claims, 8 claims | 22 of 22 each |
| 9 claims, 14 claims, long actions | **21 of 22, PreCompact differs** |
| Edited file and no progress note | **Stop differs** |

The calls covered session start (startup, compact, resume), user prompt, Read, Bash and Write before use, after use, subagent, before and after compact, stop, session end and session resume.

---

## 7. Can follow later

1. **The keep-then-resend block** from section 3.
2. **Tests for six mutations that no test caught.** I broke new in 19 ways and the tests caught 13. They missed:
   - keep in the destination at the final move (`finishMove`)
   - `DeliveryStatus` never reporting that it is still waiting
   - `stuck` ignoring `stillMoving`
   - the clipped advice for an item that is not claimed
   - `--cancel` exclusive with the other flags
   - the filter for root agents in `resumeClaims`
3. **A terse toast.** When no handoff exists, the person now sees only "no handoff was written". Old added that the conversation was kept. The test pattern matches both.
4. **Small layout points:** an extra blank line in `parseRow` (`ledger.go`), a double blank line in the mod README, an import out of order in `delegationledger/ledger_test.go`.

---

## 8. Checks, with output

**Build and vet**, root and core: `go build ./... && go vet ./...` printed nothing and returned 0 in both.

**Core tests**, `go test ./...` inside `core`: 43 packages `ok`, no `FAIL`, exit code 0.

```
ok  	github.com/shakestzd/wipnote/core/claimledger	0.741s
ok  	github.com/shakestzd/wipnote/core/hooks	48.146s
ok  	github.com/shakestzd/wipnote/core/usage	0.590s
ok  	github.com/shakestzd/wipnote/core/workitem	0.718s
ok  	github.com/shakestzd/wipnote/core/worktree	10.411s
```

**Command tests**, `scripts/go-test-streaming.sh ./cmd/wipnote`: exit code 1. Only the two known failures, and the same two fail on old.

```
--- FAIL: TestNoteReadOnlyLock (0.00s)
--- FAIL: TestTaskClaimWarning (0.02s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	132.235s
```

**Mod tests**, `claude plugin test .`: exit code 0. `claude plugin validate .` passed with one warning about a missing author.

```
 276 pass
 0 fail
Ran 276 tests across 26 files. [19.80s]
```

**Extra**, `go test` on `internal/delegate/...`, `internal/gate/...` and `internal/statusall/...`: all pass except `TestHeavyPermissionFallback` in `internal/gate`. **This third failure was not on your list.** It fails on old too, because root can write read-only files.

---

## 9. Not checked

- `go test` with `-race`
- The full `go test ./...` from the root on either branch
- `wipnote check --gate`
- Hook payloads from Codex and Antigravity
- What Claude Code does with a PreCompact output over 10,000 characters
- A handoff file that names its own session as the source
- The items under "Could not rebuild" in section 4

## Next steps

1. Restore the two old hook outputs, or accept the changes by name.
2. Rerun the hook comparison for the Stop nudge and for PreCompact with nine or more claims.
3. Put section 7 in a follow-up.

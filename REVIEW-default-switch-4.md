# Fourth review: take the fresh start by default

Reviewed `604c8eade` and `18827f3e4` on `fix/default-switch-review-3`. "Base" is `f0dc4a75b`, the commit before them. `2a1d1dc5c` was ignored.

## Verdict: request changes

This is a large improvement. Of the 12 High and Medium findings in the third review, 10 are fixed and 2 are partly fixed. The one entry function is real, and a normal crash now recovers.

**Four gaps block a merge.** Each breaks a promise in the task or the design page, and each looks like a small fix.

| # | Problem | Needs | New here? |
|---|---|---|---|
| **B1** | An unrelated turn can confirm a prompt the model never got. The text is then erased. | Another plugin refuses the submission, then a background task reports | No |
| **B2** | A manual prompt over about 7,500 characters is cut. The model is not told, and the full text is then erased. | Nothing unusual | No, but the new pointer to the file is cut too |
| **B3** | The fresh session can refuse every prompt without a time limit. The message names `wipnote usage keep`, which does nothing there. | A lost start, and the old session reopened and closed elsewhere | **Yes** |
| **B4** | After a prompt is taken back, "continue" in the fresh session can still run it. It can then run in both sessions. | Nothing unusual | No |

**Ran** means I reproduced it with a throwaway test. Those tests are not committed.

## What blocks a merge

### B1. A confirmation can be forged. Ran.

`ran` (`core/hooks/usage_reconcile.go:54`) needs three facts: the response was written, a prompt hook let the submission through, and then *any* turn ended or *any* model answer arrived. Nothing ties that turn to the submission.

1. The prompt is submitted in the fresh session. Our hook lets it through and sets `Sent`.
2. Another plugin's hook refuses it, so the model gets nothing.
3. A background task reports. `hand` adds nothing for a system prompt (`usage_recover.go:299`).
4. That turn ends. The record becomes `delivered` and the text is erased.

```
FORGED auto/stop: state=delivered text="" model=false person=false
FORGED auto/model call: state=delivered text="" model=false person=false
FORGED manual, start output lost/stop: state=delivered text="" model=false person=false
FORGED manual, start output lost/model call: state=delivered text="" model=false person=false
```

The comment above `ran` names this case: "Another plugin can still refuse a submission".

**Fix:** when a system prompt arrives while `Sent` is set and no model answer came since, attach the text again or clear `Sent`.

### B2. A long manual prompt is cut, then erased. Ran.

- `capContext` cuts a response at 8,000 characters. The session rules take part of that.
- `forModel` (`usage_effects.go:122`) puts "If this is cut off, read Text in …" *after* the prompt. A cut removes the pointer first.
- The receipt is still redeemed, so the next turn erases the only full copy.

| Prompt length | Model has the end | Model has the pointer | Handoff brief | Text kept |
|---|---|---|---|---|
| 7,000 | Yes | Yes | Yes | No |
| 7,500 | Yes | **No** | Not checked | Not checked |
| 7,600 | **No** | **No** | Not checked | Not checked |
| 9,000 | **No** | **No** | **No** | No |
| 20,000 | **No** | **No** | **No** | No |

Only the manual path is affected. The mod submits the full text itself. No test covers `longPromptRunes`.

**Fix:** put the pointer before the text, clip the text to leave room, and keep the file while the model may still need to read it.

### B3. The fresh session can be blocked without a limit. Ran.

`bind` (`usage_clear.go:85`) checks the end note of the cleared session before anything checks expiry or `keep`. If the newest note is not a clear, it stops there every time.

1. A prompt is held. `/clear` runs, but the fresh `SessionStart` is lost.
2. The old session is resumed in another terminal and closed there. Its newest note now says `prompt_input_exit`.
3. Every prompt in the fresh session is refused:

```
now:                              "block" state=held
after keep in the fresh session:  "block" state=held
after three days:                 "block" state=held
```

The message says "Send this again to retry, or run wipnote usage keep". Neither works there. Base let the prompt through. From reading the code, another `/clear`, or any hook in the old session after ten minutes, should release it.

**Fix:** apply expiry and `keep` before `bind`, and do not block a prompt on an unconfirmed clear.

### B4. A prompt that was taken back can still run. Ran.

1. `/clear` gives the fresh session the text with "Send a follow-up to start the turn."
2. The person resumes the old session, runs `wipnote usage keep` and sends the prompt there. It runs, with no warning.
3. Back in the fresh session they type "continue". It passes. The person sees "Switch cancelled", but **the model is told nothing**. It still has the prompt and the instruction to start.

The source notice also does not warn, because "Check there before you send it again" depends on `Sent`, and `Sent` is not set yet. Expiry after ten minutes takes the same path.

I checked what each session receives. I did not run a model to see it act.

**Fix:** in `giveUp` (`usage_recover.go:256`), tell the model the prompt was taken back whenever `Attached` is set. Use `Attached` for the source warning too.

## What can follow later

| # | Severity | Finding |
|---|---|---|
| F1 | Medium, new | **A returned prompt can fill the box twice.** The mod redeems no receipt, so Go offers the same text on every submission until a settings hook runs. `register.tsx:967` adds it each time. Two submissions, then an empty box, gave `"move me\n\nmove me"`. Go does not recognise the doubled text. Skip a text that is already waiting. |
| F2 | Low | **Enter on a returned prompt is refused once.** The mod puts the text in the box. The first Enter gives "Switch cancelled. Prompt returned." The second passes. Same on base. |
| F3 | Low, new | **No warning for the same text in the source.** If the prompt was sent in the fresh session and the record then expires, retyping it in the source passes with an empty notice (`usage_recover.go:96`). Base blocked it. |
| F4 | Low | **The model can see the text twice in one turn.** If the start was lost and the person retypes the prompt, the same text is also attached. This is one turn, not two. |
| F5 | Low | **The guard test is narrower than its comment.** It checks that `into`, `offer` or `answer` is called somewhere in the function. It does not see what those three leave out. |

## 1. Findings of the third review

| Finding | Status | Code | Test that proves it |
|---|---|---|---|
| H1 manual prompt never delivered | **Fixed** | `hand`, `attach` in `usage_recover.go` | `TestEffectManualTextSurvivesEveryRoute` (3 routes) |
| H2 source blocked forever | **Fixed** | `asSource`, `usage_recover.go:66` | `TestEffectSourceReleasesItsBoundRecord`, `TestEffectKeepReleasesFromEitherSession` |
| H3 lost start strands the record | **Partly** (B3) | `findIncoming:165`, `follow`, `usage_clear.go:117` | `TestEffectLostStart`, `TestEffectSecondClearFollowsTheChain` |
| H4 returned prompt not shown | **Fixed**, see F1 | `show:90`, `offer`, `placeReturned` | `TestEffectReturnedReachesThePerson`, mod test "a prompt that expired is shown…" |
| H5 uncertain tab loses the prompt | **Fixed** | `reportLaunch`, `dropPrompt` | Mod tests "…more than two minutes later", "…another turn here" |
| M1 handoff lost after expiry | **Fixed** | `takeHandoff`, `usage_clear.go:211` | `TestEffectHandoffOutlivesThePrompt` |
| M2 later ordinary handoff | **Fixed** | `switchHandoff:161` | `TestEffectLaterOrdinaryHandoff` |
| M3 dead source hides its handoff | **Fixed** | `usage_session.go:357` | `TestEffectDeadSourceShowsItsHandoff` |
| M4 cold sessions changed | **Fixed** | `guardPrompt`, `usage_switch.go:194` | `TestEffectColdBelowThreshold`, and my comparison in section 7 |
| M5 erased before the turn | **Partly** (B1) | `ran`, `redeem` | `TestEffectTextKeptUntilTheTurnEnds` |
| M6 block explains nothing | **Fixed** | `hand` | `TestEffectRefusalShowsTheHeldPrompt` |
| M7 another tab took the work | **Fixed** | `finishMove`, `usage_clear.go:186` | `TestEffectAnotherTabTookTheWork` |

The three Low findings are fixed too: repeated display, the wrong "held" message and the `fresh_start: "off"` note. The Low about the ten-minute promise is fixed except for B3.

The old reproductions were never committed. I used the new tests as their equivalent, after checking that each follows the steps in the old report.

### New tests on the base tip

Two helpers did not exist there. I added a three-line stand-in for `startGrace` and kept the old `afterClear`.

- **All 13 `TestEffect…` tests in `usage_effects_test.go` fail on base.**
- `TestRecoveryCrash`: 76 of 104 cells fail. 28 pass.
- `TestDeliveryReplay`, `TestDeliveryReplayAfterModelCall` and `TestModReplies` fail.
- `TestDeliveryReceiptEndsWithTurn` and the changed `TestDeliveryManualBoundaries` pass on both. They prove nothing new.
- `usage_effects_guard_test.go` does not compile there, because the type it checks is new.
- Mod tests: 9 fail, 238 pass.

## 2. The claimed design: yes, with limits

**One entry function: yes.** `recoverDeliveries` has five callers:

| Caller | Used by | Effects go to |
|---|---|---|
| `startEffects` (`ownership.go:54`) | Session start, and a start whose work moved on | `into` |
| `guardPrompt` (`usage_switch.go:198`) | Prompt submission | `into` |
| `usageHandoffOnStop` (`usage_session.go:165`) | Stop | `into` |
| `PrepareSwitch` (`usage_switch.go:63`) | The mod, for a new prompt | `offer` |
| `DeliveryStatus` (`usage_delivery.go:182`) | The mod's poll | `answer` |

`SessionEnd` does not call it. It only writes the clear marker. The design page does not claim otherwise.

**Finds the record by every key: yes.** Index, ownership route, clear marker and the source's own files. The marker then goes through `bind`, which is where B3 sits.

**No effect dropped: not literally, but I found no loss from it.**

- `answer` ignores the context, receipts and returned texts, and most notices.
- `offer` ignores the context, block and receipts.
- A blocked prompt drops its context.
- In each case the `Seen` and `Written` flags stay unset, so a later hook shows the text again. F1 is the cost.

**Text stays until a later hook confirms: yes.** I ran the real binary through five hooks:

```
user-prompt:   held       written=false sent=false text=true
session-end:   held       written=false sent=false text=true
session-start: owned      written=true  sent=false text=true
user-prompt:   owned      written=true  sent=true  text=true
stop:          delivered  written=true  sent=true  text=false
```

## 3. Crash table

I killed a process in 13 states. Then I ran 12 hooks in both sessions, before and after ten minutes, each with four follow-ups. That is 2,496 cases.

Each cell shows the state after one hook. "P" means the person saw the text and "M" means the model got it. "Man." is manual and "auto" is automatic. "Sent" means that the hook let the prompt through. "Lost" means that its output was also lost.

### Within ten minutes, source session

| State | Resume | Startup, clear | Prompt | Stop, SessionEnd | Poll |
|---|---|---|---|---|---|
| held | held | held | blocked, new one queued | held | `manual` |
| approved | held | approved | blocked, new one queued | approved | `waiting` |
| cleared | cleared, P | cleared | blocked, P | cleared | `waiting` |
| owned, sent, lost | owned, P | owned | blocked, P | owned | `done`, P |
| delivered | final | final | passes | final | `done` |
| returned | P | P | P, new one held | P on Stop | `returned`, P |

### Within ten minutes, fresh session

| State | Startup | Resume | Clear | Prompt | Stop | SessionEnd | Poll |
|---|---|---|---|---|---|---|---|
| held | held | held | owned, M | owned, M | owned | held | `done` |
| approved | approved | approved | owned | owned, M | owned | approved | `claimed`, P |
| cleared or owned, auto | owned | owned, M | owned | blocked, P | owned | no change | `claimed`, P |
| cleared or owned, man. | owned, M | owned, M | owned, M | owned, M | owned | no change | `done` |
| sent | owned, M | owned, M | owned, M | owned, M | **delivered** | owned | `done` |
| lost | owned, M | owned, M | owned, M | owned, M | owned | owned | `done` |
| delivered | final | final | final | final | final | final | `done` |
| returned | no change | no change | P | P | P | no change | `returned`, P |

### After ten minutes

- **Source:** every state except delivered becomes returned, with P, on any hook but `SessionEnd`. Once the work has moved, retyping the same text passes with no notice (F3). Before that, it is held again as a new request.
- **Fresh:** the same, with these exceptions. `held` and `approved` do not change on startup or resume, because the marker is only for the next clear. A `sent` prompt is delivered on Stop. A manual `sent` prompt is attached again on a follow-up.

### Cells that fail

**Text gone and nobody saw it:** `sent`, automatic or manual, then a system prompt in the fresh session, then Stop. This is B1. `sent` then Stop alone is correct when that turn carried the prompt. The code cannot tell the two apart.

**The prompt twice as a new turn:** none by itself. B4 can run it in two sessions, by way of a follow-up.

**Not in this table:** B2 needs a long prompt and B3 needs a second terminal.

## 4. Confirmation

- **What counts:** `owned`, a written response, a submission let through, then a Stop or a later model answer.
- **Can it be forged?** Yes. See B1.
- **Can the text be attached forever?** I found no such case. The next Stop or model answer ends it. Copies after the first say the text was already shown.
- **By design, any follow-up counts.** "What time is it?" confirms a manual prompt if the session start already showed it to the model.

## 5. Expiry and the blocked message

- **Can the source always expire its own record?** Yes, in every state I tried. `wipnote usage keep` releases it at once, from either session, including when the move failed.
- **Is the blocked message true, and does it name the release?** In the source, yes. In the fresh session, yes except for B3.

## 6. The mod

- **Returned prompts are visible:** yes, as a 15-second toast with the text.
- **Only into an empty box:** yes. A refused fill is tried again. See F1 for the double text.
- **Mod memory:** in the uncertain-tab case, the mod holds the only copy. Quitting Claude before the box is empty loses it, after it was shown.
- **Test kit matches Go:** yes for the recorded replies. `TestModReplies` records them from the real commands and fails when they change. The four differences from the last review are gone. Two limits remain:
  - The `usage cold` status reply is still written by hand in `freshkit.ts`.
  - The kit repeats one first reply for every submission.

## 7. No change elsewhere: yes

I compared this branch with `abe5cd4`, from before the feature. Each case ran six prompts, a Stop, three starts and a `/clear`, warm and cold.

| Harness | Sizes | Result |
|---|---|---|
| Claude | 50k, 150k, 200k | Same |
| Codex | 50k, 150k, 200k, 300k | Same |
| Antigravity | 50k, 150k, 200k, 300k | Same |

All 22 cases match once timestamps and temporary paths are removed.

## Size

- **No file went over 500 lines. No function went over 50.**
- `register.tsx` grew from 1,195 to 1,244 lines. It was already over and has a `size-ok` reason.
- Two functions in changed files were already over and did not grow: `emitCodexResponseForEvent` (59) and one test (65).

## Test output

`go build ./...` and `go vet ./...`, root then `core`:

```
root 0
core 0
```

`scripts/go-test-streaming.sh`:

```
ok  	github.com/shakestzd/wipnote/core/hooks	37.188s
ok  	github.com/shakestzd/wipnote/core/usage	0.304s
    note_test.go:135: want sidecar error, got <nil>
--- FAIL: TestNoteReadOnlyLock (0.00s)
    task_selection_test.go:228: 
--- FAIL: TestTaskClaimWarning (0.01s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	118.401s
```

The two failures are not from this branch. They need a read-only file to refuse a write, and this container runs as root. Without root's file override, both pass:

```
--- PASS: TestNoteReadOnlyLock (0.01s)
--- PASS: TestTaskClaimWarning (0.02s)
PASS
```

Race detector on `TestRecovery|TestDelivery|TestSwitch|TestEffect`:

```
ok  	github.com/shakestzd/wipnote/core/hooks	20.706s
```

Mod tests, with Claude Code 2.1.358:

```
 247 pass
 0 fail
Ran 247 tests across 26 files. [21.34s]
```

## Not checked

- A live Claude session: the real `/clear`, prompt box, hook timeout or model behaviour.
- B1 with a real second plugin. I dropped our response instead.
- Whether Claude shows a `systemMessage` next to a block. The hooks-only path relies on it.
- What Claude does with a prompt typed while a turn is running.
- Whether Claude changes spaces in a prompt the mod submits. A changed prompt would not match its digest.
- The desktop app, Herdr, a real new tab, Windows and macOS.
- A full disk or a read-only store.
- `wipnote check --gate`. I measured sizes with a small script.
- Other Go packages, beyond build and vet.

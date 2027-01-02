# Third review: take the fresh start by default

Reviewed `f0dc4a75b` on `delegate/take-the-fresh-start-by-default`, with `9818fc69a` and `aedf6139b` before it. "Base" below is `abe5cd4`, the commit before those three.

## Verdict: request changes

The record format is right: one state table, one pure `reconcile`, one locked and versioned write. The gaps are in the code around it, which decides when `reconcile` runs and whether its output reaches anyone.

Four things block approval:

1. A manual prompt can be erased without the model or the person ever seeing it. One route needs no crash.
2. If the fresh session never runs again, the source session refuses every prompt, with no time limit.
3. If the fresh session's `SessionStart` is lost before it writes its index, no hook there ever finds the record.
4. When a prompt is returned, the person often does not get it. In the mod path it is silent, and after an uncertain tab it is dropped from memory.

Findings marked **Ran** were reproduced with throwaway tests in a separate worktree. Those tests are not committed.

## Findings

### High

**H1. An `owned` manual prompt is marked delivered without being delivered.** Ran.

- `guardPrompt` attaches the prompt text only when this same call moved the record to `owned` (`core/hooks/usage_switch.go:220`, `before.State != owned && after.State == owned`).
- If the record was already `owned`, the returned context is thrown away. `receivePrompt` then accepts any follow-up and `reconcile` clears `Text`.
- Three routes reach it:

| Route | Crash needed | Result after the follow-up "continue" |
|---|---|---|
| `owned` written, `SessionStart` output lost | Yes | `model=false person=false state=delivered text=""` |
| Move fails at `/clear`, a slash or attachment turn ends, `Stop` finishes the move | No | Same |
| Move fails at `/clear`, lease ran out, the mod's poll finishes the move | No | Same. The poll says `done` with no notice |

- The user sees "Send a follow-up to start the turn", sends one, and the model never had the original request.
- `Stop` (`usage_session.go`, `recoverIncoming(...)` result ignored) and `DeliveryStatus` (`usage_delivery.go`) both discard the context that carries the prompt.
- `TestRecoveryCrash` misses this because it always recovers with `SessionStart(resume)`, the one hook that works.
- Fix: in `guardPrompt`, attach the text whenever an `owned` manual record is accepted. Do not key it on which call made the move.

**H2. The source session is blocked forever once a record has a destination.** Ran.

- `recoverSource` skips records with a destination (`usage_clear.go:69`), so the source never expires them. `preparePrompt` blocks on them (`usage_switch.go:97`).
- Steps: switch, close the terminal before delivery, resume the old session three days later. Every prompt gives `block`, "Work moved to session ab1c…", for both `cleared` and `owned`. The record does not change.
- In `cleared` the move may never have happened, so the message can be false.
- The only way out is `wipnote usage keep`, which the message does not mention.
- This breaks "an expired record never blocks a later prompt". Fix: let the source expire a bound record after the ten-minute window.

**H3. A lost `SessionStart` strands a `held` or `approved` record.** Ran.

- `/clear` ran and `SessionEnd` wrote the marker, but `SessionStart` died before `claimDelivery` wrote the index.
- Only `SessionStart(clear)` reads the marker. Prompt submission and `Stop` in the fresh session look only for the index, find nothing and say nothing.
- The mod's poll turns `approved` into `held` after 30 seconds and says "Type /clear to switch". Doing that in the fresh session deletes the marker. The second clear then gives no prompt, no notice and no handoff.
- The same dead end follows a second `/clear` while the record is `cleared` or `owned`. The third session gets nothing.
- Fix: let prompt submission and `Stop` try the marker too, and follow the chain when a destination is itself cleared.

**H4. A returned prompt is often not shown.** Ran.

- *Mod path.* `PrepareSwitch` marks the expired prompt returned and answers `leave` with the text in `notice`. The mod ignores the notice on `leave` (`register.tsx:924`). The settings hook then finds a terminal record and adds nothing. The person sees neither the old prompt nor a reason.
- The same submission is then held by the settings hook as a manual request, so the new prompt asks for `/clear` too.
- *Two returned at once.* If that output is lost, resume shows only the last one (`first=false second=true`).
- Fix: toast the notice for `leave`, or keep an unseen marker until a hook has shown the text.

**H5. The uncertain tab path can now lose the prompt. New in `f0dc4a75b`.** Ran.

- Go does take the file before it returns text, and only one side wins. That part is correct.
- But the winner now holds the only copy in mod memory. One more turn in the old session drops it (`register.tsx:259`), and so do 121 seconds (`GIVE_BACK_MS`).
- The toast says to look for a new tab. It does not say the prompt is here. If the tab did open, it has the handoff and no prompt.
- Before this commit the file stayed on disk for the tab.
- Fix: put the prompt in the box when Go returns it, or restore the file when the mod drops it.

### Medium

**M1. A `/clear` after expiry or cancellation loses the handoff.** Ran.

| Case | Brief in the fresh session | Claim moved |
|---|---|---|
| Normal | Yes | Yes |
| Expired (11 minutes) | No | No |
| Cancelled after approval, clear still ran | No | No |
| Base: threshold handoff, then `/clear` | Yes | Not checked |

`clearSwitch` reports the clear as handled, so `pickUpHandoff` never runs. Someone who takes a break and then types the `/clear` we asked for gets less than before this branch. An expired prompt should not cancel the handoff.

**M2. A later ordinary handoff disables the held one.** Ran. `clearSwitch` needs the newest handoff to be `Fresh`. If `Stop` saves a normal handoff after the prompt is held, `/clear` gives "Clear source unconfirmed. Prompt held.", with no prompt, no brief and no move. This can happen when an attachment or slash-command turn runs after the hold and crosses the 500k threshold, or when the first handoff had been blocked.

**M3. A dead source hides its handoff.** Ran. `latestHandoff` skips a source with a non-terminal record (`usage_session.go:360`) and does not check age. An hour-old held record gave `pointer=false`, and no record gave `pointer=true`. So an expired record still counts as pending here.

**M4. Cold sessions below the threshold do change.** Ran on both commits at 150k tokens with a cold cache.

| Prompt | Base | This branch |
|---|---|---|
| First prompt | Held. Handoff written and named in the message | Held. **No handoff written**, though the message says the new session picks it up |
| Same prompt again | Passes quietly | Passes, then warns again about the cost just accepted |
| `/model` | Shows the cold note | Shows nothing |
| `[Image #1] hi` | Held | **Not held** |

The cause is the new order and the early return in `guardPrompt`.

**M5. `delivered` is written before the turn starts.** Ran for the record, not in a live session. If Claude dies then, or another plugin's hook blocks the prompt, the text is erased. Polls say `done`, and retyping it in the same window gives "This prompt was already delivered." Keeping the text until `Stop` would close this.

**M6. An automatic `owned` record with no mod blocks without explaining.** Ran. Every other prompt gets "Finish the held delivery before sending another prompt." for up to ten minutes. The message does not show the held prompt or say how to finish it. A resume fixes it.

**M7. A new tab can take the work while a prompt is held.** Ran. After that, `/clear` leaves the record `cleared` with "Ownership transfer failed". Every prompt in the fresh session is blocked until expiry. Retrying cannot work, because another session owns the work.

### Low

- A returned prompt is shown again on every resume of the source.
- After `wipnote usage keep`, the fresh-start button says "Your prompt is held" when none is.
- `fresh_start: "off"` also turns off the older threshold handoff and its readiness check. The design page does not say so.
- The design page says an unfinished request goes back to the person after ten minutes. H2 and H3 show that is not always true.

## Answers to the eight checks

### 1. One table, one reconcile: yes

- `deliveryTransitions` is the only table, and it matches the design page.
- `delivery.save` has one production caller, `advanceLocked`. It holds the lock, compares the version and checks the table.
- Every change goes through it: `enqueue`, `claimDelivery`, `returnQueue`, `DeliveryStatus`, `recoverSource`, `recoverIncoming`, `resumeMove`, `changeSwitch`, `MaySwitch`, `receivePrompt`.
- Two side files also decide what happens: the clear marker and `incoming-delivery`. They are not versioned with the record. H3 comes from that.

### 2. Crash table: no, it does not always recover

Each cell is the state after one hook. "P" means the person saw the prompt and "M" means the model got it. Automatic and manual records are split where they differ. "None" means the record did not change and the prompt was not shown.

Within ten minutes:

| State | Source resume | Source Stop | Source prompt | `/clear`, fresh start | Fresh prompt, start lost | Fresh Stop | Fresh poll |
|---|---|---|---|---|---|---|---|
| held | held | held | held, new one queued | owned, M | **None** | **None** | held, "type /clear" |
| approved | held | approved | approved, new one queued | owned | **None** | **None** | approved, then held |
| cleared, manual | None | None | **blocked** | owned, M | delivered, M | owned, **text dropped** | owned, **text dropped** |
| cleared, automatic | None | None | **blocked** | owned | owned, blocked | owned | owned, claimed |
| owned, manual | None | None | **blocked** | owned, M | **delivered, nobody saw it** | owned, text dropped | owned, `done` |
| owned, automatic | None | None | **blocked** | owned | owned, blocked | owned | owned, claimed |
| delivered | final | final | final | final | final | final | `done` |
| returned | final, P | final | final | final, P if cancelled in the last 30 s | final | final | `returned` |

For `cleared` and `owned`, a resume of the fresh session gives `owned` with the text in the model context.

After ten minutes:

| State | Source hooks | Fresh start after `/clear` | Other fresh hooks |
|---|---|---|---|
| held, approved | returned, P from Go (the mod drops it, H4) | returned, P | **None**, except the poll: returned |
| cleared, owned | **None. Prompts blocked forever** | returned, P | returned, P |

States with no way out:

- `held` and `approved`, when the fresh `SessionStart` was lost and the source is never resumed.
- `cleared` and `owned`, when the destination never runs again.

### 3. Never lost, never twice

I found no way to run a prompt twice. I did find ways to lose one.

| Case | Result |
|---|---|
| Crash after approval, resume, manual `/clear` | Pass |
| Ownership moved, prompt not delivered | Pass on resume. **Fails on a follow-up (H1)** |
| Second prompt while the first is held | Pass. The second comes back as text |
| Cancel after approval, clear still runs | Prompt returned and not run. **Handoff lost (M1)** |
| Expired record | **Fails in the mod path (H4) and with a destination (H2)** |
| Two fresh sessions, one record | Pass. One winner, also under `-race` |

### 4. Terminal and expired records: partly

- Terminal records never count as pending. Pass.
- Expired but unprocessed records do. They block the source (H2) and hide the handoff (M3).

### 5. Same may-switch question: yes

- The button, the command and the automatic path all reach `MaySwitch`. The mod asks again just before `/clear`.
- `--force` is the only bypass, and it is refused with `--new-session`.
- The rules are not identical. An explicit start still works with `fresh_start: "off"`, which seems right.

### 6. Uncertain tab takes the file first: yes, but see H5

`TakeHeldPrompt` renames the file before text is returned, and a late tab finds nothing.

### 7. Test kit against Go: four differences

| Fake | Kit returns | Go returns |
|---|---|---|
| Refused `--fresh-start` (`freshstart.test.tsx:77`) | `not_ready` **with** `prompt` | `freshStart` clears `Prompt`, so there is none |
| `--manual` | The original reply, such as `switch` | `leave` with a notice |
| `--may-switch --cancel` | `leave` with an `id`, "Switch cancelled." | `leave`, no `id`, "Switch cancelled. Your prompt is held." |
| `--may-switch --explicit`, accepted | `switch` with an `id` and a notice | `switch` only |

- The first one matters. "A refused fresh start … keeps the prompt" passes only because of the fake. With Go's real shape the box stays empty (`Received: []`). The prompt is still on disk.
- `--attachment` prints JSON in the kit and nothing in Go. The mod ignores it.
- The poll answers `claimed`, `waiting`, `returned` and `done` match Go. No fake returns `manual`.
- The kit keeps no record state, so it cannot catch an ordering bug between Go and the mod.

### 8. No change elsewhere: partly

- Codex and Antigravity: identical to base at 50k, 200k and 300k, warm and cold. Pass.
- Warm Claude sessions at 50k and 200k: identical. Pass.
- Cold Claude sessions below the threshold: changed. **Fail (M4).**
- Invalid `fresh_start` (`oops`, `false`, `42`, `null`): asks and names the value. It does not switch. Pass.

## Size

- No Go file in the change is over 500 lines. No Go function is over 50.
- `register.tsx` grew from 1,020 to 1,195 lines. It was already over, and it has a `size-ok` reason. I found no top-level function over 50 lines in it.

## Test output

Build and vet, root then `core`:

```
root 0
core 0
```

`scripts/go-test-streaming.sh` for the three packages:

```
ok  	github.com/shakestzd/wipnote/core/usage	0.663s
ok  	github.com/shakestzd/wipnote/core/hooks	31.756s
    note_test.go:135: want sidecar error, got <nil>
--- FAIL: TestNoteReadOnlyLock (0.00s)
    task_selection_test.go:228: 
--- FAIL: TestTaskClaimWarning (0.01s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	115.671s
```

The two failures are not from this branch. Both tests need a read-only file to refuse a write, and this container runs as root. They also fail on base. With root's file override removed, both pass on this branch:

```
--- PASS: TestNoteReadOnlyLock (0.00s)
--- PASS: TestTaskClaimWarning (0.02s)
PASS
```

Race detector on `TestRecovery|TestDelivery|TestSwitch`:

```
ok  	github.com/shakestzd/wipnote/core/hooks	7.459s
```

Mod tests, with Claude Code 2.1.358 (`claude plugin test mods/wipnote-orchestra`):

```
 243 pass
 0 fail
Ran 243 tests across 26 files. [21.24s]
```

## Not checked

- A live Claude session. I did not run the real `/clear`, the real prompt box or a real hook timeout.
- How Claude handles a prompt when a hook is killed. H1's crash route, H3 and M5 depend on a hook dying while the session goes on.
- The desktop app, Herdr and a real new tab.
- Windows and macOS.
- My crash table stops after each write and drops the output. It does not kill the process. The branch's own `TestRecoveryCrash` does kill it, and passes.
- `wipnote check --gate`. I measured sizes with a small script instead.
- Go packages other than the three you named, beyond build and vet.

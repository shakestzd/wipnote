# Fifth review: take the fresh start by default

Reviewed `9f0bfa902` and `730de5d1c` on `fix/default-switch-review-4`. "Base" is `18827f3e4`, the commit before them.

## Verdict: request changes

**B1, B2 and B3 are fixed. B4 is only fixed on the manual path.** Two gaps block a merge. Both let a prompt run after the person took it back, and both look like a fix of a few lines.

| # | Problem | Where | New here? |
|---|---|---|---|
| **N1** | On the **automatic** path (the default), the model is never told that the prompt was taken back. "continue" can run it. | `usage_recover.go:313` | No, but B4 claims to fix it |
| **N2** | `! wipnote usage keep` **starts a model turn by itself**. In the fresh session that turn holds the prompt, and nothing says it was taken back. | `cmd/wipnote/usage_switch.go:38` | No, but this branch names the command in more messages |

I found no way to erase a prompt that the model never got, no block without an end, and no change for other sessions.

**How I tested.** "Live" means Claude Code 2.1.358 in a terminal, with this branch's binary, plugin and mods. A local stand-in answered for the model. So I saw exactly what the model is sent, not what a real model would do with it. "Ran" means a throwaway Go test. None of these tests are committed.

## What blocks a merge

### N1. An automatic prompt that was taken back can still run. Live and ran.

The notice "was taken back" depends on `Attached` (`needsRecall`, `usage_turn.go:170`). On a normal automatic move, `Attached` stays false:

1. The start hook's response is written, so `Written` is set.
2. The mod submits the prompt. `hand` takes the branch `d.Written && before.Sent.IsZero()` and sets `Sent` only.

The live record after a successful move shows it: `"Automatic":true,"Attached":false,"Written":true,"Sent":"2027-01-02T02:42:06Z"`.

Steps that go wrong, seen live:

1. The prompt moves by itself and its turn fails with an API error. Esc before an answer should do the same.
2. The person runs `wipnote usage keep`, or ten minutes pass. The prompt returns.
3. The person types "continue" in the fresh session. The model gets the old prompt and "continue", and no notice.

```
start written/keep in source:    fresh continue: MODEL TOLD=false  state=returned sent=true attached=false
start written/keep in fresh:     fresh continue: MODEL TOLD=false  state=returned sent=true attached=false
start written/expired in fresh:  fresh continue: MODEL TOLD=false  state=returned sent=true attached=false
start written/expired in source: fresh continue: MODEL TOLD=false  state=returned sent=true attached=false
start lost/(all four):           fresh continue: MODEL TOLD=true
```

If the person also sent it again in the source, it runs in both sessions. The source does warn "Check there before you send it again".

`TestTakenBackIsFinal` misses this because it only uses the manual mode.

**Fix:** set `Attached` whenever `Submit` is set, or test `Attached || !Sent.IsZero()` in `needsRecall`. Run the test in both modes.

### N2. The release command starts a turn with the prompt in it. Live.

Claude Code answers a `!` command by default. That turn has a `Stop` but no `UserPromptSubmit`, so no hook can warn the model first.

1. A manual `/clear` gives the fresh session the prompt and "Send a follow-up to start the turn."
2. The person runs `! wipnote usage keep` there, as the message says.
3. Claude sends the model this turn:

```
TURN: prompt text in request: true | told taken back: false |
      ends with: "Keeping session 0f18db08-…. Resend any held prompt here."
```

The next typed prompt does carry the notice, but that is one turn too late. The same happens after N1's API error.

**Fix:** the command's own output reaches the model. Make it say that a held prompt shown above was taken back and must not be started.

## What can follow later

| # | Severity | Finding |
|---|---|---|
| F1 | Medium, new | **A prompt that is still being worked on can be called "taken back".** If a turn is not confirmed and takes over ten minutes, its `Stop` returns the prompt as expired. The next prompt then tells the model "Do not start it or go on with it". I reproduced two causes: a subagent read the long prompt's file (this repository asks for that with long files), and a Claude Code version without `prompt_id`. I don't know which version added that field. |
| F2 | Low, new | **The same can happen from the source.** If someone resumes the source after ten minutes while the manual turn still runs, text typed during that turn carries the stop notice. Expiry in the source does not look at the fresh session's transcript. |
| F3 | Low | **A chain of two clears leaves a copy.** Source, fresh, `/clear`, third session: if the fresh one is reopened, "continue" gets no notice, also when the prompt already ran in the third. Same on base. |
| F4 | Low, new | **A refused resend ends the notice.** `Resent` is saved before the outcome is known (`usage_turn.go:181`). If another plugin refuses that submission, "continue" gets no notice. Found by random sequences. |
| F5 | Low | **The design page overstates one thing.** It says that sending the same text again in the source repeats the warning. Once the notice was shown there, it does not. |
| F6 | Low | **A crash can leave the `.txt` copy.** `advanceLocked` deletes it after the save, and nothing cleans up later. From reading the code. |
| F7 | Low | **One new test proves nothing new.** `TestSwitchKeepReleasesHere` also passes on base. |

F2 and F4 of the fourth review were not claimed and have not changed. Its F1 is fixed. Its F3 is fixed when the text is retyped before the notice was shown.

## 1. Status of each finding

| Finding | Status | Code | Test that proves it |
|---|---|---|---|
| **B1** forged confirmation, and **M5** | **Fixed** | `ran`, `ended` in `usage_reconcile.go`; `evidence` in `usage_turn.go` | `TestTurnCannotBeForged`, `TestTurnAnswered`, live |
| **B2** long prompt cut | **Fixed** | `forModel`, `within` in `usage_effects.go`; `attach`; `whole` | `TestLongPromptIsNeverCutSilently`, `TestCutResponseRedeemsNothing`, live |
| **B3** block without a limit, and **H3** | **Fixed** | `unconfirmed` in `usage_clear.go`; `over`, `recent` | `TestBlockNeverOutlivesItsRecord`, `TestOneTimeRefusalsEnd`, live |
| **B4** taken-back prompt runs | **Partly** (N1, N2) | `recall`, `needsRecall` in `usage_turn.go` | `TestTakenBackIsFinal`, manual only |

The fourth review's reproductions were not committed. I rebuilt them from its steps.

### New tests on the base tip

Base needed small stand-ins to compile: the `PromptID` and `Turn` fields, `textPath` and an empty `evidence`.

- **All 10 tests in `usage_turn_test.go` fail on base.** `TestTurnAnswered` fails only because its function is new.
- The changed `TestDeliveryReplayAfterModelCall` fails too.
- In `TestTurnCannotBeForged` the two "model call" cases pass on base. They do not reproduce that half of B1.
- `TestBlockNeverOutlivesItsRecord`: 4 of its 10 cases fail.
- `TestRecoveryCrash` and the `TestEffect…` tests pass on both.
- Mod tests: the 2 new ones fail, 247 pass.

## 2. B1: I could not forge a confirmation

| Attempt | Result |
|---|---|
| Another plugin refuses the submission | Kept. Live, with a real second plugin |
| A `!` command's turn then ends and is answered | Kept. Live. It has its own id |
| A background task reports | Kept (ran). Live, its report had its own id in both hooks |
| A system prompt arrives | Kept, and it is not given the text |
| `Stop` without an id | Kept |
| Two submissions overlap, only the first ends | Kept, and attached again with "already shown" |
| The second of two is refused, then the first ends | Kept |

After each, the prompt's own turn did confirm it.

## 3. B2: long prompts

I tried 248 lengths from 6,000 to 8,200: many lines, one line, multi-byte characters and blank edges, at the start hook and at the prompt hook. **None failed.**

| Hook | Longest that arrived whole | Shortest that was shortened |
|---|---|---|
| Session start | about 6,700 | about 6,750 |
| Prompt | about 6,950 | about 7,020 |

When it is shortened, the path comes first, the person sees the same path, the handoff is there, and the record keeps the text. Live, a 9,000-character single line was read whole by Claude's own Read tool. Only then was the text erased and the file removed.

## 4. B3: every block ends

I caused 12 refusals over both sessions and both modes. After `wipnote usage keep` in that session, the next prompt passed in all 12. The tests cover the ten-minute limit, also with a store that cannot be written.

- **Command in both sessions: works, live.** It needs `!`, because it refuses to run outside Claude Code. See N2 for its side effect.
- **Messages are true.** Two one-time refusals ("just sent here", "already ran here") name no command. They tell the person to send it once more, and that works.
- The unconfirmed clear now lets the prompt through and says where the held one is.

## 5. B4: in short

| Path | Fresh session told? |
|---|---|
| Manual, next typed prompt or background report | Yes |
| Manual, the turn that `! wipnote usage keep` starts | **No** (N2) |
| Automatic, start response lost | Yes |
| Automatic, start response written (the normal case) | **No** (N1) |

The source session never holds the text in its context, so nothing can run there by itself.

## 6. Crash table

I killed a process in 13 states and added 4 where the start response was written. Then 14 hooks ran in both sessions, before and after ten minutes, each with 4 follow-ups: **1,904 cases**. Prompt cells include the end of that prompt's turn.

"P": the person saw the text. "M": the model got it.

### Within ten minutes, source

| State | Resume | Startup, clear | Prompt | Stop, SessionEnd | Poll |
|---|---|---|---|---|---|
| held | held | held | blocked, new one queued | held | held |
| approved | held | approved | blocked, new one queued | approved | approved |
| cleared | cleared, P | cleared | blocked, P | cleared | cleared |
| owned, sent, lost | owned, P | owned | blocked, P | owned | owned, P |
| delivered | final | final | passes | final | final |
| returned | P | P | P | P on Stop | P |

### Within ten minutes, fresh

| State | Startup | Resume | Clear | Prompt | Stop | SessionEnd | Poll |
|---|---|---|---|---|---|---|---|
| held | held | held | owned, M | delivered, M | owned | held | owned |
| approved | approved | approved | owned | delivered, M | owned | approved | delivered, M |
| cleared or owned, auto | owned | owned, M | owned | blocked, P | owned | no change | delivered, M |
| cleared or owned, manual | owned, M | owned, M | owned, M | delivered, M | owned | no change | owned |
| sent | owned, M | owned, M | owned, M | delivered, M | delivered | owned | owned |
| lost | owned, M | owned, M | owned, M | delivered, M | owned | owned | owned |
| delivered | final | final | final | final | final | final | final |
| returned | no change | no change | P | P | P | no change | P |

### After ten minutes

- Every hook but `SessionEnd` returns the prompt, with P.
- `held` and `approved` stay on a fresh startup or resume. The marker is only for the next clear.
- A `sent` prompt is delivered by its own Stop. A manual prompt that was shown is still delivered by a typed follow-up.
- A prompt cancelled over ten minutes ago is shown in the source only.

### Cells that fail

- **Loses the text: none.**
- **Puts an unmarked second copy in the model: none.**
- **Can run after it was taken back: 63 cases.** All are one state: `sent`, automatic, with the start response written. 52 come after expiry and 11 after `keep`. This is N1.

I also ran 2,616 random sequences of hooks, refusals, lost outputs, `keep` and time. None lost text. 32 let a returned prompt run. I read 13 of those. The cause was a killed hook, which nothing can prevent, or F4.

## 7. No change elsewhere: yes

I compared the exact hook output with base and with `abe5cd4`, from before the feature. 28 cases with 13 responses each: Claude at 50k, 150k, 200k and 249k tokens, Codex and Antigravity up to 300k, warm and cold. All 364 responses match once times, ids and temporary paths are removed.

## Size and `.wipnote/`

- **No Go file went over 500 lines and no function went over 50**, in these commits or in the whole branch.
- Already over before the branch: `emitCodexResponseForEvent` (59) and `TestHandoffClaim_WorkersThatShareTheItem` (56 on `main`, 65 now).
- `register.tsx` is 1,262 lines, up from 1,244 on base and 1,020 on `main`. It has a `size-ok` reason.
- **No file under `.wipnote/` is in the diff against `main`.**

## Test output

```
root build 0
root vet 0
core build 0
core vet 0
```

`scripts/go-test-streaming.sh`:

```
ok  	github.com/shakestzd/wipnote/core/hooks	32.943s
ok  	github.com/shakestzd/wipnote/core/usage	0.318s
--- FAIL: TestNoteReadOnlyLock (0.00s)
--- FAIL: TestTaskClaimWarning (0.01s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	91.198s
```

The two failures are not from this branch. They need a read-only file to refuse a write, and this container runs as root. Without root's file override both pass:

```
--- PASS: TestNoteReadOnlyLock (0.00s)
--- PASS: TestTaskClaimWarning (0.01s)
PASS
```

The delivery tests also pass with the race detector (`PASS`).

Mod tests, with Claude Code 2.1.358 (the CLI is available):

```
 249 pass
 0 fail
Ran 249 tests across 26 files. [19.55s]
```

## Not checked

- What a real model does with the text in N1 and N2. I only saw what it is sent.
- Esc during a turn. I used an API error, which also ends without a `Stop`.
- What ids Claude Code gives a prompt typed while a turn is running. Overlap was tested in Go only.
- The mod's eleven-minute limit and its "moving" refusal, live. The mod tests cover them.
- The long-prompt file in an app-owned store. It is outside the project, so Read may ask for permission there.
- Older Claude Code versions, the desktop app, Herdr, Windows and macOS.
- A full disk, and `wipnote check --gate`. I measured sizes with a small script.
- Other Go packages, beyond build and vet.

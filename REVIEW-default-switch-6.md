# Sixth review: take the fresh start by default

Reviewed the seven commits `fbcb60246..e2d92c035` on `fix/default-switch-review-5`. "Base" is `730de5d1c`, the tip of `fix/default-switch-review-4`.

## Verdict: request changes

**One thing blocks a merge, and it looks like a fix of one line.** N1, N2, D1, F4, F5, F6 and F7 are fixed. F1 is only partly fixed: the new "its turn still runs" check does not work with the transcript that Claude Code 2.1.358 wrote in every live run.

| # | Problem | Where | New here? |
|---|---|---|---|
| **G1** | After ten minutes, typing while the prompt's turn **still runs** returns the prompt. The model is then told "Do not start it or go on with it". | `usage_running.go:28` | **Yes, on the automatic path.** On base the model was not told |

I found no lost text, no block without an end, and no dead prompt that stays for ever. B3 is not back.

**How I tested.** "Live" means Claude Code 2.1.358 in a terminal, with this branch's binary, plugin and mods. A local stand-in answered for the model, so I saw what the model is sent, not what a real model would do. I made ten minutes pass by changing the record's `Created` time. "Ran" means a throwaway Go test. None of these are committed.

## What blocks a merge

### G1. A running turn is still called "taken back". Live and ran.

`turnLife.see` treats any line with text, no `promptId` and no `isMeta` as the next prompt. It does not check that the line's `type` is `user`. Claude Code also wrote lines like this one, right after the prompt's own line:

```
{"type":"api-request-blob", ... "message":{"role":"user","content":[{"type":"text","text":"<system-reminder>…
```

`eachTranscriptLine` lets it through, because it contains `"user"`. So the turn counts as over as soon as its first request is sent. The transcript from the live run, read by `turnLife`:

```
user role=user: started=true over=false
api-request-blob role=user: started=true over=true
```

Steps, seen live:

1. A prompt moves by itself, and its turn takes more than ten minutes.
2. The person types "also the tests" while it runs.
3. The record goes to `returned` ("The held prompt expired"). The next request carries the notice that the prompt was taken back.

Resuming the source during that turn returns the prompt too, and says "expired". That is F2 of the fifth review.

The N1 fix makes this matter more. Base also returned the prompt here, but on the automatic path it told the model nothing:

```
base:   state=returned  model told taken back=false
branch: state=returned  model told taken back=true
```

**Fix:** in `see`, ignore a line whose `type` is not `user` or `assistant`. `evidence` already does that. I tried it in a copy:

| Live step | This branch | With the type check |
|---|---|---|
| Typed during the turn | `returned`, model told to stop | `owned` |
| Source resumed during the turn | `returned`, "expired" | `owned`, "was sent in session …" |
| Turn ends | `returned` | `delivered` |

Add such a line to `TestTurnLife` and to `checkRunning`. The tests pass today because their transcripts have only `user` and `assistant` lines.

**How often:** 32 of these lines appeared across my live transcripts. This review's own transcript, from a cloud session with the same version, has none. So it depends on the setup, and I don't know what turns it on. My runs used a custom API address.

## What can follow later

| # | Severity | Finding |
|---|---|---|
| G2 | Low, new | **Without `prompt_id`, a background report can end the notice.** Any `Stop` after the submission counts as the prompt's own turn. Example: the turn is interrupted, a background task reports and stops, ten minutes pass. "continue" then gets no notice. 3 of 2,800 random sequences hit this. The same three are fine on base. |
| G3 | Low, new | **A draft that starts with the sent text loses its start.** `withoutHeld("good idea", "go")` gives `"od idea"`. It needs the person to clear the box and type such a draft within about 0.4 s. From running the function, not seen live. |
| G4 | Low, new | **A killed session can keep the prompt for up to an hour** before the source gets it back (ten minutes on base). Nothing is refused meanwhile, and the source names the other session and `wipnote usage keep`. This is the stated design. |
| G5 | Low | **The notice can name text that the model never got**, for example when another plugin refused the submission. Harmless. |
| G6 | Low | `mods/wipnote-orchestra/README.md:150` says 157 tests. There are 254. |

F3 of the fifth review (a chain of two clears) was not claimed and has not changed.

## 1. N1: fixed

Live, on the automatic path, with an API error in the prompt's turn:

| Step | Model told? |
|---|---|
| `! wipnote usage keep` in the fresh session | Yes, in that same turn |
| Ten minutes pass, then "continue" | Yes |
| Esc, ten minutes pass, then "continue" | Yes |
| The prompt after a turn that was told | Not told again, as intended |

**There is one rule:** `modelMayHold` (`Attached || !Sent.IsZero()`). `needsRecall`, `returnReason` and `forModel` all use it, and `KeepNotice` goes through `needsRecall`. No caller adds its own condition for "may hold". `returnReason` looks at `Sent` once more, only to choose its wording.

### Crash cases

The fifth review did not commit its harness, so I rebuilt it from its description: 17 states, 14 hooks, before and after ten minutes, 4 follow-ups. I ran all 1,904 twice, without and with transcript lines.

| | Base | This branch |
|---|---|---|
| Cases | 3,808 | 3,808 |
| Can run after it was taken back | 156 | **0** |
| `keep` in the fresh session says nothing | 348 | **0** |
| Text lost | 0 | 0 |
| Unmarked second copy in the model | 0 | 0 |
| Running turn called expired | 40 | 10, all without a transcript |

In 144 cases on both branches the source refused twice in a row. The refused text was a **new** prompt, held for its own fresh start. That is the feature, and it ends with `keep` or after ten minutes.

### Random sequences

| | Base | This branch |
|---|---|---|
| Sequences | 2,800 | 2,800 |
| Can run after it was taken back | 232 | 3 (all G2) |
| `keep` says nothing | 451 | 0 |
| Text lost, or a block without an end | 0 | 0 |

My transcripts had no `api-request-blob` lines, so these runs could not find G1. Only the live run did.

## 2. N2: fixed, live

The turn that `! wipnote usage keep` starts now gets this, on the manual and on the automatic path:

```
Keeping session 69135c6b-…. Resend any held prompt here.
The held prompt that wipnote showed in this session was taken back. Do not start it or go on with it, even if this message says to continue. Run it only if the person sends its text again.
```

**The wording has one source,** the constant `recallNotice`. `TestSwitchKeepTellsTheModel` compares both outputs. In the source, and before an automatic prompt was sent, the command says nothing extra. Both are right.

## 3. D1: fixed, live

| What the person did during the switch | Box afterwards | Sent |
|---|---|---|
| Typed after the sent text | The draft only | Once |
| Typed at once, with no pause after Enter | The draft only | Once |
| Typed 36 characters, about 30 ms apart (2 runs) | All 36, nothing lost | Once |
| Sent two lines, then typed | The draft only | Once |
| Deleted the end of the sent text | The shortened text stays | The original, once |

- **Edited text stays,** because it no longer matches. A later Enter sends the edited version. I think that is right: an edit is the person's own text.
- **Text put directly before the sent text on the same line stays too,** together with the sent text. Checked in the function only.
- **Text added directly after it** stays, without the sent part.

See G3 for the one way to lose typing.

## 4. F1: partly fixed

| Case | With `prompt_id` | Without |
|---|---|---|
| The turn's own `Stop` comes after ten minutes without a proof | Fixed (test) | Fixed (test) |
| Something else happens while the turn runs | **Not fixed live** (G1) | Fixed in the test. It reads the same lines, so G1 should apply |

**Can the rule block without an end, or keep a dead prompt?** No.

- **Blocks:** `over` and `mayBlock` ask only for the age, not for a running turn. A prompt past ten minutes refuses nothing.
- **Dead prompts:** the source gets the text back once the transcript has been silent for an hour. Resuming the dead session returns it at once.
- **Weakest case:** no ids, no readable transcript and every turn fails. The fresh session then keeps the prompt and attaches it again, marked. The source still gets it back.

```
DEAD silent=0s      source blocks=0  source state=owned     after fresh resume=returned
DEAD silent=30m0s   source blocks=0  source state=owned     after fresh resume=returned
DEAD silent=1h1m0s  source blocks=0  source state=returned  text shown=true
NOIDS               blocks=0  fresh state=owned, after the source=returned
```

## 5. F4 to F7

| Finding | Status | Evidence |
|---|---|---|
| **F4** refused resend ends the notice | **Fixed** | `TestRefusedResendKeepsTheNotice`. No random sequence failed this way |
| **F5** design page overstates the warning | **Fixed** | The page now says that the warning repeats only if the notice was not shown there yet. That matches `show` |
| **F6** a crash leaves the `.txt` copy | **Fixed** | `dropCopy` runs on the next hook in either session. `TestLeftoverCopyIsRemoved` |
| **F7** test that proved nothing | **Fixed** | Replaced by `TestSwitchKeepTellsTheModel`, which fails on base |

The new section "Turns longer than ten minutes" in the design page is not true live until G1 is fixed.

## 6. New tests on the base tip

**Every new test fails on base.** Base needed stand-ins to compile: a `Running` field, an empty `turnLife`, `modelMayHold` with base's own rule, and a `withoutHeld` that only matches the whole box.

| Test | On base |
|---|---|
| `TestTakenBackIsFinal` | The 10 new automatic cases with a written start fail |
| `TestRefusedResendKeepsTheNotice` | Fails |
| `TestLongTurnIsNotTakenBack` | Both cases fail |
| `TestRunningTurnDoesNotExpire` | All 4 cases fail |
| `TestLeftoverCopyIsRemoved` | Both cases fail |
| `TestSwitchKeepTellsTheModel` | Fails |
| `TestModelMayHold` | Fails on "sent" |
| `TestTurnLife`, `TestExpiryWaitsForTheTurn` | Fail, but only because what they test is new |
| Mod tests | The 5 new ones fail, 249 pass |

`TestTakenBackThenSentAgain` passes on base. It was moved to another file and is not new.

## 7. Size and `.wipnote/`

- **These commits push no file over 500 lines and no function over 50.**
- `register.tsx` is 1,263 lines (1,262 on base, 1,020 on `main`). It has a `size-ok` reason.
- **No file under `.wipnote/` is in the diff against `main`.**

## Test output

```
root build 0
core build 0
root vet 0
core vet 0
```

`scripts/go-test-streaming.sh ./core/hooks ./core/usage ./cmd/wipnote`, exactly as asked:

```
FAIL	./core/hooks [setup failed]
FAIL	./core/usage [setup failed]
--- FAIL: TestNoteReadOnlyLock (0.00s)
--- FAIL: TestTaskClaimWarning (0.01s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	114.862s
```

The setup failures are not from this branch. `core` is its own module, so the root cannot use `./core/...`. With full package names both pass:

```
ok  	github.com/shakestzd/wipnote/core/usage	0.280s
ok  	github.com/shakestzd/wipnote/core/hooks	36.121s
```

The two failed tests are the known ones that fail as root.

`claude plugin test mods/wipnote-orchestra`:

```
 254 pass
 0 fail
Ran 254 tests across 26 files. [25.00s]
```

## Not checked

- What a real model does with the notices.
- Which setups write `api-request-blob` lines, and whether older or newer versions do.
- A turn that really takes ten minutes, and a real subagent that stays silent for long.
- Claude Code without `prompt_id`, live. I ran it in Go only.
- D1 with an image or pasted text in the box, in vim mode, in the desktop app or in Herdr.
- A second plugin that refuses a resend, live.
- The comparison of other sessions' output with base that the fifth review made.
- Windows, macOS, a full disk, the race detector, `wipnote check --gate`, and the other Go packages beyond build and vet.

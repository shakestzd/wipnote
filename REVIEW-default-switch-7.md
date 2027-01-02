# Seventh review: take the fresh start by default

Reviewed the five commits `e2d92c035..84f9b2812` on `fix/default-switch-review-6`. "Base" is `e2d92c035`, the tip of `fix/default-switch-review-5`.

## Verdict: approve

**Nothing blocks a merge.** G1, G2, G3 and G6 are fixed as claimed. I saw G1 and G2 work in the requests that Claude Code sends to the model.

**Fix H1 first after the merge.** The G3 fix brings back an older problem in a common case: someone types right after pressing Enter. No text is lost and it is visible in the box. But the next Enter sends the prompt a second time. If you count that as a must-have, H1 is the one thing to fix before the merge.

| # | Severity | Finding | New here? |
|---|---|---|---|
| **H1** | Medium | Typing straight after Enter leaves the sent prompt in the box, mixed with the draft | **Yes** |
| **H2** | Low | Without `prompt_id`, a second gap exists that the design page does not name | No, base does it too |
| **H3** | Low | The session ledger counts a failed tool call twice when Claude Code writes `api-request-blob` lines | No, same code on `main` |
| **H4** | Low | No test covers the `origin.kind` check in `classifyLine` | Yes |
| **H5** | Low | `scripts/go-test-streaming.sh` cannot run from inside `core` | No |

I found no lost text, no block without an end, and no taken-back prompt that can run.

**How I tested.** "Live" means Claude Code 2.1.358 in a terminal, with the branch's binary, plugin and orchestra mod. A local stand-in answered for the model. I made ten minutes pass by changing the record's times. "Ran" means a throwaway Go test. None of these are committed.

## What can follow later

### H1. Typing right after Enter: the sent prompt stays in the box. Live.

I sent "hold this work" and typed "newdraftxyz" at once, about 50 ms per key.

| | Box after the switch | What the next Enter sends |
|---|---|---|
| Base | `newdraftxyz` | `newdraftxyz` |
| This branch | `n` / `hold this workewdraftxyz` | **`n` / `hold this workewdraftxyz`** |

- This is the case that D1 fixed in the fifth branch. Claude Code puts the later typing directly behind the sent text, so no line break separates them.
- Nothing tells the person that the prompt was already sent.
- The rare case that G3 was about needs the person to clear the box and type a draft with the same first letters within about 0.4 s. The new rule trades that for this more common one.

**Possible fix, not tried:** cut without a line break when the sent text is longer than a person can type in that time, for example 12 characters. "go" and "good idea" stay safe, and a normal prompt leaves the box.

### H2. Without `prompt_id`: two gaps, not one. Ran.

The design page says "one gap is left". Both of these return the prompt while its turn runs, if someone resumes the source after ten minutes:

| Held prompt | State | Next prompt in the fresh session |
|---|---|---|
| Plain | `owned` | Nothing said |
| Plain, and a prompt is typed while it runs (named on the page) | `returned` | **Told that it was taken back** |
| Starts with `<bash-stdout>` or another local tag (not named) | `returned` | **Told that it was taken back** |
| The last two, with `prompt_id` | `owned` | Nothing said |

- The page says that the source "names the session to check first". It leaves out that the model is also told to stop.
- **Fix for the second gap:** trust `origin.kind` `human` or `plugin` before looking at the text. Claude Code 2.1.358 writes it. I don't know if the versions without `prompt_id` do.

### H3. One reader outside `core/hooks` still counts copies. Ran.

`Totals.claude` in `core/transcript/read.go` counts `tool_use` and `tool_result` blocks before it checks the type of the line:

```
one failed call: 1
with its blob copy: 2
```

Live transcripts do hold `tool_result` blocks in `api-request-blob` lines. This only changes a number in the ledger.

### H4 and H5

- **H4:** I removed `origin.kind == "task-notification"` from the classifier and every test I ran still passed. The text of a report is enough in each test. The other five parts that I removed each broke a test.
- **H5:** the script changes to the root of the repository first. See "Test output".

## 1. G1: fixed, live

| Live step | Base | This branch |
|---|---|---|
| Typed during the turn, after ten minutes | `returned` | **`owned`** |
| Source resumed during the turn | `returned`, "expired" | **`owned`**, "was sent in session …" |
| Turn ends | `returned` | **`delivered`** |
| Model told to stop, in the same turn | Yes | **No** |
| Model told to stop, at the next prompt | Yes | **No** |

My transcripts had `api-request-blob` lines, so the cause was present.

### Is there one classifier?

**Yes, for the delivery.** `eachTranscriptLine` has two users, `evidence` and `turnLife`. Both ask `classifyLine`. Each still looks at `isApiErrorMessage` itself, which is about the answer and not about the kind of line.

Other readers that `core/hooks` uses have their own rule, for other jobs:

| Reader | Its rule | Fooled by copies? |
|---|---|---|
| `tool_failures_transcript.go` | Any line with `"is_error":true` | No. It collects by call id |
| `runs_transcript.go` | Only `queue-operation` lines | No |
| `usage.Tail`, `usage.ParseCall` | Checks the type | No |
| `core/transcript/read.go` (ledger) | Any line | **Yes, H3** |

## 2. The classifier

"Right" means right for the life of a turn. All but the last two rows come from lines that Claude Code wrote live. The last two are in the branch's fixture, and I saw the typed one live too.

| Line | Kind | Right? |
|---|---|---|
| Typed prompt that starts with `<command-name>`, `<bash-stdout>` or `<local-command-stdout>` | `inside` | **No, it is a prompt.** Harmless with ids. Without ids: H2 |
| Typed prompt that starts with "[Request interrupted" | `stopped` | No, but it also ends the turn before it |
| Typed prompt that starts with "This session is being continued" or a code reviewer text | `report` | No, but it opens a turn either way, and such a prompt is never held |
| Skill | `prompt`, its text `inside` | Yes |
| Pasted `<system-reminder>` | `prompt` | Yes |
| Image alone, or with text | `prompt`. Claude Code writes `[Image #1]` as text | Yes |
| Compact summary, `/compact` and its output | `inside` | Yes |
| Another plugin's `Stop` refusal, or "Output token limit hit" | `inside` | Yes, the turn goes on |
| Background report with its own turn | `report` | Yes |
| Prompt or report while a turn runs | `none`, it is an attachment | Yes |
| Subagent line | `none` | Yes |

**What can a wrong kind do?**

| Harm | Possible? |
|---|---|
| Lose text | No |
| Run a taken-back prompt | No |
| Block without an end | No |
| Call a running turn taken back | Only without `prompt_id`, H2 |

With ids a turn is found by its id, so the kind of its own line does not matter.

## 3. G2: fixed, live and ran

Live, with `prompt_id` removed from the hook input. The held prompt starts a background task and is interrupted. The task reports and stops, ten minutes pass, and the person types "continue":

| | Model told in that request? |
|---|---|
| Base | No |
| This branch | **Yes** |

### Random sequences

I rebuilt the harness, because the last one was not committed. This one writes `api-request-blob` lines, puts half a minute between events, and includes typed prompts with misleading starts. Half of the sequences have ids.

| | Base | This branch |
|---|---|---|
| Sequences | 1,400 | 4,200 |
| Can run after it was taken back | 1 | **0** |
| `keep` says nothing | 0 | 0 |
| Text lost, or a block without an end | 0 | 0 |
| Returned while a turn on it runs, with ids | 47 | 1, a false alarm |
| The same, without ids | 58 | 20 |
| Running or finished work called taken back, with ids | 17 | **0** |
| The same, without ids | 30 | 4 |

- **The one with ids** is a mistake of my harness. The prompt's turn had been interrupted, and another prompt was running.
- **The 20 without ids:** my output listed 16 of them. Each has one of the two H2 gaps.
- **The 4:** one is H2. In the other three the prompt had run once, then a second turn on it was interrupted. Telling the model is defensible there.

## 4. G3: fixed as described

Results of `withoutHeld`. "Stays" means that the box is not touched.

| Box | Sent text | Base | This branch |
|---|---|---|---|
| `good idea` | `go` | `od idea` | Stays |
| `note⏎good idea` | `go` | `noteod idea` | Stays |
| `pre⏎go` | `go` | `pre` | `pre` |
| `go⏎post` | `go` | `⏎post` | `post` |
| `pre⏎go⏎post` | `go` | `pre⏎post` | `pre⏎post` |
| `x⏎a⏎b⏎y` | `a⏎b` | `x⏎y` | `x⏎y` |
| `prego` | `go` | Stays | Stays |
| `gopost` | `go` | `post` | Stays, **H1** |
| `n⏎goew` | `go` | `new` | Stays, **H1** |

No draft text is lost. If the draft holds a line equal to the sent text, the last such line goes.

## 5. G6 and the design page

- **G6: true.** The README names the test files and gives no number.
- **Design page: true, except for H2.** I saw live that a prompt typed during a turn is an attachment and opens no turn, that a report after the turn has its own id and turn, and that later typing follows right behind the dropped text.

## 6. New tests on the base tip

**Every new or changed test fails on base.** Base needed stand-ins to compile: `classifyLine` with base's own rule, and the fields `OtherTurn` and `other`.

| Test | On base |
|---|---|
| `TestClassifyLine`, `TestClassifyLineWithoutOrigin` | Fail |
| `TestTurnLife`, with the new cases | Fails |
| `TestRunningTurnDoesNotExpire` | All 4 cases fail |
| `TestReportIsNotThePromptsTurn` | All 3 cases fail |
| `TestTurnLifeOther`, `TestExpiryWaitsForTheTurn` | Fail, but only because what they test is new |
| Mod tests | 5 fail, 252 pass |

## 7. Size and `.wipnote/`

- **These commits push no file over 500 lines and no Go function over 50.**
- `register.tsx` is still 1,263 lines and has a `size-ok` reason. These commits do not touch it.
- The branch against `main`: `TestHandoffClaim_WorkersThatShareTheItem` grew from 56 to 65 lines. It was over the limit before.
- **No file under `.wipnote/` is in the diff against `main`.**

## Test output

```
root build 0
root vet 0
core build 0
core vet 0
```

`scripts/go-test-streaming.sh ./cmd/wipnote`, from the root. These two are the known failures as root:

```
--- FAIL: TestNoteReadOnlyLock (0.00s)
--- FAIL: TestTaskClaimWarning (0.01s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	109.791s
```

`../scripts/go-test-streaming.sh ./hooks ./usage`, from inside `core`, exactly as asked:

```
stat …/hooks: directory not found
FAIL	./hooks [setup failed]
FAIL	./usage [setup failed]
```

That is H5, not this branch. With full package names both pass:

```
ok  	github.com/shakestzd/wipnote/core/usage	0.293s
ok  	github.com/shakestzd/wipnote/core/hooks	36.089s
```

`claude plugin test mods/wipnote-orchestra`:

```
 257 pass
 0 fail
Ran 257 tests across 26 files. [25.35s]
```

## Not checked

- What a real model does with the notices.
- A turn that really takes ten minutes, or a subagent that is silent for long.
- A real older Claude Code version. I removed `prompt_id` from the hook input of 2.1.358 instead.
- H1 with an image, in vim mode, in the desktop app or in Herdr, and its proposed fix.
- Automatic compaction in the middle of a turn. I ran `/compact` only.
- Messages from other agents or scheduled prompts in the transcript.
- Function lengths in TypeScript files.
- The mod tests of the other mods.
- Windows, macOS, a full disk, the race detector, `wipnote check --gate`, and the other Go packages beyond build and vet.

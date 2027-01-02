# Review: stack/fresh-start-keys against stack/fresh-start-maint

Reviewed `0746d61` (new) against `538eb05` (old), on main `261422f`. No code was changed.

## Verdict: request changes

- **Part A is right.** Both lost behaviours are back, and each follow-up does what it should.
- **Part B fixes the lost key.** 28 live switches with typing during the whole move lost nothing. The splice arithmetic is correct.
- **Part B's guard and the prompt left in the box cause five new failures.** Each one wrongly drops, cuts, repeats or never sends a prompt. All five work on the old branch.

| # | Blocks | What happens | Proved by |
|---|---|---|---|
| B1 | yes | Go says "not sent yet", and the guard refuses the prompt as "already sent" | live, kit |
| B2 | yes | The guard never ends on a drop: the same text is refused for ever | live, kit |
| B3 | yes | A recalled prompt that starts with the sent text is cut before it is sent | live, kit |
| B4 | yes | A returned prompt appears twice: two Enters send it twice | live |
| B5 | yes | A second switch from Remote Control clears the session and never sends the prompt | kit |
| F1 | no | `/clear` empties `$.state`, so a reload after the clear finds no move | live |
| F2 | no | One key during the timer, then a veto: the prompt leaves the box for a toast | live |
| F3 | no | The cold button takes the already-sent prompt along as a draft | kit |

"Live" is the real Claude Code 2.1.358 terminal in tmux, with the real mod, a stub `wipnote` that prints the recorded replies, and an API address that refuses connections. "Kit" is a throwaway test with `claude plugin test`.

Line numbers below are in `mods/wipnote-orchestra/hooks/register.tsx` unless a file is named.

## Blocking

### B1. "Not sent yet" is treated as sent

`deliver` arms the guard for every `done` answer (line 900). Go also answers `done` for a prompt it has **not** sent: `State == owned && !Automatic` in `core/hooks/usage_effects.go:72`. That happens when the 30-second approval ran out, or after a resume. The recorded reply is `movedManual`.

Sequence: switch, Go answers "Your held prompt is not sent yet. Send a follow-up to start the turn.", press Enter on the prompt that is still in the box.

```
new  submit "hold this work" -> dropped: This prompt was already sent.
     clear the box, type it again, Enter -> dropped: This prompt was already sent.
old  box is empty; type it again, Enter -> ok
```

Kit: `sent [] drop This prompt was already sent.` The prompt has never run, and the message says that it did.

Fix: arm the guard only after `$.prompt.submit` was accepted, or when Go's answer says that the prompt was sent. Go needs a field for that. The mod should not read it from the notice.

### B2. The guard refuses the same text for ever

Line 984 returns the drop **without** ending the guard. The type comment calls it "one-shot" (`types/index.d.ts:97`), but it is not. Only different text, an edit that removes the span, or the end of the session ends it.

Live, after the delivered prompt failed with an API error:

```
Enter -> dropped: This prompt was already sent.
Enter -> dropped: This prompt was already sent.
Enter -> dropped: This prompt was already sent.
ctrl+u, type the same text, Enter, Enter -> dropped, dropped
```

Kit, five finished turns later: `drops ["This prompt was already sent.", ... x5]`.

- A retry after an API error and a second "continue" are normal requests.
- Deleting the text by hand does not help. That edit overlaps the span, so the guard becomes `exact` and still matches the retyped text.
- Go tells the person the opposite: "Send it once more to run it again." (`core/hooks/usage_recover.go:250` and `:312`). The mod refuses that second send before Go sees it.

Fix: end the guard on the first drop. Let the message say that sending it again runs it again.

### B3. A prompt that only starts with the sent text is cut

Without an edit event, the guard runs `withoutHeld` on the whole submission (line 983). A history recall raises `prompt.change`, which the mod does not hook. From 12 characters on, `heldSpan` needs only a line that starts with the text.

Live: send "hold this work and run the tests". Later "hold this work" is moved. Press Up, then Enter:

```
new  the model gets: " and run the tests"
old  the model gets: "hold this work and run the tests"
```

Kit: "hold this work again, but only the parser" was sent as " again, but only the parser". A toast says "This prompt was already sent."

By the typings, undo, dictation and accepted completions also raise `prompt.change`. I did not run those.

Fix: also hook `prompt.change`. For any change after the restore, set `cleanup: 'exact'`. Or strip only when the submission equals the box as the mod last saw it.

### B4. A returned prompt is sent twice

The old code took the prompt out of the box before the clear. The new code leaves it there. When the move ends in `returned`, or after the 11-minute limit, `giveReturned` queues the same text for an empty box. It does not look whether the box holds it already.

Live, after a cancel that crossed the clear:

```
new  box "hold this work" -> Enter, sent -> box is filled again with "hold this work" -> Enter, sent again
old  box "hold this work" -> Enter, sent -> box empty
```

The existing test `poll returns a cancelled prompt` misses this because the kit empties the box on `/clear`. The real engine keeps it.

Fix: in `placeReturned`, drop an entry that the box already holds as a span.

### B5. A Remote Control prompt can lose its move

Only a `composer` submission ends the guard (line 982). A message from a phone has origin `bridge` and goes on to the switch with the old guard still set. During the next `/clear`, `session.end` tests `guard || ...` first (line 1041) and calls `finishMove`. That deletes the running move.

Kit, two switches in one process with `session.end` raised as the engine does:

```
composer  clears 2  deliveries after 1st 1  after 2nd 2
bridge    clears 2  deliveries after 1st 1  after 2nd 1
```

The session is cleared and the prompt is never submitted. No toast says so. Go still holds the record, so the text exists on disk. I did not run Remote Control live.

Fix: end the guard when a new move starts, and let `session.end` keep a move in phase `clear` whatever the guard holds.

## Can follow later

**F1. The saved move does not survive the clear.** `/clear` starts `$.state` empty. The mod saves before the clear (line 952) and not again until an edit or the end. A hot reload in between read `{"value":"none","version":0}`. Polling stopped and nothing was submitted, even once Go answered `claimed`. With one key typed after the clear, the same reload worked: one delivery.
The old branch had no resume, so this is not worse than before. The text stays in the box and in Go. But the resume fails in its longest window, and the test passes only because it supplies the state itself. Save again right after `command.run`.

**F2. A cancelled switch can take the prompt out of the box.** Enter, one key "x" within 400 ms, then a veto:

```
new  box "x"                toast: Switch cancelled. Your prompt is held. hold this work
old  box "hold this workx"
```

Go still holds the text, so it is not gone. The box is no longer a copy of it. Use the `returned` queue when `cleanup` is `removed`.

**F3. The cold button carries a sent prompt.** `readDraft` (line 312) reads the box as the draft. After a switch without a key it gets the sent prompt: `cold button draft ["hold this work"]`. The new tab then offers it unsent and has no guard. Strip the guarded text there.

**F4. An append can glue two texts.** See question 4. Nothing is lost.

**F5. An attachment skips the guard.** Line 980 returns first. If pasting an image raises no `prompt.edit`, the restored prompt goes along a second time. Not run.

**F6. Dead branch.** `deliver` never saves the phases `waiting`, `sending` and `retry` itself. They reach the store only when an edit happens to save.

## The eight questions

**1. The three functions.**

- `withoutHeld`: equal to the old version by construction. With `at > 0` both give `box[0, at-1) + box[at+len, ...)`. With `at === 0` both drop the prompt and one line break after it. A fuzz run compared 300,000 boxes, 113,333 of them with a match, and found no difference. It covered start, middle, end, line breaks on each side, prompts under 12 characters, prompts that appear twice or overlap, and prompts of several lines.
- `editHeld`: 300,000 random edits, 57,257 of them handled by the mod. Text and caret matched an independent model each time.

| Edit | Result |
|---|---|
| Before the span | Correct, caret unchanged |
| After the span | Correct, shifted by the span length |
| At either edge | Correct. The span includes the line break before the prompt |
| Between the prompt and a line break after it | Native. That break is part of the span, so cleanup ends |
| Selection or delete that overlaps the span | Native, `cleanup: 'exact'` |
| Selection or delete outside the span | Correct |

**2. What was typed before the clear.** It reaches the fresh box, because the engine keeps the box across `/clear`. Live: 36 characters typed during the move, at pauses of 15 and 40 ms. Old and new each kept the draft in 28 of 28 trials and sent the prompt once. So my run did not reproduce the old loss of one in forty either.
The new code depends on the engine here. If a later version empties the box, the draft is lost, and the test `an emptied composer never gets a stale draft back` now fixes that as expected.
Nothing else used what was deleted. `newer` belonged to the switch alone. The draft file, `wipnote usage draft` and the cold button use `restart.draft`, `owe` and `payOwed`, which did not change. F3 is the one side effect.

**3. The guard.**

| Case | Result |
|---|---|
| Same text again on purpose | Dropped every time (B2) |
| Draft that contains the sent text | Cut if no edit came first (B3) |
| Submission from elsewhere | Passes, but leaves the guard set (B5) |
| Slash command or attachment | Passes, guard stays |
| `/clear`, resume, exit | Guard ends. It does not reach another session |
| Later prompts in the same session | It survives any number of turns until a different composer prompt |

**4. Replace to append.** There are two such fills, not three: `placeReturned` and `returnPrompt`. Both still run only when the box was read as empty, so a box with text is left alone and the person sees the toast. If a key lands between the read and the fill, the box now holds "x" and the prompt on one line with no break. Before, the key was lost, so this is better. A returned prompt can appear twice: B4.

**5. Reload.** I found no second delivery. A resumed move only polls. Resuming from `clear`, `waiting`, `sending` and `retry` gave no clear and one submission each, and from `timer` one clear and one submission.
The mod still defers to Go. It submits only on `claimed`, and Go answers `done` once `Sent` is recorded. If a reload falls between the submission and that record, the second submission reaches the prompt hook, which refuses it ("This prompt was just sent here"). I read that path and did not force the race live. The real gap is F1: no delivery.

**6. The key queued before the drop.** Correct. In phase `timer` without a span, `editHeld` returns `pending`, the key goes to the editor, and `cleanup` stays unset. The engine then restores the prompt behind it, and the next key removes it. Just before the clear, a box without the prompt sets `exact`. The live stream crosses this moment in every trial.

**7. Docs, step 3.** The main path matches. Three things do not:

- An edit that touches the prompt leaves it in place and ends the cleanup. The page does not say so.
- "says that it already sent the prompt" is false in the case of B1.
- It does not say that the same prompt stays refused (B2). Further down, the page says that Go lets a second send through.

**8. Tests.** `claude plugin test mods/wipnote-orchestra` with the claude CLI 2.1.358: 286 pass, 0 fail. Bun was not needed.

## Part A

| Check | Result |
|---|---|
| Stop nudge | Restored. `stop_progress.go` is identical to main |
| PreCompact limit | Restored: 4,000 bytes, cut at a whole character |
| New tests | All four fail when the old source is put back |
| `go build`, `go vet` | Pass in the root and in core |
| `go test ./hooks/...` in core | Pass |

**Hook output against main.** I ran both binaries through the same small session of about 20,000 tokens: start, prompt, edit, stop, compact, resume, end and a new start. One output differs, the PreCompact text. It now wraps the resume brief, which also tells the summariser "Your context was compacted". The old branch has the same text, so this pull request did not add it. But "nothing else changed against main" is not strictly true. The Stop nudge did not fire in my run with either binary, so its wording rests on the source and the unit test.

**Follow-ups.**

- `handoff_ready.go`, "after any state note": right. A state note written later would hide the next action.
- `usage_recover.go`, `keptBeforeStart`: right. It lets the first resend through only when the clear marker alone led to the record and this session was kept. A submission by the mod needs a bound record, so that refusal still works.
- `usage_cold_tab.go`, the longer reason: right. The recorded fixture matches, and its Go test passes.

## Not checked

- Remote Control, the desktop app, vim mode, image paste, dictation, undo and an external editor in a live terminal.
- The live runs used a stub for `wipnote`, so the real Go record and the real mod were not run together.
- A reload at the exact moment of a submission, and a restart of the whole process.
- The five approved parts that both branches share, beyond what these paths needed.
- The full root and core test suites. I ran the hooks package, the fresh-start tests in `cmd/wipnote` and the mod tests.

## Throwaway tests

They were run on a copy and are not committed. Shortened:

```ts
// B2
await $.prompt.submit(typed('continue')); await clock.advance(500); await settle()
for (let i = 0; i < 5; i++) {
  await $.turn.complete({ answer: 'x', reason: 'answer' } as never)
  drops.push((await $.prompt.submit(typed('continue'))).drop)
} // five times "This prompt was already sent."

// B3: the box held the prompt before and after the clear
await $.prompt.submit(typed('hold this work')); await clock.advance(500); await settle()
await $.prompt.submit(typed('hold this work again, but only the parser'))
// sent: [the held prompt, " again, but only the parser"]

// B1: Go answers GO_SWITCH.movedManual
seen.onClear = () => { seen.id = 'fresh'; seen.box = 'move me'; seen.record = 'manual' }
await $.prompt.submit(typed('move me')); await clock.advance(500); await settle()
await $.prompt.submit(typed('move me')) // sent: [], drop: "This prompt was already sent."

// B5: origin { kind: 'bridge' } both times, the second clear raises session.end
await $.prompt.submit(bridge('first prompt here')); await clock.advance(500); await settle()
seen.id = 'session-1'; seen.record = 'held'
seen.onClear = () => {
  seen.id = 'fresh'
  end = $.session.end({ reason: 'clear', sessionId: 'session-1', resume: { id: 'x' } })
}
await $.prompt.submit(bridge('second prompt here')); await clock.advance(5500); await settle()
// cleared twice, delivered once. With origin composer: delivered twice.
```

# Review: stack/fresh-start-keys-2 against stack/fresh-start-keys

Reviewed `25da8bb` (new) against `0746d61` (old). No code was changed.

## Verdict: request changes

- **B1 to B5 are fixed**, and by the model. So are F1 and F6. F2, F3 and F5 are fixed in part. F4 is unchanged.
- **Plain typing with a long prompt is safe.** 24 of 24 live streams kept every key and sent the prompt once.
- **Seven new or remaining holes block.** In six of them the held prompt or the draft is sent or shown twice. In one the person's own text is cut. The old branch handles six of the seven correctly, and the seventh (an image) is F5 from the last review.
- **Most of them share one cause.** The mod finds the copy again by its text, after the timer. It should remember where the engine put it.

| # | Blocks | What happens | Proved by | Old branch |
|---|---|---|---|---|
| N1 | yes | Short prompt ("continue") and one key in the timer: the model gets "continuecheck the docs" | live | correct |
| N2 | yes | A second Enter while the move waits ends the copy: the next message goes out as "hold this worknext question" | live | correct |
| N3 | yes | A long paste or an image does not end the copy cleanly: the held prompt goes along again | live | paste correct, image wrong |
| N4 | yes | Rule 5b, then the draft is refused or starts a second switch: the next Enter sends everything again | live | correct |
| N5 | yes | The person replaces the prompt during the timer: rule 5b and the next key **cut** their new text | live | correct |
| N6 | yes | The draft ends in a space: the engine trims it, so rule 5b never matches | live | correct |
| N7 | yes, narrow | The cold button puts the draft in the box twice | kit | correct |

"Live" is the real Claude Code 2.1.358 terminal in tmux with the real mod, a stub `wipnote` that prints replies in the recorded shape, a fake model API that logs what the model got, and a second mod that logs every prompt event. "Kit" is a throwaway test with `claude plugin test`.

Line numbers are in `mods/wipnote-orchestra/hooks/register.tsx` of the new branch unless a file is named.

## Blocking

### N1. A short prompt is no longer cleaned after a key in the timer

The engine puts the dropped prompt back, and typing goes on right behind it. The old code removed the prompt at the first key, while it still was a whole line. The new code leaves the timer to the editor (rule 1). When the copy starts, the box holds "continuec". A prompt under 12 characters must be a whole line (`heldSpan`, `cold.tsx:108`), so no copy starts at all.

Enter, then typing at 150 ms a key, which is a normal speed:

```
new  model gets "continue", then "continuecheck the docs"      (2 of 2)
old  model gets "continue", then "check the docs"
```

With typing straight after Enter: new sends "no\ncontinuew check the docs", old sends "now check the docs". One key "n" in the timer and then Enter sends "continuen".

"continue", "go on", "yes" and "run tests" are all under 12 characters. This is probably the most common case of all.

### N2. A second Enter during the move ends the copy

`transition` ends the copy on every submission (`restored.ts:12`), also when the mod itself refuses that submission with "Your held prompt is moving" (line 1014). The engine then puts the text back, but nothing tracks it any more.

```
Enter, clear, Enter (dropped: moving), delivered, type "next question", Enter
new  model gets "hold this worknext question"
old  model gets "next question"
```

With only a third Enter, the prompt is sent again with no warning. The window runs from the clear to the accepted delivery. It lasts as long as Go answers `waiting`.

Fix: a submission that is dropped because a move runs must not end the copy when its text is still the recorded box.

### N3. A long paste and an image arrive as prompt.change

Claude Code folds a long paste into `[Pasted text #1 +29 lines]`. It raises `prompt.change` with origin `engine`, not `prompt.edit`. Rule 3 then ends the copy and leaves the held prompt in the box.

```
after delivery: paste 30 lines, Enter
new  model gets "hold this work\n\n<pasted_content ...>line 0 ..."
old  model gets "\n<pasted_content ...>line 0 ..."
after delivery: paste an image path, Enter
both submit "hold this work[Image #1]"
```

Pasting a log as the first act after a switch is normal. Old removed the prompt at Enter.

Fix: when the new box is the old box with text inserted outside the span, keep the copy with the new box, and take the span out at Enter. At Enter the folded paste is already expanded, so the exact comparison needs care.

### N4. Rule 5b loses its guard when the draft does not go through

Rule 5b ends the copy and sends the draft on through the rest of the hook (lines 1003 to 1010). If anything then refuses the draft, the engine puts back the **original** box, with the sent prompt in it. No copy tracks it.

```
box "hold this work and my own draft text", Enter
  toast "Left out the prompt that was already sent."
  Go refuses the draft once (ask, held)
  box again "hold this work and my own draft text"
Enter as the message asks
new  model gets "hold this work and my own draft text"
old  model gets " and my own draft text"
```

It is worse when the draft itself crosses the threshold and starts a second switch. The model then gets "hold this work", " and my own draft text", and after one more Enter "hold this work and my own draft text". Both texts ran twice. The old code returned straight after the cut, or had already cleaned the box.

The refusal can also come from `usage.fresh_start` set to ask, a prompt that is already held, the cold-cache guard in the settings hook, or another plugin. I ran the first kind live, with the stub's answer.

Fix: rule 5b is used up only when the draft was accepted. After a drop, the same copy must stand again.

### N5. Rule 5b cuts text the person wanted

This is the stale case you asked for. The box is recorded correctly, but the span in it is not the restored copy.

```
Enter "hold this work"
during the timer: ctrl+u, paste "hold this work, but only the parser"
delivered, Enter
new  toast "Left out the prompt that was already sent."
     model gets ", but only the parser"
old  model gets "hold this work, but only the parser"
```

With a key before Enter, the edit cuts it in the same way: ", but only the parser!".

The edit in the timer replaced the copy. Rule 1 ignores that edit, so at the commit the mod takes the person's own line for the copy. Old noted the overlapping edit and left the text alone. The window was 0.8 s in my run. Really it is 0.4 s plus the Go checks. It needs a quick paste, but it cuts text silently except for a toast that says something else.

### N6. A space at the end defeats rule 5b

The engine trims the submission. The recorded box is not trimmed, and the comparison is exact (`restored.ts:13`).

```
typed in the timer: " more words " , then Enter after delivery
new  model gets "hold this work more words"
old  model gets " more words"
typed in the timer: " " , then Enter
new  "hold this work" is sent a second time, no message
old  nothing is sent
```

Pausing after a space is normal when typing. Fix: compare with the trimmed box, and treat a blank rest as "only the sent prompt". Otherwise the fix would send a blank draft.

### N7. The cold button doubles the draft

`readDraft` now leaves the sent prompt out (line 319), which is right. But after the clear, `payOwed` gives the draft back through `putBack` (line 227), which reads the whole box as the person's draft. That breaks rule 8.

Kit, box "my draft\nhold this work", no new tab, `/clear` here:

```
new  box "my draft\nhold this work\n\nmy draft"
old  box "my draft\nhold this work"
```

It needs an untouched mixed box, a cold cache and no Herdr tab, so it is rare.

### One fix for N1 and N5

After the drop the engine raises `prompt.change` with origin `engine` and the exact new box. I saw it in every run. At that moment the place of the copy is certain. Record the position then, move it with each edit in the timer, and give it up when an edit overlaps it. No edit needs to change during the timer, so a veto still leaves everything in place.

## Can follow later

- **A refused delivery that works on the retry.** Rule 6 ends the copy, and the retry does not bring it back. Live: the next message goes out as "hold this worknext question". Old sent "next question". It follows your rule and needs a refused submission first, but the rule gives up too much.
- **Looking at the history.** With a mixed box, Up changes the text and ends the copy. By the code, Down brings the same box back untracked. Stash and pop does the same, and that I did run: the prompt is sent again with no message. The box shows it.
- **A failed clear after a key (rest of F2).** Kit: the box is "x" and the prompt is only in the toast. Go still holds it.
- **F4.** An append can still join two texts on one line. Nothing is lost.

## A. The earlier findings

| # | Result | By the model? | Evidence |
|---|---|---|---|
| B1 | Fixed | Yes, only `accepted` arms the guard | live: Go says "not sent yet", Enter, the model gets "hold this work". Kit `sent ["move me"]` |
| B2 | Fixed | Yes, one shot | kit, 5 turns: `["This prompt was already sent. Press Enter to send it again.","sent","sent","sent","sent"]`. Live the same, also mid-turn |
| B3 | Fixed | Yes, exact text or nothing | live: Up, Enter sends "hold this work and run the tests". Kit without any event: "hold this work again, but only the parser" passes whole |
| B4 | Fixed | Yes, rule 7 | live: returned, Enter, sent once, box stays empty |
| B5 | Fixed | Yes, every submission ends the copy, and the move test no longer reads it | kit: `clears 2, first 1, after 2` (old: `after 1`) |
| F1 | Fixed | Yes, rule 9 | live: reload after the clear with no key, then `claimed`: one delivery, and the next key cleans the box. A reload after delivery keeps the guard |
| F2 | Fixed in the timer | Yes, rule 1 | live: box "hold this workx" after the veto. Open after the commit |
| F3 | Fixed for the prompt alone | Partly | kit: no draft on stdin, and "my draft" for the mixed box. But see N7 |
| F4 | Unchanged | | |
| F5 | Half fixed | Attachments no longer skip the guard | But an image changes the box first, so the copy is gone: N3 |
| F6 | Fixed | Every phase is saved | read, and the new test lists the phases |

## B. Attack on rule 3 and rule 5b

**Emptied state: I found no event order where it survives an event that it should not.**

- Stash then pop, ctrl+c then Up, ctrl+c then a paste of the same text, stash then another prompt: each ended it, live.
- Only a caret move leaves it standing, and that changes no text.
- The engine can merge changes ("one per batch") and sometimes raises the submission before the clear. Both orders end correctly.

**Rule 5b: the recorded text was never stale in my runs, but it fails in three other ways.** The span can be the person's own text (N5), the comparison can miss (N6), and the use can be spent on a draft that never went out (N4).

A key that lands between the read of the box (line 964) and the start of the copy makes the record stale. That is safe: the next Enter does not match, and the next edit uses the live box.

**Fuzz.** 60,000 runs of up to 6 events against an independent model that tags the copy's characters. It covered 3,022 cleaned edits, 454 drops, 1,659 drafts and 98,444 passed submissions, with no difference. My first version reported differences. They came from the test model losing its tags, and from drafts that repeat the held prompt word for word on their own line, where the wrong one of two equal lines can go. I left those drafts out of the final run. So `restored.ts` does what its rules say. The holes are in the rules and in the wiring.

**Typing.** 45 random letters at 15, 40 or 80 ms from Enter on, prompt "hold this work": new 24 of 24, old 16 of 16.

## C. Code against the model

**One matcher: yes.** `heldSpan` is behind `withoutHeld`, `editHeld`, `placeReturned` and `returnPrompt`.

**One place that ends the copy: yes for the decision.** `transition` decides and `updateCopy` stores. Two lines write beside it, and neither ends a copy.

| Where | What |
|---|---|
| 842 `updateCopy` | The only change of a live copy, in memory and in `$.state` |
| 856 `resumeMove` | Loads it, past `transition` |
| 981 `clearForSwitch` | Saves it again after the clear, past `transition` |
| 970 | Start |
| 897 `finishMove` | Accepted, or end |
| 887, 940 | End after a failed step or a refused delivery |
| 989 | `prompt.change` |
| 995 | `prompt.edit` |
| 1003 | `prompt.submit` |
| 1064 `session.end` | End when no move runs |
| 319 `readDraft` | Read through `ownDraft` |

**Can the move and the copy disagree?**

- The copy never decides anything about a running move. An unaccepted copy can neither drop nor cut.
- A move can run on without its copy, after N2 or a refused delivery. The move then ends well and the box is left unguarded.
- Rule 5b can start a new move for the draft while the box still shows the old text (N4). This is the one real conflict.
- Rule 8 is not met in `payOwed` (N7).

## D. The test kit

**The claim is only partly true.** `engine()` in `freshkit.ts:139` still empties the box on `/clear`. Only the `terminal()` helper in `restored.test.ts` puts it back, along with the tests that do so themselves.

| Point | Real engine | Kit |
|---|---|---|
| Box through `/clear` | Kept | Emptied by default |
| Enter | Clear change, then submission. Sometimes the reverse, sometimes merged | `enter()` always clear first. Some tests submit first |
| After a drop | `prompt.change`, origin `engine`, with the text put back | No event, and the box is not refilled |
| Submission text | Trimmed | As given. Hides N6 |
| Long paste, image | `prompt.change`, origin `engine` | Not covered. Hides N3 |
| `/clear` | `session.end` during it, and `$.state` starts empty | Neither, unless a test does it by hand |

The order clear, submission, drop is right for the usual case. The missing event after the drop is the important gap, because N2 and N4 happen there.

## E. docs/design/fresh-start.md

Step 3 describes the code well, including the drop, the draft, attachments and manual handoff. These lines need work:

- "Once the mod commits to clearing, it tracks the restored copy": not when a short prompt already has a key behind it (N1). The line about 12 characters does not say what then happens.
- "If the box also holds a draft, the mod sends just the draft": not after trailing space (N6), and it does not say what happens when the draft is refused (N4).
- "A history recall, undo or other write that changes the text also ends tracking": true, but it should name a long paste and an image, where the prompt then goes along again.
- Missing: an Enter during the move and a refused delivery also end the tracking.

## F. Tests and Go

- `claude plugin test mods/wipnote-orchestra`: **305 pass, 0 fail**.
- `claude plugin validate`: passed, with one warning about the README's install line.
- `git diff --stat` between the branches lists 8 files: the design page, `cold.tsx`, `register.tsx`, `restored.ts`, `types/index.d.ts` and three test files. **No Go file changed.**

## Not checked

- Remote Control, the desktop app, vim mode, dictation and prompt suggestions in a live terminal. Ctrl+R search was tried, but the search began with the box text and found nothing.
- The real Go binary with the real mod. Go was a stub, so N4's refusals and the time of the Go checks in N5 come from the stub.
- Undo did nothing to the restored copy in my run, so the undo origin was never seen.
- A clear that fails in a live terminal. Only the kit ran it.
- A reload at the exact moment of a submission.
- Go tests and the quality gate, because no Go changed.

## Throwaway runs

Not committed. `P` is "hold this work", and the stub delays the last Go check by the time given.

```
N1  Enter "continue"; 250 ms; type "check the docs" at 150 ms a key; Enter
N2  Enter P; Go answers the poll after 1.5 s; Enter after the clear; wait for delivery; type; Enter
N3  Enter P; wait for delivery; paste 30 lines; Enter
N4  Enter P; check 1.2 s; type " and my own draft text"; wait for delivery; Enter (refused); Enter
N5  Enter P; check 0.8 s; ctrl+u; paste P + ", but only the parser"; wait for delivery; Enter
N6  Enter P; check 1 s; type " more words "; wait for delivery; Enter
N7  kit: box "my draft\n" + P; switch; press the cold button; reply without a tab; /clear runs here
```

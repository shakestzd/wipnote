# Moving a session to a fresh one without typing

This page records what was tested on 2027-01-01 with Claude Code 2.1.358. It answers one question: can wipnote move a session to a fresh one when the person types nothing?

## Result

A mod can do it in a terminal. It drops the prompt, runs `/clear`, then sends the prompt to the fresh session. The settings hooks that wipnote already uses fire on both sides of the move.

| Surface | Method | Result | Typing needed |
|---|---|---|---|
| Terminal, session started with the mods folder | Mod runs `/clear` after a dropped prompt, then submits the prompt | Works | None |
| Terminal, session started with the mods folder | Mod runs `/clear` at the end of a turn, then submits a prompt | Works | None |
| Terminal, no mod loaded | Hooks only | A hook cannot clear a session | One `/clear` |
| Herdr pane | Same as terminal | Not run | Unknown |
| Desktop app | Mod runs `/clear` | Not run | Unknown |
| Herdr, new tab with `wipnote claude --handoff-from` | Existing fresh-start button | Exists, not timed here | One press today |
| Codex | None found in `codex exec --help` | No way to switch a running session | Unknown |
| Antigravity | None found in `agy --help` | No way to switch a running session | Unknown |

## What the terminal test showed

The test used a throwaway mod and a session started with `claude --plugin-dir`. Each run first gave the model a code word. A session that still knew the word did not move.

1. Call `$.command.run({ command: 'clear' })` inside a `prompt.submit` hook. The engine refuses it. The message says the call would wait on the turn the hook holds. It names `turn.complete` as the place to run it.
2. Return `{ drop }` from the `prompt.submit` hook and run `/clear` 400 ms later with `$.clock.after`. The clear succeeds.
3. Read the prompt box after the clear. It still holds the dropped text, so the mod must empty it with `$.prompt.fill`.
4. Call `$.prompt.submit({ text, asUser: true })`. The fresh session receives the prompt and answers it. The answer showed no memory of the code word.
5. Read the settings hooks. `SessionEnd` fired for the old session with reason `clear`. `SessionStart` fired for a new session id with source `clear`, before the prompt was submitted.

The mod's own `session.start` hook did not fire again after the clear. A mod that needs the new session id must read it another way.

## How delivery works

Claude checks the next typed prompt at 250,000 tokens. The cold cache guard runs first.
The mod asks Go to check readiness again before clearing. The fresh start button and command use the same check.
Only an explicit manual `--force` can override a veto.

The source session stores one file per request. Each file holds the text, its digest, a delivery ID and a version.
A source lock protects the version check and atomic replacement. The destination index points to that file.
The index alone cannot authorize submission.

### State transitions

| State | Allowed next states | What happens |
|---|---|---|
| New request | held | Save the prompt before dropping the submission. |
| held | approved, cleared, returned | Wait for approval or a typed `/clear`. |
| approved | held, cleared, returned | Wait up to 30 seconds for the clear. Resume or a failed clear restores manual pickup. |
| cleared | owned, returned | Bind one destination. Retry the existing ownership move until its receipt confirms that destination. |
| owned | owned, cleared, delivered, returned | Show the prompt and record what was written. A `/clear` of the destination starts the next hop. |
| delivered | None | The prompt ran. Remove the text. Keep the digest to reject replay until the turn ends. |
| returned | returned | Give the text back to the person with a reason. Record which session showed it. Never submit it automatically. |

### One entry function

`recoverDeliveries` runs at session start, prompt submission and turn end, for each mod poll, and when the mod asks about a new prompt.
It finds the record, calls `reconcile` with the current facts and writes only changes.

It finds the record by every key that can exist:

1. The index in the fresh session.
2. The ownership route to the fresh session.
3. The clear marker of this process, which names the source and the delivery ID.
4. The source session's own records.

A fresh session that lost its `SessionStart` therefore finds its record at the next prompt or turn end.
A poll waits ten seconds before it binds such a record, because the start hook can also give the model the handoff.

The function returns effects: text for the model, a notice for the person, a block and receipts.
A test reads the source and fails when a caller drops them.

### Acknowledgement

The text stays on the record until the prompt ran. Three facts prove that, in this order:

1. A response with the text was written to Claude Code. The writer redeems a receipt after the write, never before.
2. A prompt hook let a submission through with that text in the conversation.
3. A turn ended, or the model answered after that submission.

Until then each prompt attaches the text again. A repeated attachment says that the text was shown before and must run only once.
An automatic prompt that was sent but not confirmed is blocked once. The message says to send it again to run it again.

### Returned prompts

| Cause | Who can cause it |
|---|---|
| Ten minutes passed | The source or the fresh session, also after the record was bound |
| The person kept the session (`wipnote usage keep`) | Either session |
| Another prompt went first | The fresh session |
| The person cancelled the switch | The source or the mod |

Both sessions show a returned prompt once. The mod also shows it and puts the text in the prompt box when that is empty.
The text never enters the model context. A queued request comes back the same way, so it cannot run as a surprise turn.
If the prompt was sent before it came back, the notice names the session to check first.
The handoff outlives the prompt. A `/clear` after expiry or a cancellation still gets the brief and the claim.

When a move is not finished, the message says that the prompt has not run and names `wipnote usage keep`, which releases it.
When another session took the work, no switch is offered.

### Crashes and races

The fresh session writes its index before it binds the destination. If ownership already moved, recovery checks the receipt and finishes the move.
An unchanged session ID means that the mod must wait. A dropped submission can retry at turn end.
A changed digest triggers a warning instead of replay.
A cancellation can cross the final check while the engine runs the clear. The fresh session then shows the returned prompt.

With hooks alone, type `/clear` once. The fresh session receives the prompt as context. Send a follow-up to start the turn.
For an uncertain tab launch, the tab and the manual fallback compete for one file. Only the winner gets the prompt.
If the fallback wins, the mod shows the prompt and puts it in the prompt box when that is empty.

### Settings

`fresh_start: "off"` turns off the switch. It also turns off the handoff at the threshold and the readiness check.

## Limits of the terminal experiment

The original experiment did not test the desktop app, Herdr, attachments, interruptions, repeated Enter or a failed clear.
It checked only the help text for Codex and Antigravity.

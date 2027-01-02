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
| owned | owned, delivered, returned | Resume switches to manual pickup. The prompt hook accepts the automatic text or a manual follow-up. |
| delivered | None | Remove the text. Keep the digest to reject replay until the turn ends. |
| returned | None | Give the text back to the person with a reason. Never submit it automatically. |

Go runs `reconcile` at session start, turn end, prompt submission and each mod poll.
It checks the current facts and writes only changes. Terminal records leave the queue.
After ten minutes, an unfinished request goes back to the person. A changed digest triggers a warning instead of replay.

The clear marker pairs the source session and delivery ID with the next clear in the same process.
The fresh session writes its index before binding the destination. If ownership already moved, recovery checks the receipt and finishes delivery.
An unchanged session ID means the mod must wait. A dropped submission can retry at turn end.

A cancellation can cross the final check while the engine runs the clear.
The fresh session shows the returned prompt to the person. It keeps that text out of the model context.
The hook also returns queued requests as text so they cannot run as surprise turns.

With hooks alone, type `/clear` once. The fresh session receives the prompt as context. Send a follow-up to start the turn.
For an uncertain tab launch, the tab and the manual fallback compete for one file. Only the winner gets the prompt.

## Limits of the terminal experiment

The original experiment did not test the desktop app, Herdr, attachments, interruptions, repeated Enter or a failed clear.
It checked only the help text for Codex and Antigravity.

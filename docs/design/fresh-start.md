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

## What this means for the design

- The switch belongs at prompt submission. A clear at the end of a turn removes the answer the person is still reading.
- The prompt never needs to be held on disk for this path. The mod keeps it in memory for under a second. The held-prompt file stays as the fallback when the mod is absent or the clear fails.
- Every session that `wipnote claude` starts loads the mods folder, so the method reaches those sessions. A session started with bare `claude` has hooks only.
- wipnote's shipped mod already runs `/clear` this way for the cold-resume button. It also has a fallback that puts `/clear` in the prompt box for one Enter.

## Not tested

- The desktop app and a Herdr pane.
- A prompt with an attachment, and an interrupted submission.
- A second Enter inside the 400 ms gap, and a clear that fails.
- A blocked prompt in a terminal with no mod: whether anything returns it after a typed `/clear`.
- Codex and Antigravity beyond their help text. No page read so far shows a switch inside a running session.

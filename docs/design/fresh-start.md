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
3. Read the prompt box after the clear. It still holds the dropped text.
   A `$.prompt.fill` that replaces the box can overwrite a key typed after the read. So the mod never replaces the box during a switch.
   During the timer the editor keeps every key. A veto leaves the prompt and those keys together.
   Once the mod commits to clearing, it tracks the restored copy. The next edit removes that copy and applies the key in one operation.
   If typing stops before approval, the restored prompt can still sit inside the draft. The mod records the entire box.
   If the edit touches the prompt or the mod cannot find it, the editor keeps the entire edit. The mod stops tracking the copy.
   A history recall, undo or other write that changes the text also ends tracking.
   Enter can empty the box before Claude reports the submission. An empty box keeps the guard for just the next event.
   Once Claude accepts the mod's submission, the guard checks the next Enter against the whole recorded box.
   If the box holds only the sent prompt, the mod blocks Enter once. Press Enter again to send it.
   If the box also holds a draft, the mod sends just the draft and says it left out the sent prompt.
   The same check applies to attachments. If even one character differs, the entire submission passes through unchanged.
   Typing after a stash or clearing by hand ends tracking on the first key. Go decides whether the prompt ran.
   For example, the box can hold "n", a line break and "hold this workewdraft". Removing "hold this work" and the break leaves "newdraft".
   A prompt shorter than 12 characters must occupy a whole line. This protects a draft that starts with the same letters.
4. Call `$.prompt.submit({ text, asUser: true })`. The fresh session receives the prompt and answers it. The answer showed no memory of the code word.
5. Read the settings hooks. `SessionEnd` fired for the old session with reason `clear`. `SessionStart` fired for a new session id with source `clear`, before the prompt was submitted.

The mod's own `session.start` hook did not fire again after the clear. A mod that needs the new session id must read it another way.

## How delivery works

Claude checks the next typed prompt at the first configured threshold (`handoff_thresholds[0]`, 250,000 tokens by default). The cold cache guard runs first.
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

1. A response with the whole text was written to Claude Code. The writer checks the written bytes and redeems a receipt after the write, never before.
2. A prompt hook let a submission through with that text in the conversation. The record keeps the id of that submission.
3. That same turn ended, or the model answered it.

Claude Code gives each submission a `prompt_id`. It sends the id to `UserPromptSubmit` and to the `Stop` of the turn, and writes it as `promptId` on the prompt's transcript line.
A live capture with Claude Code 2.1.358 on 2027-01-02 showed these cases:

| Event | Its id |
|---|---|
| A prompt and the `Stop` of its turn | The same |
| A prompt that another hook refused | Its own. No `Stop` and no transcript line with that id |
| The report of a background task | Its own, in `UserPromptSubmit` and in `Stop` |

So the turn of a background task, or of any other prompt, confirms nothing. An API error and a subagent's answer are no answers either.
Without ids nothing can confirm a prompt. It then goes back to the person after ten minutes, once its turn has ended.

### Turns longer than ten minutes

A prompt does not expire while the turn it was sent in still runs. The turn has ended when one of these is known:

- Its `Stop` came. Without ids, the next `Stop` in that session counts, because turns run one by one. It does not count when the transcript shows that another turn opened since, such as the one of a background report.
- The session resumed or ended.
- The transcript shows an API error, an interruption, the next prompt or a background report with a turn of its own.
- The transcript got no line for an hour. A killed session never closes its turn.

`classifyLine` alone decides which transcript lines count. Only lines of type `user` and `assistant` are messages. Claude Code also writes copies of messages under other types, such as `api-request-blob`, and those say nothing about a turn.
A prompt or a report that arrives while the turn runs is an attachment in that turn. It opens no turn, so the turn goes on.

The source reads the transcript of the fresh session for this. If that shows no start of the turn, the prompt expires as usual.
Without ids two gaps are left. In both the source can find no start of the turn, and take the prompt back after ten minutes while its turn still runs:

- A prompt typed while the turn runs moves the time from which the start is looked for.
- A held prompt that starts with the tag of a local command, such as `<bash-stdout>`, looks like the output of that command and not like a prompt.

In both gaps the source names the session to check first. The model in the fresh session is told that the prompt was taken back, so it is told to stop work that the person still wants.

A turn that ended without a proof returns the prompt to the person only. The model did the work, so it is not told that the prompt was taken back.
`wipnote usage keep` always returns the prompt, also while its turn runs.

If the start response already supplied the full prompt, the first follow-up skips the attachment. Later prompts repeat the text until confirmation. Each repeat tells the model it saw the text before and must run it only once.
A background turn never gets the text. The hook skips the attachment when the prompt itself matches the held text.
Go checks the delivery record separately. If an automatic turn still lacks confirmation, Go can block one repeat and ask for another send.
A manual handoff can finish without sending the prompt. In that case the mod lets Enter submit it immediately.

### Long prompts

A hook response holds 8,000 characters. A prompt that does not fit is shortened, and never without saying so:

1. The full text goes to a file next to the record. Its path comes before the shortened text.
2. The model is told to read the whole file first. The person sees the same path in a notice.
3. That response gets no receipt. The record keeps the text until the transcript shows that the model read every line of the file.
4. The file goes away when the prompt ran or came back. If a crash leaves it, the next hook in either session removes it.

The handoff comes after the prompt. When it does not fit, its own path comes first.

### Returned prompts

| Cause | Who can cause it |
|---|---|
| Ten minutes passed, and its turn does not run | The source or the fresh session, also after the record was bound |
| The person kept the session (`wipnote usage keep`) | Either session, also after the fresh session showed the prompt |
| Another prompt went first | The fresh session |
| The person cancelled the switch | The source or the mod |

Both sessions show a returned prompt once. The mod also shows it and puts the text in the prompt box when that is empty.
The text never enters the model context. A queued request comes back the same way, so it cannot run as a surprise turn.
If the fresh session has the text already, the notice names that session and says to check there first. Sending the same text again in the source repeats that warning only if the notice was not shown there yet.

Taking a prompt back is final. No later turn can deliver a returned record.
The model in the fresh session can hold the text already: a response showed it, or it was sent. Each turn there then says that the prompt was taken back and must not be started, until one of those turns is known to have run.
Claude Code answers `! wipnote usage keep` with a turn that no hook can warn first. So the output of that command carries the same notice.
Sending the text again is a new request. It ends the notice once the transcript or a `Stop` shows that the model got it. Another plugin can refuse it, and then the notice stays.
The handoff outlives the prompt. A `/clear` after expiry or a cancellation still gets the brief and the claim.

When a move is not finished, the message says that the prompt has not run and names `wipnote usage keep`, which releases it.
When another session took the work, no switch is offered.

### Blocks

Every refusal ends after ten minutes, or at once with `wipnote usage keep` in the session that shows it. Both hold even when the record cannot be written.
A marker is unconfirmed when the cleared session has ended in another way since. The prompt may belong there, so the fresh session takes nothing and refuses nothing. It says where the prompt is.
The mod gives a prompt back itself when Go has not answered for eleven minutes.

### Crashes and races

The fresh session writes its index before it binds the destination. If ownership already moved, recovery checks the receipt and finishes the move.
An unchanged session ID means that the mod must wait. A dropped submission can retry at turn end.
A changed digest triggers a warning instead of replay.
A cancellation can cross the final check while the engine runs the clear. The fresh session then shows the returned prompt.

With hooks alone, type `/clear` once. The fresh session receives the prompt as context. Send a follow-up to start the turn.
For an uncertain tab launch, the tab and the manual fallback compete for one file. Only the winner gets the prompt.
If the fallback wins, the mod shows the prompt and puts it in the prompt box when that is empty.

### Settings

The default `fresh_start: "auto"` lets the terminal mod switch automatically. The `"ask"` mode waits for a manual clear. Invalid values select `"ask"`.
Setting `handoff: false` disables threshold switches.
`fresh_start: "off"` turns off the switch. It also turns off the handoff at the threshold and the readiness check.

## Limits of the terminal experiment

The original experiment did not test the desktop app, Herdr, attachments, interruptions, repeated Enter or a failed clear.
It checked only the help text for Codex and Antigravity.

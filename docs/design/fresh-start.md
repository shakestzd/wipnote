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
3. Read the prompt box after the clear. It still holds the dropped text, so the mod must take it out with `$.prompt.fill`.
   Typing during the switch surrounds it. What was typed before the drop comes first, then the dropped text on a new line, and later typing follows right behind it. The mod takes out the dropped text where it starts a line, together with the line break before it. So "n", a new line and "hold this workewdraft" become "newdraft".
   A draft can begin with the same letters as a short prompt. A prompt of fewer than 12 characters is therefore taken out only when it is a whole line. Otherwise the box stays as it is.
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

Until the confirmation each prompt that a person types attaches the text again. A repeated attachment says that the text was shown before and must run only once.
A background turn never gets the text. A prompt that is itself the held text is not attached a second time.
An automatic prompt that was sent but not confirmed is blocked once. The message says to send it again to run it again.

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

`fresh_start: "off"` turns off the switch. It also turns off the handoff at the threshold and the readiness check.

## What the report measures

`wipnote usage` prints a section named "Fresh start at the context threshold". It covers this project's threshold events and the scanned transcripts, for the last 30 days or for `--days`. `--json` holds the same figures under `fresh_start`.

```
Fresh start at the context threshold, last 30 days
  Threshold events by outcome: 20 (taken 10, held 10)
  Pick-up rate of ready handoffs: 50% (10 of 20, root sessions)
  Units per call in this project, 7 days before and after this store's first threshold event (2027-01-01 23:37 UTC): 250k before (20 calls), 31k after (20 calls), change -88%
    Counts sessions that started in the project folder, in a folder below it or in a linked worktree. Exceptions: a session in a linked worktree outside the project folder is left out once that worktree is removed; a session in another project inside the project folder counts
    Counts root sessions: every session that this store does not know as a delegate. It cannot tell these apart, so they count too: a headless run (`claude -p`) that no delegate run started; a worker that another project's store started in this project; a harness that a worker started, once its run folder is swept, 7 days after the run ended
  First-call cost of fresh sessions, median: 61k units (10 sessions)
  Reads in the first 20 calls of a fresh session: median 2, total 20 in 10 sessions, 10 of 20 repeat a file that the source session read
```

These numbers come from a test fixture, not from real use.

### A threshold event

A threshold event is one crossing. It opens when a check first finds the context at or over a configured threshold. It closes when a later check finds the context below it, for example after a compaction. The next crossing is a new event.

Its id is `<session>:<threshold>:<ordinal>`. Every record of the event carries that id, so a retry, a second held prompt or a rewritten handoff adds no event. Two logs under `.wipnote/usage/` hold the records:

- `thresholds.jsonl`: reached, not ready, failed, held, returned, kept and below, each with its reason.
- `handoffs.jsonl`: a handoff written (ready) and a handoff picked up (taken).

The outcome of an event is the furthest step it got to. Within one row of this table the latest record counts.

| Step | Outcome | Meaning |
|---|---|---|
| 5 | taken | A later session took the handoff |
| 4 | kept | The person ran `wipnote usage keep` |
| 3 | held, returned | A prompt waits for the switch, or went back to the person |
| 2 | ready, not ready, failed | A handoff was saved, missed something, or could not be written |
| 1 | reached | Nothing else happened yet |

One session can open several events:

- **Two thresholds.** A session that passes 250k and then 500k opens an event at each. A handoff belongs to the highest event that is open. A session that saves a handoff at both and then moves has two ready events and one taken, so the rate shows 1 of 2 for one session that did move. The rate is per event, not per session, and this lowers it.
- **One threshold, several times.** A context that moves around the threshold, such as 250.2k, 249.9k and 250.1k, opens an event at each crossing. There is no margin. The event count goes up. The rate changes only when a handoff was saved for the later events too.

### A root session

Every figure below covers root sessions, and all of them use one rule. The same rule decides which events the outcome line counts as in delegate sessions. It is in `core/usage/rootsession.go`. A root session has its own top-level transcript and is not known to this store as a delegate. The store knows a delegate from any of these:

- its session id is in the delegation ledger
- its hooks wrote into a run folder under `.wipnote/delegate/runs/`. This also covers a harness that a worker started itself
- its threshold event was recorded with `root: false`

The store cannot tell these from a person's session, so they count as root sessions:

- a headless run (`claude -p`) that no delegate run started
- a worker that another project's store started in this project
- a harness that a worker started, once its run folder is swept, 7 days after the run ended

More of such runs in one of the two weeks moves the units per call. The report names all three below the figure. The list is `RootExceptions` in `core/usage/rootsession.go`, and a test compares this page with it.

### A session of this project

One function decides whether a transcript belongs to the project: `Project.Owns` in `core/usage/project.go`. The units per call, `--this-project` and "Continue last session" in the launcher all ask it. It reads the folder that Claude Code filed the transcript in, and the folder that the session started in, which is the first `cwd` in the transcript. Symlinks are resolved first, in the project folder and in the `cwd`.

| The session started in | Belongs to the project when |
|---|---|
| The project folder or a folder below it, such as `.claude/worktrees/<id>` | The transcript folder also has the encoded project path as its prefix. That name alone is not enough: `/x/proj` and `/x-proj` encode alike |
| A linked worktree anywhere else | Git names the project folder as its main checkout. The hooks of that session write to the store of the same checkout |
| Any other folder, or a transcript without a `cwd` | Never |

A subagent belongs where its session does.

The rule gets these wrong:

- a session in a linked worktree outside the project folder is left out once that worktree is removed
- a session in another project inside the project folder counts

Git can no longer say where a removed worktree belonged. A worktree inside the project folder keeps counting after it is removed, because its path is enough. The report names both cases below the figure, from `ProjectExceptions`.

A session of a renamed project folder keeps its old `cwd`, so it no longer belongs to the project. The report then shows no calls before, and no change.

### The figures

| Figure | Definition |
|---|---|
| Pick-up rate | Events whose handoff was taken, over events with a ready handoff. Only events that opened in the window, in root sessions. A subagent never opens an event, and a delegate worker's events are left out of the rate. A handoff that still waits counts as ready. Shown from 10 ready handoffs |
| Units per call | Units over calls of root sessions of this project, in the 7 days before and the 7 days after the switch. The switch time belongs to this store, so calls of other projects never count here, with or without `--this-project`. Sessions in a worktree of the project count, see "A session of this project". The switch is the time of the first threshold event in this store, because only the version that switches by default records one. An event time from before v0.109.0 was published is ignored: no build could record one then, so the clock was wrong (`firstEventPossible`) |
| First-call cost | Median units of the first API call of each root session that took a handoff in the window, whatever led to that handoff. An API error is no call |
| Reads | Read calls in the first 20 API calls of those sessions. A repeat is a file that the source session itself read before the fresh session took over. Files that only its subagents read do not count, and neither do sessions whose source has no transcript |

The minimum sample and the windows are named values in `core/usage/freshstart.go`. `SwitchedAt` in that file returns the switch time.

Two Reads name the same file when their paths lead to the same file after resolving symlinks. A file that is gone is compared by the path alone. A copy in a worktree is a different file, so work that moves between a checkout and a worktree shows fewer repeats.

### The estimate in the notices

The notice at the threshold and the cold-cache notices use the same first-call median, always over the last 30 days. Below 10 measured sessions they use `usage.fresh_session_tokens`, priced as a cache write at the rate that the session pays. Each notice says which of the two it shows, and so does the band: `fresh start ~61k (measured)` or `(configured)`.

One measurement serves every notice and the band for up to an hour (`estimateMaxAge`). It is saved in `.wipnote/usage/fresh-estimate.jsonl`. A measurement opens one transcript per fresh session, and the median of 30 days hardly moves in an hour. So the notices can switch from the configured to the measured value up to an hour late. When the file cannot be read or written, the value is measured again and the hook goes on. A prompt that shows no cost does not ask for the estimate.

The file is replaced in one step. A kill in the middle can leave a temporary file next to it. Git ignores that file through the managed `.wipnote/.gitignore`, which a store gets or updates at the next session start. The next measurement removes it once it is over an hour old.

Until this change the notices always showed 30,000 tokens at the 5-minute rate, which is the 38k units that people saw.

### The 7-day comparison is a later check

The switch time is different in each store. The check is due 7 days after it, and the report prints that moment with its time, in UTC. Until then it prints the calls so far and no change. In a store without a threshold event it prints that no switch was seen, and no comparison.

Run `wipnote usage` after the due time and within 23 days of the switch, while the default 30 days still cover both weeks. After that pass a larger `--days`. Claude Code deletes old transcripts, so a late check can miss part of the first week.

The comparison shows what changed, not why. It cannot tell the switch from other changes in those weeks. The first event comes when a session first reaches a threshold, so the version can be older than the switch time. Days between the two count as "before".

A store with `fresh_start: "ask"` records events too, but it never switches by default. The report then says next to the figure that this store asks. It goes by the setting at the time of the report. With `fresh_start: "off"` it says that the switch is off now. The calls after the switch time can then come from both settings.

#### A wrong clock after the floor

A time before v0.109.0 is ignored, but a wrong time after it is not. Take a store that really began on 2027-02-10 and has one event from 2027-01-05. That event is the switch time for good. The default report then says that `--days` does not reach back. With a larger `--days` it compares the wrong two weeks. To repair it, remove the lines of that event from `.wipnote/usage/thresholds.jsonl`.

No rule finds such an event from the records:

- **The session's own calls.** They carry the time of the same clock. When the clock was wrong for the whole session, calls and event agree.
- **An event no later than the first call of its session.** A right event always comes after that call, because a session needs many calls to reach a threshold. This rule would drop almost every right event.
- **An event before the first call of its session.** That shows that the clock moved, not which of the two times is wrong. A clock that ran ahead at the first call and was then set right gives the same picture, and there the event is the right one.
- **The order of the log.** A time that goes back between two lines shows the same, with the same doubt. A wrong first event, the usual case, has no line before it. After it, the log looks like that of a store that was quiet for five weeks.

### Limits

- Events are recorded from this version on. Earlier handoffs have no event id, so they count for the first-call cost and the Reads, but not for the pick-up rate.
- A record or transcript that cannot be read is listed with its path at the end of the report.

## Limits of the terminal experiment

The original experiment did not test the desktop app, Herdr, attachments, interruptions, repeated Enter or a failed clear.
It checked only the help text for Codex and Antigravity.

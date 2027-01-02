# Moving a session to a fresh one without typing

This page records what was tested on 2027-01-01 with Claude Code 2.1.358. It answers one question: can wipnote move a session to a fresh one when the person types nothing?

## Result

A mod can do it in a terminal. It drops the prompt, runs `/clear`, then sends the prompt to the fresh session. The settings hooks that wipnote already uses fire on both sides of the move.

| Surface | Method | Result | Typing needed |
|---|---|---|---|
| Terminal, session started with the mods folder | Mod runs `/clear` after a dropped prompt, then submits the prompt | Works | None |
| Terminal, session started with the mods folder | Mod runs `/clear` at the end of a turn, then submits a prompt | Works | None |
| Terminal, no mod loaded | Hooks only | A hook cannot clear a session | One `/clear` |
| Herdr pane | Same as terminal | Works, run on 2027-01-02 with a lowered threshold | None |
| Desktop app | Hooks only: the mod switches by itself only in a terminal | Not run. The hook path is the one proved in the terminal with no mod | One `/clear`, by the code |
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

The hook tries every key that can identify the record.

1. Check the index in the fresh session.
2. Follow the ownership route to the fresh session.
3. Read this process's clear marker for the source and delivery ID.
4. Check the source session's own records.

A fresh session that lost its `SessionStart` therefore finds its record at the next prompt or turn end.
A poll waits ten seconds before it binds such a record, because the start hook can also give the model the handoff.

The function returns effects: text for the model, a notice for the person, a block and receipts.
A test reads the source and fails when a caller drops them.

### Acknowledgement

The record keeps the text until the prompt runs. Check these three facts in order.

1. Verify that the writer sent Claude Code the whole response. The writer checks the bytes before redeeming a receipt.
2. Check that a prompt hook allowed a submission with that text in the conversation. The record keeps its id.
3. Confirm that the same turn ended or the model answered it.

Claude Code gives each submission a `prompt_id`. It sends the id to `UserPromptSubmit` and to the `Stop` of the turn, and writes it as `promptId` on the prompt's transcript line.
A live capture with Claude Code 2.1.358 on 2027-01-02 showed these cases:

| Event | Its id |
|---|---|
| A prompt and the `Stop` of its turn | The same |
| A prompt that another hook refused | Its own. No `Stop` and no transcript line with that id |
| The report of a background task | Its own, in `UserPromptSubmit` and in `Stop` |

So the turn of a background task, or of any other prompt, confirms nothing. An API error and a subagent's answer are no answers either.
Without ids nothing can confirm a prompt. The person gets it back after ten minutes, once its turn ends.

### Turns longer than ten minutes

A prompt stays valid throughout its turn. Turns run one by one, but a background report can start a separate turn. Any of these signals marks the end of the turn.

- Its `Stop` arrives. Without ids, the next `Stop` counts unless the transcript shows another turn began.
- The session resumed or ended.
- The transcript shows an API error, an interruption, the next prompt or a background report starting its own turn.
- The transcript stays silent for an hour. A killed session never closes its turn.

`classifyLine` alone decides which transcript lines count. Only lines of type `user` and `assistant` are messages. Claude Code also writes copies of messages under other types, such as `api-request-blob`, and those say nothing about a turn.
A prompt or a report that arrives while the turn runs is an attachment in that turn. It opens no turn, so the turn goes on.

The source reads the transcript of the fresh session for this. If that shows no start of the turn, the prompt expires as usual.
Without ids the source can miss the start of a turn in two cases. It can then take the prompt back after ten minutes while its turn still runs.

- Typing another prompt during the turn shifts the start of the search window.
- A held prompt starting with a local command tag such as `<bash-stdout>` looks like command output.

In both cases the source names the session to check first. The fresh session tells the model about the return and asks it to stop work the person still wants.

If the turn ends without proof, only the person gets the prompt back. The model did the work, so it gets no return notice.
`wipnote usage keep` always returns the prompt, also while its turn runs.

If the start response already supplied the full prompt, the first follow-up skips the attachment. Later prompts repeat the text until confirmation. Each repeat tells the model it saw the text before and must run it only once.
A background turn never gets the text. The hook skips the attachment when the prompt itself matches the held text.
Go checks the delivery record separately. If an automatic turn still lacks confirmation, Go can block one repeat and ask for another send.
A manual handoff can finish without sending the prompt. In that case the mod lets Enter submit it immediately.

### Long prompts

A hook response holds 8,000 characters. When a prompt exceeds that limit, the hook warns about the cut and follows these steps.

1. Save the full text beside the record. Put its path before the shortened text.
2. Tell the model to read the whole file first. Show the person the same path in a notice.
3. Skip the receipt. Keep the text until the transcript shows the model read every line of the file.
4. Remove the file after execution or return. After a crash, the next hook in either session removes it.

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
If the fresh session already holds the text, the notice names that session and says to check there first. Resending the text in the source triggers the warning only if the source never showed it before.

Taking a prompt back is final. No later turn can deliver a returned record.
The model in the fresh session may already know the text from a response or submission. Each turn there tells the model that the source took the prompt back and warns against starting it. The warning continues until the session confirms that one such turn ran.
Claude Code answers `! wipnote usage keep` with a turn that no hook can warn first. So the output of that command carries the same notice.
Sending the text again is a new request. It ends the notice once the transcript or a `Stop` shows that the model got it. Another plugin can refuse it, and then the notice stays.
The handoff outlives the prompt. A `/clear` after expiry or a cancellation still gets the brief and the claim.

Until a move finishes, the message says the prompt did not run and names `wipnote usage keep`, which releases it.
When another session took the work, the hook offers no switch.

### Blocks

Every refusal ends after ten minutes. Run `wipnote usage keep` in the session showing the refusal to end it immediately. Both options work even if the hook cannot write the record.
If the cleared session later ends another way, the marker lacks confirmation. The prompt may belong there, so the fresh session takes nothing and refuses nothing. It says where the prompt is.
The mod returns the prompt itself after eleven minutes without an answer from Go.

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

## What the report measures

`wipnote usage` prints a section named "Fresh start at the context threshold". It covers this project's threshold events and the scanned transcripts, for the last 30 days or for `--days`. `--json` holds the same figures under `fresh_start`.

```
Fresh start at the context threshold, last 30 days
  Threshold events by outcome: 20 (taken 10, held 10)
  Pick-up rate of ready handoffs: 50% (10 of 20, root sessions)
  Units per call in this project, 7 days before and after this store's first threshold event (2027-01-01 23:37 UTC): 250k before (20 calls), 31k after (20 calls), change -88%
    Counts sessions that started in the project folder, in a folder below it or in a linked worktree. Exceptions: removing a linked worktree outside the project folder excludes its sessions; a session in another project inside the project folder counts
    Counts root sessions: every session that this store does not know as a delegate. It cannot tell these apart, so they count too: a headless run (`claude -p`) that no delegate run started; a worker that another project's store started in this project; a harness that a worker started, once the host removes its run folder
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

One session can open several events.

**Two thresholds.** Crossing 250k and then 500k opens an event at each threshold. Each handoff belongs to the highest open event. Saving a handoff at both thresholds and then moving gives two ready events and one taken. Counting events lowers the rate to 1 of 2 even though the session moved.

**One threshold, several times.** A context of 250.2k, 249.9k and then 250.1k opens an event at each crossing. There is no margin. Each crossing raises the event count. Later events change the rate only if the session also saves a handoff for them.

### A root session

Every figure below covers root sessions, and all of them use one rule. The same rule decides which events the outcome line counts as in delegate sessions. It is in `core/usage/rootsession.go`. A root session has its own top-level transcript and is not known to this store as a delegate. The store knows a delegate from any of these:

- its session id is in the delegation ledger
- its hooks wrote into a run folder under `.wipnote/delegate/runs/`. This also covers a harness that a worker started itself
- the hook recorded its threshold event with `root: false`

The store cannot tell these from a person's session, so they count as root sessions:

- a headless run (`claude -p`) that no delegate run started
- a worker that another project's store started in this project
- a harness that a worker started, once the host removes its run folder

The host uses `delegate.keepDays` to decide when to remove run folders. The default is 7 days.

More of such runs in one of the two weeks moves the units per call. The report names all three below the figure. The list is `RootExceptions` in `core/usage/rootsession.go`, and a test compares this page with it.

### A session of this project

`Project.Owns` in `core/usage/project.go` decides whether a transcript belongs to the project. Units per call, `--this-project` and "Continue last session" in the launcher all use it. It checks where Claude Code filed the transcript and where the session started. The first `cwd` in the transcript gives that starting folder. The function first resolves symlinks in the project folder and the `cwd`.

| The session started in | Belongs to the project when |
|---|---|
| The project folder or a folder below it, such as `.claude/worktrees/<id>` | The transcript folder also has the encoded project path as its prefix. That name alone is not enough: `/x/proj` and `/x-proj` encode alike |
| A linked worktree anywhere else | Git names the project folder as its main checkout. The hooks of that session write to the store of the same checkout |
| Any other folder, or a transcript without a `cwd` | Never |

A subagent belongs where its session does.

The rule gets these wrong:

- removing a linked worktree outside the project folder excludes its sessions
- a session in another project inside the project folder counts

Git can no longer say where a removed worktree belonged. For a worktree inside the project folder, the path alone still counts after removal. The report names both cases below the figure, from `ProjectExceptions`.

A session of a renamed project folder keeps its old `cwd`, so it no longer belongs to the project. The report then shows no calls before, and no change.

### The figures

| Figure | Definition |
|---|---|
| Pick-up rate | Events whose handoff was taken, over events with a ready handoff. Only events that opened in the window, in root sessions. A subagent never opens an event, and a delegate worker's events are left out of the rate. A handoff that still waits counts as ready. Shown from 10 ready handoffs |
| Units per call | Units over calls of root sessions of this project, in the 7 days before and the 7 days after the switch. The switch time belongs to this store, so calls of other projects never count here, with or without `--this-project`. Sessions in a worktree of the project count, see "A session of this project". The switch is the time of the first threshold event in this store, because only the version that switches by default records one. An event time from before v0.109.0 was published is ignored: no build could record one then, so the clock was wrong (`firstEventPossible`) |
| First-call cost | Median units of the first API call of each root session that took a handoff in the window, whatever led to that handoff. An API error is no call |
| Reads | Read calls in the first 20 API calls of those sessions. A repeat is a file that the source session itself read before the fresh session took over. Files that only its subagents read do not count, and neither do sessions whose source has no transcript |

The minimum sample and the windows are named values in `core/usage/freshstart.go`. `SwitchedAt` in that file returns the switch time.

Two Reads match when their paths lead to the same file after resolving symlinks. For a missing file, the report compares paths alone. A worktree copy counts as a different file. Moving work between a checkout and a worktree therefore reduces repeats.

### The estimate in the notices

Threshold and cold-cache notices estimate the median first-call cost over the last 30 days.
They read only the first 8 MB of each transcript. The report scans whole transcripts over the `--days` window.
A later first call can count in the report and miss the notice sample. Below 10 measured sessions they use `usage.fresh_session_tokens`, priced as a cache write at the rate that the session pays. Each notice says which of the two it shows, and so does the band: `fresh start ~61k (measured)` or `(configured)`.

The hook saves one measurement in `.wipnote/usage/fresh-estimate.jsonl` for all notices and the band for up to an hour (`estimateMaxAge`). Each measurement opens one transcript per fresh session. The median over 30 days hardly moves in an hour. Notices can therefore switch from the configured value to the measured value up to an hour late. If the hook cannot read or write the file, it measures again and continues. A prompt that shows no cost skips the estimate.

The hook replaces the file in one step. A kill midway can leave a temporary file beside it. Git ignores that file through the managed `.wipnote/.gitignore`, which the store creates or updates at the next session start. The next measurement removes the temporary file once it exceeds an hour in age.

### The 7-day comparison is a later check

The switch time is different in each store. The check is due 7 days after it, and the report prints that moment with its time, in UTC. Until then it prints the calls so far and no change. In a store without a threshold event it prints that no switch was seen, and no comparison.

Run `wipnote usage` after the due time and within 23 days of the switch, while the default 30 days still cover both weeks. After that pass a larger `--days`. Claude Code deletes old transcripts, so a late check can miss part of the first week.

The comparison shows what changed, not why. It cannot tell the switch from other changes in those weeks. The first event comes when a session first reaches a threshold, so the version can be older than the switch time. Days between the two count as "before".

A store with `fresh_start: "ask"` records events too, but it never switches by default. The report then says next to the figure that this store asks. It goes by the setting at the time of the report. With `fresh_start: "off"` it says that the switch is off now. The calls after the switch time can then come from both settings.

#### A wrong clock after the floor

`FreshLog.SwitchedAt` picks the earliest threshold event at or after the release of v0.109.0. It never compares events with session calls. Suppose a store began on 2027-02-10 but contains an event from 2027-01-05. That event fixes the switch time until you repair the log. The default report says `--days` does not reach back. A larger `--days` compares the wrong two weeks.

To repair the log, remove that event’s lines from `.wipnote/usage/thresholds.jsonl`. An app-owned store keeps that file under `~/.wipnote/projects/<encoded path>/.wipnote/usage/`.

The records alone cannot reliably identify the wrong timestamp.

- **Shared clock.** A clock error throughout the session shifts both calls and events together.
- **Event after the first call.** Reaching a threshold normally takes many calls. That order alone proves nothing.
- **Event before the first call.** Someone could correct a fast clock between the call and a valid event.
- **Log order.** A backward jump cannot identify the wrong entry.

The usual case involves the first event, which has no predecessor. The log then looks like a store that stayed quiet for five weeks.

### Limits

- Versions after v0.109.0 record events. Earlier handoffs lack ids and count toward first-call cost and Reads only.
- The report lists paths to unreadable records and transcripts at the end.

## Limits of the terminal experiment

The original experiment did not test the desktop app, Herdr, attachments, interruptions, repeated Enter or a failed clear.
It checked only the help text for Codex and Antigravity.

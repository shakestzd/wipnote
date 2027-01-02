# wipnote-orchestra (dev mod)

A Claude Code mod (function hooks) that turns the line under the prompt into an orchestration band: where you are, what is being worked on, how the subagents are getting on with it, and a count of the project's `wipnote delegate` runs. A Runs pane (`/runs-pane`) lists those runs, and each row opens to its details and whole answer. It also draws `wipnote-ref` fences in replies as work-item cards. It replaces the former wipnote-cards mod.

```
⏵⏵ auto mode on · (shift+tab to cycle) · esc to interrupt · ← for agents        ← Claude Code's own hint line, unchanged
  5h 42% resets 9:40 PM   7d 83% resets Fri 3:00 PM    Tue 20 · 7:40 PM        ← usage limits, then the clock
 ionna-rca   main !3 ⇡1  ✻ Opus 5.5  ctx 33%  Raw-data RCA agents [1/46]  → Routine setup script  ◉ 3 agents · ✔ 12 ✘ 1  ⇄ 1 live · 2 waiting on you · 1 ended 
   ⚠ Explore no tool call for 6m12s  Survey workbench types  ↳ $ npm test         ← needs a look
   ▸ Routine setup script 2/5 steps   ● 2 running  ✔ 1 done                     ← agents by work item
```

## What it shows

| Row           | Content                                                                                                                                                                                                                                              | Source                                                                             |
| ------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| Hint          | Claude Code's hint line exactly as it draws it (the mode pill stays beside it)                                                                                                                                                                       | `PromptHint` props                                                                 |
| Limits        | each rate-limit window (`5h`, `7d`, `spend`): % used, green/amber/red at 50/80, local reset time; then the clock: weekday, day of the month, local time (without a limits row, in compact or before limits are known, the clock is the last segment) | `$.session.usage().rateLimits`, `timeZone`                                         |
| Segments      | repo/worktree name · git branch, dirty count, ahead/behind · model · context % · per track: title `[done/total]` · per work item: `→ title n/m` (steps), coloured by status · live agent count and the session's finished tally (`✔ done ✘ failed`)  | `git`, `$.session.*`, `wipnote`                                                    |
| Needs a look  | a running agent quiet for 5 min: on one call that long (`◷ one call running for …`) or with no tool call at all (`⚠ no tool call for …`), with its last call; and a failed or stopped agent for 10 min (`✘`)                                         | `tool.call`, `$.agent.list()`                                                      |
| Delegate runs | one segment for all `wipnote delegate` runs, one-shot or interactive: how many are live, how many wait on you, and how many ended in the last hour. Amber while a run waits on you. Absent with no run in view. The Runs pane lists the runs         | `.wipnote/delegate/runs/` (incl. `state.json`), `.wipnote/delegations-ledger.html` |
| Work items    | one row per work item the agents' briefs name: title, steps, and how many of its agents are running, waiting, done, failed (finished ones counted 90 s)                                                                                              | `agent.spawn`, `$.agent.list()`, `wipnote`                                         |

**No row per agent.** Claude Code's own agent panel under the prompt already lists every subagent with its time, tokens and current activity, and opens one with Enter (or from `/tasks`). The band only adds what that panel does not show: agents grouped by work item, a stall warning, failures that stay past the panel's 30 s, and a session tally.

Segments are powerline-style with rounded caps and **wrap between segments** to the pane width (re-laid out on every resize); a segment wider than the pane is cut with `…`. Every line is one truncated Text, so nothing wraps mid-row.

## wipnote integration

- **Active work items**: the session's claim from `wipnote who --json` comes first. It is read at session start, after `/resume`, `/branch` or `/clear`, and after each turn (a swap is a changed session id, folder or project variable, seen after `session.end` and on the 1 s tick; each swap clears the band and rehydrates once); when `who` fails, the last claim stays. Then come the items started by shell commands any loop runs: `wipnote <feature|bug|spike|track> start <id>` adds, `… complete <id>` removes. A subagent's work item is the first `feat-/bug-/spk-/trk-` id in its brief.
- **Titles and progress**. Every 30 seconds, the band checks store folders for changes. It runs item and track `show` commands and `wipnote status` on first use or when their folders change. It tracks up to 12 items and refreshes cached results after five minutes.
- **Open questions**. Every five seconds, the band checks the item folders. It runs `wipnote question list` on discovery, context changes, folder changes or five-minute expiry. An older CLI that rejects the format gets another attempt after five minutes.
- **Hidden band**. Turning the band off pauses item, track and status checks. Fresh start can still run a silent question list to locate the store. Showing the band refreshes its cards immediately.
- **Retries**. Failed reads wait one minute, then two, four and finally five minutes. Changed inputs trigger an earlier retry.
- **Delegate runs**: every second the mod lists `.wipnote/delegate/runs/` and reads each open run's folder (`label`, `start`, `end`, `exit`, `last.md`; see `internal/delegate/runstore`), so a run folder Go writes shows within 2 s. A run has ended once its folder has an `exit` file or its ledger row is closed (a stopped worker has no exit code). Mode, harness and name come from the run's row in `.wipnote/delegations-ledger.html`, read again only when that file changes; a folder with no row shows its label alone. The project is found as wipnote's CLI finds it: `WIPNOTE_PROJECT_DIR`, else the main checkout of a git worktree, else the nearest folder with a `.wipnote/` up from the session's directory. Files only, so it works outside herdr. The mod never writes a run file.
- The band and the cards never write to a project's store: the run reader only lists, stats and reads.
- **Usage limits**: the mod passes the limits that Claude Code reports to `wipnote usage record`: the kind, the percentage used and the reset time. wipnote keeps them in your account-wide usage history, where `delegate spawn` and `wipnote usage` read them. A session sends a changed reading at most once in ten minutes, also while the band is off.

## Cards (`wipnote-ref`)

While the mod is loaded, a one-line rule (`prompt.md`, which `wipnote claude` appends to the system prompt when it loads the mods) asks the model to end a report on a work item with a fenced block whose info string is `wipnote-ref` and whose only line is the id. The mod draws that block as a card: title, coloured status, step bar. The saved message keeps only the short block (about 10 tokens), and without the mod it still reads as an id.

- **Fetches**: when a reply with a fence is stored, right after a Bash call that runs `wipnote <kind> add-step|complete-step|start|complete <id>` on a card already drawn (so the bar moves mid-turn), after each turn (open or failed cards, stalest first, up to 10), and on start or resume for fences already in the transcript. A card is fetched again after 60 s.
- **One lookup per item**: an item that is also in the band takes its card from the band's next successful item read.
- **Failures** read as `not in this checkout (pull to update)`, `wipnote unavailable` or `details unavailable`.

The former wipnote-cards status line (`wipnote · <id> · <status> · n/m steps`) is gone: the band shows the same fields.

## Runs pane

`/runs-pane` opens a pane beside the chat that lists every delegate run, one row per run (never one per pane or split).

```
Delegate runs · 1 live · 2 waiting on you · 1 ended

Waiting on you
▸ w1  codex · interactive  ● live
  Working on it.
▾ Fix the tests  ccx · oneshot  ✘ ended exit 2
  dlg-0a0000000004 · feat-00000001
  state failed · started 8:01 AM · ended 8:02 AM · ran 30s · exit 2
  > ccx: failed in 3s
  the tests still fail
```

- **Groups**: runs sit under their Projects Overview group, in this order: Waiting on you, Ready for review, Working, Landing, Idle, Resolved. The group is the one the last `wipnote delegate list` wrote in `state.json`, which counts the run's pull request.
- **Rows**: a row shows the run's name or label, harness and mode, and `● live` or how it ended. A closed row shows the first line of `last.md` under it.
- **Open a row**: press Enter on it or click it. It shows the run id, the work item and model the ledger names, the delegate state, start and end times, the exit code, and the whole `last.md` as Markdown. A live run's answer is read again every second while its row is open. A `last.md` longer than `DETAIL_MAX` characters is cut, and the pane says so.
- **Which runs**: every live run, oldest first, then the newest `ENDED_CAP` ended runs. A closing line counts the older ones.
- **Read-only**: the pane starts, stops and answers no run. Use `wipnote delegate` for that.

## Threshold switches

With `usage.fresh_start` set to `"auto"`, the terminal mod clears a ready session and submits the held prompt once.
Choose `"ask"` for manual clearing or `"off"` to disable threshold switches.
Run `wipnote usage keep` to take back the prompt. See [threshold switches](../../docs/guides/usage-guard.md#threshold-switches).

## Fresh start (cold cache)

When the prompt cache expires, the next prompt re-sends the whole context. Every 15 seconds the mod checks for changes to the session, settings and held prompt.
The mod calls `wipnote usage cold --json` at startup, when inputs change and after the warm period expires.
A completed turn clears the offer and schedules a new read on the next check.
If the store is unknown or the signal fails, the cached result expires after five minutes.
When the cache is cold and context exceeds `usage.cold_resume_min_context`, a row above the prompt shows the cost of resuming.
It also shows a **Fresh start with handoff** button. The button (or `/fresh-start`) runs
`wipnote usage cold --fresh-start --new-session`, which checks [handoff readiness](../../docs/guides/usage-guard.md#handoff-readiness) first.
If the check fails, the button explains why and keeps this conversation.
Text you typed and did not send (the draft) goes along. It is never sent for you.

- **In Herdr**: the new session opens in its own tab, in the same space and folder, and the tab is
  shown. The tab and the session have one name: the title of the work item you go on with, else this
  session's name. It starts with the handoff and sends the prompt the usage guard held
  (`usage.cold_resume_block`) first. The draft appears in its prompt box, unsent, and leaves this box
  once the tab has opened, unless you typed something else since. This conversation is not cleared. The row stays away until the next idle gap.
- **Outside Herdr, or when Herdr refuses the tab**: `/clear` runs here. The next session picks up the handoff,
  and the held prompt and the draft are put back in the prompt. Where a mod cannot run `/clear`, the
  button puts `/clear` in the prompt for one Enter instead, and the draft comes back after it.
- **When it is unclear whether the tab opened** (Herdr did not answer, or the call failed): nothing is
  cleared. A toast asks you to look for the new tab. The draft stays in the box. If the new tab cannot
  get the held prompt any more, the toast shows it, and it comes back to the box when that is empty. The row stays, so you can press again. When the handoff was written you can also type `/clear`,
  which puts the draft and the held prompt back in the prompt, however late.
- **When the draft holds an image or folded pasted text** (`[Image #1]`, `[Pasted text #1]`): it cannot
  be carried as text, so it stays in this box and the toast says so. If no tab opened either, nothing is
  cleared.
- **When no handoff was written**: nothing opens and nothing is cleared.

The new session starts with a plain `wipnote claude`: launch flags of this one (`--auto`, `--dev`,
yolo) are not carried over. The new session takes over this session's work item claim, in a new tab
and after the button's `/clear`. To take the item back here, run `wipnote <kind> start <id> --force`.
A claim stays here when an unrelated live session also holds the item. This session's own delegate
workers may share it.

## Commands

`/fresh-start` — the Fresh start button from the keyboard.

`/runs-pane [close]` — open the Runs pane, or close it. Where no surface draws a pane, the command answers with the run count.

`/orchestra full | compact | off | above | below` — full band (with the needs-a-look and work-item rows), one segment line, hidden; draw under the prompt (default) or in the band above it.

## Files

```
.claude-plugin/plugin.json   manifest (name, types contract, timeZone option)
hooks/hooks.json             { "modules": ["./register.tsx"] }
hooks/register.tsx           hooks: session.start timer, session claim, agent.spawn (permission mode), tool.call, session.end, ui.render
hooks/swap.ts                conversation swaps (/clear, /resume, /branch): one tracker so each swap rehydrates once
hooks/refcards.tsx           wipnote-ref cards: fetch on reply and turn, the model rule, the AssistantMessage drawing
hooks/refs.ts                pure helpers for cards: fence parsing, show argv, card parsing, TTL, refresh order
hooks/band.tsx               the band's tree (pure: data + room → elements)
hooks/model.ts               pure helpers: parsing (git, wipnote, hint), agents (by work item, needs a look, tally), run state, layout (wrap, fit), formatting (time, limits)
hooks/runs.ts                delegate runs, pure: run folders, the delegations ledger, the project lookup, which runs show, the band's count
hooks/runspane.tsx           the Runs pane's tree (pure: runs + open rows → elements)
hooks/cold.tsx               the fresh-start row: `wipnote usage cold` parsing, its argv and the button
types/index.d.ts             $.state contract (PluginState['wipnote-orchestra'])
tests/*.test.ts(x)           claude plugin test suites (pure helpers + mounted band on terminal and desktop)
tests/memfs.ts               an in-memory $.fs for the run tests, logging every fs op
tests/fixtures/replies.ts    Go command replies for switch tests
tests/fixtures/runs.ts       run folders and ledger rows written by the Go run store; generated, do not edit
```

## Run it

`wipnote claude` loads it (with every mod in `mods/`) by default; `WIPNOTE_NO_MODS=1` skips the mods. On its own:

```bash
claude --plugin-dir mods/wipnote-orchestra
```

Mods draw only where Claude Code itself draws: a local terminal or a local desktop
session. A cloud session viewed in the Claude app has no drawing surface, so the band
does not show there.

## Check it

After changing switch replies, regenerate `tests/fixtures/replies.ts` with `RECORD_MOD_REPLIES=1 go test ./cmd/wipnote -run TestModReplies`.


```bash
claude plugin validate mods/wipnote-orchestra
claude plugin test mods/wipnote-orchestra     # runs tests/*.test.ts and *.test.tsx
tsc -p mods/wipnote-orchestra                 # after a load lays .claude-plugin/types/
```

`tests/fixtures/runs.ts` is written by the Go run store, ledger and renderers, and
`go test ./internal/delegate/render -run TestOrchestraFixture` fails when it drifts from
what they write. To regenerate it after a run-folder or ledger change:

```bash
WIPNOTE_UPDATE_FIXTURES=1 go test ./internal/delegate/render -run TestOrchestraFixture
```

Built on Claude Code 2.1.292 and checked on 2.1.310. The function-hooks API is early
access and changes between releases. `.claude-plugin/types/` is generated on each load
and is not committed.

It is not yet part of the generated plugin tree; shipping mods needs `build-ports` support.
The mod stays at `mods/wipnote-orchestra`, and it is tracked and shipped as part of the
`wipnote delegate` feature: its run rows replace the Claude Code run pane of the herdr pane mod, which was removed in 0.85.0.

## Settings

| Option         | Default            | Effect                                                                                                                                                                                                                                                                                                           |
| -------------- | ------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `timeZone`     | `America/New_York` | IANA zone for the clock segment and the usage-limit reset times. An unknown zone falls back to the default.                                                                                                                                                                                                      |
| `workItems`    | `active`           | `active`: only the active work item (the session's claim, else the first one started) plus one line `N in progress, M open` (project-wide counts from `wipnote status`, items only). `list`: up to `workItemRows` items, then that line. `off`: no work-item block and no count line. Anything else is `active`. |
| `workItemRows` | `3`                | With `workItems` set to `list`, the most work items drawn. A value below 1 or not a whole number is 3.                                                                                                                                                                                                           |

Set it in `/config`, or in settings under `pluginConfigs["wipnote-orchestra"].options`
(`wipnote-orchestra@inline` for a `--plugin-dir` load).

## Known limits

- **No classic hooks**: the mod reads no `classic.*` event. A managed (prepend-tier) plugin such as `cc-plugin-sec-default` continues every `classic.*` event past user-tier plugins, and Claude Code prints a transcript line for each hook it skips; with none hooked, that block costs nothing. The same plugin also continues `prompt.attachment` and `session.append` rows from the `attachment` door, so the mod hooks neither: the plan-mode attachments (`plan_mode`, `plan_mode_reentry`, `plan_mode_exit`) would never reach it there.
- **Mode pill alignment**: Claude Code draws the permission-mode pill beside the mod's tree, so the band rows are shifted left by the pill's width. Neither the `PromptHint` props (the engine cuts the pill out of `hint`) nor `SessionMode` (the footer's memory labels) carry the mode, so it is learned from a main-loop `agent.spawn`'s `permissionMode` alone. With no mode learned, a `(shift+tab …)` hint, which only shows beside a pill, takes the auto pill's width, and any other hint none. Until the first spawn, and after a shift+tab until the next one, the band can sit a few cells off: about one in plan mode (the auto fallback is 18 cells, the plan pill 17), three in accept-edits, and in auto beside a hint that does not start with `(` it is not shifted at all.
- **Usage limits** appear only with a subscription sign-in (an API key reports no windows) and after the first API response.
- **Glyphs** need a Nerd Font: powerline arrow and caps U+E0B0, U+E0B4, U+E0B6; branch U+E0A0; clock U+F017; gauge U+F0E4. The example above shows them as spaces. Write them as `\u` escapes in code, never literal: a byte-level edit tool once double-encoded the file and the engine refused the tree.
- **Colors**: hex colors fall back to the 16 ANSI colors when the terminal advertises none (`TERM=xterm`, no `COLORTERM`); set `COLORTERM=truecolor`.
- **State keys** are under the plugin name `wipnote-orchestra`: the `atom({ plugin: 'wipnote-orchestra', … })` refs in hooks/register.tsx and the `PluginState` key in types/index.d.ts change together with the manifest's `name`. The slash command stays `/orchestra`.

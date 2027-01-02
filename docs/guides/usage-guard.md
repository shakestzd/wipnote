# Usage guard: keeping Claude Code context small

Every API call re-sends the whole context, so most usage is cache reads of
context that is already there. wipnote measures that and pulls five levers to
keep context small. Each lever is visible, has its own switch and keeps
anything it trims in a file. At a threshold, wipnote can block a turn ending once to request missing handoff details.
A readiness warning takes priority over the first cold prompt hold.

Units below are tokens weighted by API price ratios: input ×1, cache read ×0.1,
5-minute cache write ×1.25, 1-hour cache write ×2, output ×5. Plan limits are
weighted in a way that is not public, so every number is labelled
API-price-weighted.

## The levers

| Lever | When | What you see | Switch (`usage.` key) |
|---|---|---|---|
| Status line monitor | every status line refresh | `ctx 312k · ~31k/call · cache 41m · 4.2M this session`, amber at 250k, red at 500k | `statusline`, `statusline_amber_tokens`, `statusline_red_tokens` |
| Bash clip | PreToolUse on a known-noisy command | head and tail of the output plus a footer naming `.wipnote/clips/<id>.log` | `clip_bash`, `clip_commands`, `clip_head_lines`, `clip_tail_lines`, `clip_max_lines`, `clip_max_bytes` |
| Read limit | PreToolUse on a Read of a large file with no offset/limit | one line telling the model how to read further | `read_limit`, `read_limit_bytes`, `read_limit_lines` |
| MCP and browser clip | PostToolUse on `mcp__*` tools | the result's head and tail plus a footer naming the saved file | `clip_mcp`, `clip_mcp_chars` |
| Handoff | at 250k and 500k | Check [readiness](#handoff-readiness) before saving a handoff. | `handoff`, `handoff_thresholds` |
| Fresh start | after a ready handoff | [Switch automatically, ask or stay](#threshold-switches). | `fresh_start` |
| Cold resume | resume or prompt after the cache expired, context ≥ 100k | what resuming costs against the median first call of the fresh sessions measured here; `fresh_session_tokens` counts until 10 were measured, and a measurement is used for up to an hour (user-only) | `cold_resume`, `cold_resume_min_context`, `fresh_session_tokens` |
| Cold-resume hold | first prompt after cache expiry at ≥ 100k without a readiness warning | Save the prompt without spending tokens. Resend it to resume or choose [Fresh start](#fresh-start). | `cold_resume_block` |
| Delegation hint | once at startup or /clear | two lines asking the agent to send noisy work to a subagent | `delegate_hint` |

`WIPNOTE_USAGE_GUARD=off` turns every lever off at once.

Example `.wipnote/config.json` (or `~/.wipnote/config.json`, or the
gitignored `.wipnote/config.local.json`):

```json
{
  "usage": {
    "clip_bash": true,
    "clip_commands": ["go test", "npm test", "pytest", "git log", "find"],
    "handoff_thresholds": [200000, 400000],
    "delegate_hint": false
  }
}
```

A key you leave out keeps its default. `clip_commands` replaces the default
list when set.

## Status line

Point Claude Code's status line at wipnote in `~/.claude/settings.json`:

```json
{ "statusLine": { "type": "command", "command": "wipnote statusline" } }
```

It reads the JSON Claude Code pipes in (`session_id`, `context_window`,
`prompt_cache`, `transcript_path`), so it needs no `--session` flag. It also
records the session's units, attributed to the work item active at the time,
in `.wipnote/usage/sessions/`, which `wipnote usage --item <id>` reads.

## What the Bash clip leaves alone

The wrapper only rewrites a command that starts with an allowlisted prefix and
that wrapping cannot change: no pipes, no output redirect, no heredoc or
backticks, nothing backgrounded (`&` or `run_in_background`), no `cd`,
`export`, `source` or other shell-state builtins, and no bounding,
interactive, watch or machine-readable flags (`-n`, `--quiet`, `-i`,
`--watch`, `-f`, `--json`, `--porcelain`, …). In a chain (`&&`, `||`, `;`)
every command must be on the list, and command substitution or a subshell
leaves the whole command alone.

Claude Code checks deny and ask rules against the rewritten command, so the
wrapper never rewrites a command that a Bash deny or ask rule in your settings
files could match (`~/.claude/settings.json`, `.claude/settings.json`,
`.claude/settings.local.json`, also the one at the root of the main checkout,
and managed settings with `managed-settings.d`). A settings file that cannot
be read or does not parse, a `managed-settings.d` that cannot be read, or a git
that fails to name the checkout stops all wrapping. Rules passed on the command line
(`--disallowedTools`, `--settings`) are not visible to a hook, which is one
reason the wrapper runs only in `usage.clip_bash_modes`. It also skips
container workers.

The command runs in your `$SHELL` (bash, zsh, sh, dash or ksh; otherwise bash).
The first head lines are printed as they arrive, so a command that times out
still shows its start. Output under the threshold passes through byte for byte.
The exit code is the command's.

`wipnote usage --actions` counts how often each prefix actually clipped and how
often it passed through, so the list can grow from evidence.

## Reports

```bash
wipnote usage --days 30          # share by token type, top sessions, tools, biggest outputs
wipnote usage --days 30 --json
wipnote usage --item feat-1234   # what one work item cost
wipnote usage --actions          # what wipnote did: clipped N outputs, saved X chars, wrote N handoffs
```

The first command also reports fresh starts at the threshold and lists image results separately.
See [the design page](../design/fresh-start.md#what-the-report-measures) for definitions.

## Threshold switches

Set `usage.fresh_start` to choose how Claude Code handles the next eligible prompt.

- Choose `"auto"` (default) to let the terminal mod run `/clear` and submit the prompt in the fresh session.
- Choose `"ask"` to hold the prompt until you type `/clear`. Without the mod, type `/clear` yourself too.
- Choose `"off"` to disable threshold handoffs, readiness checks and switches.

Invalid values fall back to `"ask"`. Setting `usage.handoff` to `false` also disables threshold switches.
Run `wipnote usage keep` to stay in this session and take back a held prompt. Resend it to continue here.

## Handoff readiness

At each threshold, wipnote checks the handoff at turn end and on later prompts. It blocks Stop once per threshold if details are missing.
Resolve open owner questions, finish session tasks, repair unreadable records and retry pending task moves. Delegates and queued starts can continue.
Record a next action for each claim after edits and other notes. Without claims, record one on an item this session touched.
Run `wipnote note <id> --kind next "what to do next"` last. Keep the entire action short enough to fit the brief.

Fresh start checks readiness at any size. A refusal keeps the conversation and names the missing facts.
Only a manual `wipnote usage cold --fresh-start --force` can override this check. Omit `--new-session` when forcing a switch.
Cold resume can save a fallback brief without checking readiness.

## Fresh start

The orchestra band's Fresh start button and `/fresh-start` run
`wipnote usage cold --fresh-start --new-session --json`.

- In an hc terminal or a herdr pane, it writes the handoff and opens a new tab
  in the same space and folder. The tab runs
  `wipnote claude --handoff-from <session> --name <name>`. The old session stays
  open. The tab has the same name: the title of the work item the handoff
  resumes, else the old session's name, else `<project>-<date-time>`.
  When the shell has moved into another project, such as a nested repository,
  the tab opens in the linked worktree the session last worked in, or else at
  the project's root.
- Anywhere else, or when Herdr refuses the tab, `opened` is empty and
  `open_error` says why. The button runs `/clear` only with a saved handoff.
- When Herdr does not say whether the tab opened, `uncertain` is true. The
  button clears nothing and asks you to look for the tab. If it took the held
  prompt back from the tab, it shows the text and puts it in the prompt box when
  that is empty.

Text you typed in the prompt box and did not send goes to the new session's box,
still unsent. The button adds `--draft-stdin` and passes the text on stdin, so it
never shows in a process list. wipnote keeps it in
`.wipnote/sessions/<session>/draft-prompt.<id>.md`, which only you can read. Each
launch has its own file. The tab learns its name from `--handoff-draft`. The
new session takes the text once with
`wipnote usage draft --from <session> --file <name>`. It fills the box, or tries
again each second while a dialog hides it. Then wipnote deletes the file.

The button empties the old box only after the tab opened, and only if the box
still holds exactly the text it read. After `/clear` the held prompt and the draft
come back to the box, and wipnote deletes the file if no session took it. When the
new session dies, or you switch it to another conversation before the box has the
text, the file stays in the old session's folder. A draft with an image or folded
pasted text stays in the old box.

`wipnote claude --handoff-from <session>` also works by hand. It starts a new
session in place, in the current checkout, without the launch chooser. The
session gets that session's full handoff once, even while that session runs. A
prompt the guard held there is sent first. The session must have written a
handoff.

Only one launch gets the held prompt. It renames the file to
`cold-prompt.claimed-<id>.md` in the old session's folder, and the new session
deletes it at its start. If the launch fails before Claude Code starts, wipnote
puts the prompt back. If the launch is killed in between, the claimed file stays
in `.wipnote/sessions/<session>/`. The text is not lost, but wipnote never sends
it again by itself.

If wipnote cannot find the old session's transcript, it cannot tell whether the
prompt is current. It then keeps the file, and both the launcher and the new
session say where it is.

The new session also takes over the old session's work item claim, so it can
edit at once. Its first context names the item and the session it came from. To
take the item back, run `wipnote <kind> start <id> --force` in the old session.

- With `--handoff-from`, every open claim of the old session itself moves. The
  claims of its subagents stay.
- Clear within 10 minutes of a fresh start, automatic switch or prompt hold to transfer claims.
- A plain `/clear` alone moves no claim.
- A claim stays where it is when its item is no longer in progress, or when an
  unrelated live session holds the item too. The old session's own delegate
  workers may share the item. They keep their claims and do not stop the move.
- A delegate worker never takes a claim this way.

## What Claude Code does not allow

Checked against https://code.claude.com/docs/en/hooks and the Claude Code
2.1.346 binary on 2026-12-12:

- Hooks cannot run `/clear` or `/compact` or start a session. The terminal mod can run `/clear`.
- UserPromptSubmit can refuse a prompt. Wipnote saves its text for the next session.
- SessionStart with `source=resume` shows the resume notice before you type.
- `updatedToolOutput` must match the tool's output shape, or Claude Code keeps
  the original. The MCP clip keeps the shape (a string stays a string, a
  content-block list stays a list, images untouched) and otherwise only
  advises once per session per tool.

# Usage guard: keeping Claude Code context small

Every API call re-sends the whole context, so most usage is cache reads of
context that is already there. wipnote measures that and pulls five levers to
keep context small. Each lever is visible, has its own switch and keeps
anything it trims in a file. One lever holds a prompt: the first prompt sent
to a cold session, once per idle gap, which it saves and gives back (sending
it again goes through).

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
| Handoff | end of a turn, first time context reaches 250k, then 500k | "Handoff saved. /clear and the next session picks it up." (user-only) | `handoff`, `handoff_thresholds` |
| Cold resume | resume or prompt after the cache expired, context ≥ 100k | what resuming costs against a fresh session (user-only) | `cold_resume`, `cold_resume_min_context`, `fresh_session_tokens` |
| Cold-resume hold | first prompt of an idle gap after the cache expired, context ≥ 100k | holds the prompt (no tokens spent) and saves it; send again to resume, or press Fresh start in the orchestra band (`wipnote usage cold --fresh-start`, then `/clear`) to start fresh with the handoff and get the prompt back | `cold_resume_block` |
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
`.claude/settings.local.json`, managed settings). A settings file that does not
parse stops all wrapping. Rules passed on the command line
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

## What Claude Code does not allow

Checked against https://code.claude.com/docs/en/hooks and the Claude Code
2.1.346 binary on 2026-12-12:

- No hook can run `/clear` or `/compact` or start a session. The handoff lever
  writes the brief and tells you; `/clear` stays one keystroke, and the next
  session gets the brief injected at SessionStart.
- UserPromptSubmit cannot hold or replace a prompt, so the cold-resume note on
  a prompt arrives with that prompt. The resume-time note (SessionStart with
  `source=resume`) arrives before you type.
- `updatedToolOutput` must match the tool's output shape, or Claude Code keeps
  the original. The MCP clip keeps the shape (a string stays a string, a
  content-block list stays a list, images untouched) and otherwise only
  advises once per session per tool.

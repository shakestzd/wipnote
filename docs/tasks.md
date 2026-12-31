# Tasks and steps

Run `wipnote who` to see the active item for your session.
Claude Code and the CLI use the same steps, including those added by hand.
Without an active item, the store keeps a separate HTML file for the session family.
Tasks and `who` use your newest open claim, then the root agent’s newest open claim in the same session.
Switching back releases the earlier claim and opens a new one. Repeating the current start leaves the ledger unchanged.
Starting an item in a plain shell changes the current item for the session it adopts, and unfinished family tasks follow.
The family records the destination before copying. The next family operation or start finishes an interrupted move to that item.
The item records each transfer so a retry preserves edits and deletions.
A create checks the current item again under the family lock before writing a family step.
If a step ID collides, the incoming step gets a new ID and its local links follow it.

Task commands require a session from the caller’s environment. They ignore the project’s active-session file.
The session state and family index connect resumed sessions to their shared tasks.
The mod supplies `WIPNOTE_TASK_SESSION_ID`, which takes precedence over inherited session settings. It passes the acting agent through `WIPNOTE_AGENT_ID`.
If a task command cannot verify a claim or look up the family, it stops with an error.
Run `wipnote who` to check the session. It shows available details and reports a warning if the claim is unclear.
A start warns if it cannot record the claim or move the tasks. Unfinished tasks stay in the session list.
Restore a missing destination before retrying an interrupted move. Run `wipnote task list` to resume it.

## Commands

Use `--json` for compact output. Pass create and update input through `--stdin-json`.
See the [task mod examples](../mods/wipnote-tasks/README.md#try-the-cli).

| Command | Input | Result |
| --- | --- | --- |
| `task create` | `subject`, optional `description` and `activeForm` | New pending task |
| `task update` | `taskId` and changed fields | Success, updated fields and any status change |
| `task get ID` | ID from this scope | Task or null |
| `task list` | None | Tasks in step order |

Update a subject, description, active form, owner or status.
Choose `pending`, `in_progress`, `completed` or `deleted`. Deletion removes the step and its dependency links.
Pass arrays of IDs in `addBlockedBy` or `addBlocks` to link steps.
An unknown update ID returns `success: false`. The store rejects text that looks like a credential.

## Claude Code

The launcher enables task tools when it finds the wipnote-tasks mod and respects an explicit `CLAUDE_CODE_ENABLE_TODO_TOOLS` value.
The [task mod](../mods/wipnote-tasks/README.md) handles all four tools.
In a wipnote project, the synchronous TaskCreated guard cancels native creation even if it cannot read or parse the input.
Outside a project the mod lets Claude handle the call without creating a store. Without the mod, the guard cannot intercept TaskGet, TaskList or TaskUpdate.
After a timeout or unreadable write response, run `wipnote task list` before retrying.
TaskCompleted allows older tasks to finish without editing steps.

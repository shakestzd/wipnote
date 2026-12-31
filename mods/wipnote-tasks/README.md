# wipnote tasks

Claude Code uses the steps on the work item shown by `wipnote who`.
`TaskCreate` adds a step. `TaskUpdate` edits or deletes it.
`TaskGet` reads one step and `TaskList` includes manual steps.

Before you start an item, tasks belong to your session family.
Starting an item moves unfinished tasks there with their IDs intact.
Completed tasks stay with the family. Start any open item again to select it.
The next task command picks up late arrivals. Interrupted moves resume at the original destination.

The mod calls `wipnote task` with the Claude session ID in `WIPNOTE_TASK_SESSION_ID`. It keeps no local list.
A failed command denies the tool call. A timeout or unreadable answer leaves the write outcome unknown.
Run `wipnote task list --json` before retrying.
The launcher enables task tools only when it finds this mod, unless you set `CLAUDE_CODE_ENABLE_TODO_TOOLS` yourself.
If the mod fails to load, the TaskCreated hook cancels native creation in wipnote projects.
The guard cannot intercept TaskGet, TaskList or TaskUpdate.
You can still finish tasks from older sessions.

## Try the CLI

Run these commands in the same session. Replace ID with the ID from creation.

```sh
printf '%s' '{"subject":"Check docs","description":"Read the examples"}' | wipnote task create --stdin-json --json
wipnote task list --json
wipnote task get ID --json
printf '%s' '{"taskId":"ID","status":"completed"}' | wipnote task update --stdin-json --json
```

Run `claude plugin test mods/wipnote-tasks` from the repository root.

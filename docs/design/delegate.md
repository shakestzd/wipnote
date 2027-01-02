# wipnote delegate: the live spec

`wipnote delegate` is wipnote's one native delegation path. It runs one-shot tool calls and drives
interactive Claude and Codex workers in herdr panes. Every run is one canonical row in
`.wipnote/delegations-ledger.html`. This page is the live spec. Its source of truth is plan
plan-28b4a7f6 and the owner's answers in it. History: [orch-integration.md](orch-integration.md)
(feat-ac66c687). Port checklist: [orch-inventory.md](orch-inventory.md).

## Cloud workers

Run `wipnote delegate spawn parser --cloud --work-item ID --base main` to send a self-contained brief to the vendor.
Only opt in when the vendor may read the repository and task.
Use a branch already on GitHub. The clean clone refuses unpublished commits.
The brief includes the item title, description, acceptance criteria, files, unfinished steps and any extra instructions.
The text check names the line of a suspected credential, home path or item ID.

Codex 0.175.0 or later runs headless. A local CLI process streams JSON while the worker runs remotely.
If Codex is absent, Claude needs a Herdr terminal for its start.
Select either explicitly with `--harness codex` or `--harness claude`.
Run `wipnote cloud env write` and `wipnote cloud env open` to prepare setup.
Set `codex_environment` or `claude_environment` at the top level of the stored YAML to choose an environment.
Run `wipnote cloud probe --harness codex` or `wipnote cloud probe --harness claude` to check that environment.
The probe sends setup checks to the selected vendor and records the result against the YAML hash.
Run it again after editing the definition. Dispatch requires a valid environment ID and current passing proof for that harness.
Keep brief and follow-up files inside the checkout.
Cloud runs have 6 slots independent of the local load guard and pane count.

1. Run `wipnote delegate list` to find the worker.
2. Run `wipnote delegate wait parser --timeout 20m` or `wipnote delegate watch parser`.
3. Send another task with `wipnote delegate send parser "Check the edge cases"`.
4. Run `wipnote delegate result parser` to read the reply, fetch work, link commits and report CI. The worker stays open.
5. Run `wipnote delegate stop parser` to release the local slot and claim. It ends the local Codex process. Stop the vendor session by hand.

The ledger records cloud runs by name. The run folder stores the vendor session and reply.
Codex returns its final message. Claude pushes `result.md` to `delegate/<run>-result`.
Each follow-up adds a turn number to the report branch. Only `stop` closes the worker, and a closed worker takes no follow-up.
The list command leaves reports alone. Wait checks for the remote ref at once, again after 2 seconds, and then ever more rarely, down to every 30 seconds.
A failed check is tried again until the timeout. Only result fetches reports. It returns and removes those of every turn.

A follow-up is saved as pending before it is sent. When its outcome is unknown, `send` prints `"status": "unknown"` and the reason.
The report of that turn settles it. Until then `result` is `none` and never repeats the older reply. You can send again: each send has its own number.
After 15 minutes the next `list`, `wait` or `result` asks GitHub for the report. Without one the worker is `unknown`, and `wait` exits 6. A report that comes later still counts.

A Codex process waits until its id is saved, and only then sends the turn. After a crash the turn is therefore `gone` as not sent, or its process is known.
Send again after any failed Codex turn that has a session. A send during a running turn is refused as still running. A start that was killed is `gone`, and `stop` releases its slot.

Result collects commits and default-branch changes also when the worker failed. It then prints them with `"result": "failed"` and exits 1.
A failed worker keeps its slot until `stop`.
Collection reads GitHub without the lock that `list` and `stop` need. One Git call may take 30 seconds. A fetch and the checkout of a clone may take 10 minutes.
A report branch without text in `result.md` gives a reply that says so and holds its last commit message.
**That report is public in a public repository.** Collection deletes only the run's own report branches, each with a lease.
Review `delegate/<run>` yourself. Collection never merges it.
Check stray commits before merging. Each collection reports the default-branch commits since the last one that had no error, including concurrent work by others, and a default branch that was rewound.
On other branches it checks matching SHAs and session or run trailers. Without a pull request, CI follows the worker branch head: all its check runs and commit statuses. With none, `reason` says whether the repository has workflows.
Use `wipnote delegate run -- codex exec --cloud "Review the parser"` for a one-shot review. A review or probe names stray commits on stderr and closes itself.
The first Ctrl-C ends the wait and leaves 30 seconds to collect. A second one ends the collection too. When the command is killed, the next cloud start or `list` on that computer, or a `wait`, `watch` or `result` of that run, ends its local process and releases its slot.
Every other call is judged by `internal/delegate/cloudgate`, where the process starts: in `delegate run`, in its pane, and in a worker's boot, after all flags, containers, saved starts and defaults are resolved. The gate knows the flags that keep work on this computer and refuses the rest, so it needs no list of cloud spellings. Only the cloud service holds a pass, after the environment proof, the text check, the cap and the ledger row.
When a new local flag of Claude, Codex or agy is refused, add it to `cloudgate/flags.go` and to the recorded list in `cloudgate/testdata`. Put a prompt of several words in one pair of quotes: a tool can run its first word as a command.
Leave a new cloud flag out of `flags.go`. Add it to the recorded list, to `away` in `cloudgate_test.go` and to `cloudWords` in `cmd/wipnote/delegate_cloud_gate_test.go`.
The rules of a cloud worker's life are in `internal/delegate/cloud` (`Service`), and every sentence that wipnote adds to a brief is in its `brief.go`. Commands parse, collect the text of the task and print.

**Status words.** "Available" means the command is on main today, and its flags and exit codes here
are taken from the code. "Planned (slice N)" means plan-28b4a7f6 slice N will add it. A planned
command does not exist yet. Do not call it.

## 1. One path

The earlier split (the `codex-herdr-pane` mod for one-shot runs, orch for interactive sessions) is
withdrawn. One path now covers both:

- One-shot runs (`codex exec`, `codex review`, `claude -p`, `ccx task`) and interactive workers share
  one run store, one herdr adapter and one record type.
- The `codex-herdr-pane` mod is absorbed into `wipnote delegate run` and is removed in the release
  that ships `delegate run` and the Bash redirect (q-mod-removal, slice 14).
- The `wipnote-orchestra` mod is merged into delegate (section 7 of [delegate-history.md](delegate-history.md)).
- orch is the reference, not a dependency (q-adopt-vs-port: port orch natively in Go).
- There is no daemon. Every verb is a short CLI process, a bounded wait, or a process in a herdr
  pane. A hook writes one small file and returns. A queued start (2.5.1) waits for the next verb, or for the tick of a running wait or watch.
- A wait settles on durable signals only: the worker's result file, an exit file, or the Stop
  hook's "turn ended" signal. herdr agent state is a hint. Nobody parses a pane's screen to decide
  that a worker finished.
- Antigravity workers are not in v1 (q-antigravity).

## 2. Commands

| Command | Status | What it does |
|---|---|---|
| `delegate run` | available (slice 8) | One tool call as a recorded run, in a herdr pane or headless |
| `delegate run-pane` | available (slice 8), hidden, internal | The pane worker that `run` starts in its pane |
| `delegate view` | available (slice 7) | Follow a run's log until it ends, then show the answer |
| `delegate import-orch` | available (slice 18) | Copy orch's run history into the ledger once |
| `delegate spawn` | available (slice 10) | Start an interactive worker in the project's workers tab |
| `delegate boot` | available (slice 10), hidden, internal | Runs in the worker's pane: reads the brief, starts the launcher |
| `delegate spawn --queue` | available | Save a start that has no room and start it once, when there is room |
| `delegate queue`, `delegate queue cancel` | available | List the waiting starts; remove one |
| `delegate stop` | available (slice 10) | Verified stop of a worker |
| `delegate list` | available (slice 10) | List runs and worker readiness |
| `delegate tree` | available (slice 10) | Caller, runs, workers and sub-agents as a tree |
| `delegate send` | available (slice 11) | Put a task in a worker's inbox, with a herdr hint |
| `delegate wait` | available (slice 11) | Block until a durable signal or the timeout |
| `delegate result` | available (slice 11) | Print the newest result file a worker wrote |
| `delegate questions` | available (slice 11) | List a worker's pending questions |
| `delegate inbox` | available (slice 11) | The worker's own read of its mailbox |
| `delegate doctor` | available (slices 12, 21) | Preflight checks (Codex sandbox; `--container`: the devcontainer; profile in slice 27) |
| `delegate answer` | planned (slice 17) | Answer a pending worker question by typing into its pane |

Errors in every available command: wipnote prints the reason on stderr and exits 1. That includes a
bad flag, a wrong argument count and a refused input.

### 2.1 `wipnote delegate run` (available)

```
wipnote delegate run [--label L] [--work-item ID] [--no-pane] [--write] [--container] -- <codex exec|codex review|claude -p|ccx task> ...
```

Runs one tool call. It opens a ledger row, creates a run folder and runs the tool in a herdr pane when
`HERDR_ENV=1`, else headless. It prints a status line, the answer (or the end of the cleaned log on a
failure) and the run page. Then it closes and enriches the row and sweeps old runs.

| Flag | Meaning |
|---|---|
| `--label L` | Pane title. It is the only label the ledger keeps (q-label: explicit only). Without it the title is `<title> · <id>` of the run's work item (cut to 48 runes), or one derived from the prompt when there is none; that title goes only to the run folder's `label` file |
| `--work-item ID` | Work item for the row. Default: the caller's active claim |
| `--no-pane` | Run headless even inside herdr |
| `--container` | Run the tool in the project's own devcontainer (section 2.7) |
| `--` | Everything after it is the tool's argv. wipnote parses no flag after the first argument |

Accepted argv: `codex exec` (or `codex e`), `codex review`, `claude` with `-p` or `--print`, and
`ccx task`. The following cases exit with status 1 before starting a run.

- an empty argv, or any other tool or subcommand (for example a `claude` subcommand such as `mcp`);
- `--help`, `-h`, `--version` or `-V` for the tool;
- shell syntax: a pipe, `;`, `&&`, a redirect, or one quoted shell string (q-chained: chained runs
  are v2);
- `claude --output-format` with a value other than stream-json, because the run reads stream-json.

| Exit | When |
|---|---|
| the tool's exit | The tool ran. 0 on success |
| 128+n | The tool ended on signal n. An interrupt stops a headless tool; the row ends with `end_reason=stop` |
| 130 | The herdr pane closed before the tool finished (`end_reason=pane_closed`) |
| 127 | The tool was not found |
| 126 | The tool could not start for another reason |
| 1 | A refused argv or another error. Also an interrupt of the caller while the tool runs in a pane: the run goes on in the pane and the error names the pane and the run folder |

Ledger harness values: `codex`, `codex-review`, `claude-print`, `ccx`. A `ccx` run is recorded with
`host=container` (decision C).

Settings: the `delegate` object, merged per key from the user-level wipnote config file, then
`.wipnote/config.json`, then `.wipnote/config.local.json` (gitignored). Keys and defaults:
`layout` (auto), `direction` (right; legacy, used only when layout is auto or unset), `maxPanes` (6),
`closePane` (always), `closeDelay` (3 s), `tailLines` (200), `maxReturnLines` (60), `leanProfile`
(true), `leanProfileName` (lean), `ccxRunsDir` (no default; read only from the user and local files;
`CCX_RUNS_DIR` wins), `ccxWaitSeconds` (30) and `keepDays` (7).

Before checking load, `delegate spawn` rejects conflicting `--brief` and `--brief-file` values
and reads the requested file or stdin. If a resume cannot take a brief, the command rejects it after the load check.
Both `delegate spawn` and `delegate run` check the one-minute load average per logical CPU, free swap and local worker count.
A refused start creates no run, worktree or pane. The CLI may create the project store first.
Set these keys in the same `delegate` object.

- Treat `maxLoadPerCore` (4) as a starting value. Tune it for the machine.
- The default `minFreeSwapMiB` is the smaller of 512 MiB and half the total swap.
  An explicit value applies as written. Zero disables the check. Hosts without swap skip it.
  macOS grows swap files as needed, so the floor applies only at warning or critical memory pressure.
- Set `maxLocalWorkers` (6) as a soft limit across projects. Two simultaneous starts can both pass or both refuse to start.
  The separate project pane cap still applies.

The worker count reads host processes. It excludes pull request reviewers and usage probes.
It misses workers inside a devcontainer
and workers launched with `--project-dir` when the path contains spaces.
It counts `wipnote codex --in-place` even when a person starts it manually.
The host load average still reflects all of this work.

Wait for capacity or pass `--force-load` before the tool arguments.
Each failed reading prints one warning. The remaining readings still apply.

`wipnote check`, `wipnote check --gate`, completion rechecks and `scripts/go-test-streaming.sh`
share the file lock at `~/.wipnote/locks/check.lock`. The supervisor holds the lock while a command runs.
If permissions prevent locking or `HOME` is unset, the check warns and runs without the lock.
If the supervisor dies, the operating system releases the lock. Its tests can briefly keep running without the lock.
A waiting check prints the holder. Set `WIPNOTE_CHECK_WAIT_SECONDS` to a nonnegative whole number of seconds.
Missing or invalid values give the default of 30 minutes.
All commands of one check share this limit. When it expires, the runner warns, names the holder and runs without the lock.
Later commands and their children get the time that is left. Zero still tries the lock once and takes it when free.
Cancelling a waiting check still stops it. Nested checks share the turn only when the inherited PID matches the live holder.
A detached child from an earlier command can share a later command's turn because the supervisor keeps the same PID.

Codex sandbox (slice 12, decision S): `codex exec` always gets exactly one `--sandbox`:
`read-only` by default, `workspace-write` with `--write`. The caller's own `--sandbox`/`-s`,
`--full-auto` or bypass flag is read as the rung it asks for and replaced by that one flag.
`danger-full-access` is passed, with a warning on stderr, only on a host listed in
`delegate.codex.dangerFullAccessHosts` in `~/.wipnote/config.json` (the key is ignored, with a
note, in the project and local files). Before the run, a bwrap probe (cached per host for ten
minutes in `.wipnote/delegate/`, bounded to 5 s) runs on Linux; a definite bwrap failure refuses the
run with the probe output, before any ledger row or run folder is written, unless the host opted in.
A probe that times out does not refuse. `codex review` runs as given. The thread id from
`thread.started` goes into the row's worker sessions, and the last `turn.completed` usage fills
input, cached, output and reasoning.

One-shot runs get no automatic approval flag (bug-9ebfb576), because none of them waits for a person.
`codex exec` never asks for approval, so a blocked command fails and the run goes on. Codex also
refuses `--approve-for-me` next to the `--sandbox` the ladder always passes. `agy --print` denies an
action that needs approval, names it on stderr and goes on. With no saved `agentMode` it already
runs in auto mode where the account has it. `--mode auto` would override a saved one.

Planned changes to `run`:

- `--tools`, `--plugin`, `--mcp`: widen the lean default profile by named items. Planned (slice 27).
- Inside herdr, a Claude run becomes an interactive worker (spawn, send, wait, stop) with the same
  report. Planned (slice 22). Outside herdr, `claude -p` stays (q-no-herdr).
- Inside herdr, a Codex run becomes an interactive TUI worker with the same report. Planned
  (slice 26). Outside herdr, `codex exec` stays. `codex review` and `ccx task` stay one-shot.
- A bare `codex exec` or `claude -p` in the Bash tool is denied, and the reason holds the exact
  `wipnote delegate run -- <same argv>`. A bare `ccx task` gets the `--container` form
  (`wipnote delegate run --container -- <task words>`) only when its arguments are plain task words
  and the project has its own devcontainer (`.devcontainer/devcontainer.json` and the devcontainer
  CLI); a ccx flag such as `--resume`, or no devcontainer, gets the exact-argv form instead. This is a PreToolUse hook, not a command.
  Chained commands, a command fed on stdin, `dev exec`, and anything else `delegate run` would
  refuse run as typed; a command that starts with `wipnote delegate` is never denied. Available
  (slice 9; q-intercept: deny-redirect; recogniser in `internal/delegate/detect`).

### 2.2 `wipnote delegate run-pane <run-id>` (available, hidden)

Internal. `delegate run` types it into the run's pane. The pane runs `job.json` while the Go viewer follows the log.
The worker closes any open ledger row, then closes its pane according to `closePane`. The pane prints viewer errors except cancellation and keeps the tool's exit code.
It returns 2 if it cannot read the run folder or `job.json`.

### 2.3 `wipnote delegate view <run-id>` (available)

The viewer follows steps in `raw.log` and shows startup notes from `clean.md`. Antigravity and Codex reviews show plain lines from `raw.log` once. For ccx, the viewer follows `clean.md` alongside errors from `raw.log`.

If `raw.log` has no transcript events, the viewer reads `clean.md` or `clean.log` at exit. It keeps diagnostics and skips startup notes it already showed.

When `exit` appears, the viewer prints the status and answer. If the answer is missing, the viewer shows the log path after structured steps or plain lines. This keeps tool inputs private and avoids repeating plain lines. Other runs show the end of `clean.log`.

✓ means exit code 0. ✗ marks a reported failure. • means the tool gave no exit code. A pipeline or chain gets one mark for the whole invocation.

Only structured reads and searches group together. Commands stay visible, including Bash titles from `clean.md`. Codex tool rows show available server and tool names without arguments. Commands keep repeated spaces and show ⏎ for each line break. A ccx run is the exception: it stores commands without extra spaces and cuts them at 100 characters. The viewer strips control characters. Commands wrap to three lines at most. The third line counts omitted characters when needed.

When a later step finishes first, the viewer prints the open call once with ◐. It repeats the command with its result when the call ends. This keeps completed steps visible in scrollback and redirected output. The terminal redraws only the remaining tail within the screen height.

If a log shrinks, the viewer keeps earlier output, marks interrupted calls uncertain and reads the replacement from the beginning. It ignores missing optional files. Other read errors name the file and cause exit 1.

The viewer tracks one Codex execution wrapper at a time. When calls overlap, an extra tool event can appear.

It replaces the mod's Textual viewer (q-viewer: the Go viewer only). It writes nothing.

| Exit | When |
|---|---|
| 0 | The run ended and the answer was printed |
| 1 | Unknown run id, a read error, or an interrupt before the run ended |

### 2.4 `wipnote delegate import-orch` (available)

```
wipnote delegate import-orch [--mail-root DIR]
```

A one-shot, idempotent copy of orch's history (q-orch-import). It reads orch's registry
(`$ORCH_REGISTRY`, else orch's default registry file) and its mailboxes, archived ones included. It
writes one closed row per past orch run with `end_reason=imported`. A rerun adds nothing. Host paths
and derived labels are dropped. Event format v1 and v2 are read; any other version is refused by name
before anything is written.

| Flag | Meaning |
|---|---|
| `--mail-root DIR` | orch's mail root. Without it: `$ORCH_MAIL_ROOT`, then `$ORCH_SHARED_ROOT/.orch/mail`, then orch's known default mail roots |

| Exit | When |
|---|---|
| 0 | Done. It prints the count imported, the count already present and each skip reason |
| 1 | An error, such as an unknown event format. It names how many rows were imported before it stopped |

### 2.5 Interactive workers (available, slice 10)

```
wipnote delegate spawn [NAME] [--work-item ID] [--brief TEXT | --brief-file PATH|-]
wipnote delegate stop NAME [--wait D]
wipnote delegate list [--all] [--json]
wipnote delegate tree [--all] [--json]
```

Spawn chooses an eligible harness and explains the choice in `harness_reason`.
Set `delegate.harnessOrder` in `~/.wipnote/config.json` to a list of harness names in preference order.
Spawn still considers unlisted harnesses in the default order of Codex, Antigravity, then Claude.
Use `--harness claude|codex|antigravity` to override the choice.
Codex and Claude both support `--profile standard`, `--profile full` and `--profile review`.
The default order tries Codex first for standard and full.
For a new worker, specify `--harness` for `--plugin` or `--mcp`. Each harness has its own inventory.
A resume keeps the recorded harness.
Claude-only profiles, `--tool`, `--user-rules`, `--project-rules` and `--cache-ttl` select Claude.
Reviews prefer another harness within its weekly pace, then the caller's harness within pace.
If all run ahead, spawn chooses the harness with the most quota left. Unknown usage counts as within pace.
Container reviews require Claude because Codex needs full access there.

Automatic routing reads stored Claude limits without spending quota on a refresh.
Delegated Claude workers report limits through the status line.
Interactive Claude sessions with the Orchestra mod also record changed limits, even with the band off.
The mod sends at most one update per session every ten minutes.
A machine without recent Claude sessions or a current manual reading reports unknown usage.
It compares the percentage used with the elapsed share of the seven-day window.
It checks both the all-model limit and any weekly limit for the worker's known model family.
Either can put Claude ahead of pace. The reason shows the reading and its age.
Spawn treats readings as current for one hour because weekly pace moves less than one percentage point per hour.
Older readings in the same window give a lower bound. Spawn ignores readings from before the last reset.
Missing, unreadable or busy history leaves usage unknown. Codex and Antigravity usage also stays unknown.

**spawn** needs herdr (`HERDR_ENV=1`). It places the worker in the project's workers tab (the first
worker creates the tab in its caller's space, later ones split it, whichever delegator in the project starts them;
cap 6 per project; a caller's own tab is never split). The tab is recorded in `<store>/workers/project.json`. In the
Herdr app (hc) the Core client labels each worker terminal herdr.space and herdr.tab and names the tab
(tab.rename), best effort; hc also records the caller as the worker's parent. The tab stays in the tab
bar. The wipnote-main layout (`wipnote delegate install-layout`) is Herdr's main with mods/wipnote-agents,
its agents mod keeping only a worker's nested row, and a pane header naming the worker and work item.
**Limit:** Herdr's own main layout also gives each worker an Agents row of its own. It waits until the new pane's shell is positively a bare shell, types one
short line (`WIPNOTE_DELEGATE_RUN=<run> WIPNOTE_DELEGATE_CALLER=<sid> <wipnote> delegate boot
--project-dir <dir> <run>`) and prints `{run, name, pane, harness, harness_reason, status}` with status
`starting`. The brief is posted as the first inbox task and written to the run folder's
`brief.md` after a result preamble that names the task's result file (decision R); it is never
typed. The command refuses a bad NAME (`[a-z0-9-]`, 1 to 32, starting with a
letter), a harness other than claude, codex or antigravity, no work item (`--work-item` or the active claim),
a NAME an open row holds while its pane lives (a gone pane's row is closed first, `end_reason=gone`),
and "at cap" (6 live workers in the tab). A shell that does not settle in 2 s is never typed
into: the row closes as gone.

**boot** (hidden) runs in the pane. It reads `session.json` and `brief.md`, removes the inherited
session env (`WIPNOTE_PARENT_SESSION`, `WIPNOTE_PARENT_EVENT`, `WIPNOTE_NESTING_DEPTH`, the
session and agent ids, `WIPNOTE_PROJECT_DIR`, and stale delegate variables), and execs
`wipnote claude --in-place --name NAME -- <brief>` or `wipnote codex --in-place -- <brief>`.

**Automatic approval (bug-9ebfb576, owner decision 2026-12-28).** Nobody watches a worker, so an
approval prompt stops it until a person finds its pane. Automatic approval makes that rarer, not impossible. A Codex worker starts with
`--approve-for-me` and an Antigravity worker with `--mode auto`, on a spawn and on a resume. This
replaces the earlier rule that kept workers out of the default.

- Codex: the `wipnote codex` launcher adds the flag, by the same rules as a plain launch
  (`applyCodexApproveForMe`). It selects the workspace-write sandbox, and the launcher still passes an
  app-owned store as `--add-dir`. The git folder is not a writable root, with this flag or without it:
  Codex keeps `.git` read-only, so a commit needs an approval, which the automatic reviewer decides.
- Antigravity: `boot` adds the flag (`session.AgyAutoMode`) and does not record it in `session.json`, so a
  resume that keeps the old run's flags never passes it twice.
- An explicit choice wins. For Codex that is `--sandbox`, `-a` or a `-c` override. For agy it is
  `--mode`, `--sandbox` or `--dangerously-skip-permissions`. So does one in the user's settings: a Codex sandbox, approval policy
  or untrusted project, or an `agentMode` in the agy settings file.
- A Codex or agy whose `--help` does not list the flag (for agy, the value `auto`) starts without it.
- The review profile keeps `--sandbox read-only` and refuses a flag that widens it. A Codex worker in
  the devcontainer keeps `--sandbox danger-full-access`.

**Bind.** A worker's SessionStart, UserPromptSubmit, Stop, SubagentStart and SubagentStop hooks
append one line each to `events-<session>.ndjson` in the run folder when `WIPNOTE_DELEGATE_RUN`
names a run folder. The hook takes no lock and fails open. The next `list` moves bound sessions
(one more after each `/clear`) into the row's `worker_sessions`.

**Nested sessions.** A session that a worker's tool call starts (`claude -p`,
`codex exec`, `agy -p`) inherits the run environment, so its hooks write into the same run folder.
Each event therefore carries an `origin`:

- `delegate boot` writes `boot` to `harness.proc`. The next harness that runs a hook is the worker, and
  its process (pid and start time) replaces that word. A person can run the boot line again in the pane
  after the harness quit, while the row is open. The run then goes on in the new process.
- `worker`: the hook runs under that process. This holds for a new session too.
- `nested`: the hook runs under another harness process while the pinned one still runs. Such a hook
  binds no session, acks no task, saves no reply and claims no launch item. It also creates an empty file
  `nested-<pid>-<start>`. That process stays nested when the worker is gone, whatever session id it
  uses. No other process does, so a new worker can resume a session that a nested harness used.
- No origin: the hook could not tell. The pinned process is gone, the run began under an older wipnote,
  or the hook cannot read the process table. A hook wrapped in a program that `core/procid` does not
  know as a launcher also gets none, or in rare cases a wrong one. These limits are accepted.

One rule reads this for every reader, `runstore.WorkerEvents`. It drops nested events whole. An event
with no origin counts when its session is the worker's: the pinned or first one, or one that took over.
A wrong "nested" would leave the worker stuck, so without evidence against it a new session takes over.

| Harness | A new session in the worker's own process | What an event with no origin goes by |
|---|---|---|
| Claude 2.1.358 | `/clear`: `session_end` `clear`, then a start. `/branch`: `session_end` `resume`, then a start. A compaction: a start with the same id | A start after `clear` or `resume` takes over. Any other start during a turn or an open tool call is nested |
| Codex 0.178.0 | `/new`, `/clear`: a start at the next prompt. The old session's `session_end` comes later, with no useful reason | A start during an open tool call is nested. Any other takes over |
| Antigravity 1.6.4 | `/clear`: a start at the next prompt. No `session_end`, and no `stop` for a turn it cut off | As Codex |

Without an origin, a Codex or agy worker that was interrupted inside a tool call and then cleared is
taken for nested.

**list** prints open runs (all with `--all`). An interactive run's state comes from one
predicate (D2): `gone`, `blocked` (a folder-trust dialog, named by its labels; delegate presses no
key on it), `starting` (no session bound), `question`, `working` (a prompt event with no stop
after it), `done` (the turn ended and the newest task's result file exists), `idle_shell` (the turn
ended while a background shell still runs), `idle_no_result`, or `ready`. Input-line text never
makes a worker working (D8). `list` also renames the herdr agent to NAME and pins its terminal id once herdr lists an agent in the pane.

**Overview groups (slice 25).** list, tree, the orchestra band and `run.html` also name each run's
Projects Overview group (decision P). `internal/delegate/session/groups.go` holds the one table:

| Group | States |
|-------|--------|
| Working | `starting`, `working`, `idle_shell`, `running` (an open one-shot run) |
| Waiting on you | `question`, `blocked`, `idle_no_result`, `gone` (incl. a run ended `gone`), `failed` (ended with a non-zero exit), `unknown` (a cloud send without an outcome) |
| Ready for review | `done` (the result file waits to be read); any idle or ended run with an open PR |
| Landing | an idle or ended run whose PR is approved or queued |
| Idle | `ready` |
| Resolved | `ended` (exit 0, `stop`, `pane_closed`, `imported`); a merged PR |

Working and Waiting on you win over a PR. Waiting on you matches the run and agent kinds of
`status --all`'s needs_you (`blocked_agent`, `failed_run`, `lost_run`). The band runs no
readiness predicate: `list` keeps each open worker's observed state in its run folder
(`state.json`), and the band and tree read it until the ledger row closes.

`list` is the one verb that asks GitHub. It reads the PRs of all its runs with one call
(`gitwatch.FetchBranchPRs`), within 5 seconds, and keeps each run's PR state and group in
`state.json`. For a `--worktree` worker, `list` checks the current branch or falls back to the original
branch. Workers can reuse branch names. Each run matches PRs from its start up to, but excluding,
the next independent start on that branch. A resume inherits the original start from the ledger.
Without that start, no PR matches. An open PR wins, then the most recently updated match.
If cleanup removes a later run's folder, `list` loses its branch name.
That run no longer limits which PRs an older worker on the same branch can match.

If GitHub reports more than 20 PRs for a branch, `list` and `tree` use the saved PR state.
After the lookup, `list` checks the saved PR under the session lock.
It skips the write if the saved PR changed or the worker stopped during the lookup.

A run without its own worktree has no PR here, since its branch is the caller's. `tree`
and the band read the kept copy, also for a closed run. Plain `list` skips closed runs, so
`list --all` moves their PR state on. When the GitHub lookup fails, `list` shows the state's own
group, says so once on stderr and leaves the kept copies as they were.

**stop** records the pane's foreground pids and their start times, refuses to type when the
input line may hold a draft (plain or mixed text, or a failed styled read; an all-grey
suggestion reads as empty), types `/exit` (Claude) or `/quit` (Codex), waits until process-info
positively shows the shell alone, closes the pane, then reports recorded pids still running with
the same start time. It never signals. It prints `{run, name, pane_closed, tab_closed,
survivors[], why}`; `why` always names the reason when the pane stays open. The workers tab
closes after its last worker. When a pinned worker's pane id now holds another terminal, stop types
nothing and closes nothing, and the row closes as gone. The name check and the row open run under one
project-wide lock (`.wipnote/delegate/names.lock`), so concurrent spawns of one name from any callers
yield one worker. A close takes the same lock while it closes the row and then the worker's claims, so
a `spawn --resume` of that session starts only after both and keeps its own claim.

**Who ends a run.** A process that ends a run says so with a file in the run folder,
`ending-<pid>@<start time>-<n>`, and removes it at the end. `stop` holds one while it works, and
`delegate run` holds one for its interactive Claude worker from the spawn until the row is closed.
While that process lives, no other command closes the run as lost. One that finds the worker
gone leaves the row, the claims and the pane alone. One rule decides this (`workerLost`), and `list`,
`wait`, the name and item checks of `spawn`, its sweep and `stop` follow it:

- `list` shows `done` for an answered task, else `gone`, and the row stays open.
- `wait` reports `done` for an answered task. Else it looks again until the row closes and reports that
  end. After 30 seconds (`endingSettle`) it reports `gone` and closes nothing.
- `spawn` refuses the name and the item as it does for a live worker, and `send` refuses.
- A second `stop` waits, at most its `--wait`, for the first to close the run and reports that end.
  Past that time it ends the run itself, as `stop`.
- `delegate run` still sees that its worker is gone. It closes an answered run with exit 0 and an
  unanswered one as gone.

A process that was killed blocks nothing: its pid and start time no longer match a live process, so the
run closes as lost. The same holds where the system names no process, and for an older wipnote, which
writes no file. A `stop` whose pane is gone while it waits ends the run at once with its own reason.
Any other failed look at the pane says nothing. A `stop` that typed no exit command closes the worker's
claims itself, because no SessionEnd is certain then.

**Parallel worktree workers (feat-4310a889).** `spawn --worktree [--base REF]` creates a git
worktree at `<root>/.claude/worktrees/<name>` on a new branch `delegate/<name>` before placing the
worker, under `.wipnote/delegate/worktrees.lock`, and runs the worker there through `--work-dir`
and `--project-dir` (hooks and the ledger stay on the root; workspace trust is pre-seeded). A taken
name or branch refuses the spawn; any later failure removes the fresh worktree. Because each worker
has its own checkout, the one-worker-per-item rule does not apply to it, and the sibling workers of
one caller are family for the claim gate; the cap of 6 and the per-session episode close are
unchanged. `stop` removes the worktree and branch only when untouched (no changes, no untracked
files, no commits past the recorded base) and never forces; else it reports `worktree`, `branch`
and `kept`. A worker spawned from a linked worktree likewise runs in it (WorkDir = cwd).

**Codex in a worktree (feat-5f366a39).** Boot passes the folder to `wipnote codex --worktree`, on
spawn and resume. Hooks, ledger, claims and store stay on the project root. A Codex worker runs in
its caller's folder only when that folder is in a linked worktree.

Codex's `workspace-write` sandbox writes the folder it starts in and keeps git's folders read-only.
The launcher adds these `--add-dir` roots for a delegate worker in a linked worktree:

- the project's `.wipnote/` (or the external store),
- `objects/`, `refs/` and `logs/` in the repository's common git dir,
- the worktree's own git dir, `worktrees/<name>`,
- the top of the checkout, when the worker starts in a folder inside it.

git names these folders, and the checkout must be in `git worktree list` for the project, or nothing
is added. The git dir's `gitdir` file must name that checkout's `.git` file. No git root is added
when `objects/`, `refs/` or `logs/` is a symlink. `spawn` refuses `-C` and `--cd` with `--worktree`,
and the launcher adds nothing when one names a folder outside the checkout. A missing `logs/` folder is created first, unless the choice is read-only. A read-only choice (the review profile,
`--sandbox read-only`, a read-only Codex config) drops every added root. A worker in the main
checkout gets no git root.

Limits:

- The worker can move or delete other local branches, tags and remote-tracking refs stored as files,
  and can rewrite their reflogs.
- It can write its worktree's git dir, including `commondir` and `gitdir` (and `config.worktree` where
  `extensions.worktreeConfig` is on). That affects git commands run in that checkout later, the
  unsandboxed ones that resume and stop run included.
- It cannot write `packed-refs`, so it cannot delete or repack a packed ref. `git commit` can print
  `Unable to create '.../packed-refs.lock': Operation not permitted` and still commit.
- A reftable repository gets no git root, so its worker cannot commit.
- A custom Codex permission profile is not read for what it allows; only `read-only` in its name
  counts as a read-only choice.
- Folder trust: Codex looks up trust for the folder, then for the main repository's root, so a new
  worktree asks nothing when the project is already marked. In an unmarked project Codex asks, as it
  does at the root.

| Exit | When |
|---|---|
| 0 | spawn, list and tree succeeded; stop closed the pane |
| 1 | a refusal or error; stop left the pane open (the JSON still prints) |

**Names by work item (slice 15).** Without NAME, spawn names the worker `<item-id>-<slug of the
item title>`, cut to 32 characters on a word boundary (`core/slug.WorkerName`). That one name is
the mailbox name, the ledger `name` and the herdr agent name
`list` sets. A given NAME is kept as is. It is an address, not what a person reads: the Claude session
name (`--name`) is `<parent> › <item title>`, with ` · NAME` after it when the caller chose NAME.
`wipnote claude` names a fresh launch for a work item after the item's title. With no item it starts
as `<project>-<timestamp>`, the first prompt renames it to that prompt's opening words, and the
generated title replaces those. `--name`, `--resume` and `--continue` keep their names. A root
Claude session that later claims an item (`<kind> start`) is renamed to the item's title (cut to
48) on its next prompt, once, through the UserPromptSubmit hook's
`hookSpecificOutput.sessionTitle` (code.claude.com/docs/en/hooks). The claim leaves a mark in
`.wipnote/sessions/<sid>/`; the hook reads and removes it, and renames only while the session still
holds that item. Subagents and delegate workers are never renamed by a claim.

**Codex: recorded as unsupported (checked 2026-10-28).** learn.chatgpt.com/docs/hooks documents
only `additionalContext` (and a block decision) as UserPromptSubmit and SessionStart output, with no
title or name field, and the Codex emitter's field set is pinned because an unknown field drops the
whole response. No launch flag that names a Codex session is documented; the changelog's `/title`
(codex-cli 0.164.0) is a TUI command, not a launch or hook contract. So a Codex worker is named only
in wipnote (mailbox, ledger) and in herdr (agent name); boot passes it no name flag. Revisit when a
Codex doc names a session-title contract.

`spawn --container` starts the worker in the project's devcontainer (section 2.7).

`spawn NAME2 --resume NAME` (slice 20, `delegate-resume.md`) starts NAME2 on NAME's last harness
session: `wipnote claude --in-place --resume <id>` or `wipnote codex --in-place --resume <id>`, in
NAME's recorded cwd and place, with NAME's harness and work item unless given. The new row has
`resumed_from` = NAME's run id. The old row stays closed. The command refuses a
live NAME, a swept run folder, no recorded session id, a gone working folder, `--harness` or
`--container` that disagree with the old run, a run already resumed, and a Codex resume with a brief.

A resume keeps the old run's profile and flags and changes only what it was given
(`session.inheritSetup`), so `--model` on a review worker leaves it read-only. A new access flag after
`--` replaces the old one, and a new `--profile` starts a new setup.
New `--tools` lift an old `--disallowedTools` entry only when they name that exact tool, so
`Bash(git push *)` stays. `--tool`, `--mcp`, `--plugin`,
`--cache-ttl` and the rules flags rebuild a Claude worker's generated flags and keep the caller's own.
The caller's own `--settings` replaces the file that all of these but `--tool` write to. Such a resume is
refused unless it passes `--settings` again.

Slice 16 adds the claim rules of section 5 of [delegate-history.md](delegate-history.md): spawn also refuses a second live worker on the same
work item (its id resolved first, after a resume's default), the brief and every sent task begin
with the worker's own claim line, and list, stop, wait and spawn close a lost worker (folded first,
like every close) with its run folder finished and its claim episodes expired. After a clean stop the
worker's SessionEnd closes its episodes as abandoned; Antigravity sends none, so stop closes them.

**Codex worker setup.** Codex workers start with only the wipnote plugin and no configured MCP servers.
Run `wipnote codex --init` first if the plugin or its hooks are missing.
Host workers reuse the recorded Codex home at boot and resume. They leave the owner's config and hook trust unchanged.

The `--mcp` flag reads system servers from `/etc/codex/config.toml` and user servers from `config.toml` in the Codex home. Add project-only servers there before selecting them.

- Use `--profile standard` to add a configured plugin with `--plugin NAME` or a server with `--mcp NAME`. Repeat either flag for more names.
- Use `--profile review` for a read-only sandbox. Review rejects both flags on spawn and resume.
  Plugins and MCP servers can write outside the sandbox.
- Use `--profile full` alone to keep configured plugins and MCP servers. It requires wipnote enabled and rejects `--plugin` and `--mcp`.
- Resume with `--resume` to keep the selection. A new profile replaces it.
- Use `--container` for a separate Codex home. The container runs setup and resolves names there. Its full access rules out review.

Codex reads sandbox and approval choices from the base configuration.
Remove the unsupported top-level `profile` key from `config.toml`. Move named settings to `NAME.config.toml` for explicit Codex launches.
Worker files named `wipnote-worker-*.config.toml` contain only plugin and MCP server switches. Each launch replaces the matching file atomically.
Project settings outrank the profile. The launcher uses command-line overrides to enable selected entries and disable the rest.
Names containing dots or equals signs may keep their project settings. Check the spawn warning.
A full container reports `null` for both lists until its own configuration is known.

**Worker setup (feat-d6db84fc).** A Claude worker starts lean, and the delegator chooses its setup per
task; spawn never infers it from the brief. `--profile` is one of `simple` (haiku, low), `standard`
(sonnet, medium; the default), `deep` (opus, high) or `full` (Claude's own start: no lean flags, the
user's model and effort, the orchestrator prompt). A user profile in `~/.wipnote/config.json`
(`delegate.claude.profiles.<name>`: model, effort, tools, mcp, plugins, userRules, projectRules) replaces a built-in
of the same name, and `delegate.claude.defaultProfile` picks the default. `--model`, `--effort`,
`--tool T`, `--mcp NAME`, `--plugin NAME`, `--user-rules` and `--project-rules` add to or override the profile; raw flags
after `--` win. Lean Claude workers cache for 5 minutes
(`promptCacheTtl`) unless `--cache-ttl 1h` or a profile's `cacheTTL` says otherwise. `simple` and `standard`
leave out the project's `CLAUDE.md` and rules, and tell the worker so; `deep` and `--project-rules` keep them.
A managed policy `CLAUDE.md` cannot be excluded. Measured results
against native subagents, and their limits, are in
[delegate-token-benchmark.md](delegate-token-benchmark.md).

What lean drops, and the flags that do it (they follow the brief, as BootArgv requires; `--tools` is
one comma-joined value because the flag is variadic): no `~/.claude/CLAUDE.md`, auto memory, git
status in the prompt or plugin sync (the `--settings` overlay, with `claudeMdExcludes` JSON-encoded
from the OS home); no MCP servers (`--strict-mcp-config`); no skills or subagents and only Bash,
Read, Edit, Write (`--tools`); no Chrome (`--no-chrome`); no orchestrator or research-routing prompt
(the hidden launcher flag `--no-orchestrator-prompt`; the mods' rules stay). `--setting-sources` is
not used: `project` hangs a worker on an "Allow external CLAUDE.md file imports?" dialog.
Measured first request (cache write tokens): 75,100 default, 19,043 native subagent, 15,134 lean.

`--mcp`: a local server (`~/.claude.json` `mcpServers`, its `projects[<root>]`, or `.mcp.json`) stays
under `--strict-mcp-config` with a generated `mcp.json` in the run folder (mode 0600; only the path is
on argv). A claude.ai connector (`claude.ai NAME`) or plugin server (`plugin:x:y`) cannot load under
strict, so strict is dropped and every other server `claude mcp list` shows is denied by exact name
(`deniedMcpServers` in the settings; `allowedMcpServers` removes all connectors). ToolSearch is added
to `--tools` with any MCP server (159,656 tokens of definitions without it, 18,474 with). `--plugin`:
`enabledPlugins` only overlays, so every plugin in `~/.claude/settings.json` is set false except the
requested ones, and Skill is added. An unknown profile, server or plugin refuses the spawn and lists
the valid names. The setup is in spawn's JSON, in `session.json`, and in the ledger's `setup` column
(names only); a `--resume` that chooses nothing keeps it. Container workers get no
`claudeMdExcludes` (the container's home is not the host's).

Planned on top: `--write` (slice 12).

### 2.5.1 Queued starts (`delegate spawn --queue`)

A start that the load guard or the worker limit refuses can wait. `--queue` saves it in
`<store>/delegate/spawn-queue.ndjson` and wipnote starts the worker exactly once when there is
room, also after the session that asked for it ended. It is an outbox on the pattern of
`internal/commitqueue`, not a job engine, and it adds no process.

**What wakes it.** Nothing runs in the background. These drain the queue, and only in a delegator
(never in a worker's own process, and never in a container worker):

- `delegate wait` and `delegate watch` drain when they begin, then about every 20 seconds while
  they run (`spawnqueue.DrainTick`), and once more when they end, inside their own deadline. After
  the timeout they start nothing and wait for no lock.
- `spawn`, `run`, `send`, `stop`, `list`, `tree`, `result`, `questions` and `answer` drain once
  when they end without an error. A stop, a lost worker and an ended one-shot run are all seen by
  such a verb, so the room they leave is used.

The other delegate verbs do not drain: `queue`, `inbox`, `reply`, `boot`, `run-pane`, `status-line`, `view`,
`doctor`, `profiles`, `install-layout` and `import-orch`. With nothing queued a drain reads one file
size. **A waiting start pauses while no wipnote process runs**, and while the draining process has
no herdr pane or hc terminal. `wipnote status` and `delegate queue` list the waiting starts and say
so. A drain that fails prints a warning, once per command for the same message, and never fails its
verb or ends a wait.

**Waiting for a queued worker.** `delegate wait NAME` and `delegate watch NAME` take the name of a
queued start. They wait for the start and then for the worker, in one call and within the one
`--timeout`. Until the worker starts, wait's payload has `queue` (the request's id) and an empty
`run`, also when it ends as `timeout`, and watch prints `queue=Q name=N state=queued`. A start that
stopped or was cancelled ends both as `not_started`, with the reason, and exit status 5. `delegate
watch` with no name also lists the queued starts and keeps watching while one waits. A started
request counts as waiting only while its run has no boot claim.

The name is resolved once: the active request of that name; else, when a worker of that name is
open, that worker; else a stopped request. From then on the wait follows that request's id and the
run id it records, and nothing else of that name. So a request that is cancelled and queued again,
or an older worker of the same name, is never taken for it. When the request is gone before the
wait saw a run id, another command started the worker and removed the request: the wait then
follows the booted run of that name whose row opened after the request was queued, and reports a
cancel only when there is none. Each ordinary poll looks at the
recorded run, so a worker that booted is followed at once and not at the next drain. `delegate
queue cancel` resolves an exact id first, then the active request of that name as it is displayed,
then a stopped one.

**Parts.** `internal/delegate/spawnqueue` stores and claims requests and knows nothing about
workers. `session.Spawn` starts workers. `session.QueueStarter` joins them, and the commands give it
the same routing, options and load guard that `delegate spawn` uses.

**The request** is one JSON line: a version, an id, the spawn's flags, who asked (session and
label), the folder it ran in and the branch that folder was on, the state, the run id of the attempt
in flight, the failed starts and a reason. A `--worktree` start saves the commit that its base named
when it was queued, and its checkout is cut from that commit. The request holds no environment, no
generated configuration and no pane. The brief and the flags after `--` are saved until the worker
starts, so `--queue` refuses either when it looks like a secret. A request larger than 1 MiB
(`spawnqueue.MaxRequestBytes`) is refused when it is added; the reader has no size at which it
gives up, so one line cannot block the others. The file is mode 0600 in the git-ignored `delegate/`
folder. A line of another version is written back byte for byte and is never started, changed or
cancelled.

**The lock.** Every change runs under `filelock.GuardStrict` on the queue file, for the whole
drain. When the lock cannot be taken nothing is done and the error is reported. The kernel drops
the lock when its process dies. No process id is read as proof that an owner lives. `spawn
--queue`, `queue cancel` and the save of a request wait for the lock. A drain that only follows a
verb, or runs on a tick, does not (`filelock.TryGuardStrict`): when another process holds the
lock it skips silently, because that process is draining already. So `delegate list` in a second
session never waits for a start in the first.

**Exactly once.** Three facts carry it:

1. The run id is made and saved in the request before the start, and `Spawn` passes it to the
   ledger, which refuses a second row with the same id.
2. The request stays until the worker booted. `Spawn` returns when the start line is typed, and the
   request then waits in state `started`.
3. A run's boot is decided once. `delegate boot` and a drain that gives up on a run both try to
   create `boot-claim` in the run folder by hard link, which fails when the name exists. Boot writes
   `booted`, the drain writes `closed`, and the first one wins. Boot starts a worker only in the
   call that made the claim: it refuses a run that is closed, claimed `closed`, or already claimed
   `booted`, so a start line that is typed or run twice starts one worker. Recovery reads the word.
   A claim that cannot be read is an error, never "nobody claimed it", and only the word `closed`
   lets a drain start the request again. The check of the ledger row alone would not do: boot reads the row and starts the harness later,
   after `devcontainer up` for a container worker, and a drain could close the row in between.

| The process dies | The next drain finds | It does |
|---|---|---|
| after the request is saved | no run id, or a run id with no row | starts the worker with that run id |
| after the ledger row | a row, no boot claim | claims `closed`, closes the row, saves a new run id, starts |
| after the pane | the same, and a pane | the same, and closes the pane while it holds its terminal |
| after the start line, before the outcome is saved | `booted` when the line ran | removes the request |
| | no claim when the line did not run yet | claims `closed` and starts with a new run id; the late line is refused |

A run that never booted is closed as a spawn that fails is: its slot in the workers record is taken
by run id, and its pane, then the tab, are closed only while the pane still holds the terminal the
run pinned (the check `unplace` uses, in one shared function). A pane id that herdr gave to another
terminal is left alone. `delegate stop` and a spawn whose boot fails release the same way. The
untouched checkout of a `--worktree` run that never booted is removed, so the retry finds its
branch free; a checkout with changes is kept and the request stops with that reason.

**One start at a time.** The load guard counts launcher processes, and a typed start has none until
it boots. So a drain starts one worker and stops, and the next request waits until that worker
booted or its 2 minutes passed. A start that failed and will be tried again stops the drain too,
so the order holds. The rule holds within one project. Two projects that drain at the
same moment can each start one worker, so the machine-wide worker limit can be passed by one worker
for each further project, as two plain `delegate spawn` calls at the same moment can.

**Failed starts.** A run that never booted counts as a failed start, as does a start that returns
an error. After 3 (`spawnqueue.MaxAttempts`) the request stops with its reason and stays listed
until it is cancelled. A typed line gets 2 minutes (`spawnqueue.BootGrace`) to boot before it counts
as failed. A refusal by the load guard, a full workers tab or a missing terminal is waiting: no
failed start, and the drain stops there so the order holds. A start that its caller cut short (a
wait's timeout, an interrupt) is no failed start either.

**Work that changed.** Before a queued start runs, wipnote checks that the work item is still open
and that the saved folder is on the branch it was on when the start was queued. When one differs,
or a live worker holds the name or the item, the request stops with that reason.

**Where the worker goes.** To the project's workers tab. When the tab does not exist yet, it is
made in the workspace of the process that drains. The pane that asked is not saved: it may be gone,
and herdr can give its id to another terminal. `--queue` outside herdr is refused, and so is
`--queue` inside a worker, before anything is saved: a worker starts nobody else's workers.

**Limits.**

- Exactly once covers the start, up to the boot. After a worker boots, its own failure is a worker
  failure: `wait` reports it as `gone`, and the queue does not start it again.
- A process that is killed between the creation of a `--worktree` checkout and its ledger row
  leaves the checkout. The next start finds the branch taken, and the request stops with that
  reason. Remove the checkout and queue the start again.
- Between its boot claim and its launcher process, a worker is not counted by the load guard. A
  slow container start can so let one more worker begin.
- A wait can pass its timeout while it waits for the workers lock or the worktree lock of a start
  that began before the deadline. After the deadline no start begins.
- The harness is chosen when the worker starts, by the routing of that moment, not when the start
  is queued.
- `--queue` never passes the load guard and refuses `--force-load`. It does not take `--resume`.
- A binary older than this one ignores the queue and its `delegate boot` does not claim; the start
  line always names the binary that typed it.

### 2.6 Mailbox verbs (available, slice 11)

```
wipnote delegate send NAME [TEXT | --file PATH|-]
wipnote delegate wait NAME --timeout D
wipnote delegate result NAME
wipnote delegate questions NAME
wipnote delegate inbox            # inside a worker
```

**send** refuses, writing nothing, unless the readiness predicate accepts input and the input line
holds no draft (the same `SendCheck` as slice 10; a grey suggestion reads as empty), and while the
newest inbox task is not acked yet. The whole decision (row still open, readiness, input line,
ack) and the post run under `mail/<name>/send.lock`. It writes
`inbox/<seq>-<task>.json` first, with the result preamble (decision R) that also names the question
file `outbox/<task>-q<n>.json`, then types the same text with `herdr agent prompt` as a hint and
marks the message `hinted`. A failed hint keeps the task in the inbox (`hinted: false`,
`hint_error`). Prints `{run, name, task, turn, hinted, hint_error}`. `turn` counts the worker's tasks.

**wait** needs `--timeout` and settles, in this order: a closed row (`stopped`, or `gone` for
`end_reason=gone`) at once; a lost pane (`gone`: the row closes as gone only if still open, and only
the worker sessions' own claim episodes are expired; a harness that exited in a live pane counts
the same, and a run that another process is ending is left to it, see **Who ends a run**); the
current task's result file (`done`, even
with silent hooks or a turn stuck at working, D1 and D1b); a pending ask (`asks`, with the rows of
`questions`, D7); a folder-trust dialog (`blocked`, even before the first task is acked); then the
predicate's `ready`, `idle_no_result` or `idle_shell`. While the newest task is not acked, the hook
turn state belongs to an older turn and never settles the wait; the ack is read before the events.
Every herdr call is bounded by the wait's deadline, which still ends in `timeout` and exit 124.
`gone` exits 3 and `blocked` exits 4, so `wait && result` never reads a lost or held worker as
finished; every other outcome exits 0 (bug-da9bde6f).
It polls at most twice a second, never reads the input line (D8) and writes no run state; its only
writes are the two ledger ones under the ledger lock on a still-open row (a `/clear` session joins
`worker_sessions`; the worker-loss close). Prints `{run, name, turn, outcome, task, detail, asks}`.

**Run scoping.** A mailbox is keyed by worker name, so a later worker with the same name shares
it. Every message carries `run`, and send, wait, list, result, questions, inbox and the worker's ack
hook read only their own run's tasks (and the result and question files of those tasks).

**result** prints the newest result file's body and the task it answers whatever the state
(D3), or `"result": "none"`. **questions** prints the current session's pending AskUserQuestion
and PermissionRequest calls and the newest task's unanswered question files as rows `{id, kind, task,
tool, text, options}`; a question file is answered once an inbox message has `in_reply_to` set to
its id (slice 17 writes it). `delegate view` of an interactive run prints each new set of pending
asks. **inbox** reads the mailbox of the run named by `WIPNOTE_DELEGATE_RUN`; `lost: true` marks a
task that was neither hinted nor acked.

**Worker hooks** (in addition to the bind events): PreToolUse writes `tool_start`, or `question`
for AskUserQuestion with a bounded summary of the questions and options; PostToolUse and
PostToolUseFailure write `tool_end` (a Claude background shell: see below); PermissionRequest writes
`permission_request` when the prompt reaches the person; UserPromptSubmit, after its `prompt` event, acks the newest inbox task. The
Stop event records only that the turn ended.

**Background shells.** Claude fires PostToolUse when a background shell starts, not
when it ends. That `tool_end` carries `background: true` and the task id (`task`), and it does not
close the shell. The real end is a second `tool_end` with no mark. Two things write it:

- The Stop or UserPromptSubmit hook that reads the shell's task-notification in the transcript,
  whatever its status. UserPromptSubmit writes its `prompt` event first, so a woken worker never
  looks idle in between. A worker's Stop reads up to 256MB of new transcript. A nested harness can
  resume the worker's own session and share its transcript. Its hooks do not read it: the worker's next
  Stop or prompt does. The session is the nested harness's own only when every event in its events file
  is `nested`. In any other case, and when that file is missing or over 8MB, the worker reads.
- The `TaskStop` call that ended the shell. Claude sends no notification then, so the event names the
  `task`.

A notification can name several tasks and no tool call. It then writes one `tool_end` for each `task`.

A shell that a subagent started also closes when that subagent ends: at its `subagent_stop`, at its
notification, or at the `TaskStop` that names it. Claude can report no end for such a shell. In
older versions one could outlive its subagent. It does not hold the worker then.

A shell that a person stops in Claude's own task view can leave no trace. The worker then stays at
`idle_shell` until its next session starts. A `session_start` of the worker with a new id (`/clear`) starts the
shell state over. One with the same id, after a compaction, does not. Codex and Antigravity fire PostToolUse at the shell's real
end, so theirs carry no mark.

A one-shot Claude run inside herdr waits through `idle_shell`. It fails with `no_result` only after
the worker stayed at `idle_no_result` for 3 seconds (`WorkerOptions.IdleGrace`). A Stop hook can read
a shell's end just before Claude starts the turn that end wakes. A new prompt or a result in that time
cancels the failure. `wait` has no such grace and reports what it sees.

| Exit | When |
|---|---|
| 0 | send, result, questions and inbox succeeded; wait settled on `done`, `ready`, `asks`, `idle_no_result`, `idle_shell` or `stopped` |
| 3 | wait: `gone`, the worker is lost (pane or harness gone, or its run ended `gone`) |
| 4 | wait: `blocked`, the worker waits at a dialog in its pane (folder trust) |
| 5 | wait, watch: `not_started`, the queued start of that name stopped or was cancelled (2.5.1) |
| 6 | wait, watch: `unknown`, a cloud worker may have got its message or not, and no report came |
| 124 | wait: the timeout passed |
| 1 | a refusal or error, including wait without `--timeout` |

### 2.7 Container workers (available, slice 21)

`delegate run --container` and `delegate spawn --container` run the worker in the project's own
devcontainer (decision C): `.devcontainer/devcontainer.json`, `devcontainer up --workspace-folder
<root>`, then `devcontainer exec --workspace-folder <root>`. wipnote never names an image, a config
override or a docker command. There is no second-account gate.

- **Container startup refusals** include no `.devcontainer/devcontainer.json` or no
  `devcontainer` CLI (each names the fix), a working folder outside the project, `ccx task` under
  `--container`, and Codex unless this host is in `delegate.codex.dangerFullAccessHosts` (bwrap fails
  in containers, so slice 12's ladder refuses; opted in, `codex exec` and a Codex worker get
  `--sandbox danger-full-access` with a warning). `codex review` is refused under `--container`.
- **run:** an argv that is not `claude` or `codex` is a ccx task's arguments and runs as
  `claude -p` (harness `claude-print`). The run (pane or headless) runs `devcontainer up`, writes
  `container.json` (place, workspace folder) and `up.log`, then the tool through `devcontainer exec`
  with run-folder paths and the cwd mapped into the container's workspace folder. The output comes
  back through exec, so the logs and the answer are written on the host. The host's codex profiles
  are not used inside.
- **spawn:** returns `starting` at once with the same boot line. The boot, in the pane, runs
  `devcontainer up` (minutes the first time) and execs `devcontainer exec --workspace-folder <root>
  [--remote-env ...] wipnote claude|codex --in-place ...`, with the cwd and the brief's result path
  mapped. `session.json` records `place=container`, the root and the workspace folder.
- **Inside:** the worker carries `WIPNOTE_DELEGATE_PLACE=container`, `WIPNOTE_DELEGATE_RUN` and
  `WIPNOTE_DELEGATE_CALLER`. Its hooks write only files it alone owns in its run folder, each replaced
  by rename (`core/containerwrite`): `events-<session>.ndjson`, `session-<session>.json` (its
  sessions-ledger row and family entry), `harness.proc` and `nested-<pid>-<start>` (section 2.5), `gate-<id>.json` (gate runs, which its own completion gate
  also reads), and its own claim shard. It never writes the sessions, gate or delegations ledger,
  the family index, `.active-session` or `.wipnote/.gitignore`.
- **Fold:** every close of a container worker's row (stop, wait's or list's loss close, spawn's
  cleanup) and the end of a one-shot run first fold those files into the host's sessions ledger
  (`host=container`, the real harness, each run and its end, a resumed run's folder included), the
  family index and the gate ledger. The host records what it folded in the run folder's
  `folded.json`, so nothing is folded twice. A file the worker writes after its row's last fold (a
  late SessionEnd) is folded by the next `delegate list` or before a sweep, and a sweep keeps a run
  folder until its files are folded.
- **Claims inside:** a container worker's claim shards are its own, in `<run>/claims/`; a
  completion that would close another session's shard leaves a pending close
  (`claim-close-<id>.json`). The fold merges the shards and applies each pending close once, under
  each shard's lock.
- **Paths:** every task sent to a container worker (the brief and each `delegate send`) names its
  result and question files in the container's workspace folder; a send before the boot recorded
  that folder is refused.
- **stop:** herdr sees only the host's `devcontainer exec`. stop also records the worker's processes
  inside (found by its run id in `/proc`, through `devcontainer exec`) before it types anything, and
  after the pane closes reports any still running with the same start as a survivor with
  `where=container`. It never signals. A failed probe is named in `unchecked`.

### 2.8 Planned commands

None of these exist yet. Flags come from the plan. Where the plan sets no exit code, the row says
"not set in the plan"; that is open, and the plan has no question id for it.

**`delegate doctor [--container]`, available (slices 12, 21).** Pass, warn, fail or skip per check, with the exact
stderr. Slice 12: `codex` (on PATH, its version), `bwrap sandbox` (a fresh probe, which refreshes
the cache `run` reads; skipped off Linux), `danger-full-access opt-in` (this host's name and
whether it is listed), `sandbox ladder` (the `--sandbox` a worker gets by default and with
`--write`) and `herdr`. Exits 1 when a check fails. With `--container` (slice 21; it starts the
container): `devcontainer` (the config and the CLI), `devcontainer up`, `wipnote inside`, `hook inside`
(a `wipnote hook user-prompt` fired inside as a worker of a probe run, whose events file must reach
the host's `.wipnote/delegate/`; the probe folder is removed after), `claude config writable` (the
container user's `~/.claude`; fix: chown the named volume) and `claude login` (`claude auth status`;
fix: log in once inside with `/login`). Without `--container` it prints one skip line. Slice 27: the
effective profile, and anything it could not turn off.

**`delegate answer NAME <qid> <text|option>`, planned (slice 17).** Checks that the question is still
pending and that the pane and terminal_id match. Then it types the answer with `herdr pane send-text`
and `herdr pane send-keys enter`. It refuses a pane or terminal_id mismatch, a permission,
folder-trust or login dialog, a stale or unknown qid, and any call outside herdr. Until Phase B B9
passes, an option number is refused with that reason. Exit codes: not set in the plan.

Related planned commands outside `delegate`: `wipnote doctor --project-thread` (slice 23).
`wipnote plan project-instructions <plan-id>` is on main (slice 24).

## 3 to 8. Decisions, claims, parity, orchestra and Phase B results

Moved to [delegate-history.md](delegate-history.md): section 4 Owner decisions, 5 Claims, 6 Interactive
parity, 7 wipnote-orchestra merges into delegate, 8 Phase B results. Section numbers there are unchanged.

## 9. Open

- Whether `spawn` NAME becomes optional when slice 15 derives `<item-id>-<slug>`. The plan has no
  question id for it.
- Exit codes for every planned command. The plan sets none and has no question
  id for them.
- Slice 27's notes leave four facts to verify on the real CLIs: whether `--strict-mcp-config` also
  drops plugin-bundled MCP servers; whether `codex -c mcp_servers={}` replaces the table; whether the
  key is `tools.view_image` or `features.view_image`; and which servers a trusted project's Codex
  config can still add.

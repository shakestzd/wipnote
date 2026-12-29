# CLI Reference

All commands are invoked as `wipnote <command>`. Run `wipnote help --compact` for a quick summary, or `wipnote <command> --help` for detailed usage on any command.

---

## Work Items

Commands for managing the core work item types. All four types share the same lifecycle subcommands.

| Command | Description |
|---------|-------------|
| `feature [create\|show\|start\|complete\|list\|add-step\|delete]` | Feature work items |
| `bug [create\|show\|start\|complete\|list\|add-step\|delete]` | Bug tracking |
| `spike [create\|show\|start\|complete\|list\|add-step\|delete]` | Time-boxed investigation spikes |
| `track [create\|show\|start\|complete\|list\|add-step\|delete]` | Multi-feature tracks (initiatives) |

### Common subcommands

| Subcommand | Usage | Description |
|------------|-------|-------------|
| `create` | `wipnote feature create "Title" --track <trk-id> --description "..."` | Create a new work item |
| `show` | `wipnote feature show <id>` | Display work item details |
| `start` | `wipnote feature start <id>` | Mark as in-progress and set as active |
| `complete` | `wipnote feature complete <id>` | Mark as done. `--remove-lane` also removes the item's lane worktree when that loses nothing |
| `list` | `wipnote feature list [--status todo\|in-progress\|done]` | List work items with optional status filter |
| `add-step` | `wipnote feature add-step <id> "Step description"` | Add an implementation step |
| `delete` | `wipnote feature delete <id>` | Delete a work item |

!!! note "Required flags"
    `feature create` and `bug create` require `--track <trk-id>` and `--description "..."`.

!!! note "`remove_lane_on_complete` (config key) and `--remove-lane`"
    `complete` keeps the item's lane worktree and branch by default. `--remove-lane` removes them for one `feature`, `bug` or `spike`. `.wipnote/config.json` key `remove_lane_on_complete` (`true` or `false`, default `false`) does it for every completion in the project, and `--remove-lane=false` beats it. A completion that a hook starts, such as after a commit or a merge, ignores the key and keeps the lane, because nobody reads its output.

    The worktree stays when it has changes, hidden edits, untracked files or a git operation in progress. It also stays when it is locked, is the current folder, is open in another program, or is used by another unfinished item or a live delegate worker. Git-ignored files keep it too, and the output names some of them. Only files with evidence that a tool makes them again do not count: those in a `node_modules` folder beside a tracked `package.json`, `.pyc` files in `__pycache__` and an unedited `.wipnote/.gitignore`. The item is done either way, and the output gives the path of a worktree that stays and the reason.

    A branch with commits that are not pushed or merged stays. The tip of a deleted branch is first saved at `refs/wipnote-archive/<branch>/<commit>`, so `git gc` cannot drop it. Starting the item again brings the branch back at the same commit, with its upstream.

!!! note "`completion_base` (config key)"
    `complete` needs a linked commit on the default branch. `.wipnote/config.json` key `completion_base` (env `WIPNOTE_COMPLETION_BASE` wins) sets which one: `upstream` (origin default only), `local` (local `main`/`master` or upstream; for projects that merge locally and never push), or `auto` (default: upstream, plus local `main`/`master` while it is ahead of upstream). Unknown values warn and use `auto`.

---

## Search & Status

Quick commands for finding work items and checking project state.

| Command | Usage | Description |
|---------|-------|-------------|
| `find` | `wipnote find <query>` | Search work items by title or ID |
| `wip` | `wipnote wip` | Show all in-progress work items |
| `status` | `wipnote status` | Quick project status summary |
| `snapshot` | `wipnote snapshot [--summary]` | Full project overview with counts and details |
| `web` | `wipnote web fetch <url>` | Read a web page whole and keep a dated copy; `web find`, `list`, `show`, `forget` manage the copies |

---

## Planning

Commands for creating, reviewing, and executing structured CRISPI plans.

| Command | Usage | Description |
|---------|-------|-------------|
| `plan create` | `wipnote plan create "Title" --track <trk-id>` | Create a new plan |
| `plan create-yaml` | `wipnote plan create-yaml "Title" --track <trk-id>` | Create a v2 YAML plan file |
| `plan show` | `wipnote plan show <id>` | Display plan details |
| `plan start` | `wipnote plan start <id>` | Mark plan as in-progress |
| `plan complete` | `wipnote plan complete <id>` | Mark plan as done |
| `plan list` | `wipnote plan list` | List all plans |
| `plan list-yaml` | `wipnote plan list-yaml` | List all YAML plans sorted by created_at |
| `plan generate` | `wipnote plan generate <trk-id>` | Generate a CRISPI YAML plan for a track |
| `plan rewrite-yaml` | `wipnote plan rewrite-yaml <id> --file <path>` | Validated atomic update of plan YAML |
| `plan validate-yaml` | `wipnote plan validate-yaml <id>` | Validate a YAML plan's schema |

### v2 Slice Lifecycle

Commands for per-slice review and incremental promotion (v2 plans only).

| Command | Usage | Description |
|---------|-------|-------------|
| `plan approve-slice` | `wipnote plan approve-slice <plan-id> <num>` | Set `approval_status=approved` for a slice |
| `plan reject-slice` | `wipnote plan reject-slice <plan-id> <num> [--changes-requested]` | Set `approval_status=rejected` (or `changes_requested`) |
| `plan answer-slice-question` | `wipnote plan answer-slice-question <plan-id> <num> <question-id> <answer-key>` | Record answer to a slice-local question |
| `plan set-slice-status` | `wipnote plan set-slice-status <plan-id> <num> <status>` | Set execution status (`not_started\|promoted\|in_progress\|done\|blocked\|superseded`) |
| `plan promote-slice` | `wipnote plan promote-slice <plan-id> <num> [--waive-deps]` | Promote an approved slice to a feature work item |

---

## Specifications & Quality

Commands for feature specs, test generation, code review, and quality enforcement.

| Command | Usage | Description |
|---------|-------|-------------|
| `spec` | `wipnote spec [generate\|show] <feature-id>` | Generate or view feature specifications |
| `tdd` | `wipnote tdd <feature-id>` | Generate test stubs from spec acceptance criteria |
| `review` | `wipnote review` | Structured diff summary against base branch |
| `compliance` | `wipnote compliance <feature-id>` | Score implementation against spec |
| `check` | `wipnote check` | Run automated quality gate checks |
| `health` | `wipnote health` | Code health metrics (module sizes, function lengths) |

---

## Sessions & Observability

Commands for session management, analytics, and work item relationships.

| Command | Usage | Description |
|---------|-------|-------------|
| `session list` | `wipnote session list` | List recorded sessions |
| `session show` | `wipnote session show <id>` | Display session details and tool calls |
| `analytics summary` | `wipnote analytics summary` | Work analytics overview |
| `analytics velocity` | `wipnote analytics velocity` | Development velocity insights |
| `link add` | `wipnote link add <from-id> <to-id> --type <type>` | Create a typed edge between work items |
| `link remove` | `wipnote link remove <from-id> <to-id>` | Remove an edge |
| `link list` | `wipnote link list <id>` | List edges for a work item |

---

## Data Management

Commands for data import, export, and index maintenance.

| Command | Usage | Description |
|---------|-------|-------------|
| `batch apply` | `wipnote batch apply <file.yaml>` | Apply bulk work item operations from YAML |
| `batch export` | `wipnote batch export` | Export work items to YAML |
| `ingest` | `wipnote ingest` | Ingest Claude Code session transcripts (JSONL) |
| `backfill` | `wipnote backfill [feature-files\|tool-calls-feature]` | Rebuild derived tables |
| `reindex` | `wipnote reindex` | Sync HTML work items to SQLite index |

---

## Development & Operations

Commands for autonomous development, building, agent configuration, and maintenance.

| Command | Usage | Description |
|---------|-------|-------------|
| `claude` | `wipnote claude [--dev] [--continue\|--resume <session-id>]` | Launch Claude Code with wipnote plugin; `--resume <id>` resumes a specific prior session |
| `yolo` | `wipnote yolo --feature <id> [--track <id>] [--resume <session-id>]` | Autonomous dev mode with engineering guardrails |
| `build` | `wipnote build` | Build Go binary (dev workflow) |
| `agent-init` | `wipnote agent-init` | Output shared agent context (safety, attribution, quality gates) |
| `statusline` | `wipnote statusline --session <id>` / `--cache` | Print the active work item (icon + title, with track progress) as one line. For Claude Code, use the native `/statusline` and point it at `wipnote statusline`, e.g. `wipnote statusline --session "$(jq -r .session_id)"` (or the session-independent `wipnote statusline --cache`) |
| `worktree` | `wipnote worktree list [--json]` / `wipnote worktree clean [--yes] [--json]` | List the repo's worktrees with dirty and merged state (including squash merges); `clean` dry-runs by default and with `--yes` removes clean, merged worktrees and their local branches. It keeps the worktrees of unfinished work items and open delegate runs, edits hidden by `assume-unchanged` or `skip-worktree`, and a branch whose commits are not pushed or merged. Gitignored files and folders go to `archive/worktrees` in the store first, without extended attributes or macOS resource forks. More than 200 MB of them keeps the worktree, and so does a store that cannot take the archive. A program with its working directory or an open file there keeps the worktree. An archive that something deletes during the removal is written again. A store, item, branch record, run or ledger it cannot read stops it before it removes anything. One that becomes unreadable later keeps the worktrees still to be checked. The tip of every deleted branch is first saved at `refs/wipnote-archive/<branch>/<commit>` |
| `upgrade` / `update` | `wipnote upgrade [--check] [--version 0.54.9]` | Self-update CLI from GitHub releases |

!!! note "`launch.claude.autoCompactWindow` (config key)"
    `wipnote claude`, `yolo`, `dev` and `delegate spawn` Claude workers pass `--autocompact 400k` to Claude Code (a one-shot `claude -p` worker does not), which then compacts at about 367K tokens. Cost per turn grows with context. Set `launch.claude.autoCompactWindow` in `~/.wipnote/config.json` to another size (`"300k"` or `300000`, from 100k to 1M), or to `"auto"` or `"off"` to add no flag. An invalid value warns once and uses `400k`. wipnote adds nothing when you pass `--autocompact` yourself or set `CLAUDE_CODE_AUTO_COMPACT_WINDOW`, `DISABLE_AUTO_COMPACT` or `DISABLE_COMPACT`. Codex and Antigravity launches are unchanged.

!!! note "`launch.claude.startup` (config key)"
    Leaves things out of the context of the Claude sessions wipnote launches. Tools, connector text and the skill list are sent again after every compaction, so they decide how full a session restarts. Set it in `~/.wipnote/config.json`:

    ```json
    {"launch": {"claude": {"startup": {
      "denyMcpServers": ["claude.ai Google Slides"],
      "disablePlugins": ["plugin-dev@claude-plugins-official"],
      "disallowedTools": ["NotebookEdit"],
      "skillListingFraction": 0.004
    }}}}
    ```

    `denyMcpServers` takes the names `claude mcp list` prints. `skillListingFraction` is the share of the context window the skill list may use (Claude Code's default is `0.01`): every skill keeps its name, and the least used lose their descriptions. Unset keys change nothing. `wipnote claude -- -p` launches follow it too. If you pass `--settings` yourself, none of it applies; a `--disallowedTools` you pass replaces only that list. Lean and one-shot delegate workers bring their own settings, so none of it applies to them. Other delegate workers follow it except for `disallowedTools`, because a worker without Bash cannot reply. An unknown key, a wrong value or a config file wipnote cannot read warns, and then nothing is left out. `WIPNOTE_FULL_STARTUP=1` loads everything for one launch.

    A session also starts with every claude.ai connector (Notion, Gmail and so on) off. Claude turns one on with its `connect` tool when a task needs it, and you can with `/connectors Notion`. It works in the running session and lasts until that session closes. Set `"holdConnectors": false` to connect them all at the start. A connector named in `denyMcpServers` cannot be turned on at all, so leave out of that list any you want on request. Delegate workers, and launches where you pass `--settings` yourself, start with their connectors on, except those a setting denies.

!!! note "`launch.claude.trustStore` (config key)"
    `wipnote claude`, `yolo`, `dev` and delegated Claude workers add the project's app store to the session. Claude Code asks about an added folder in every new session until that folder has its own trust flag. At launch wipnote sets that one flag in Claude Code's config for a store made on this machine, and prints one line when it does. Set `launch.claude.trustStore` to `false` in `~/.wipnote/config.json` to keep the choice. wipnote then only warns, and `wipnote store trust` sets the flag on request. A store copied from another machine always needs `wipnote store trust`. So does a store that holds a `.claude` entry at any depth, in any letter case, or a folder wipnote cannot list: Claude Code loads skills, commands and agents from an added folder, and wipnote never writes one there. The launch names the entry in a warning, also after you trust the store. A value wipnote cannot read as `true` or `false`, or a config file that is not valid JSON, turns launch-time trust off. The warning says why wipnote did not set trust. A new store records a hash of the machine that made it (the hardware UUID on macOS, the machine id file on Linux), so a store restored to another machine with the same paths is not trusted at launch. When wipnote writes Claude Code's config it copies the file, keeps its indent and line ends, and changes only the trust flag. It refuses a config that is not one JSON object, a `projects` value that is not an object, and a config link whose target is missing.

---

## Work Item Types

| Type | Prefix | Purpose |
|------|--------|---------|
| Feature | `feat-` | Units of deliverable work |
| Bug | `bug-` | Defects to fix |
| Spike | `spk-` | Time-boxed investigations |
| Track | `trk-` | Initiatives grouping related work |
| Plan | `plan-` | CRISPI implementation plans |
---

## Deployment Profiles

wipnote launchers apply per-profile defaults based on the detected runtime environment.
Profiles are derived automatically — no manual configuration required for basic use.

| Profile | Runtime | Rollout Mode | Cleanup |
|---------|---------|--------------|---------|
| `host-production` | Host / bare metal | warn-only | manual |
| `devcontainer-dev` | VS Code devcontainer / Codespace | config-gated | auto-worktree |
| `local-plugin-dev` | Host + `--dev` / generated port | warn-only | manual |
| `ci-test` | CI / GitHub Actions | config-gated | auto-worktree |

**Staged rollout:** Host production stays warn-only until slice-9 migration tooling and runbooks
exist. Devcontainer and CI profiles are config-gated: isolation enforcement is off by default
and may be opted into via a config key. No profile flips to default-on in this release.

**Status output:** The `wipnote status` command reports fstype and journal-mode diagnostics
independently (plan-ae0c37b2 slice-4). Deployment profile information is a launcher concern
and does not duplicate that output.

---

## Launcher Doctor

`wipnote launcher doctor` diagnoses launcher/worktree health and prints
non-destructive remediation steps.

```bash
wipnote launcher doctor
```

**What it checks:**

| Check | Description |
|-------|-------------|
| Git state | Dirty main branch, ahead/behind origin |
| Managed worktrees | Stale entries whose directory has been removed |
| Session family | Legacy sessions (no family-id), canonical-root mismatch |
| Rollout gate | Whether `WIPNOTE_ENFORCE_ISOLATION` is active |

**Delegation:** The doctor reports that you should run
`wipnote cleanup orphan-sessions` and `wipnote reconcile` — it does NOT
run them automatically. This keeps it non-destructive by default.

**Legacy sessions:** Sessions created before `session_family_id` was
introduced are labeled **"legacy"** in the doctor output. They remain fully
visible to the CLI and require no migration.

**Rollout gate:** Host-production stays warn-only by default. To advance to
enforced isolation after doctor checks pass:

```bash
export WIPNOTE_ENFORCE_ISOLATION=true
```

See `docs/runbook/launcher-isolation.md` for the full step-by-step guide.

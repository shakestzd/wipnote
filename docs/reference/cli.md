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
| `complete` | `wipnote feature complete <id>` | Mark as done |
| `list` | `wipnote feature list [--status todo\|in-progress\|done]` | List work items with optional status filter |
| `add-step` | `wipnote feature add-step <id> "Step description"` | Add an implementation step |
| `delete` | `wipnote feature delete <id>` | Delete a work item |

!!! note "Required flags"
    `feature create` and `bug create` require `--track <trk-id>` and `--description "..."`.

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
| `pr audit` | `wipnote pr audit [--base B] [--json] [--gate]` | List each commit, work item and changed file on the branch, and what blocks a clean pull request. `--gate` exits non-zero on any problem |
| `pr reviewed` | `wipnote pr reviewed --by R [--findings N] [--fixed N] [--note T]` | Record an adversarial review as a git note on `HEAD^{tree}` in `refs/notes/wipnote-review`. It survives `pr tidy` and goes stale on any new change |
| `pr tidy` | `wipnote pr tidy [--base B] [--dry-run] [--allow-pushed]` | Rewrite the branch to one commit per work item. Writes a backup ref first and restores it on a conflict or a changed tree. Never pushes |
| `pr body` | `wipnote pr body [--base B]` | Print the facts for a pull request description, then the repo's template or a default outline |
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
| `relink-commits` | `wipnote relink-commits [id] [--dry-run]` | Repair commit links whose commit no branch, remote branch, tag or HEAD reaches after a rebase, amend or reword. It matches by patch id, then by subject and author time. Links with no match are kept and listed. |
| `ops verify` | `wipnote ops verify [--repair]` | Check that each work item's operation log replays to its HTML. `--repair` appends the change that catches a behind log up. |
| `ops sync` | `wipnote ops sync <folder>` | Merge this store's work items, plans, tracks and ledgers with other copies through a shared plain folder. Each copy runs it with the same folder. |
| `store move` | `wipnote store move [--dry-run] [--untrack]` | Move an in-tree `.wipnote/` store to the app store, so store commits stop landing on the project's branches. Every command does the copy on first use, and the launchers also do `--untrack`: one commit that removes the folder from the git index, then the folder is deleted. |
| `store adopt` | `wipnote store adopt [store-id \| old-project-path \| store-path]` | Give this project the store of a folder that moved or was cloned again. A moved git repo needs no command: its git config names its store. With no argument, lists the stores whose project folder is gone. |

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
| `worktree` | `wipnote worktree list [--json]` / `wipnote worktree clean [--yes] [--json]` | List the repo's worktrees with dirty and merged state (including squash merges); `clean` dry-runs by default and with `--yes` removes clean, merged worktrees and their local branches |
| `upgrade` / `update` | `wipnote upgrade [--check] [--version 0.54.9]` | Self-update CLI from GitHub releases |

!!! note "`launch.claude.autoCompactWindow` (config key)"
    `wipnote claude`, `yolo`, `dev` and `delegate spawn` Claude workers pass `--autocompact 300k` to Claude Code. Claude Code compacts 1M-context models at about 967K by default, and cost per turn grows with context. Set `launch.claude.autoCompactWindow` in `~/.wipnote/config.json` to another size (`"400k"` or `400000`, from 100k to 1M), or to `"auto"` or `"off"` to add no flag. An invalid value warns once and uses `300k`. wipnote adds nothing when you pass `--autocompact` yourself or set `CLAUDE_CODE_AUTO_COMPACT_WINDOW`, `DISABLE_AUTO_COMPACT` or `DISABLE_COMPACT`. Codex and Antigravity launches are unchanged.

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

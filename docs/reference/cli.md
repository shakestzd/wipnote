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
| `pr needs` | `wipnote pr needs [pr\|branch] [--json]` | List what a pull request needs: failed checks with the end of their log, open review threads, a conflict with the base. Changes nothing on GitHub |
| `pr open` | `wipnote pr open --title T --body-file F [--base B] [--reviewer codex\|claude\|agy] [--item <id>] [--check]` | Check the branch, push it, open or update its draft pull request, and get a critical review of it |
| `pr ready` | `wipnote pr ready [--base B]` | Mark the reviewed pull request ready, after the owner agreed |
| `health` | `wipnote health` | Code health metrics (module sizes, function lengths) |
| `pr follow` | `wipnote pr follow [pr\|branch] [--work-item <id>] [--timeout 60m]` | Follow a pull request until it is ready. Without an argument that is the one open pull request of the current branch. Send each trusted finding of `pr needs` to a Claude worker, check its commit and push it. Each finding gets a new Claude session on purpose, so that one finding does not steer the next. It reads the pull request again every 60 seconds while it waits, also while a part of the list cannot be read. A checked fix that was not pushed is checked again and pushed by the next start, when the head and the base branch are the same and the finding is still open. The check uses the rules and the `pr` settings of `pr open`. A finding that the pull request had before does not stop a push, also under another file name; one more credential, item id or path in your home folder does, a copy or a restored one too, but not one that a folded fix brings back while the files have no more of it than the base. Nobody reads the commit before the push, so text that only looks like a credential stops it as well. Another home folder path is a notice. wipnote does not check that the worker ran the tests; the checks of the pull request do that. The fix folds into its commit. That rewrites commits, so a local branch has then diverged. It is a new commit on top when a person has reviewed, when another open pull request has the same head branch or GitHub does not say whether one has, when the branch has a merge commit, or when that commit or a later one is by somebody else than the identity git uses here. For a commit on top, the rules `commit-count`, `fix-commit` and `file-twice` do not look at the commits before it, so `pr open` can ask for a fold or an `--override` later. A conflict gets no worker and always waits for you. When all that is left waits for you and no check is running, it stops with exit code 1 and one line for each finding. Run it in a clone of the repository; the worker gets a worktree of its own. It never merges, approves, comments or resolves a thread. The worker gets no GitHub login and its git cannot push, which guards against mistakes and is no security boundary. The text of a finding goes to the worker's provider, is visible in the worker's command line while it runs, and stays in the local run folder of the delegate |

!!! note "`pr` (config key)"
    `wipnote pr open` refuses a branch until every rule passes. Each finding names the command that fixes it.

    | Rule | Refuses |
    |------|---------|
    | `commit-count` | A push that publishes more than 10 commits |
    | `fix-commit` | A commit that fixes code the same branch added, a `fixup!`, `squash!` or `amend!` commit, a repeated subject |
    | `file-twice` | A file changed by more than one commit |
    | `stacked-branch` | Commits that the base lacks and that the open pull request of another branch brings. Pass `--base <that branch>`, wait until it merges, or take them out. Also a branch that starts with the commits of a merged pull request |
    | `changelog-section` | A line added to a changelog in a section other than Unreleased |
    | `item-id`, `home-path`, `credential` | A wipnote item id, the home folder of the user who runs the command, or a certain credential in anything that becomes public |
    | `description` | A description with no text under a section of the repository's pull request template. Without a template the sections are What and why, Risk tier, Proof it works, AI involvement, Where to look and How to revert |

    A squash merge leaves the commits of a lower branch on the branch above it. When a branch has findings, wipnote asks GitHub once which merged pull requests hold its first commit. When one of them ends at a commit of the branch, one `stacked-branch` finding stands for all the merged commits, and its command drops them: `git rebase --onto origin/<base> <that head>`, after a fetch of the base. Without such a pull request the branch is judged as a whole. When the read fails too, and then one line says that this was not checked. With `stacked-branch` off, wipnote does not ask.

    The count and the subject rules see every commit that the push publishes. The rules about files leave out merges and the `.wipnote/` folder.

    The three text rules read the branch name, the title, the description and every commit that the push publishes: its message, the names of new files and each added line. That includes merges, binary files, text that a later commit removes and the `.wipnote/` folder. In a test file, or a `testdata` or `fixtures` folder, an item id counts only when your store holds it. In `.wipnote/` ids pass when the project lets them into its git history (`git.itemIds`).

    `stacked-branch` refuses only what is certain too. When another branch has commits of this one, wipnote reads the open pull requests once. It refuses when the pull request of that branch brings the commits. In every other case one notice names the branch and the commits: a backup, a worker's branch, or an upper branch on an older version of this one looks the same in git. When the read fails, the notice says so.

    `home-path` and `credential` refuse only what is certain: your own home folder, a token in a format that a provider documents, or a private key with a body. Your home folder comes from the environment and is never printed. The homes of `root` and of the GitHub Actions runner name nobody and pass. Every other match is a notice: a home folder of somebody else, text after a word such as "password", and a token or key in a test file, or in a `testdata` or `fixtures` folder. Notices come after the findings, one line for each file, with its rules and line numbers. They never show the value of a credential and do not change the exit code. The reviewer gets them to judge.

    The first line of `wipnote pr open` and of `--check` names the work item that the branch belongs to, with its title. The reviewer gets the text of that item as the ticket, and the item keeps the review. A branch that no item owns goes to the active item of your session. `--item <id>` records the branch under another item before the checks run, also when one is recorded already, and says which one it replaced. An unknown id is an error, and `--check` takes no `--item` because it records nothing. The id stays in the terminal and in the store.

    Set `{"pr": {"maxCommits": 15, "off": ["file-twice"]}}` in `.wipnote/config.json` to change the limit or turn a rule off. `--override '<rule>=<reason>'` passes one rule for one run, and the description shows the reason.

    The branch is compared with `origin/<base>` as this clone last fetched it. The push stops when origin has moved on: fetch and run the command again. It goes to origin's push address, and an origin with several is refused.

    The review uses the principal review brief and runs in a new session, in another harness than the author's when one is installed. The reviewer gets the pull request, the checkout and the title and text of the work item, and not the item's notes. Claude gets no tool that writes and Codex a read-only sandbox. Antigravity runs in its plan mode, and wipnote cannot check that this mode writes nothing.

    `wipnote pr open` prints the report and always stops at the draft. It fails unless the verdict is merge with no blocking finding, and then prints the state of the pull request. An answer whose last two lines are missing or do not agree with its findings has no verdict. The work item that owns the branch keeps the verdict for the exact files and the base branch. A fold that changes no file needs no new review. A rebase onto a changed base does.

    `wipnote pr ready` compares the pull request's head on GitHub with the reviewed files and then marks it ready. GitHub has no call that does both at once. So the command reads the pull request again, and sets it back to draft when its commit or base changed in between. For that short time it was ready, and a push after the second read is not seen. When GitHub refuses the mark, or does not show the pull request open and ready after it, the command fails, changes nothing more and prints the state it finds.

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
| `store move` | `wipnote store move [--dry-run] [--untrack]` | Move an in-repo `.wipnote/` store to the app store, so store commits stop landing on the project's branches. Only this command moves a store. Without `--untrack` the git index does not change. With it, the command stages the removal in the checkout you run it in and renames the folder to `.wipnote.moved-<time>`. It deletes no store record and makes no commit, and names the files in the renamed folder that differ or were not copied. Run it again to take in records written after the move. |

---

## Development & Operations

Commands for autonomous development, building, agent configuration, and maintenance.

| Command | Usage | Description |
|---------|-------|-------------|
| `claude` | `wipnote claude [--dev] [--continue\|--resume <session-id>]` | Launch Claude Code with wipnote plugin; `--resume <id>` resumes a specific prior session |
| `yolo` | `wipnote yolo --feature <id> [--track <id>] [--resume <session-id>]` | Autonomous dev mode with engineering guardrails |
| `build` | `wipnote build` | Build Go binary (dev workflow) |
| `cloud env write` | `wipnote cloud env write` | Read what the project's checks need and store one cloud environment definition; a later run keeps your edits and says what changed |
| `cloud env show` | `wipnote cloud env show` | Print the steps to create the environment in Claude and in Codex |
| `cloud env export` | `wipnote cloud env export <folder>` | Write the setup script and the variables file to a folder outside the repository |
| `agent-init` | `wipnote agent-init` | Output shared agent context (safety, attribution, quality gates) |
| `statusline` | `wipnote statusline --session <id>` / `--cache` | Print the active work item (icon + title, with track progress) as one line. For Claude Code, use the native `/statusline` and point it at `wipnote statusline`, e.g. `wipnote statusline --session "$(jq -r .session_id)"` (or the session-independent `wipnote statusline --cache`) |
| `worktree` | `wipnote worktree list [--json]` / `wipnote worktree clean [--yes] [--json]` | List the repo's worktrees with dirty and merged state (including squash merges); `clean` dry-runs by default and with `--yes` removes clean, merged worktrees and their local branches |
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

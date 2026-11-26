# Changelog

All notable changes to wipnote will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed
- A delegated Claude worker no longer waits unseen at Claude Code's trust prompt for the app store folder. `wipnote store trust` marks the project's store as trusted once, and `wipnote delegate spawn` warns when it is not (bug-65bf54aa). The check needs the store's own trust flag: a trusted parent folder, such as the home folder, no longer counts. `wipnote claude` and a delegated Claude worker now set that flag at launch for a store made on this machine, and print one line when they do. Set `launch.claude.trustStore` to `false` in `~/.wipnote/config.json` to keep the choice. A store copied from another machine, or one that holds a `.claude` entry at any depth or a folder wipnote cannot list, still needs `wipnote store trust`. Claude Code loads skills, commands and agents from an added folder, so the launch warns about that entry. A `launch.claude.trustStore` value that is not `true` or `false` now turns launch-time trust off with a warning. The write to Claude Code's config copies the file and changes only the trust flag: key order, escapes, numbers, indent and line ends stay as they were. It refuses a `projects` value that is not an object, data after the config object, and a config link whose target is missing. A left-over config lock no longer delays each launch. A run that stays `claude -p`, and a launch that cannot find `claude`, write no trust. A worker that gets no pane leaves Claude Code's config alone: the working folder is seeded just before the boot line is typed. The launch warning now says why it did not set trust for a store.
### Added
- `wipnote delegate run -- agy -p PROMPT` runs the Antigravity CLI as a recorded one-shot delegation, with a ledger row (harness `antigravity-print`), a run folder and the answer in the report (feat-e014b05b).
### Added
- `wipnote pr` prepares a branch for a pull request (feat-a2deb179):
  - `audit` lists each commit, work item and changed file, then each problem with its fix. `--gate` exits non-zero on any problem.
  - Audit flags commits with no item or several, fixup or wip subjects, split items and merge commits.
  - Audit also flags uncommitted changes and a missing or stale review.
  - A spike named beside one feature or bug is a reference. The feature or bug owns the commit.
  - `reviewed` records an adversarial review as a git note on the tree in `refs/notes/wipnote-review`. The record survives `pr tidy` and goes stale on any new change.
  - `tidy` rewrites the branch to one commit per work item and folds fixups into their target. It writes a backup ref first, keeps the tree identical, and restores the branch on a conflict. It never pushes.
  - `body` prints the facts for the description and the repo's pull request template.
- The injected instructions gain a "Before a pull request" section with these steps.

## [0.85.0] - 2026-10-29

### Added
- `wipnote delegate` is the one way to hand work to another harness. Every run is a row in `.wipnote/delegations-ledger.html` (feat-89cfa21c):
  - `run`: one codex exec, codex review, claude -p or ccx task call, with its answer and a run page. `--write` gives `codex exec` a writable sandbox. `--container` runs the tool in the project's devcontainer.
  - `spawn`: an interactive Claude or Codex worker in a herdr pane. NAME is optional (it comes from the work item). `--container` starts it in the devcontainer. `--resume OLD` continues a stopped worker and needs a NAME.
  - `send`, `wait` (needs `--timeout`; a timeout exits 124), `result`, `questions`, `inbox` and `stop` for workers.
  - `list`, `tree` and `view` to see runs. The wipnote-orchestra band shows them too, inside and outside herdr.
  - `doctor` (and `doctor --container`) to check the host and the devcontainer.
  - `import-orch` to copy orch's run history into the ledger.
- Inside herdr, `wipnote delegate run -- claude ...` runs as an interactive worker you can watch and answer, with the same report as `claude -p`. Outside herdr, or with `--no-pane`, it stays `claude -p`. wipnote pre-seeds workspace trust, enforces `--max-turns` and `--max-budget-usd` itself, and names start failures such as `session_start_timeout` and `plugin_not_loaded` (feat-21ae0920).
- Workers are named after their work item, co-claim it, and can resume a stopped session with its context. Container workers keep their session, gate and claim records in their own run folder, and the host folds them into the shared ledgers.
- Lineage shows delegations: a worker's session sits under the session that started it.
- `wipnote doctor --project-thread` checks a Claude project thread for the binary, plugin, hooks and rules, and names the fix for each missing part. `scripts/cloud-env-setup.sh` installs a pinned, checksum-verified wipnote binary in a Claude cloud environment. `docs/guides/claude-projects.md` explains the setup (feat-e3f36f91).
- The `delegate` skill now covers every verb and the claim rules: the worker co-claims its item, there is one live worker per item, and you stop the worker before you complete the item. It ships to Claude Code and Codex, not to Antigravity.
- A bare `codex exec`, `codex review`, `claude -p` or `ccx task` in the Bash tool is denied with the `wipnote delegate run` form to use. A plain `ccx task` is offered the `--container` form only when the project has a devcontainer.
- A one-time notice at `wipnote claude` launch tells a user who set options for the removed mod which `delegate` settings in `~/.wipnote/config.json` they map to. wipnote does not move them.

### Fixed
- `wipnote delegate wait` no longer exits 0 when the worker is gone or blocked: `gone` exits 3 and `blocked` exits 4. `done` and the other settled outcomes still exit 0, a timeout still exits 124, and the JSON is unchanged (bug-da9bde6f).

### Removed
- The `codex-herdr-pane` mod. `wipnote delegate run` does its job, `wipnote delegate view` replaces its viewer, and the wipnote-orchestra band replaces its Claude Code pane.

### Known limits
- Chained delegations skip the ledger until v2. A delegation in a pipe, after `;` or `&&`, fed on stdin or behind `dev exec` runs as typed and gets no ledger row.

## [Unreleased]

### Added
- `wipnote store move` moves an in-tree `.wipnote/` store to the app store under `~/.wipnote/projects/`. After the move wipnote commits to the store's own repository and no longer to the project's branches. A moved store wins over a folder that an old commit puts back. `--untrack` removes the folder from the project's git index in one commit and deletes it (feat-e383e3d0, #159).
- wipnote moves an in-tree store on its own (feat-b153fe64). Any command copies the store to the app store the first time it runs in such a project, and changes nothing in the project. `wipnote claude`, `codex`, `antigravity` and `yolo` also commit the removal of `.wipnote/` and delete the folder. That commit touches only the store path and runs no hook. A launch skips it on a detached HEAD or during a merge or rebase. Stores below a repo's root and stores in folders outside git move too.
- The store move loses no file and makes no extra commit (feat-b153fe64, #390). Before a launch or `wipnote store move --untrack` untracks or deletes an old store folder, it checks every file in it against the app store. It copies a file the app store lacks, such as a record tracked only on another branch, a linked worktree's record or a file written after the move. It keeps a file that differs and that git history does not hold in `rescued/` beside the store. It never overwrites a file in the app store, and a failed copy leaves the folder and the index as they are. The move drops the commits queued for store files and no longer drains them into the project. A checkout of another repository, such as a submodule, keeps its `.wipnote/` and gets no commit.
- `delegate` skill (preview) for `wipnote delegate run`: one codex exec, codex review, claude -p or ccx task call, with its result on the run page and a row in `.wipnote/delegations-ledger.html`. It ships to Claude Code and Codex, not to Antigravity. Interactive delegate commands (spawn, send, wait, stop and others) come in Release 2. Until Release 2 there are two one-shot paths: `wipnote delegate run` and the codex-herdr-pane mod, which stays installed (feat-cea63bd1)
- `wipnote upgrade` / `wipnote update` — self-update CLI from GitHub releases with atomic binary replacement and self-test (feat-d16a24ac)

- Every store has an id, shown by `wipnote status`. A git repo keeps the id in its local git config (`wipnote.storeId`), which git never commits. When the repo's folder moves, the first wipnote command in the new place re-keys the store to it. `wipnote store adopt` does the same by hand for a moved folder outside git and for a fresh clone (feat-0c25536f).

- A commit made while a work item is active is linked to that item in the store, by hash. The commit message needs no work item id. Each commit link also records the commit's patch id (feat-cef12cf2).
- `wipnote relink-commits` now treats a link as stale when no branch, remote branch, tag or HEAD reaches its commit. It no longer waits for `git gc` to delete the old commit. It matches the replacing commit by patch id first, so a reworded commit is found too (feat-cef12cf2).
- `wipnote relink-commits [id] [--dry-run]` repairs commit links that a rebase or an amend left pointing at missing commits. It finds the replacing commit by subject and author time and notes the hash it replaces. A link with no match is kept and listed. Completing an item runs the repair for that item (feat-1ed82e6a).
- Each work item write appends one immutable change file under `.wipnote/ops/<id>/`. A change holds the field, property and edge operations of that write, a hybrid logical clock and the id of the store copy. Replaying an item's changes in file-name order gives its state. The HTML stays the source of truth. `wipnote ops verify` checks that every log replays to its HTML, and `--repair` catches up items written before the log existed. Set `WIPNOTE_OPLOG=off` to stop writing the log (feat-981d04d9).
- `wipnote ops sync <folder>` merges two copies of a store through a plain folder that both can reach. It takes in the change files the store lacks, writes each changed feature, bug and spike from the merged log, and copies out the files the folder lacks. The later change to one field wins, changes to different fields, properties and edges are all kept, and a delete wins over an edit. It rejects a file whose content does not match its name or whose clock is more than a day ahead. (feat-b6f45fb1).
- `wipnote ops sync` also merges plan and track files, where the later write wins, and the session, gate, delegation, claim and run ledgers, row by row. An item's spec and compliance sections now travel with it. Raw session transcripts and event files stay local. The field-level log now covers features, bugs and spikes only (feat-f789689a).

### Removed
- `wipnote init --in-repo`. The app store is the only place wipnote keeps a project's store (feat-b153fe64).

### Documented
- Standalone `install.sh` one-liner is now documented in README and docs/index.md. The installer itself already existed but was not advertised.

### Fixed
- The wipnote-orchestra band refreshes its cards every 30 s, down from every 5 s, and never starts a refresh while one is running. Stacked refreshes from every open session loaded the machine (bug-0672aef0).
- `bootstrap.sh` standalone install — now resolves version via `$WIPNOTE_VERSION` env var or GitHub API when no `plugin.json` is present (bug-b08a2ec9)

## [0.13.9] - 2025-12-30

### Added
- **Orchestrator Mode Enforcement System** - Complete implementation of orchestrator pattern enforcement
  - PreToolUse hook that intercepts tool calls before execution
  - Configurable thresholds for Bash, Read, Edit, Grep, Glob operations
  - Two enforcement modes: strict (blocks) and guidance (warns only)
  - Operation classification system (allowed/warned/blocked)
  - Auto-generated delegation suggestions with examples
  - CLI commands: `orchestrator enable/disable/status`
  - Configuration via `.wipnote/orchestrator.json`
- **Comprehensive Documentation**
  - Complete orchestrator mode section in AGENTS.md
  - Standalone ORCHESTRATOR_MODE_GUIDE.md with examples
  - Updated orchestrator skill with activation notes
  - Operation reference matrix with rationales
  - Troubleshooting guide and FAQ
- **Orchestrator Tests** - Complete test suite for enforcement system
  - Threshold enforcement tests (strict and guidance modes)
  - CLI command tests
  - Configuration management tests
  - Operation classification tests
  - Delegation suggestion tests

### Changed
- Orchestrator skill now includes enforcement behavior documentation
- Session tracking improvements for orchestrator mode

### Technical Details
- PreToolUse hook: `.claude/hooks/pre-tool-use/orchestrator_enforcement.sh`
- Enforcement logic: `src/python/wipnote/orchestrator.py`
- CLI integration: `src/python/wipnote/cli.py` (orchestrator subcommand)
- Tests: `tests/unit/test_orchestrator.py`

## [0.13.8] - 2025-12-29

### Added
- Session tracking and drift detection system
- Enhanced PreToolUse hook with pattern detection
- Active learning from tool usage patterns

### Changed
- Improved session management
- Better drift detection and warnings

## [0.13.5] - 2025-12-28

### Added
- Comprehensive code quality checks in deploy script
- GitHub installation instructions for Claude plugin

### Changed
- Updated deployment automation
- Improved marketplace.json version handling

## [0.13.0] - 2025-12-27

### Added
- TrackBuilder fluent API for complex track planning
- Multi-pattern glob support for file operations
- Strategic analytics module (recommend_next_work, find_bottlenecks)

### Changed
- Enhanced SDK with builder patterns
- Improved track management capabilities

## [0.12.0] - 2025-12-26

### Added
- Session tracking with automatic hooks
- Feature-session linking
- Session analytics and insights

### Changed
- Improved SDK ergonomics
- Better context management

## [0.11.0] - 2025-12-25

### Added
- Complete SDK for AI agents
- Feature collections with fluent builders
- Track planning and management
- Dependency analytics

### Changed
- Major API refactoring for agent-first design

## [0.10.0] - 2025-12-24

### Added
- Initial public release
- Basic HTML graph functionality
- Python SDK
- REST API server
- CLI interface

### Technical
- justhtml for HTML parsing
- Pydantic models for validation
- SQLite indexing (optional)

[Unreleased]: https://github.com/shakestzd/wipnote/compare/v0.13.9...HEAD
[0.13.9]: https://github.com/shakestzd/wipnote/compare/v0.13.8...v0.13.9
[0.13.8]: https://github.com/shakestzd/wipnote/compare/v0.13.5...v0.13.8
[0.13.5]: https://github.com/shakestzd/wipnote/compare/v0.13.0...v0.13.5
[0.13.0]: https://github.com/shakestzd/wipnote/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/shakestzd/wipnote/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/shakestzd/wipnote/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/shakestzd/wipnote/releases/tag/v0.10.0

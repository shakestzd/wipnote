# Changelog

All notable changes to wipnote will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Work item ids stay out of git in a project whose store is outside the repository. Branches are named after the item's title, a hook blocks an agent's commit, branch, push or pull request that would carry an id, and the store records which branches and commits belong to each item. `wipnote link commits` reads git again, follows squash and rebase merges, and `wipnote lineage <sha>` names the item behind a commit. `git.itemIds` in the config changes the default. See `docs/guides/shared-repos.md`.
- The usage guard holds the first prompt sent to a session whose prompt cache expired (context at or above `usage.cold_resume_min_context`), once per idle gap, so waking it costs nothing until you choose. Send it again to resume. Only prompts a person typed into an interactive session are held: never slash commands, background-task notices, `claude -p`/SDK runs or delegate workers. `usage.cold_resume_block=false` turns it off. `wipnote usage cold [--fresh-start] [--json]` reports the cold state and, with `--fresh-start`, writes the handoff and gives the held prompt back once. The wipnote-orchestra mod shows the cost above the prompt with a **Fresh start with handoff** button (and `/fresh-start`) that writes the handoff, runs `/clear` and puts the held prompt back.
- `wipnote web fetch <url>` reads a web page whole, converts it to Markdown and keeps a dated copy in `~/.wipnote/web`. A later fetch reuses a fresh copy and asks the server about an old one. `wipnote web find`, `list`, `show` and `forget` search and manage the copies. The agents' research guidance now tells them to read pages this way (feat-a793b78b).
- `wipnote delegate run -- agy -p PROMPT` runs the Antigravity CLI as a recorded one-shot delegation, with a ledger row (harness `antigravity-print`), a run folder and the answer in the report (feat-e014b05b).
- `launch.claude.startup` in `~/.wipnote/config.json` picks the MCP servers, plugins and tools a launched Claude session leaves out, and how much context the skill list may use. `WIPNOTE_FULL_STARTUP=1` loads everything for one launch.
- `wipnote feature complete <id> --remove-lane` (also `bug` and `spike`) removes the item's lane worktree when that loses nothing. `"remove_lane_on_complete": true` in `.wipnote/config.json` does it on every completion that you or an agent runs in the project. A completion that a hook starts keeps the lane. The default is to keep the worktree. It also stays when it holds edits, untracked files or git-ignored files that may not be rebuildable, or while something else uses it, such as an open shell or editor. The item still completes, and the output gives the worktree's path and the reason. A branch with commits that are not pushed or merged stays. Starting the item again brings a deleted branch back at the same commit, with its upstream.
- The `wipnote-connectors` mod starts a `wipnote claude` session with every claude.ai connector off. Claude turns one on in the running session with its `connect` tool, and you can with `/connectors <name>`. `launch.claude.startup.holdConnectors=false` connects them all at the start.

### Changed
- wipnote saves a branch's tip at `refs/wipnote-archive/<branch>/<commit>` before it deletes the branch, so `git gc` cannot drop the commits. This covers `wipnote worktree clean`, `delegate stop`, a lane removed on completion, a start that is rolled back and `scripts/worktree-cleanup.sh`. A tip that cannot be saved keeps the branch. `git branch <name> <ref>` restores one.
- `wipnote claude`, `yolo`, `dev` and `delegate spawn` Claude workers now start Claude Code with `--autocompact 400k` (was `300k`). A `launch.claude.autoCompactWindow` value in `~/.wipnote/config.json` still wins.

### Changed
- Sessions and herdr panes are named after their work instead of codes. A session for a work item is called by the item's title. A session with no item takes its first prompt's opening words, then the generated title, and its `<project>-<date-time>` launch name no longer stays in front. A delegate worker's Claude session reads `<parent> › <item title>`, with ` · NAME` after it when you chose one. A pane label reads `<title> · <id>`. Mailbox, ledger and herdr agent names are addresses and stay the same.

### Fixed
- `wipnote delegate stop` removes a clean `--worktree` checkout even when its branch has unmerged commits. The branch then stays and holds them. A program that still works in the checkout keeps it. The worktree's gitignored files go to `archive/worktrees` in the store first. `wipnote delegate spawn NEW --resume OLD` brings the checkout back. It refuses a merged branch and a checkout that a newer worker took. A Claude worker whose conversation is gone starts a new one (feat-4fc6749d).
- `wipnote worktree clean --yes` keeps the worktree of an unfinished work item or its track, and any worktree an open delegate run uses. It read a lane with no commits as merged once main moved past it. It also keeps edits hidden by git's `assume-unchanged` or `skip-worktree` flags, and a branch that gained a commit after the checks. `delegate stop` keeps such hidden edits too. Only the store that serves the main checkout decides which work is live. Clean finds a worktree's item by the branch or folder name, or by the branch the store recorded for the item. Clean refuses when it cannot read that store or its branch record, meets a link in it that leads nowhere, or finds its ledger cut short. The output says when a branch stays after its worktree is removed (feat-b57ba68a).
- `wipnote worktree clean --yes` archives a worktree's gitignored files and folders to `archive/worktrees` in the store before it removes the worktree. The worktree stays when the archive fails or is lost, when the files no longer match it, or when they exceed 200 MB. The dry run says so when the store cannot take the archive or an ignored file cannot be opened. A failed run deletes only the archive it wrote itself. Extended attributes and macOS resource forks are not archived. A program with its working directory or an open file in the worktree keeps it. An archive that something deletes during the removal is written again. A branch whose commits are not pushed, in the default branch or in a merged pull request is kept (feat-b57ba68a).
- A delegated Claude worker no longer waits unseen at Claude Code's trust prompt for the app store folder. `wipnote store trust` marks the project's store as trusted once, and `wipnote delegate spawn` warns when it is not (bug-65bf54aa). The check needs the store's own trust flag: a trusted parent folder, such as the home folder, no longer counts. `wipnote claude` and a delegated Claude worker now set that flag at launch for a store made on this machine, and print one line when they do. Set `launch.claude.trustStore` to `false` in `~/.wipnote/config.json` to keep the choice. A store copied from another machine, or one that holds a `.claude` entry at any depth or a folder wipnote cannot list, still needs `wipnote store trust`. Claude Code loads skills, commands and agents from an added folder, so the launch warns about that entry. A `launch.claude.trustStore` value that is not `true` or `false` now turns launch-time trust off with a warning. The write to Claude Code's config copies the file and changes only the trust flag: key order, escapes, numbers, indent and line ends stay as they were. It refuses a `projects` value that is not an object, data after the config object, and a config link whose target is missing. A left-over config lock no longer delays each launch. A run that stays `claude -p`, and a launch that cannot find `claude`, write no trust. A worker that gets no pane leaves Claude Code's config alone: the working folder is seeded just before the boot line is typed. The launch warning now says why it did not set trust for a store.
- The ledger and architecture pages in the store now declare their language with `<html lang="en">`. A screen reader no longer has to guess it. An existing ledger gains the attribute on its next full rewrite (bug-e794cbc0).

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
- `delegate` skill (preview) for `wipnote delegate run`: one codex exec, codex review, claude -p or ccx task call, with its result on the run page and a row in `.wipnote/delegations-ledger.html`. It ships to Claude Code and Codex, not to Antigravity. Interactive delegate commands (spawn, send, wait, stop and others) come in Release 2. Until Release 2 there are two one-shot paths: `wipnote delegate run` and the codex-herdr-pane mod, which stays installed (feat-cea63bd1)
- `wipnote upgrade` / `wipnote update` — self-update CLI from GitHub releases with atomic binary replacement and self-test (feat-d16a24ac)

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

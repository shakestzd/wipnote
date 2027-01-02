# Changelog

All notable changes to wipnote will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Start a Codex or Claude cloud worker with `wipnote delegate spawn --cloud`. Follow it with `wait` or `watch`, read its reply and collect commits with `result`, and close it with `stop`.

### Changed
- `wipnote delegate run` and `delegate spawn` refuse a flag of Claude, Codex or agy that they do not know to keep the work on this computer. They check the final command, also in a container, on a resume and for a queued start.
- A cloud worker whose turn failed or was never sent takes another `delegate send`. `wait` reports a send without an outcome as `unknown` after 15 minutes and exits 6.
- `delegate list` and the next cloud start release the slot of a review or probe that was killed. A second Ctrl-C ends its collection.
- `delegate result` reads every check run and commit status of a cloud branch without a pull request, and says when none has reported yet.

## [0.109.0] - 2027-01-01

### Added
- Use `wipnote task create|update|get|list` to manage work item steps. Unfinished session tasks move to the item when you start it.

### Changed
- Claude Code edits stored steps directly through the task mod. The TaskCreated guard cancels native creation in wipnote projects if the mod misses a call.
- Restarting an open item selects it for both `who` and task commands. Interrupted moves resume at the original destination.
- Task commands require a session. List tasks before retrying a write after a timeout or unreadable response.

## [0.108.0] - 2026-12-31

### Added
- `wipnote delegate spawn --queue` saves a worker start that the load guard or the worker limit refuses, and starts that worker exactly once when there is room, also after the session that asked for it ended. Nothing runs in the background, so a waiting start pauses while no wipnote process runs: in a herdr pane or hc terminal of the project, `delegate wait` and `delegate watch` retry it about every 20 seconds while they run, and `spawn`, `run`, `send`, `stop`, `list`, `tree`, `result`, `questions` and `answer` retry it once when they end. One worker starts at a time, and the next waits for its boot. A start whose work item closed, or whose folder changed branch while it waited, stops with that reason. `delegate wait NAME` and `delegate watch NAME` follow a queued start into its worker within the one `--timeout`; a start that stopped or was cancelled ends them as `not_started` with its reason and exit status 5. `wipnote delegate queue` and `wipnote status` list the waiting starts, and `wipnote delegate queue cancel ID|NAME` removes one. A start that fails 3 times stops with its reason and stays listed. A live worker on the name or the item ends it with that reason. `--queue` never passes the load guard: it refuses `--force-load`. It also refuses `--resume`, a call outside herdr, and a brief or a flag after `--` that looks like a secret.
- Run `wipnote cloud env open` to read setup instructions and copy settings for each cloud in your browser.
- Use the same cloud setup script in Claude, Codex and Antigravity. It requests sudo only when a non-root user needs it.

### Changed
- `wipnote delegate stop`, and a spawn whose boot fails, release the worker's slot by its run id and close only a pane that still holds the worker's terminal, so a pane id that herdr reused keeps its worker.
- `wipnote delegate boot` refuses a run that was closed before its worker booted, and a second boot of a run that already booted, so a start line that runs late or twice cannot start a second worker.

## [0.107.0] - 2026-12-31

### Added
- `wipnote delegate spawn` checks stored Claude weekly limits when choosing a worker. The reason includes the reading and its age. Spawn never refreshes limits.

## [0.106.0] - 2026-12-31

### Added
- Codex workers start with only the wipnote plugin. Codex and Claude share `--profile standard`, `--profile full` and `--profile review`. For a new worker, specify `--harness` for `--plugin` or `--mcp`. Standard and full try Codex first by default. Full keeps configured plugins and MCP servers. Workers reject the obsolete top-level `profile` key in Codex configuration. Review gives read-only access. Resume keeps the selection. Containers resolve names locally and require full access.
- `wipnote pr needs [pr|branch]` lists what a pull request needs: failed or cancelled checks with the end of their log, open review threads and a conflict with the base. A branch that is only out of date is a note. Each entry has an id that survives a push. A thread by someone who is not the owner, has no write access and is not the Codex review bot waits for you. `--json` prints the same list. It changes nothing on GitHub.
- `wipnote delegate spawn` and `wipnote delegate run` refuse local work when load, swap or worker counts cross configured limits. Spawn reads the brief first. A refused start creates no run, worktree or pane. Set `maxLoadPerCore`, `minFreeSwapMiB` and `maxLocalWorkers` in the `delegate` config. The worker count is a soft limit because simultaneous starts can both pass. Use `--force-load` to override the checks. `wipnote check --gate` and `scripts/go-test-streaming.sh` now take turns on one machine.
- `wipnote pr open` checks a branch and everything that a push of it publishes, pushes it, opens or updates its draft pull request and prints a critical review by another harness than the author's. It stops at the draft. `wipnote pr ready` marks the pull request ready after the owner agreed, and only when a review says merge for exactly the files on GitHub. `--check` only runs the checks, `--override '<rule>=<reason>'` passes a rule and shows the reason in the description, and the `pr` config object sets the commit limit and turns rules off. See `docs/reference/cli.md`.
- `check --gate`, `feature show` and `ci status --work-item` find an item's pull request by the branch that the store records for it. They no longer send the item's id to GitHub when there is such a branch.
- `wipnote cloud env write` stores one definition of a project's cloud environment in its wipnote store: name, network level, extra hosts, variables, setup steps and checks. It reads them from `go.mod`, `package.json` and the CI workflows. A later run keeps your edits and says what changed. `wipnote cloud env show` prints the steps to create the environment in Claude and in Codex, and `wipnote cloud env export <folder>` writes the setup script and the variables file. A value that looks like a secret is refused, and the message names only its variable. See `docs/guides/claude-projects.md`.
- `wipnote delegate spawn` chooses the harness when you leave out `--harness`: Codex, then Antigravity, then Claude, or your order in `delegate.harnessOrder`. The result says why in `harness_reason`. `--profile review` prefers another harness than the caller. The hook that stops a coding subagent inside Herdr no longer names Claude. An option that only Claude has selects Claude, and an unknown model or a flag after `--` asks for `--harness`.
- `wipnote store move` moves an in-repo `.wipnote/` store to the app store under `~/.wipnote/projects/`. After the move wipnote commits to the store's own repository and no longer to the project's branches. Only this command moves a store: launches and other commands leave an in-repo store alone, and `wipnote init --in-repo` works as before. `--dry-run` shows what a move would do (#159, #390).
- Without `--untrack`, `wipnote store move` does not change the project's git index, and says so. With `--untrack` it stages the removal of the store folder and renames the folder to `.wipnote.moved-<time>`. It deletes no store record and makes no commit in the project: you commit the removal. The command names the files in the renamed folder that differ from the app store's copy and those it did not copy, so look at them before you delete it. When git refuses the removal, nothing changes. A second `wipnote store move` takes in records that an older process wrote after the move, and never overwrites one (#390).
- Groundwork for delegate workers in a Claude cloud session (`internal/delegate/cloud`): start one from a clean clone under `~/.wipnote/cloud/`, and send it a message. No command uses it yet.
- `wipnote delegate list` groups a worker with its own worktree by its pull request: open is Ready for review, approved or queued is Landing, merged is Resolved. A worker that is working or waits on you keeps that group. `--json` has the new field `pr_state`. The list reads all pull requests with one `gh` call of at most a few seconds. Without an answer it prints the groups as before and says so on stderr. `delegate tree` and the Runs pane show what the last list found.
- `wipnote delegate list` and `wait` report a Claude worker that stops at the sign-in screen as blocked, with the command that signs in.
- `wipnote config list`, `show` and `why` read the settings files of Claude Code for the user and the project, also under `CLAUDE_CONFIG_DIR`, and change nothing. In a JSON file `show` prints a value only when its key is known to be safe. For every other key, command lines included, you see the name, the type and the count. Hook scripts are listed, and their content is never shown. A text file with a credential, a variable that a shell command sets, a private path or the user name in it is not shown, and the message names the file and the line. This check of text is best effort, and it does not hide the values of JSON inside a text file. The paths and names of the files are printed as they are. `why <tool>` names the file, the list and the position of each permission rule for a tool, in the managed settings and in the local settings of the main checkout too, or lists the files it checked. It says what each rule alone does and gives no verdict for a session, because a shared project file counts only for sessions started in its folder. It follows links as Claude Code does; `show` does not. See `docs/guides/config.md`.

### Changed
- The questions pane and the orchestra band no longer run `wipnote question list` every five seconds in each open session. They compare the modified times of the item folders, and run the command only when one changed or after five minutes. They watch the store folder that wipnote itself reads. `wipnote question list` has the new field `raised_at` in its JSON and the new `--format json-store`, which adds the store folder.
- The delegated run pane shows the tool’s result. ✓ means exit code 0. ✗ marks a reported failure. • means no exit code. Only structured reads and searches group together. Commands stay visible, including Bash titles from `clean.md`. Codex tool rows show available server and tool names without arguments. Commands keep repeated spaces and show ⏎ for line breaks. They wrap to three lines and count omitted characters. Later steps appear immediately. The pane repeats an open command when its result arrives. It prints viewer errors except cancellation and keeps the worker’s exit code.
- `scripts/cloud-env-setup.sh` installs the current release, 0.105.0 (was 0.85.0). The release script now moves that pin with every release.

### Fixed
- `wipnote doctor --project-thread` leaves session files, the project registry and worktree links alone. It reports missing hooks and plugins and skips path-specific rules.
- A user profile named `review` that changes only the model keeps the review's block on Bash, Edit, Write and NotebookEdit. Before, it replaced the whole profile, and the review worker could write.
- The Claude projects guide and `wipnote doctor` match the current Claude projects pages: a cloud thread loads the repository's skills, agents and commands, project instructions sit under General, and you enable plugins on claude.ai.
- The orchestra band skips unchanged work items, tracks and project counts, and checks cache expiry only when due or when inputs change.
- Hidden secrets now include the credential of an `Authorization: Bearer` or `Basic` header. Before, wipnote hid the word `Bearer` and kept the credential.
- `wipnote ci status`, `ci watch` and the pull request warning of `wipnote check --gate` count every failed check. Before, a newer check hid a failed one when name and workflow, joined with a slash, read the same: `ci status` did not show it, `ci watch` could exit 0 and the gate did not warn. When GitHub sends only part of a review, `ci status` and `ci watch` now add a note with the reason. The gate does not show that note.
- A session that names its project through `WIPNOTE_PROJECT_DIR`, `CLAUDE_PROJECT_DIR` or a session hint never uses another project's store. A named project whose store moved gets the moved store. When no store serves the named folder, the command fails and names that folder. Before, wipnote went on to the store of the working folder (#390).
- On a file system that ignores case, two spellings of one project folder share one app store (#390).
- `wipnote store import-home` commits only the files it copied. Before, its commit also took in every other pending change in the store's repository. A copy that fails no longer leaves an empty or partial file behind (#390).
- Delegate runs, notes and scratch captures recognize more credentials: names such as `DB_PASSWORD`, `PGPASSWORD` and `accessToken`, `--token value`, `curl -u user:password`, a login in a URL, values in single quotes or with spaces, cookies, private keys and Slack or Discord webhooks. The mask of a login now covers the user name too, because it can be an API key. In the text of a delegate run and of a check log, the mask now runs to the end of the line, or of the command or the quoted text when it goes on over more lines. A value of more lines can keep its later lines when the quote opened on a line before its label, or has no end in the text.
- The Bash output clipper also leaves a command alone when a deny or ask rule in `managed-settings.d` or in the local settings of a worktree's main checkout could name it, and leaves every command alone when a settings file exists and cannot be read.

## [0.105.0] - 2026-12-29

### Added
- `wipnote note <id> --kind <kind>` records the state of work on its item: what was verified, what failed, what was decided and the next action. The context pack, the handoff and the session start text print the notes. The Stop hook asks once for a note. The command refuses text that looks like a credential, and a path in a home folder unless you add `--allow-host-paths`.
- The context pack says where the work lives: branch, worktree, newest commit, merge state and changed files.
- The session ledger names each session's own transcript, so a reader opens the harness's record and not a stored copy. The ledger leaves out the project folder name, because it holds the user name.

### Changed
- The agent prompts and worker rules state the design rules: DRY, separation of concerns, composability and maintainability. The researcher prompt drops its repeated rules.

### Fixed
- Retention and orphan cleanup remove only stored telemetry. Before, they deleted the whole session folder with its page and handoff.
- Every retention pass skips the active session, also `wipnote prune` and the daemon. The delete waits for the telemetry writer, and a session that wrote events during its archive keeps them.
- `wipnote session restore` joins all archives of a session. A session that was archived again after a restore does not come back with its history twice. When wipnote dies between the archive and the delete, a restore can still repeat events.
- An archive gets its name only when it is complete. Before, an archive that stopped halfway blocked every later restore.
- `wipnote cleanup orphan-sessions --delete` stops when it cannot read the session ledger or the id of a row, and checks each folder again right before it deletes.
- Retention and orphan cleanup refuse a session folder that is a link. A link that replaces the folder in the instant between this check and the delete is still followed.
- `wipnote session archive` and `wipnote session prune` report only the sessions that they archived.
- wipnote rewrites the session ledger only while it holds the ledger lock, and keeps every row that it cannot read. When the lock file cannot be opened, a new session is still added without the lock, so a rewrite at the same moment can lose that row.
- Claude Code shows a warning at session start when wipnote cannot update the session ledger.
- `wipnote wip reset` keeps a note that another process adds in the meantime, and exits with an error when it cannot write an item. `--dead` lists the live sessions once, at the start, so it can still reset an item that a new session takes over after that.
- A write to a work item stops with an error when wipnote cannot open the lock file. Before, two writers could both report success and one change was lost.
- `wipnote link remove` no longer rewrites an item file when it finds no link to remove. Before, the command reported an error but still dropped custom HTML from most item files.

## [0.104.2] - 2026-12-29

### Fixed
- A delegate worker no longer looks busy for good after its own tool call resumed its live session with `claude -p --resume`. Before, the resumed copy could take the end of the worker's background shell.
- A delegated run that finished well keeps exit 0 and its answer when `delegate list`, `wait` or `spawn` runs while its worker closes. Before, it could show as failed. A stop no longer waits its full time for a pane that is already gone.
- `wipnote link remove` can remove a link to an item that was deleted, when you give the target's full id. Before, it answered that the item was not found and the dead link stayed.

## [0.104.1] - 2026-12-29

### Fixed
- The release script commits only its version files, changelog and port trees. Files that another process has staged stay staged and are no longer published. A commit that takes in another file is undone before anything is tagged or pushed. `--docs-only` commits only the staged docs, `README.md` and `CHANGELOG.md`, and names what it leaves behind. A run that would push stops before changing anything when the branch is not `main`. The branch and tag are published together or not at all.
- A delegated Claude run that waits for its own background shell, such as a build, keeps running until the shell ends. Before, wipnote stopped it and reported `no_result`.
- A Claude, Codex or Antigravity session that a delegate worker starts from its own tool call no longer changes that worker's state, sessions, claims or answer. Before, the worker could look idle while it still worked, and a resume could pick the wrong session.

## [0.104.0] - 2026-12-28

### Added
- `wipnote delegate spawn --harness codex --worktree [--base REF]` gives a Codex worker its own checkout and branch, and a Codex worker spawned from a linked worktree runs there. The worker may write the project's store and, so it can commit, git's objects, refs and logs folders and its own worktree git dir, never git's config or hooks. It can therefore move other local branches. A read-only sandbox choice grants none of this (feat-5f366a39).
- **Fresh start with handoff** (and `/fresh-start`) opens a new wipnote session in its own Herdr tab and keeps the old conversation. The new session starts with the full handoff and sends the held prompt first. Outside Herdr, or when Herdr refuses the tab, it runs `/clear` as before. When it is unclear whether the tab opened, it clears nothing and asks you to look for the tab. New commands behind it: `wipnote claude --handoff-from <session>` and `wipnote usage cold --fresh-start --new-session` (feat-6b8ad299). The new session also takes over the old session's work item claim, so it can edit at once (feat-094eceec). The old session's live delegate workers count as its own, so `feature start` is not refused on either side (bug-0ceccad1). The tab opens in the session's own project, also when its shell has moved into a nested repository (bug-175cd586). A session in a linked worktree gets its tab in that worktree (bug-f64ea474).

### Changed
- Delegated Codex and Antigravity workers start in automatic approval mode, on a spawn and on a resume. Codex gets `--approve-for-me` and Antigravity gets `--mode auto`. Fewer approval prompts stop a worker that nobody is watching. Your own sandbox, approval or mode choice wins, after `--` or in your Codex or agy settings. An older Codex or agy starts without the flag. In both cases, and for an action that still needs a person, a prompt can stop the worker.

### Fixed
- **Fresh start** takes the unsent text of the prompt box along. It appears in the new session's prompt box, still unsent, and leaves the old box only once the new tab opened. After the `/clear` fallback it comes back together with the held prompt. A draft with an image or folded pasted text stays where it is, and the toast says so.
- **Fresh start** names the new tab and its session after the work item the handoff resumes. Without one it takes the old session's name. Every such tab was called `fresh-start` before, so several could not be told apart.
- `wipnote delegate stop` closes the claim of an Antigravity worker it stopped. Antigravity sends no session-end event, so the claim stayed open and the item still looked held.
- A delegate worker resumed while `stop`, `list` or `wait` is still closing its old run keeps its claim. The close could end the resumed worker's claim, because both use the same session.
- After a compaction, the cold-resume guard, handoffs and status line use the context size after it, not the size of the last call before it. When the size is unknown, no prompt is held.
- `delegate spawn --resume` changes only what you pass. Before, a resume with `--model` or `--effort` dropped the old profile and access flags. A `review` worker then came back able to write. It now keeps them unless you choose new access or another `--profile`. A resume with `--tool`, `--mcp` or `--plugin` also keeps the flags you gave the old run after `--`. It refuses a choice that your own `--settings` would hide.
- `delegate spawn --profile review` refuses every spelling of a Codex sandbox flag or preset, `--approve-for-me` and `--yolo` included.
- A Codex resume works in a project whose store is outside the repository. Codex 0.178.0 refuses `--add-dir` on a resume beside `--approve-for-me`, so wipnote passes the store and your `--add-dir` folders as `sandbox_workspace_write.writable_roots`. It keeps the folders your Codex config or flags already list.
- A delegated Codex worker starts without the "Update available" question. Pass `-c check_for_update_on_startup=true` after `--` to keep it.
- `wipnote codex` reads your Codex sandbox and trust settings as Codex does. The entry for the launch folder wins, then its project root, then the main repo of a worktree. A `.codex/config.toml` in any folder up to the project root counts. `-C` and `--cd` read the settings of the folder they name. `-c=sandbox_mode=read-only` counts as a choice.
- The check that keeps work item ids out of git follows `cd --`, `cd -P`, `cd -`, a bare `cd`, `pushd` and `popd`, and returns to the right folder after `( ... )`. It no longer refuses a clean commit because of a file added in another repo, or because a commit path runs through a worktree folder named after an item.

## [0.103.0] - 2026-12-25

### Added
- Work item ids stay out of git in a project whose store is outside the repository. Branches are named after the item's title, a hook blocks an agent's commit, branch, push or pull request that would carry an id, and the store records which branches and commits belong to each item. `wipnote link commits` reads git again, follows squash and rebase merges, and `wipnote lineage <sha>` names the item behind a commit. `git.itemIds` in the config changes the default. See `docs/guides/shared-repos.md`.
- `launch.claude.startup` in `~/.wipnote/config.json` picks the MCP servers, plugins and tools a launched Claude session leaves out, and how much context the skill list may use. `WIPNOTE_FULL_STARTUP=1` loads everything for one launch.
- The `wipnote-connectors` mod starts a `wipnote claude` session with every claude.ai connector off. Claude turns one on in the running session with its `connect` tool, and you can with `/connectors <name>`. `launch.claude.startup.holdConnectors=false` connects them all at the start.

### Changed
- `wipnote claude`, `yolo`, `dev` and `delegate spawn` Claude workers now start Claude Code with `--autocompact 400k` (was `300k`). A `launch.claude.autoCompactWindow` value in `~/.wipnote/config.json` still wins.
- Sessions and herdr panes are named after their work instead of codes. A session for a work item is called by the item's title. A session with no item takes its first prompt's opening words, then the generated title, and its `<project>-<date-time>` launch name no longer stays in front. A delegate worker's Claude session reads `<parent> › <item title>`, with ` · NAME` after it when you chose one. A pane label reads `<title> · <id>`. Mailbox, ledger and herdr agent names are addresses and stay the same.

## [0.102.0] - 2026-12-17

### Added
- The usage guard holds the first prompt sent to a session whose prompt cache expired (context at or above `usage.cold_resume_min_context`), once per idle gap, so waking it costs nothing until you choose. Send it again to resume. Only prompts a person typed into an interactive session are held: never slash commands, background-task notices, `claude -p`/SDK runs or delegate workers. `usage.cold_resume_block=false` turns it off. `wipnote usage cold [--fresh-start] [--json]` reports the cold state and, with `--fresh-start`, writes the handoff and gives the held prompt back once. The wipnote-orchestra mod shows the cost above the prompt with a **Fresh start with handoff** button (and `/fresh-start`) that writes the handoff, runs `/clear` and puts the held prompt back.

## [0.98.0] - 2026-11-28

### Added
- `wipnote web fetch <url>` reads a web page whole, converts it to Markdown and keeps a dated copy in `~/.wipnote/web`. A later fetch reuses a fresh copy and asks the server about an old one. `wipnote web find`, `list`, `show` and `forget` search and manage the copies. The agents' research guidance now tells them to read pages this way (feat-a793b78b).

## [0.97.1] - 2026-11-27

### Fixed
- The ledger and architecture pages in the store now declare their language with `<html lang="en">`. A screen reader no longer has to guess it. An existing ledger gains the attribute on its next full rewrite (bug-e794cbc0).

## [0.97.0] - 2026-11-26

### Added
- `wipnote delegate run -- agy -p PROMPT` runs the Antigravity CLI as a recorded one-shot delegation, with a ledger row (harness `antigravity-print`), a run folder and the answer in the report (feat-e014b05b).

### Fixed
- The wipnote-orchestra band refreshes its cards every 30 s, down from every 5 s, and never starts a refresh while one is running. Stacked refreshes from every open session loaded the machine (bug-0672aef0).
- A delegated Claude worker no longer waits unseen at Claude Code's trust prompt for the app store folder. `wipnote store trust` marks the project's store as trusted once, and `wipnote delegate spawn` warns when it is not (bug-65bf54aa). The check needs the store's own trust flag: a trusted parent folder, such as the home folder, no longer counts. `wipnote claude` and a delegated Claude worker now set that flag at launch for a store made on this machine, and print one line when they do. Set `launch.claude.trustStore` to `false` in `~/.wipnote/config.json` to keep the choice. A store copied from another machine, or one that holds a `.claude` entry at any depth or a folder wipnote cannot list, still needs `wipnote store trust`. Claude Code loads skills, commands and agents from an added folder, so the launch warns about that entry. A `launch.claude.trustStore` value that is not `true` or `false` now turns launch-time trust off with a warning. The write to Claude Code's config copies the file and changes only the trust flag: key order, escapes, numbers, indent and line ends stay as they were. It refuses a `projects` value that is not an object, data after the config object, and a config link whose target is missing. A left-over config lock no longer delays each launch. A run that stays `claude -p`, and a launch that cannot find `claude`, write no trust. A worker that gets no pane leaves Claude Code's config alone: the working folder is seeded just before the boot line is typed. The launch warning now says why it did not set trust for a store.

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

## [0.83.0] - 2026-10-26

### Added
- `delegate` skill (preview) for `wipnote delegate run`: one codex exec, codex review, claude -p or ccx task call, with its result on the run page and a row in `.wipnote/delegations-ledger.html`. It ships to Claude Code and Codex, not to Antigravity. Interactive delegate commands (spawn, send, wait, stop and others) come in Release 2. Until Release 2 there are two one-shot paths: `wipnote delegate run` and the codex-herdr-pane mod, which stays installed (feat-cea63bd1)

## [0.55.1] - 2026-04-13

### Documented
- Standalone `install.sh` one-liner is now documented in README and docs/index.md. The installer itself already existed but was not advertised.

## [0.55.0] - 2026-04-13

### Added
- `wipnote upgrade` / `wipnote update` — self-update CLI from GitHub releases with atomic binary replacement and self-test (feat-d16a24ac)

### Fixed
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

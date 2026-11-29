# Prior art: how other tools bind work to a branch or workspace (spk-aeef143b)

Run date: 2026-11-29. Method: `wipnote web fetch <url>` (dated copies in `~/.wipnote/web/pages/<id>/page.md`) and the public GitHub issue search API with generic queries. No query named the owner, the project or a local path. No project file was changed.

Each "Source" line gives the URL, the fetch date (all 2026-11-29) and the stored copy id.

## 1. Claude Code

Sources: code.claude.com/docs/en/worktrees.md (copy cc290915063fb509), /agent-view.md (031cd10cdfe3b0d7), /sub-agents (7dc93e85c023d968), /agent-teams (80ee58656d67f7f5), /changelog (3d68ad8e1324eb33).

- **Binding.** `claude --worktree <name>` creates `.claude/worktrees/<name>/` on a new branch `worktree-<name>` (worktrees.md line 24). The name you give is the binding. The session records a "worktree binding" and `--resume` re-enters it (lines 89-95). If the directory is gone, the session resumes in the launch directory and clears the binding (line 419).
- **Base branch.** New worktrees branch from the remote default branch (`worktree.baseRef: "fresh"`), not from the parent session's HEAD. `"head"` is opt-in. You cannot set it to a named branch (lines 177-184). `--worktree '#123'` or a PR URL branches from that PR's head, at `.claude/worktrees/pr-<n>` (line 204).
- **Isolation of parallel workers.** Subagents with `isolation: worktree` get their own worktree (sub-agents.md line 313). A session that starts with `--worktree` is enforced by four checks: edits to the main checkout are blocked, commands whose cwd is the main checkout are blocked, git redirects (`git -C`, `GIT_DIR`) are blocked, and unparseable commands are blocked (worktrees.md lines 109-125). The doc says plainly that `cp` or a shell redirect into the main checkout is not caught (line 123).
- **Background sessions** (`claude --bg`, agent view): the session starts in your directory and moves into a worktree *before the first edit* (agent-view.md line 588). It skips this if already in a linked worktree. It then commits and pushes the branch without asking, may open a draft PR, and never pushes to main, force-pushes or merges (lines 618-623). It must end with a report naming the path, branch or PR (line 627).
- **Agent teams.** No worktree per teammate. The doc says "Two teammates editing the same file leads to overwrites. Break the work so each teammate owns a different set of files" (agent-teams.md line 435). Isolation is by file ownership, by convention.
- **Cleanup.** Interactive exit checks for changed files, untracked files and new commits. Clean unnamed worktree: removed with its branch. Dirty: prompt. Cannot verify: prompt. Another session inside: keep (lines 71-77). `-p` runs never clean up (line 79). A periodic sweep removes subagent and background worktrees older than `cleanupPeriodDays` (line 155). Claude takes a `git worktree lock` on each worktree it creates, so cleanup cannot race a first run (line 167). A reopened worktree resets to the default branch if its PR merged and the remote branch is gone, detected from git state alone (lines 240-247).
- **Unrelated work.** Mostly prevented by path guards, not detected afterwards. Changelog entries show the guards grew by repair: "Fixed `ExitWorktree` and the worktree exit dialog deleting a worktree that another running session was working in" (changelog line 391); "subagents isolated in a worktree refuse git commands that can rewrite branches shared with your checkout" (line 1027); "ExitWorktree refuses to remove a worktree while a background subagent may still be running" (line 1028).
- **What failed (user reports):**
  - Stale worktrees never cleaned up, and a lock left by a crashed session blocks `git worktree remove --force`: anthropics/claude-code#26725 (opened 2026-02-18, open).
  - A new task reused the directory of an earlier task, so the directory name no longer matched the branch and leftover files leaked into the new task: #79366 (2026-07-20, open).
  - Reads and edits resolved to main-checkout paths in subagents, "leaking" work onto the main tree: #36182 (2026-03-19, open); Plan agent used the main path: #11239 (2025-11-08, open).
  - Resuming a worktree subagent whose worktree was auto-removed runs it in the main checkout with no isolation: #104928 (2026-10-25, open).
  - `WorktreeRemove` hook not fired for subagent worktrees: #28363 (2026-02-25, closed); #99270 (2026-10-03, open).
  - Idle worktrees reaped by a hidden count cap (default 3 per repo) in a desktop-app worktree pool, separate from `cleanupPeriodDays`: reported in #79366 comments.
  - `--worktree` overwrote `core.hooksPath` in the shared git config: #27474 (2026-02-21, open).

## 2. Codex

Sources: developers.openai.com/codex/app/worktrees (7570312735d222c4), /codex/cloud (8ac2222c5db439ac), /codex/cloud/environments (715a371662239d1f).

- **Desktop app, one chat = one worktree.** Worktrees live in `$CODEX_HOME/worktrees`, start at the HEAD of the chosen branch (uncommitted changes copied in), and are in **detached HEAD**, "so Codex can create several worktrees without polluting your branches". A chat keeps the same worktree over time. A branch exists only when you press "Create branch here"; the default prefix is `codex/`.
- **Handoff.** A chat moves between Local and Worktree. Codex does the git steps because "Git only allows a branch to be checked out in one place at a time".
- **Cloud.** On submit, Codex makes a container, checks out the repo at the chosen branch or SHA, runs a setup script, and sets internet access (off by default). "Each task has its own workspace." You then "commit or open a pull request when you're ready." The task is the unit; the branch appears only at review time.
- **Complaints:** no `--worktree` flag in the CLI (openai/codex#12862, 2026-02-26, closed); worktree location not configurable (#10599, 2026-02-04, open); no jj backend (#26648, 2026-06-05, open); cannot select an existing worktree (#22316, 2026-05-12, open).
- Not checked: Codex CLI's own branch behaviour beyond these pages.

## 3. Parallel-agent managers

- **Conductor** (docs.conductor.build, copy df152bf0e45f6b95): "Each task gets its own workspace, branch, files, terminal, diff, and review path", then review diff, open PR, merge, archive the workspace. Workspace is the unit; archive is the cleanup. The deeper pages (workspaces-and-branches) did not load, so details are unchecked. A Claude Code bug report shows Conductor workspaces under `.conductor/<name>` (anthropics/claude-code#11239).
- **vibe-kanban** (github.com/BloopAI/vibe-kanban, copy 18ccedbf973d29d9): kanban card = task = worktree; PRs opened with AI-written descriptions. Has `DISABLE_WORKTREE_CLEANUP` and an "orphan and expired workspace cleanup" job. Complaints: no configurable auto-cleanup (#765, 2025-09-17, open); cannot turn worktrees off (#2472); fails when the repo path is itself a worktree (#1814, closed); `.worktreeinclude` request (#1947).
- **Crystal / Nimbalyst** (copy eeacca6664e4bc4d): sessions in parallel worktrees. Complaints: deleting a multi-session folder leaves worktree dirs behind (#196, closed); worktrees not gitignored (#152, open); worktree should `git pull` base first (#179, open).
- **ccmanager** (copy c5f7b2c8f51db4d1): create, merge and delete worktrees from the TUI; `.worktreeinclude`; restores sessions after a crash by re-running the command preset, not by resuming the conversation. States that it does not restore terminal output or conversation.
- **claude-squad** (copy b36be77104311658): tmux session + git worktree + own branch per session. Asks for worktree setup hooks, a configurable location and multi-repo support (#260, #86, #56). Its AutoYes mode is criticised by ccmanager's README as bypassing confirmations.
- **Cursor background agents, Devin, Jules, Factory, Sweep, Sculptor, OpenHands: weak evidence.** The Cursor page I fetched returned only a model table. Jules docs say you choose the branch, get a plan, approve it before any code change (copy 8ed9306471fc2777). OpenHands docs describe hosted sandboxes (copy 8778ec392c501b35). Devin page was an intro only. Factory, Sweep and Sculptor were not fetched.

## 4. Branch workflow tools

- **jj** (docs.jj-vcs.dev, copies 7a7cb24cd649a1d8, 36ed90322d3076b6): no current branch; branch names are optional bookmarks; conflicts are committed, not blocking; "descendant commits are automatically rebased"; `jj workspace add` makes extra working copies on one repo and `jj workspace forget` leaves files on disk. Every change has a stable id, so the unit of work survives rewrites.
- **GitButler** (copy ab92ead627082014): several branches applied in one working directory as lanes. Each lane has its own staging area. Branches "will merge cleanly" because they are extracted from one merged tree. Changes are assigned to a branch by the user, which is how it handles a file that belongs elsewhere.
- **git-town** (copies 83e3a4f5b1a4c6c2, 9325789b0263bdb1): commands that create, sync, propose and ship branches; branch types (feature, prototype, parked); it "logs the git commands it runs". Stacks via `propose --stack`.
- **Graphite** (copy a18d6fd33857135e): stack-aware merge queue; rebases automatically on merge; strategies rebase, squash, fast-forward.
- **GitHub merge queue** (docs.github.com ... managing-a-merge-queue): builds a temporary `gh-readonly-queue/{base}` branch per group and requires CI to run on `merge_group` events. Merge method is merge, rebase or squash.
- **git-branchless** (copy 7f373cf3bd66c738): smartlog, restack, `git undo`.
- Not checked: Sapling (fetch returned nothing usable), deep Graphite stack docs.

## 5. Issue-to-branch binding

- **GitHub** (copy bf57f7eaa4b33cd3): "Create a branch" from the issue sidebar, from the default branch. Branches appear under "Development"; once a PR exists, the branch link is replaced by the PR. Several branches per issue are allowed. The link is stored by GitHub, not inferred from the name. In public preview.
- **Jira** (copy 82e858241bbbc67b): the work-item key must appear in the branch name or commit message (`JRA-123-...`). The link is by string match.
- **Linear:** the fetched page was a stub (copy 2111a40d56f5fc4f). Not verified. From memory only: Linear offers a copy-branch-name action. Treat as unchecked.

## Eight ideas worth copying

1. **Name the branch from the work item and store the link both ways.** GitHub stores the issue-branch link outside the name; Jira matches the key in the name. Do both. Source: GitHub copy bf57f7eaa4b33cd3; Jira copy 82e858241bbbc67b.
2. **Isolate before the first write, not after.** Claude Code moves a background session into a worktree before its first edit and refuses edits to the main checkout. Source: agent-view.md line 588; worktrees.md lines 109-125.
3. **Use detached HEAD or a throwaway branch until the work earns a branch.** Codex worktrees are detached; a named `codex/` branch appears only on request. Source: Codex worktrees page.
4. **Create from the remote default branch by default, `head` by opt-in, and from a PR when given one.** Source: worktrees.md lines 177-204.
5. **Lock each worktree and check state before removal.** Claude Code uses `git worktree lock`, and checks changed files, untracked files, new commits and other sessions. Cleanup of merged work uses git state alone. Source: worktrees.md lines 71-77, 167, 240-247.
6. **Dry-run cleanup that uses `branch -d`, never `-D`, by default.** Source: #26725 comment proposal.
7. **End every delegated run with a report of path, branch, PR and commit SHAs, and a safe git policy.** Commit and push the branch; never push main, force-push or merge. Source: agent-view.md lines 618-627.
8. **Record the binding in a store and re-enter it on resume.** Claude Code does this for sessions. Add a check on resume that the directory still matches the item. Source: worktrees.md lines 89-95, and the failure in #79366.

## Three ideas to avoid

1. **Isolation by convention only.** Agent teams rely on "each teammate owns a different set of files". Source: agent-teams.md line 435. Path guards also miss `cp` and shell redirects (worktrees.md line 123).
2. **Reusing a worktree directory by name or from a pool.** It led to a new task landing in an old task's directory (#79366) and to a hidden count cap reaping idle worktrees.
3. **Auto-cleanup that does not know who holds the tree.** Claude Code had to fix deleting a worktree another session was using (changelog line 391), and crashed-session locks blocked removal (#26725). The same bug class appears when a worktree is removed while a resumed subagent still points at it (#104928).

## Not checked

Sculptor, Factory, Sweep, Devin and Cursor mechanics; Sapling; Graphite stack commands; Linear branch naming; Conductor deep docs; Codex CLI source. Claims from GitHub issues are user reports, not confirmed by the vendors. The #79366 pool details come from an issue comment that decompiled the app, so treat them as unverified.

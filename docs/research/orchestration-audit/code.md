# Orchestration audit: current code map (spk-1fc41100)

Source: origin/main at 73c525443 ("Merge pull request #404"), extracted read-only with
`git archive origin/main` into a scratch folder. All `file:line` references are origin/main paths.
The main checkout was on `docs/consistency-and-organization` during the audit
(`git rev-parse --abbrev-ref HEAD`). That matters for several findings below.

## Headline

wipnote has no single record that ties one work item to one branch, one worktree and one PR.
Each launcher picks a branch name by its own rule. Most of them cut new branches from whatever
HEAD the main checkout has. Nothing at commit time compares the active item with the branch.
Most isolation is opt-in or advisory, and on this host it is off: no `launch_isolation` config,
orchestrator mode disabled, and git hooks pointed at a container path.

## 1. Where wipnote creates, picks, checks or removes branches and worktrees

| Entry point | Code | Branch name | Base | Default on host |
|---|---|---|---|---|
| `wipnote claude --work-item X` | `cmd/wipnote/claude_launch_intent.go:94-119` → `applyLaunchPlanOpts` (`cmd/wipnote/launcher_mode.go:56`) → `plan.PlanLaunch` (`internal/launcher/plan/plan.go:89`) → `resolveManagedWorktreeStatus` (`launcher_mode.go:139`) | `yolo-<id>`, or the parent track's id | main checkout HEAD | **No worktree.** `PlanLaunch` returns `IsolationWarnOnly` on the host runtime unless enforce is set (`plan.go:129-132`) |
| `wipnote claude` with no item, `launch_isolation: auto` | `EnsureForAdhocStatus` (`core/worktree/worktree.go:131`) | `adhoc-<UTC time>` (`cmd/wipnote/launch_isolation_config.go:84`) | main checkout HEAD | Off (needs `auto`) |
| `wipnote claude --base` | `cmd/wipnote/claude.go:97,125` | — | — | **Accepted and ignored**: `_ = baseBranch // reserved for slice-3+`. Same in `codex.go:150,156` and `antigravity.go:351` |
| `wipnote yolo --track/--feature` | `cmd/wipnote/yolo_launch.go:66-160` → `EnsureForTrackWithTitleStatus` / `EnsureForFeatureStatus` | track: `<trk-id>` in `.claude/worktrees/<title-slug>-<trk>`; feature: `yolo-<feat>`, **or its parent track's worktree** | main checkout HEAD | Always makes a worktree unless `--no-worktree`/`--in-place` (`yolo_launch.go:78`) |
| `wipnote codex`, `wipnote antigravity` | `codex_default_launch.go:46`, `antigravity.go:171-218` | same as claude/yolo | main checkout HEAD | same planner |
| `wipnote delegate spawn --worktree [--base REF]` | `internal/delegate/session/worktree.go:67` → `worktree.CreateOnNewBranch` (`core/worktree/delegate.go:22`) | `delegate/<worker-name>` (`worktree.go:41`), **not the item id** | `--base`, else `"HEAD"` of the code root (`worktree.go:76-79`) | Off; without `--worktree` the worker runs in the caller's folder (`linkedDirs`, `worktree.go:99`) |
| `delegate stop` | `settleWorktree` (`internal/delegate/session/worktree.go:139`) → `RemoveIfClean` (`core/worktree/delegate.go:55`) | — | — | Removes only an untouched worktree; one with commits is kept, and nothing merges it or opens a PR |
| Claude Code `WorktreeCreate` hook (native Agent `isolation: worktree`) | `core/hooks/missing_events_worktree.go:16` → `CreateForClaudeHook` (`worktree.go:382`) | the name Claude passes | HEAD of `event.CWD` (`git worktree add -b` with no start point) | Whenever Claude asks |
| Claude Code `WorktreeRemove` hook | `missing_events_worktree.go:64` → `autoCompleteByBranch` (`core/hooks/posttooluse_autocomplete.go:188`) | — | — | Removing a worktree whose folder name is a `feat-/bug-/spk-` id **auto-completes that item**. A `trk-` name **auto-completes every in-progress item on the track** |
| `wipnote worktree list/clean` | `cmd/wipnote/worktree_cmd.go:35,61` → `CleanWorktrees` (`core/worktree/merged.go:219`) | — | — | Manual. Removes merged or squash-merged managed worktrees |
| Carry-over of dirty main | `CarryUncommittedChanges` (`core/worktree/carryover.go:49`), called from `emitWorktreeCarryoverMessage` (`cmd/wipnote/worktree_helpers.go:30`) | — | — | Whenever a new launcher worktree is made: **`git diff HEAD` from the main checkout is applied into the new worktree**, whatever item it belonged to |
| `wipnote execute-preview` | `cmd/wipnote/execute_preview.go:65-90` | — | — | Computes waves only. The text tells the orchestrator to start each task "one worktree each, with wipnote delegate" and to "Merge each finished branch". All by hand |
| Launcher doctor | `cmd/wipnote/launcher_isolation.go:20-96` | — | — | Prints a warning when you mutate in the main worktree. Never blocks |

Key primitive: `addOrAttachWorktree` (`core/worktree/worktree.go:264-306`). It runs
`git worktree add <path> -b <branch>` **with no start point**, so the branch starts at the main
checkout's current HEAD (`worktree.go:292-297`). If the branch already exists, it attaches to it
as is. During this audit that HEAD was `docs/consistency-and-organization` (last commit
2026-11-22). Any launcher worktree or delegate worktree made now would be cut from that docs
branch, not from `origin/main`.

bug-bcf8a311 ("yolo worktree branches from HEAD") was closed by carrying dirty changes over
(`carryover.go`), not by branching from the default branch. `wipnote bug show bug-bcf8a311`
shows the options as "carry over tracked changes via patch-apply … or warn clearly".

Docs: `.claude/rules/worktree-artifacts.md` (14 lines) covers only `.wipnote/` exclusion and
Conductor. `docs/guides/launching.md` (69 lines) does not mention worktrees, isolation,
`--work-item` or `--base`. `docs/design/delegate.md:239-248` documents `spawn --worktree`.

## 2. What links an item to a branch, worktree, session and PR

- **`feature start` does nothing to git.** `afterStart` (`cmd/wipnote/workitem_set_status.go:297-324`)
  does four things: an already-fixed advisory, a claim episode, an `implemented_in` edge to the
  session, and a WIP soft-limit warning at 3 items per session (`cmd/wipnote/wip.go:22`). It
  creates or checks no branch.
- **Item → session:** `implemented_in` edge (`autoImplementedInEdge`).
- **Item → commit:** `committed_in` edges. They come from commit messages that name the id
  (`autoLinkMessageDerivedCommits` at completion, `workitem_set_status.go:331`) or from manual
  `link-commit` (`cmd/wipnote/link_commit.go:58`). trk-b1d06a84's feat-cef12cf2 (link by hash
  with no id in the message) is still open.
- **Item → branch/worktree:** none durable. `models.WriteScope{Branch, Worktree}`
  (`core/models/claim.go:38-43`) exists. Its only readers are display code in
  `cmd/wipnote/claim.go:98,150`, and nothing writes or enforces `Branch` or `Worktree`. Sessions
  carry `Branch`/`ExecWorktreePath` (`core/models/session.go:53-54`), but only in the
  per-process projection. `cmd/wipnote/workitem_completion_scope.go:23-26` says so: "There is
  no durable per-session record of the exec worktree."
- **Item → PR:** inferred, never stored. `gitwatch.FindPRForWorkItem` (`internal/gitwatch/link.go`)
  substring-matches the id in the PR title or head branch. Most current branches have no id in
  them: 85 local branches such as `feat/commit-links`, `feat/store-move`, `delegate/deploy-rules`
  (`git for-each-ref refs/heads`). For those, the link holds only if the PR title carries the id.
- **Delegate run → worktree:** the run's `Info` keeps `Worktree, Branch, BaseSHA`
  (`internal/delegate/session/spawn.go`, `openRun`), and the ledger row keeps `WorkItem`. This is
  the closest thing to "item X, branch Y, worktree Z", but only for delegate `--worktree` runs,
  with no PR, and the branch is named after the worker, not the item.

**Answer: there is no single record of item X → branch Y → worktree Z → PR N.**

## 3. Guards: what each stops and what it lets through

PreToolUse pipeline order: `core/hooks/pretooluse.go:77-97`.

| Guard | Stops | Lets through |
|---|---|---|
| `wipnote-write` | Edits under `.wipnote/` | — |
| `route-coders` (`pretooluse_route_coders.go:22`) | Native Agent coder dispatch inside herdr | Everything outside herdr. Its advice says to add `--worktree` only "when workers edit overlapping files", so shared checkout is the default |
| `orchestrator-strict` (`orchestrator_strict.go:189`) | Non-wipnote Bash/Skill by the root session, past `max_violations`, only in strict mode | Everything when disabled. **This repo: `wipnote orchestrator status` → "Orchestrator: disabled (no config)"** |
| `subagent-work-item` (`pretooluse_guards.go:72`) | Subagent writes with no claim, **YOLO only** (bug-ba6d1e1c) | All attended sessions. A child inherits the parent's claim (`inheritParentChainClaim`), so any child counts as "on" the parent's item |
| `subagent-commit` (`core/hooks/worktree_commit_guard.go:25`) | A subagent's `git commit` while on `main`/`master` | Orchestrator commits anywhere. Any commit on any non-main branch, whatever item it is for. `WIPNOTE_AGENT_BRANCH=1`. `git -C <dir> commit` and `cd x && git commit`, because `gitCommitPattern` is anchored `^\s*git\s+commit` (`core/hooks/yolo_guard.go:69`) |
| `yolo-worktree` (`yolo_guard.go:160`) | Write/Edit on main/master in YOLO | Non-YOLO sessions. Any non-main branch |
| `yolo-session` commit guard | Commit without a recent test run, YOLO only | Non-YOLO sessions |
| `port-drift-commit`, `dependency-research-commit` | Stale ports; deps with no research (block in YOLO, advise otherwise) | Everything else |
| Launch dirty-main guard (`plan.go:104-114`, `launcher_mode.go:123`) | Launch on a dirty protected branch, **only when `launch_isolation` is `enforce`/`auto` or `WIPNOTE_ENFORCE_ISOLATION=true`** | Default `warn-only` (`launch_isolation_config.go`). No `config.json` exists in this repo's store, so it is warn-only here |
| Delegate one-worker-per-item (`internal/delegate/session/claims.go:74`) | A second live non-worktree worker on the same item | Worktree workers, which may share an item. Workers default to the caller's active claim (`cmd/wipnote/delegate_spawn.go:236`), so a worker given no `--work-item` does its work under the orchestrator's item |
| WIP limit (`wip.go:22`) | Nothing: a stderr advisory at 3 per session | Everything |
| Completion: provenance (`workitem_complete_gates.go:37`) | A code-bearing item with zero linked commits | Any item with ≥1 linked commit. `--accepted-advisory` bypasses it |
| Completion: merged-upstream (`workitem_set_status.go:180-186`) | No linked commit reachable from the default branch | Items where **at least one** commit is merged. `--allow-orphan`. Skipped with no remote |
| Completion: dirty tree, gate record (`checkUncommittedSourceCompleteGate`, `checkCompletionGateRecord`) | Uncommitted source in the completion scope; no gate record | Bypassed by `--allow-dirty-complete` / `--accepted-advisory`. The scope is the caller's CWD worktree (`workitem_completion_scope.go:62`) |
| Git `pre-commit` (`.githooks/pre-commit`: build, vet, test) | Gate failures | **On this host it never runs.** `git config --show-origin core.hooksPath` → `file:.git/config /workspaces/wipnote/.git/hooks`, a devcontainer path that does not exist on the Mac. `.git/hooks/` holds only roborev's `post-commit`/`post-rewrite` |

**What stops a session from committing item B's work on item A's branch?** Nothing. No guard
compares the claimed item with the current branch, the branch's worktree or the files staged.
Only main/master is protected, and only for subagents.

**What stops an orchestrator from editing in the main checkout?** Nothing by default. Strict
orchestrator mode is off here. The YOLO worktree guard applies only to YOLO sessions. The
launcher doctor (`launcher_isolation.go:63-96`) only warns. feat-d9607f58's docs went into an
"orchestrator-directives skill". `git ls-tree -r origin/main | grep orchestrator-directives`
returns nothing: the plugin ships no skills any more, so that guidance is gone. Only the doctor
warning shipped durably.

## 4. Delegation path, and what the caller does by hand

`spawn` (`cmd/wipnote/delegate_spawn.go:217`) → `session.Spawn`, then `send`, `wait`/`watch`,
`result`, `reply --ask`/`answer`, `stop` (`settleWorktree`), `list`, `tree`, `profiles`, and
`delegate run` (`cmd/wipnote/delegate_run.go`, one-shot, **no worktree option**: codex `--write`
writes into the caller's tree).

Manual steps the tool could do:

1. **Create or choose the item.** Spawn needs an item (`spawn.go:248`), but it defaults to the
   caller's active claim rather than asking for a distinct item. Nothing makes a child item.
2. **Write the brief.** The caller writes it all. Spawn adds only a preamble (`TaskPreamble`,
   `claims.go:57`). Lean profiles drop project rules (`--project-rules` is off in simple/standard),
   so worktree and branch rules must be hand-copied into each brief (`route_coders.go:37`).
3. **Pick isolation and base.** `--worktree` is opt-in. `--base` defaults to `HEAD` of the main
   checkout, which may be any branch. Nothing uses `origin/main` or the item's own branch.
4. **Name the branch.** It is `delegate/<worker-name>`, so the item id is in the branch only if
   the worker name holds it (auto names do: `slug.WorkerName(item, title)`, `spawn.go:237`).
5. **Review, merge and PR.** Nothing runs. `execute-preview` tells the orchestrator to "Merge each
   finished branch", and no command pushes or opens a PR.
6. **Clean up.** `stop` removes only untouched worktrees. One with commits is "kept" and left for
   `wipnote worktree clean` after a merge. Live evidence: 5 worktrees, including
   `delegate/deploy-rules` and `integration/local-build`, and 85 local branches, many of them
   stale `delegate/*` from 2026-11-06 (`git worktree list`, `git for-each-ref`).
7. **Complete.** The worker or caller runs `complete`. The spawn hint asks the caller to stop the
   worker first (`delegate_spawn.go:290`). Completion only warns about a live worker (`warnLiveDelegation`).

## 5. Existing design work

- **trk-b1d06a84, durable git mutation serialization** (in-progress, 6/17 done). Shipped: repo
  lock for wipnote git mutations (feat-3f66d83f), stale lock doctor (feat-9704121b), plan
  autocommit through the helper (feat-c0307d7a), artifact commit queue (feat-76504033), and
  feat-d9607f58 "Document and enforce multi-agent Git isolation guidance". That one closed with
  an `--accepted-advisory` and shipped docs plus a doctor warning, with no enforcement. Open:
  guard profiles (feat-29e16b20, feat-3304de17, feat-534f209f, feat-1469fabc), store id and moves
  (feat-0c25536f, feat-b153fe64), ops log and sync (feat-981d04d9, feat-b6f45fb1, feat-f789689a),
  hash-based commit links (feat-cef12cf2), and relink after rebase (feat-1ed82e6a). It serializes
  wipnote's *own* git writes. It does not model which branch work belongs on.
- **plan-ff425b9f, sub-agent dispatch hardening** (finalized). Slices: 0 spike (feat-060b396d,
  done), 1 parent-chain claim walk (feat-ecd82f68, done), 2 subagent commit-on-main guard
  (feat-9cef857b, done; this is `worktree_commit_guard.go`), and 3 YOLO permission inheritance
  (feat-72876845, done). `wipnote plan slices` still shows every slice `approval_status: pending`
  even though the features are done. `wipnote context-pack plan-ff425b9f` fails: "unsupported
  work item type".
- **trk-cb36e595, multi-project hardening** (26/27 done). Mostly daemon, collector and registry
  work. Its orchestration parts are plan-ff425b9f's slices. feat-ac7532be (telemetry meta) is
  the open one.
- **trk-be293476, Yolo mode** (2/2 features done, 11 bugs, bug-6a679965 open). It shipped the
  worktree primitive (feat-e69b4c92) and fixes: branch-exists attach (bug-92690d5b), dirty-main
  carryover (bug-bcf8a311) and warning text (bug-7d4b6c63).
- **trk-2e707ed1, external-harness delegation** (26/48). It shipped herdr adapter, run store,
  spawn/send/wait/watch/stop, `delegate run`, profiles, parallel worktree workers
  (`feat/delegate-parallel-worktrees` branch, docs/design/delegate.md:239), and `--resume`.
  Still open: feat-ee335139 (interactive sessions: spawn, stop, list and tree, in-progress),
  feat-6734c55f (catch bare delegations), and question records (feat-be385b11, feat-e7500356 and
  others). No item in it covers base selection, branch per item, merge or PR, or cleanup policy.
- Docs: `docs/design/delegate*.md`, `orch-integration.md` and `orch-inventory.md` cover the run
  and mail protocol. `docs/archive/guide/{orchestration,parallel-workflow,delegation}.md` are
  archived, not current.

## Gap list: invariants and current status

| Invariant | Status |
|---|---|
| One active item ↔ one branch (branch named for the item) | **Ignored.** The name depends on the launcher: `yolo-<id>`, `<trk>`, `delegate/<worker>`, `adhoc-<time>`, or hand-made. A feature with a track shares the track branch |
| One branch ↔ one worktree | Enforced by git; `addOrAttachWorktree` refuses an unmanaged checkout (`worktree.go:274-283`) |
| A new item branch starts from the up-to-date default branch | **Ignored.** Base is the main checkout's HEAD. `--base` is a no-op on claude/codex/antigravity |
| Commits for item B never land on item A's branch | **Ignored.** No commit-time item/branch check |
| Orchestrator does not edit in the main checkout | **Advised** (doctor warning). Enforceable only via strict mode, which is off here |
| Subagents/workers do not commit on main | **Partly enforced.** Subagents only, main/master only, bypassed by `git -C` |
| Every launch with a work item is isolated | **Off by default** (`warn-only`). Enforced only with `launch_isolation: enforce/auto` |
| Dirty main changes stay with their own item | **Violated by design.** Carryover copies the whole `git diff HEAD` into any new worktree |
| Durable record item → branch → worktree → PR | **Missing.** WriteScope fields exist and are never written |
| One item ↔ one PR | **Advised/inferred.** Found by substring search; never stored or created |
| Delegated work comes back through review and a PR | **Manual.** Text in execute-preview |
| Finished worktrees and branches get cleaned up | **Partly.** `stop` removes untouched ones. `worktree clean` is manual |
| Removing a worktree never changes item status | **Violated.** WorktreeRemove auto-completes items named like the folder, and a whole track |
| Item completes only when its own commits are merged | **Weak.** Needs ≥1 linked commit on the default branch. Overrides exist |
| WIP limit per session | **Advised** (soft limit 3) |
| Git quality hook runs on every commit | **Broken on this host.** core.hooksPath points at `/workspaces/...` |

## Not checked

- Session transcripts. Another spike (spk-0cac5434) covers session history, so no claim here is
  backed by a session file.
- Whether delegate workers set `ParentSessionID`, which decides whether `subagent-commit` covers
  them at all. I did not trace hook context building for herdr workers.
- Codex and Antigravity hook parity for these guards.
- The exact behaviour of `checkUncommittedSourceCompleteGate` and `canonicalCodeBearingPathsScoped`
  beyond their comments.
- Remote PR state: no `gh` calls were made.
- `config.local.json`. I found no `config.json` in the project store, in the repo's
  `.wipnote/` or at `~/.wipnote/config.json`, so `launch_isolation` falls back to warn-only.

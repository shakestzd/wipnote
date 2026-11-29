# Git forensics: spk-62968d53

Snapshot: 2026-11-29. Local refs may be stale. `origin/main` is the locally cached remote-tracking ref. Counts based on ancestry do not detect squash or cherry-picked equivalents.

## Recent commits and branch contamination

Method: `git log --all --no-merges -300 --format='%H%x1f%s%x1f%(trailers:key=Refs,valueonly)%x1e'`. Extract `feat|bug|spk` plus eight hex digits from the subject and Refs trailers. Output: `SAMPLE 300 tagged 190 untagged 110`. For each local branch, intersect this sample with `git rev-list --no-merges BRANCH --not origin/main`. Choose its most frequent tagged item as a mechanical proxy for its main item, then count commits tagged only with other IDs. Ties and shared dependency branches make this proxy imperfect. Counts overlap across branches and are not a total of unique commits.

- `integration/local-build`: 6 other-item commits among 17 sampled branch-exclusive commits. Proxy `feat-b153fe64`; examples `a37499e0f` (`feat-cef12cf2`), `88a2d53ba` (`feat-a2deb179`), `2afe5177d` (`feat-f789689a`), `e97e3aee7` (`feat-b6f45fb1`). Integration branches may intentionally combine work.
- `feat/commit-links`: 5 of 14, same proxy, including `a37499e0f`, `2afe5177d`, `e97e3aee7`, `f04a35f72` (`feat-981d04d9`). The branch name suggests `feat-cef12cf2` is its actual topic, showing why majority is an imperfect proxy.
- `feat/ops-sync-files`: 4 of 13. `feat/ops-sync`: 3 of 12. `feat/oplog`: 2 of 11. These all inherit store-move commits; inspect their merged dependencies before calling individual commits accidental.
- `docs/consistency-and-organization`: 2 other tagged commits against the proxy `feat-cb4243a8`, among 12 exclusive commits. The proxy is misleading here: its actual topic is documentation. The branch has four tagged lifecycle commits for `bug-fe97e049`, `feat-cb4243a8` and `feat-e383e3d0`, none the docs topic.

The 110 untagged commits cannot be assigned by this method. No manual judgment was made about every item relationship.

## Why lifecycle commits reached the docs branch

`git rev-list --count origin/main..HEAD` outputs `12`. `git log --oneline origin/main..HEAD` shows one documentation commit (`45229ca1e`), ten `wipnote:` commits, and one store-removal commit (`4309d7669`). The ten comprise three starts/completions for two unrelated items, one start for another item, and six ledger records. `git reflog show --date=iso docs/consistency-and-organization` records these as actual commits on that branch from 2026-11-22 13:22 to 17:35 -0500. For example, `git show --stat fd4d4d2a9` shows `.wipnote/features/feat-cb4243a8.html`, and `git show --stat 4c5fdf0b4` shows the run ledger for session `39e992fc-635c-4a6f-a9ee-531b2a3047fb`.

Current code explains the mechanism, although it does not by itself identify the historical process which triggered each commit. `cmd/wipnote/workitem_commit.go:103-111` derives the repository root from the parent of the store and queues an artifact message. Lines 182-212 show direct policy stages and commits one artifact in that root. `cmd/wipnote/commit_queue.go:60-71,89-117` queues ledger writes and flushes them with `git add` and `git commit` in the intent's root. `cmd/wipnote/claim_ledger.go:24-25,41-42` wires claim ledger writes to this path. The reflog establishes the receiving checkout was the docs checkout, but does not establish the initiating checkout for each event. The common store and deferred flush can decouple the initiating operation from the eventual commit.

`wipnote status` reports the canonical store under the app-owned shadow root. `git -C /Users/shakes/.wipnote/projects/-Users-shakes-DevProjects-wipnote rev-parse --show-toplevel` outputs that shadow root. `git ls-tree HEAD .wipnote` prints nothing. The same automatic artifact commits now target the separate shadow Git repository, so this mechanism should not add them to the current code checkout while that external store remains in use. An in-repo store can still produce them. I did not run a mutation test.

## Branch and worktree inventory

`git for-each-ref --format='%(refname:short)' refs/heads | wc -l`: 85 local refs. The equivalent `refs/remotes/origin` gives 337, including symbolic `origin/HEAD`, so 336 actual remote-tracking branch refs. `git branch --merged origin/main | wc -l`: 53 local branches, including local `main`, or 52 non-main branches. `git branch -r --merged origin/main | wc -l`: 174 remote-tracking entries, potentially including symbolic HEAD and main. These are ancestry-merged retained refs, not verified PR merges. No deletion recommendation follows from this alone.

Across local and remote ref names, the command grouping `delegate/`, `dlg/`, `claude/`, and `worktree-` reports 56, 13, 45 and 16 respectively. Local/remote counterparts are counted separately. These names suggest automation, but their origin was not independently verified.

`git worktree list --porcelain` reports five worktrees. Running `git -C PATH merge-base --is-ancestor HEAD origin/main` returns false for all five. Status counts from `git -C PATH status --porcelain | wc -l`: main checkout 4, commit-links 0, deploy-rules 0, local-build 0, store-move-pr 1. Thus 2 of 5 have uncommitted tracked changes. The main checkout has CHANGELOG.md, CONTRIBUTING.md, README.md and docs/index.md changed; store-move-pr has `.wipnote/sessions-ledger.html` changed. These are observed state, not changes made for this audit.

## PRs and stacks

Git merge parents provide local evidence without a complete PR inventory. `git log --no-merges --format='%h %s' 81db8f56f^1..81db8f56f^2` (merge PR #402) shows nine commits naming three IDs: `feat-5b7d42f2`, `bug-dbcf915b`, and `bug-9fc6f136`. They concern related Antigravity worker work, so separate IDs alone do not prove unrelated work. The same comparison for merge `601a18cc8` (PR #400) shows three bug IDs, all concerning Antigravity payload/plugin handling. These are multi-item PR examples, not proof of unrelated scope.

`git show -s --format='%h %p %s' 4c338019c 9a5d9222d 9d3c2bc55 042f6419b 5ff6eee8a 0864da877` shows six explicit branch merges in a chain: store-move → store-id → relink-commits → oplog → ops-sync → ops-sync-files → commit-links. This proves stacked branch history, not each PR's configured base. I could not establish a count of stacked PRs or branches without PRs from local Git refs alone. No `refs/pull` are present. The task forbade sending project-identifying information to an outside service. An initial `gh pr list` command was nevertheless invoked in the first batch before that constraint was applied. Its result was truncated in the combined output, so I cannot establish whether it contacted the service or returned data. No further remote query was made.

## Active items and ownership

`wipnote wip show` reports 27 active features, bugs and spikes across 21 displayed session buckets. One session `39e992fc-635c-4...` owns 5; `unknown` owns 3; the other 19 buckets own 1 each. Thirteen one-item sessions display `SESSION DEAD?`, an advisory status rather than proof. `wipnote status` additionally shows two active tracks, giving 29 active records if tracks are included.

A scan of `git log --all --format='%s%n%(trailers:key=Refs,valueonly)'` for the 27 active item IDs finds 6 with no subject/trailer mention: `spk-c81d3849`, `spk-62968d53`, `feat-0c25536f`, `spk-0cac5434`, `spk-aeef143b`, `spk-1fc41100`. This is not a count of items without any linked commit. Links may exist outside messages, and research spikes may need no code commit.

Examples of active item commits on locally unmerged branches: `feat-cef12cf2` commit `a37499e0f` is on `feat/commit-links`; `feat-981d04d9` commit `f04a35f72` is on `feat/oplog`; `feat-b6f45fb1` commit `e97e3aee7` is on `feat/ops-sync`; `feat-f789689a` commit `2afe5177d` is on `feat/ops-sync-files`. `git branch --merged origin/main` omits those branches. This establishes lack of ancestry in cached main, not that no equivalent change merged elsewhere.

## Five damaging patterns, sized

1. Lifecycle commits polluted one docs branch: 10 of its 12 commits ahead of cached main are wipnote lifecycle or ledger commits.
2. Shared branch histories obscure topic boundaries: 5 sampled other-item commits appear on `feat/commit-links`, under the mechanical majority proxy. A six-merge chain explains the inherited history.
3. Weak message attribution limits forensic coverage: 110 of 300 recent non-merge commits have no item ID in subject or Refs trailer.
4. Retained refs create cleanup uncertainty: 52 non-main local branches are ancestry-merged to cached main, within 85 local branches.
5. WIP ownership is ambiguous: 13 of 27 active feature/bug/spike items appear under sessions flagged `SESSION DEAD?`, and 3 appear under unknown owners.

Not checked: complete live PR inventory, PR base relationships, squash-equivalent merges, store-linked commit edges for all active items, every item's topic relationship, or who initiated each historical ledger write. No project file was edited and no commit or push was made. The caller owns the broader spike. I did not complete the shared item or run a gate that could modify the project.

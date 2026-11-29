<!-- Project names and home paths are replaced with neutral labels. -->

# Orchestration Audit: Branch, Worktree, and WIP State Across Other wipnote Projects

- **Work item:** `spk-397988cc` (read-only investigation)
- **Audit date:** 2026-11-29 (14-day stale WIP cutoff: before 2026-11-15)
- **Scope:** Every wipnote-tracked project on this machine **except** `<home>/DevProjects/wipnote` (covered by another worker).

---

## 1. Project Discovery

### Commands and verbatim outputs

```text
$ ls ~/.wipnote/projects/
-<home>
-<home>-DevProjects-project-C
-<home>-DevProjects-project-R
-<home>-DevProjects-project-M
-<home>-DevProjects-wipnote
-private-tmp-claude-501--<home>-DevProjects-wipnote-39e992fc-635c-4a6f-a9ee-531b2a3047fb-scratchpad-agy-probe-ws
```

```text
$ find ~/DevProjects -name "node_modules" -prune -o -name ".git" -prune -o -name ".venv" -prune -o -name "venv" -prune -o -name ".wipnote" -type d -print | sort
<home>/DevProjects/.wipnote
<home>/DevProjects/project-N/.wipnote
<home>/DevProjects/project-H/.wipnote
<home>/DevProjects/project-A/.wipnote
<home>/DevProjects/project-D/.wipnote
<home>/DevProjects/project-O/.wipnote
<home>/DevProjects/project-E/.wipnote
<home>/DevProjects/project-V/.wipnote
<home>/DevProjects/project-P/.codex/worktrees/integrate-wasm-rerun/.wipnote
<home>/DevProjects/project-P/.codex/worktrees/weasyprint-prototype/.wipnote
<home>/DevProjects/project-P/.wipnote
<home>/DevProjects/project-S/.wipnote
<home>/DevProjects/project-T/.wipnote
<home>/DevProjects/project-B/.claude/worktrees/project-B-dashboard-categorization-trk-171a9930/.wipnote
<home>/DevProjects/project-B/.wipnote
<home>/DevProjects/project-K/project-B-bulkai-wt/.wipnote
<home>/DevProjects/project-K/project-B-income-wt/.wipnote
<home>/DevProjects/project-M/.wipnote
<home>/DevProjects/project-I/.wipnote
<home>/DevProjects/project-U/.wipnote
<home>/DevProjects/project-G/.wipnote
<home>/DevProjects/project-J/.wipnote
<home>/DevProjects/project-Q/.wipnote
<home>/DevProjects/wipnote/.claude/worktrees/commit-links/.wipnote
<home>/DevProjects/wipnote/.claude/worktrees/deploy-rules/.wipnote
<home>/DevProjects/wipnote/.claude/worktrees/store-move-pr/.wipnote
<home>/DevProjects/project-F/.wipnote
<home>/DevProjects/project-L/.wipnote
```

### Inventory classification

- **21 in-scope git repositories:**
  - 2 shadow-store-only projects: `project-C` and `project-R`.
  - 1 split-brain project with both shadow store and in-repo `.wipnote`: `project-M`.
  - 18 in-repo `.wipnote` projects under `~/DevProjects`: `project-N`, `project-H`, `project-A`, `project-D`, `project-O`, `project-V`, `project-E`, `project-P`, `project-S`, `project-T`, `project-B`, `project-I`, `project-U`, `project-G`, `project-J`, `project-Q`, `project-F`, and `project-L`.
- **5 worktree `.wipnote` folders** inside two of those repos: `project-P` (2 under `.codex/worktrees/`) and `project-B` (1 under `.claude/worktrees/`, plus siblings `project-B-bulkai-wt` and `project-B-income-wt`).
- **2 non-git wipnote stores:**
  - `<home>/DevProjects` (in-repo `.wipnote`: 10 items, 4 in progress, all >14 days old). Not a git repository.
  - `<home>` (shadow store `~/.wipnote/projects/-<home>/.wipnote`: 1 item `feat-c0f391a9`, in progress since 2026-11-01, >14 days old). Not a git repository.
- **1 orphaned temporary shadow store:** `~/.wipnote/projects/-private-tmp-...-agy-probe-ws/.wipnote`. It holds 0 work items, and its `/private/tmp/.../agy-probe-ws` directory no longer exists.
- **Excluded (other worker's scope):** `<home>/DevProjects/wipnote` and its 3 `.claude/worktrees/*` folders.

---

## 2. Git Branch, Worktree, and Working-Tree State

All counts below come from `git -C <path>` run **before** `wipnote snapshot --summary`:
- Current branch: `git -C <path> branch --show-current`
- Default branch: `refs/remotes/origin/HEAD` when set, else local `main` or `master`
- Commits ahead: `git -C <path> rev-list --count <default>..HEAD` (plus `origin/<default>..HEAD` in parentheses when local default diverges from origin)
- Worktrees: `git -C <path> worktree list`
- Local branches: `git -C <path> for-each-ref --format=%(refname:short) refs/heads`
- Merged branches: `git -C <path> branch --merged <default> --format=%(refname:short)` excluding `<default>` itself
- Uncommitted files: `git -C <path> status --porcelain | wc -l`

| Project | Current Branch | Default Branch | Commits Ahead of Default (of `origin/<def>`) | Worktrees | Local Branches | Merged into Default (excl. default) | Uncommitted Files |
|---|---|---|---:|---:|---:|---:|---:|
| `project-C` | `codex/integrate-chart-storytelling-guides` | `main` | 6 (6) | 1 | 2 | 0 | 15 |
| `project-R` | `main` | `main` | 0 (0) | 1 | 1 | 0 | 1 |
| `project-M` | `master` | `main` (`origin/HEAD`) | **480** (480) | 1 | 5 | 0 | 496 |
| `project-N` | `master` | `master` | 0 (no origin/master) | 1 | 1 | 0 | 39 |
| `project-H` | `feat/grabb-smith-figure-modules` | `main` | **46** (46) | 1 | 13 | 5 | 57 |
| `project-A` | `main` | `main` | 0 (12) | 1 | 1 | 0 | 5 |
| `project-D` | `main` | `main` | 0 (no remote) | 1 | 1 | 0 | 34 |
| `project-O` | `feat/market-context-layer` | `main` | 1 (135) | **8** | 9 | 7 | 77 |
| `project-V` | `main` | `main` | 0 (2) | 1 | 1 | 0 | 20 |
| `project-E` | `main` | `main` | 0 (0) | 1 | 1 | 0 | 0 |
| `project-P` | `main` | `main` | 0 (575) | **3** | **79** | **66** | 461 |
| `project-S` | `master` | `master` | 0 (no remote) | 1 | 1 | 0 | 78 |
| `project-T` | `feat/account-monitoring` | `main` | **100** (no remote) | **2** | 13 | 9 | 47 |
| `project-B` | `main` | `main` | 0 (no remote) | **4** | 5 | 3 | 0 |
| `project-I` | `main` | `main` | 0 (0) | 1 | **63** | **62** | 3 |
| `project-U` | `main` | `main` | 0 (3) | 1 | 1 | 0 | 5 |
| `project-G` | `main` | `main` | 0 (36) | 1 | 2 | 1 | **1789** |
| `project-J` | `master` | `master` | 0 (no remote) | **2** | 2 | 0 | 70 |
| `project-Q` | `main` | `main` | 0 (7) | **9** | 9 | 7 | 61 |
| `project-F` | `main` | `main` | 0 (21) | **14** | **34** | **30** | 18 |
| `project-L` | `main` | `main` | 0 (no remote) | 1 | 1 | 0 | 2 |

### Verbatim `git worktree list` evidence (all 7 multi-worktree projects)

- **`project-F` (14 total, 13 prunable nested Claude agent worktrees):**
  ```text
  $ git -C <home>/DevProjects/project-F worktree list
  <home>/DevProjects/project-F                                                                                                      62e6a8f1 [main]
  <home>/DevProjects/project-F/.claude/worktrees/in-tournament-data-plumbing-trk-2740679b                                           ... [trk-2740679b] prunable
  <home>/DevProjects/project-F/.claude/worktrees/in-tournament-data-plumbing-trk-2740679b/.claude/worktrees/agent-a220b855bc754642f dea4ef79 [agent-a220b855bc754642f] prunable
  ... (11 more prunable nested agent-* worktrees under in-tournament-data-plumbing-trk-2740679b/.claude/worktrees/)
  ```
- **`project-Q` (9 total: 5 live Antigravity subagent worktrees, 2 dirty, plus 3 prunable Claude worktrees):**
  ```text
  $ git -C <home>/DevProjects/project-Q worktree list
  <home>/DevProjects/project-Q                                                                                                                                      e0436ab [main]
  <home>/.gemini/antigravity-cli/brain/67a8b44f-bb46-447e-a4fc-a0b5e7079c4a/.system_generated/worktrees/subagent-Baselines-Implementer-feature-coder-sub-b429d6b8  29f4333 [...]
  <home>/.gemini/antigravity-cli/brain/67a8b44f-bb46-447e-a4fc-a0b5e7079c4a/.system_generated/worktrees/subagent-Data-Loaders-Implementer-feature-coder-sub-4b95a399 834d4f3 [...] (11 dirty)
  <home>/.gemini/antigravity-cli/brain/67a8b44f-bb46-447e-a4fc-a0b5e7079c4a/.system_generated/worktrees/subagent-Foundation-Implementer-architect-coder-65d7ee61   069c212 [...]
  <home>/.gemini/antigravity-cli/brain/67a8b44f-bb46-447e-a4fc-a0b5e7079c4a/.system_generated/worktrees/subagent-Foundation-Implementer-feature-coder-sub-1d2dab20 069c212 [...] (4 dirty)
  <home>/.gemini/antigravity-cli/brain/67a8b44f-bb46-447e-a4fc-a0b5e7079c4a/.system_generated/worktrees/subagent-Preprocessing-Implementer-feature-coder-sub-b082decc ... (2 commits ahead: feat-0ceb6254)
  <home>/DevProjects/project-Q/.claude/worktrees/agent-a11b84cf04cfeb119 ... prunable
  <home>/DevProjects/project-Q/.claude/worktrees/agent-a13707a010b415666 ... prunable
  <home>/DevProjects/project-Q/.claude/worktrees/project-Q-pytorch-spatio-trk-ca87f142 ... prunable
  ```
- **`project-O` (8 total: 6 live Antigravity subagent worktrees, 1 dirty, plus 1 prunable Claude worktree):**
  ```text
  $ git -C <home>/DevProjects/project-O worktree list
  <home>/DevProjects/project-O                                                                                                                                                  e65887f [feat/market-context-layer]
  <home>/.gemini/antigravity-cli/brain/e4afd0da-81f0-442b-b13f-24bc1b58a23e/.system_generated/worktrees/subagent-Backend---Frontend-Feature-Implementer-feature-coder-25dafc95 9dd6b27 [...]
  ... (5 more live subagent-Backend---Frontend-Feature-Implementer-self-* worktrees; self-ea66f883 has 19 dirty files)
  <home>/DevProjects/project-O/.claude/worktrees/trk-0ee453aa                                                                                                                   b7c0824 [trk-0ee453aa] prunable
  ```
- **`project-B` (4 total, all live, 3 on already-merged branches):**
  ```text
  $ git -C <home>/DevProjects/project-B worktree list
  <home>/DevProjects/project-B                                                             62ccfe6 [main]
  <home>/DevProjects/project-B/.claude/worktrees/project-B-dashboard-categorization-trk-171a9930 e8314b8 [trk-171a9930]
  <home>/DevProjects/project-K/project-B-bulkai-wt                                                                          b5b0f16 [feat/bulk-ai-categorize]
  <home>/DevProjects/project-K/project-B-income-wt                                                                          84546e2 [feat/income-bucket]
  ```
- **`project-P` (3 total, 2 live Codex worktrees with dirty files):**
  ```text
  $ git -C <home>/DevProjects/project-P worktree list
  <home>/DevProjects/project-P                                       a09731b [main]
  <home>/DevProjects/project-P/.codex/worktrees/integrate-wasm-rerun 57fdee3 [codex/integrate-wasm-rerun] (1 dirty)
  <home>/DevProjects/project-P/.codex/worktrees/weasyprint-prototype 02ebfc1 [codex/weasyprint-prototype] (7 dirty)
  ```
- **`project-T` (2 total, 1 live `/private/tmp` worktree with 11 dirty files):**
  ```text
  $ git -C <home>/DevProjects/project-T worktree list
  <home>/DevProjects/project-T  90b0408 [feat/account-monitoring]
  /private/tmp/project-T-amazon-orders 58bed4a [feat/amazon-orders]
  ```
- **`project-J` (2 total, 1 prunable Claude worktree with 29 unmerged commits on `trk-0ba10834`):**
  ```text
  $ git -C <home>/DevProjects/project-J worktree list
  <home>/DevProjects/project-J                                                          c3e6999 [master]
  <home>/DevProjects/project-J/.claude/worktrees/multi-tenant-saas-landing-trk-0ba10834 d4691ed [trk-0ba10834] prunable
  ```

---

## 3. Work Items vs. Branch Names (Last 100 Commit Subjects on Current Branch)

Command per project: `git -C <path> log -n 100 --format=%s`, scanned for `\b(?:feat|bug|spk|chore)-[0-9a-f]{8}\b`.

**Headline finding:** Across all 21 git projects, **0 of 21 current branch names match any work item ID** in their last 100 commit subjects. Five main checkouts sit on non-default branches. Four of those five carry multiple unrelated work items.

| Project | Current Branch | Sampled Commits | Distinct Item IDs (last 100) | Distinct Item IDs in `<def>..HEAD` | Branch Name Matches Any ID? |
|---|---|---:|---:|---:|---|
| `project-M` | `master` (default=`main`) | 100 | **48** | **146** | No |
| `project-O` | `feat/market-context-layer` | 100 | 44 | 0 (1 commit ahead) | No |
| `project-G` | `main` | 100 | 41 | — | No (default branch) |
| `project-V` | `main` | 75 | 39 | — | No (default branch) |
| `project-P` | `main` | 100 | 36 | — | No (default branch) |
| `project-F` | `main` | 100 | 36 | — | No (default branch) |
| `project-J` | `master` | 100 | 34 | — | No (default branch) |
| `project-I` | `main` | 100 | 32 | — | No (default branch) |
| `project-H` | `feat/grabb-smith-figure-modules` | 100 | **25** | **15** | No |
| `project-Q` | `main` | 100 | 25 | — | No (default branch) |
| `project-S` | `master` | 77 | 22 | — | No (default branch) |
| `project-R` | `main` | 100 | 21 | — | No (default branch) |
| `project-B` | `main` | 100 | 17 | — | No (default branch) |
| `project-T` | `feat/account-monitoring` | 100 | **10** | **10** | No |
| `project-N` | `master` | 100 | 7 | — | No (default branch) |
| `project-E` | `main` | 8 | 3 | — | No (default branch) |
| `project-L` | `main` | 30 | 3 | — | No (default branch) |
| `project-C` | `codex/integrate-chart-storytelling-guides` | 9 | **2** | **2** | No |
| `project-D` | `main` | 3 | 2 | — | No (default branch) |
| `project-A` | `main` | 15 | 1 | — | No (default branch) |
| `project-U` | `main` | 46 | 0 | — | No (default branch) |

### Explicit cases: branches carrying multiple unrelated work items

#### A. Main checkouts currently parked on a non-default branch

1. **`project-H` — `feat/grabb-smith-figure-modules` (46 commits ahead of `main`, 15 distinct items in `main..HEAD`, 25 in last 100 commits):**
   - The branch name refers to one figure-module task. Yet `git -C <home>/DevProjects/project-H log main..HEAD` carries unrelated infrastructure, storage, TTS, and knowledge-graph features:
     - `feat-376f3591`: "Move per-user study state from Supabase Postgres to SQLite on a Fly volume"
     - `feat-34633961`: "chore: reclaim disk space (cache purge + audio offload to Drive)"
     - `feat-51cea239`, `feat-a87151cf`, `feat-c918eb84`: OpenAI TTS generation stage, topic-agnostic TTS core, import hygiene
     - `feat-2e31abb2`, `feat-30abb6b0`, `feat-43f1b3b4`, `feat-44acffa6`, `feat-49883132`, `feat-63799f3d`: Case-led restructure and knowledge-component graph
     - `feat-7baabb2e`: "Gracilis FFMT presentation study module"
     - `feat-bc0258ba`: "Deploy 173-card figure+table decks to prod"
     - `feat-218dc39a`, `bug-d586a033`: Pipeline validation run and cross-track carry-forward bug

2. **`project-T` — `feat/account-monitoring` (100 commits ahead of `main`, 10 distinct items in `main..HEAD`, active 2026-11-28):**
   - Mixes **two separate plans** on one feature branch:
     - 7 items from `plan-c275cb89` (account monitoring): `feat-52acc98f`, `feat-a8f9c693`, `feat-86a1b2ad`, `feat-8ab5792b`, `feat-86834008`, `feat-61d236c1`, `feat-a6f27df6`.
     - 3 unrelated items from `plan-46fd084a` (Amazon orders and profile backup): `feat-b2d27849` (browser session reuse), `feat-f5005ac3` (profile backup/restore), `spk-7782a230` (DuckDB encrypted backups).
   - Earlier, `plan-c275cb89` also promoted slice 1 (`feat-52acc98f`) onto `feat/agent-capability-v2`. Evidence from `git -C <home>/DevProjects/project-T branch -vv`: `feat/agent-capability-v2 3d879d6 plan(plan-c275cb89): promote slice-1 → feat-52acc98f`.

3. **`project-M` — `master` vs. `origin/HEAD -> origin/main` (480 commits ahead of `main`, 146 distinct items in `main..master`, 48 in last 100 commits):**
   - `origin/main` stopped on 2026-04-03 (`0550b54`). All later work landed on `master` (309 commits ahead of `origin/master`). Those 146 items span project-V dashboards, interview prep, BERTopic semantic routing, Ruff lint fixes, portfolio layout, and Codex hook bugs.

4. **`project-C` — `codex/integrate-chart-storytelling-guides` (6 commits ahead of `main`, 2 distinct items in `main..HEAD`, active 2026-11-29):**
   - Created 2026-11-24 for `feat-c513ecc1` ("Integrate primitive drawing with storytelling guides"). On 2026-11-28/29, `bug-5761e3f8` ("rollout.py labels cross taller stems and headline is hard-coded") landed on the same branch (`37f0db3`, `9cbb7a6`).

#### B. Unmerged non-current branches carrying multiple or mismatched items

| Project | Unmerged Branch | Commits Ahead | Distinct Items | Evidence / Mismatch |
|---|---|---:|---:|---|
| `project-M` | `elicitation-gate-backup-20260704` | 412 | 50 | Backup branch with 50 items (project-V, BERTopic, redaction) |
| `project-H` | `backup/local-main-pre-reset` | 134 | 24 | Backup branch with 24 items |
| `project-H` | `trk-5afd89fb-history-backup` | 146 | 21 | Backup branch with 21 items |
| `project-M` | `trk-6e10c73c` | 72 | 16 | Track branch with 16 items, never merged |
| `project-J` | `trk-0ba10834` | 29 | 11 | Prunable worktree branch with 11 items (Vite migration, JWT, magic-link, Playwright E2E) |
| `project-P` | `codex/integrate-wasm-rerun` | 4 | 3 | Active `.codex` worktree with `feat-96046476`, `bug-2bd0c746`, `bug-f4524048` |
| `project-T` | `feat/amazon-orders` | 15 | 2 | `/private/tmp/project-T-amazon-orders` worktree carries Plaid monitoring `feat-52acc98f` + backup spike `spk-7782a230` |
| `project-P` | `codex/fix-live-material-exports` | 2 | 2 | `bug-4991e44d` + `bug-b24bb5ee` |
| `project-P` | `codex/review-desk` | 2 | 2 | `feat-59cb445b` + `bug-9407a1db` |
| `project-F` | `feat-1c9f7786` | 7 | 2 | Named for `feat-1c9f7786`, carries `bug-70fd5c74` and `bug-bafeb8a4` instead |

---

## 4. `wipnote snapshot --summary` and Stale In-Progress Items (>14 Days)

Command: `wipnote --project-dir <path> snapshot --summary`. We computed stale age (>14 days before 2026-11-29, i.e., before 2026-11-15) read-only from each `data-status="in-progress"` HTML file's `data-updated` attribute. Where `data-created` gives a different count, we note it in parentheses.

| Project | Store Used | Total Items | In Progress (WIP) | WIP Breakdown (feat/bug/spk/trk) | WIP >14 Days (`data-updated`) | Oldest / Newest WIP `data-updated` |
|---|---|---:|---:|---|---:|---|
| `project-P` | in-repo | 349 | **49** | 39 / 6 / 1 / 3 | **49** | 2026-06-13 / 2026-07-18 |
| `project-R` | shadow | 392 | **29** | 12 / 13 / 4 / 0 | **22** | 2026-07-16 / 2026-11-29 |
| `project-H` | in-repo | 266 | **27** | 14 / 9 / 1 / 3 | **27** | 2026-05-28 / 2026-08-07 |
| `project-G` | in-repo | 187 | **26** | 22 / 4 / 0 / 0 | **26** | 2026-05-24 / 2026-06-26 |
| `project-V` | in-repo | 37 | **23** | 23 / 0 / 0 / 0 | **23** | 2026-07-29 / 2026-11-10 |
| `project-F` | in-repo | 367 | **18** | 10 / 5 / 3 / 0 | **18** | 2026-06-19 / 2026-07-16 |
| `project-T` | in-repo | 229 | **16** | 14 / 1 / 0 / 1 | **12** (13 by created) | 2026-08-06 / 2026-11-29 |
| `project-J` | in-repo | 42 | **14** | 12 / 0 / 1 / 1 | **14** | 2026-05-20 / 2026-08-07 |
| `project-B` | in-repo | 28 | **5** | 4 / 0 / 0 / 1 | **5** | 2026-06-08 / 2026-06-08 |
| `project-Q` | in-repo | 64 | **4** | 2 / 2 / 0 / 0 | **4** | 2026-07-14 / 2026-07-14 |
| `project-S` | in-repo | 23 | **3** | 3 / 0 / 0 / 0 | **3** | 2026-06-30 / 2026-08-04 |
| `project-N` | in-repo | 9 | **2** | 2 / 0 / 0 / 0 | **1** (2 by created) | 2026-06-02 / 2026-11-28 |
| `project-O` | in-repo | 139 | **2** | 1 / 1 / 0 / 0 | **2** | 2026-07-14 / 2026-07-15 |
| `project-I` | in-repo | 222 | **1** | 0 / 0 / 1 / 0 | **1** | 2026-07-30 / 2026-07-30 |
| `project-M` | **in-repo (shadows app store)** | **0** *(143 in shadow)* | **0** *(21 in shadow)* | 0 *(shadow: 21 >14d)* | **0** *(21 in shadow)* | *(shadow: 2026-05-22 / 2026-07-29)* |
| `project-C` | shadow | 9 | 0 | — | 0 | — |
| `project-A` | in-repo | 3 | 0 | — | 0 | — |
| `project-D` | in-repo | 2 | 0 | — | 0 | — |
| `project-E` | in-repo | 3 | 0 | — | 0 | — |
| `project-U` | in-repo | 2 | 0 | — | 0 | — |
| `project-L` | in-repo | 2 | 0 | — | 0 | — |
| *(non-git)* `<home>/DevProjects` | in-repo | 10 | **4** | 4 / 0 / 0 / 0 | **4** | 2026-06-03 / 2026-07-20 |
| *(non-git)* `<home>` | shadow | 1 | **1** | 1 / 0 / 0 / 0 | **1** | 2026-11-01 / 2026-11-01 |

**Split-brain store finding (`project-M`):** Commit `8e5144e` on 2026-11-25 moved 143 items (21 in progress, all >14 days old) to `~/.wipnote/projects/-<home>-DevProjects-project-M/.wipnote`. On 2026-11-28, wipnote created a fresh runtime directory at `<home>/DevProjects/project-M/.wipnote` (ignored by `.git/info/exclude:8:/.wipnote/`). Because an in-repo `.wipnote/` wins over the app store, `wipnote --project-dir <home>/DevProjects/project-M snapshot --summary` prints `Total: 0 items` plus a `commit-queue` ignore warning.

**Total stale WIP across other projects:** Active stores hold 224 in-progress items, and **212 (94.6%)** sit stale past 14 days. Counting `project-M`'s shadowed store adds 21 more, bringing the total to **233 stale WIP items**.

---

## 5. Drift Ranking (One Score per Project)

**Drift Score formula** (higher = worse work-to-branch drift):
- Main checkout on non-default branch: `+20`, plus `min(2 × distinct_items_in_default..HEAD, 40)`, plus `+10` if `>=10` commits ahead (else `+3` if `>=1`)
- Unmerged non-current local branches: `+3` each
- Merged uncleaned local branches (excl. default): `+0.5` each (rounded)
- Extra worktrees (`worktree_count - 1`): `+3` each
- Stale WIP (>14 days, using shadowed 21 for `project-M`): `+1` each
- Uncommitted files: `+10` if `>=100`, `+5` if `20–99`, `+2` if `1–19`
- Direct-to-default dumping (`current == default`, `local_branches == 1`, `>=10` items in last 100 commits): `+5`
- Split-brain store shadowing real items (`project-M`): `+10`

| Rank | Project | Drift Score | Primary Drift Drivers |
|---:|---|---:|---|
| 1 | `project-P` | **134** | 79 local branches (66 merged, 12 unmerged incl. multi-item `codex/*`), 3 worktrees, 461 dirty files, 49 stale WIP (>14d), 575 ahead of `origin/main` |
| 2 | `project-M` | **120** | Main checkout on `master` (**480 ahead of `origin/main`**, 146 items), 3 other unmerged branches, 496 dirty files, split-brain store hiding 21 stale WIP |
| 3 | `project-H` | **112** | Main checkout stuck on `feat/grabb-smith-figure-modules` (**46 ahead**, 15 unrelated items), 6 other unmerged branches, 5 merged uncleaned, 57 dirty, 27 stale WIP |
| 4 | `project-F` | **83** | **14 worktrees** (13 prunable nested Claude agents), 34 branches (30 merged, 3 unmerged), 18 stale WIP |
| 5 | `project-T` | **80** | **Active 2026-11-28:** Main checkout on `feat/account-monitoring` (**100 ahead**, 10 items from 2 plans), cross-contaminated `/private/tmp/project-T-amazon-orders` worktree, 9 merged branches, 47 dirty, 12 stale WIP |
| 6 | `project-O` | **55** | Main checkout on `feat/market-context-layer` (1 ahead of local, 135 ahead of `origin/main`), **8 worktrees** (6 live Antigravity subagents, 1 prunable), 7 merged branches, 77 dirty, 2 stale WIP |
| 7 | `project-Q` | **40** | **9 worktrees** (5 live Antigravity subagents, 2 dirty, 1 unmerged, plus 3 prunable Claude), 7 merged branches, 61 dirty, 4 stale WIP |
| 8 | `project-G` | **36** | 1,789 dirty files, 26 stale WIP (>14d), 41 items directly on `main` |
| 9 | `project-I` | **34** | 63 local branches (**62 merged**, never cleaned up), 1 stale WIP |
| 10 | `project-V` | **33** | 23 stale WIP (>14d), 39 items dumped straight onto `main` (1 branch), 20 dirty |
| 11 | `project-C` | **29** | **Active 2026-11-29:** Main checkout on `codex/integrate-chart-storytelling-guides` (6 ahead, 2 items incl. unrelated `bug-5761e3f8`), 15 dirty |
| 12 | `project-R` | **29** | **Active 2026-11-29:** 29 WIP (**22 >14d**), 21 items directly on `main` (1 branch) |
| 13 | `project-J` | **25** | Prunable worktree branch `trk-0ba10834` holds 29 unmerged commits / 11 items, 70 dirty, 14 stale WIP |
| 14 | `project-B` | **19** | 4 live worktrees (3 on already-merged branches), 1 unmerged scratch branch, 5 stale WIP |
| 15 | `project-S` | **13** | 78 dirty files, 22 items directly on `master`, 3 stale WIP |
| 16 | `project-N` | **6** | 39 dirty files, 2 WIP (1 >14d) |
| 17 | `project-D` | **5** | 34 dirty files, 0 WIP |
| 18 | `project-A` | **2** | 5 dirty files, 0 WIP |
| 19 | `project-U` | **2** | 5 dirty files, 0 WIP |
| 20 | `project-L` | **2** | 2 dirty files, 0 WIP |
| 21 | `project-E` | **0** | Clean `main`, 0 dirty, 0 WIP |

---

## 6. Three Recurring Patterns Across Projects

1. **Sticky feature and Codex branches turn into dumping grounds for unrelated work.**
   When a session checks out a feature branch in the main repo, later sessions stay on it instead of returning to `main`. `project-H` piled 15 unrelated items (Postgres-to-SQLite migration, TTS, disk cleanup, knowledge graph) onto `feat/grabb-smith-figure-modules`. `project-T` mixed `plan-c275cb89` (monitoring) and `plan-46fd084a` (Amazon orders / backups) onto `feat/account-monitoring`, while its `feat/amazon-orders` worktree also carried Plaid monitoring `feat-52acc98f`. `project-C` added `bug-5761e3f8` onto a 4-day-old `codex/*` branch, and `project-M` put 480 commits (146 items) on `master` while `origin/HEAD` stayed on `main`.

2. **Harnesses create worktrees and local branches but rarely clean them up.**
   Every harness leaves debris behind. Claude Code left 13 nested prunable worktrees in `project-F`, 3 in `project-Q`, 1 in `project-O`, 1 in `project-J`, and 1 live in `project-B`. Antigravity left 11 live `subagent-*` worktrees under `~/.gemini/antigravity-cli/brain/` across `project-O` (6) and `project-Q` (5), 3 of them dirty. Codex left 2 dirty worktrees in `project-P`. Even after merges succeed, local branches stay behind: 66/79 in `project-P`, 62/63 in `project-I`, 30/34 in `project-F`, 9/13 in `project-T`, and 7/9 in `project-O` and `project-Q`.

3. **Abandoned in-progress items detach wipnote state from git reality.**
   Across active stores, **212 of 224 WIP items (94.6%)** sit open past 14 days (oldest from May–June 2026). The worst pileups are `project-P` (49/49), `project-H` (27/27), `project-G` (26/26), `project-V` (23/23), `project-R` (22/29), `project-F` (18/18), `project-J` (14/14), and `project-T` (12/16), plus 21 hidden in `project-M`'s shadowed store. Meanwhile, 10 of 21 repos keep only one local branch and commit everything directly to `main` or `master`.

---

## 7. What We Did Not Check & Method Notes

- **Excluded by scope:** `<home>/DevProjects/wipnote` and its 3 `.claude/worktrees/*` checkouts (assigned to another worker).
- **Paths outside `~/DevProjects` and `~/.wipnote/projects/`:** We did not scan all of `~` for arbitrary `.wipnote` folders beyond `ls ~/.wipnote/projects/` and `find ~/DevProjects`.
- **Commit trailers (`Refs: ...`) vs. subjects:** Section 3 counts work item IDs in commit subjects (`%s`) as requested. Commits that cite IDs only in trailers would raise counts slightly.
- **Remote-only branches and PRs:** We did not fetch remotes or query GitHub PRs. All git checks used local refs only.
- **Patch contents of uncommitted files:** We counted `git status --porcelain` lines only, as requested.
- **Side effect of `wipnote snapshot --summary`:** Running `wipnote --project-dir <path> snapshot --summary` created an untracked `.wipnote/sessions-ledger.html` in several older in-repo-store projects (`project-B`, `project-O`, `project-T`, `project-J`). All uncommitted counts in Section 2 came from `git status --porcelain` **before** running `wipnote snapshot --summary`. We edited or reverted no files in any project.

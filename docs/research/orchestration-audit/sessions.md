# Orchestration audit: session history (spk-0cac5434)

Read-only. I changed no project file, committed nothing, pushed nothing, and sent nothing outside.
Helper scripts are in this worker's scratchpad (`u.py`, `h.py`, `l.py`, `a.py`, `r.py`), run with `uv run python`.

## Coverage

- Wipnote project: 79 session JSONL files at `~/.claude/projects/-Users-shakes-DevProjects-wipnote/` (plus subagent files). Roughly 65 of them are one-shot delegate workers from 2 Nov, 17 Nov and 29 Nov. I read user text from all 79 and read in depth three human-driven sessions: `39e992fc` (22-29 Nov, 39,332 lines), `b8f1586f` (17-19 Nov), `9f779398` (2 Nov).
- Other projects: 365 folders and 409 session files in total. I sampled luladoc (8 top-level sessions + 20 worktree folders), nipesa (9), agent-data-toolkit (1), shakestzd (19) by hook-error and refusal counts and keyword search. I did not read these in depth.
- So: about 90 of 409 sessions looked at by keyword, 3 read in depth, about 6 episodes traced to a line.

## Not checked

- `~/.codex/sessions/`: it exists, but I saw only one 2025 file name and read none.
- `wipnote delegate tree` printed "no delegation runs". I did not look at the MCP session views.
- The other roughly 350 project folders (most are `te-side-*` temp folders).
- Why the run in `39e992fc` line 23554 ran "almost 40 minutes". I have only the user question.
- Whether the 19 Nov "did you delegate the review" got a "no". I have only the question (b8f1586f line 2221).
- Wall-clock cost is mostly unmeasured. Where I give turns or minutes, they come from line numbers and timestamps.

## Episodes

Format: date, project, what, root cause (as far as the transcript shows), cost, evidence. Project is wipnote unless named. `39e9` = session `39e992fc`.

### A. Store writes and work land on whatever branch the main checkout is on

1. 22 Nov. A test run of `wipnote store move` leaked into the repo and left a stray local commit (`bd1bb4e86`). Root cause: the test ran against the real checkout. Cost: about 5 turns to undo. Evidence: 39e9 line 429 and 986 ("I dropped the stray commit ... with a mixed reset").
2. 22 Nov. Seven (in the end ten) `wipnote:` store commits landed on `docs/consistency-and-organization`, a docs branch with no link to that work. Root cause: the store's commit queue commits into the code repo's current branch. Cost: a permanent record on an unrelated branch. Evidence: 39e9 line 1234 ("the queue flush put seven `wipnote:` commits on the docs branch"). Today: `git log main..docs/consistency-and-organization` shows 12 commits, 10 start with `wipnote:` (dated 2026-11-22).
3. 22 Nov. The user asked why doc edits were uncommitted. Root cause: the main checkout was on the docs branch, the code went on `feat/store-move`, so the docs edits sat in the wrong branch's working tree, mixed with the user's own hunks. Cost: about 15 turns of explaining and a stopped command. User line: "why are the doc edits ucommitted?" Evidence: 39e9 lines 1219 and 1234.
4. 26 Nov. A release was blocked because the main checkout was not on `main` and held four edited files. Root cause: same as 2 and 3, the checkout was never returned to main. Cost: a release path replaced by "release from a fresh worktree". Evidence: 39e9 line 17956.
5. 28 Nov. The main checkout was still on the docs branch, 6 days later. The session's shell had been working inside a worktree and the assistant had to name the repo root in each later command. Evidence: 39e9 lines 20814, 25754. Today `git branch --show-current` in the main checkout prints `docs/consistency-and-organization`.
6. 28 Nov. A docs build from a worktree missed the user's uncommitted `docs/index.md` edit in the main checkout. Cost: 3 user turns (rebuild, serve, "serve it"). Evidence: 39e9 lines 28556-28766.

### B. Completion is gated on merge, so work stays open and branches stack

7. 23 Nov. Features stayed open because "wipnote refuses to complete them before their branches merge". Six branches were stacked (`store-move`, `store-id`, `relink-commits`, `oplog`, `ops-sync`, `ops-sync-files`). Root cause: completion needs a merged commit and branches were stacked on each other unpushed. Evidence: 39e9 lines 2517, 2824, 3490, 3983.
8. 27 Nov. `wipnote bug complete bug-e794cbc0` refused: the commit had not reached `main`. Cost: 4 more user turns (push, PR, merge, complete). Evidence: 39e9 line 20053.
9. 29 Nov. `wipnote bug complete bug-9fc6f136` refused, fix not in `origin/main`. Root cause: same. The assistant created a CI bug instead. Evidence: 39e9 lines 38303, 38323.

### C. Installed binary follows the last branch built

10. 17 Nov. A worker ran `wipnote build` from its branch, which replaced the installed `wipnote` with a branch build. Evidence: b8f1586f line 1942.
11. 22-24 Nov. Nearly every status line says "The installed binary is a dev build of `feat/...`" (store-move, store-id, relink-commits, oplog, ops-sync, ops-sync-files). Then a hand-made `integration/local-build` merged five branches to give one binary (user: "combine the branches and install a build"). Root cause: `wipnote build` installs from the current branch with no guard, and features are not merged to main. Cost: about 9 build-install turns plus backups. Evidence: 39e9 lines 1234, 2517, 3626, 7995, 8458.

### D. Delegated workers stall on Claude Code's trust prompt

12. 24 Nov 13:27. A delegated worker sat on the trust prompt for the store folder. Root cause: `wipnote claude` passes `--add-dir=<app store>` (`cmd/wipnote/claude.go:381`) and `~/.claude.json` does not list it. The answer holds for one session only. Evidence: 39e9 lines 4370, 4473.
13. 24 Nov 18:39. The same stall again. User line: "this happened again". The fix was on an unpushed branch (`fix/store-trust`). Evidence: 39e9 lines 7970, 7989.
14. 25-26 Nov. The fix needed three adversarial reviews, a nested-folder guard and seven findings before PR 394 shipped (about 2 days, about 25 user turns). Evidence: 39e9 lines 13245, 15329-17711.

### E. Hooks that blocked legitimate work

15. Bare `cd` hook ("Bare `cd` changes the working directory permanently"). Wipnote project: 86 transcript files contain it. luladoc: 18 files, 83 hits in one session (`8209ab0b`). Nipesa: 12 hits in `8b382f85`. In this session: 11 hits. Cost: one wasted call each, so about 200+ turns in total. Evidence: `rg -l -F 'hook error: Bare `cd`'` counts.
16. `.wipnote/ is managed by wipnote CLI` hook: 16 hits in 39e9 (first at line 328), 7 files in wipnote, 1 in luladoc, 1 in nipesa. On 24 Nov (39e9 line 10566) it blocked copying a plan file out. The assistant then submitted its scratch copy via `wipnote plan rewrite-yaml`, which "replaces the whole file" and wiped the critique, approvals and slice promotion. Cost: about 4 user turns to restore. User line: "restore the critique, the approvals and the slice 1 promotion".
17. "An active work item is required before writing" hook: 7 hits in `9f779398`, 2 in 39e9 (line 16285, 26 Nov), 3 in agent-data-toolkit. Cost: 1-2 turns each (start the item, retry). b8f1586f line 2670: the item had to be started again from the worktree before an edit would pass.
18. "Inside Herdr, coding work goes to a lean ..." hook blocked the native Agent tool (9f779398 line ~17277, luladoc `7f9c58f8` 6 hits, nipesa 1). This one is arguably working as designed; it is listed because it denies the orchestrator's own shortcut.
19. agent-data-toolkit, 29 Nov: a worker's `REPORT.md` write was refused by the harness ("Subagents should return findings as text"). Evidence: agent-data-toolkit `27f43154` line 1120.

### F. Orchestrator skipped delegation

20. 24 Nov 18:38. The assistant committed `ec0231477` with no review. User line: "did you delegate the adversarial review?" Answer: "No." Cost: review started late; the review then found the sandbox fix "widens permissions". Evidence: 39e9 lines 7912, 7933, 8062.
21. 24 Nov 13:52. User had to ask for the review to go to Antigravity and for Antigravity to be added as a harness. Evidence: 39e9 lines 4942, 5048.
22. 19 Nov. User asked "did you delegate the review". Answer not read. Evidence: b8f1586f line 2221.

### G. Worktrees left behind, shell inside them

23. 17 Nov. Two merged worker worktrees could not be removed because the orchestrator's shell sat inside one. Evidence: b8f1586f line 1984. They were gone by 19 Nov (line 2212).
24. 27-28 Nov. The user had to ask for worktree removal in seven separate messages naming 11 worktrees (`release-097`, `ledger-lang`, `release-0971`, `runs-pane`, `web-research`, `release-main`, `biome-sweep`, `orchestra-guard`, `store-trust`, `agy-parser`, `main-build`). Evidence: 39e9 lines 18829, 20317, 20786, 23957, 24213, 24432, 33056. Today `git worktree list` shows 5 worktrees, with 4 under `.claude/worktrees/` (`commit-links`, `deploy-rules`, `local-build`, `store-move-pr`).
25. Branch count: `git branch | wc -l` prints 85 local branches.

### H. Delegated run writes into the wrong store

26. 29 Nov 04:30-04:36. A delegated `agy -p` run from a herdr pane left a modified `.wipnote/delegations-ledger.html` in the `agy-filetools` worktree and a ledger row that stayed `running` after its process was killed. Root cause not established; the assistant asked which store receives the ledger row. Evidence: 39e9 lines 33585, 33740.

### I. Many items in progress

27. 17 Nov: `wipnote status` in a worktree showed 39 features, 5 bugs and 7 spikes active (51). Today the store shows 19, 3 and 5 active (27). These are store-wide counts, not one session's. I could not tie them to one session. Evidence: b8f1586f line 2662 and the `wipnote status` output above.
28. 2 Nov: about 60 delegate workers claimed the same item `feat-d6db84fc` (benchmark runs) and two more claimed `bug-1385b2e0`. A claim-race fix followed (`feat-4310a889`, worker `fix-claim-race`). I did not trace whether claims actually collided.

## Root-cause classes, ranked by estimated cost

Cost is my estimate from turns and elapsed time. The ranking is a judgement, not a measurement.

| Rank | Class | Episodes | Estimated cost |
|---|---|---|---|
| 1 | Store commits and docs work follow the main checkout's current branch; the checkout is never returned to main | 6 (1-6) | The user's core complaint. State stuck for 7+ days, 10 unrelated commits, a blocked release, about 25 turns |
| 2 | Hooks block legitimate calls, mostly bare `cd` | 5 (15-19) | About 250 blocked calls, 1 turn each, plus about 4 turns to repair a wiped plan |
| 3 | Trust prompt stalls delegated workers; the fix took days | 3 (12-14) | 2 stalls, about 25 turns and 2 days to ship |
| 4 | Completion is merge-gated; branches stacked unpushed | 3 (7-9) | About 10 turns, plus items open for days |
| 5 | Installed binary swapped to whichever branch built last | 2 (10-11) | About 9 build-install turns and binary backups |
| 6 | Worktrees left behind or removed by hand | 3 (23-25) | 11 removal requests, about 11 turns |
| 7 | Orchestrator skips delegation | 3 (20-22) | About 6 turns, one unreviewed commit |
| 8 | Delegate run writes into the wrong store | 1 (26) | About 5 turns, unresolved |
| 9 | Many items in progress, shared claims | 2 (27-28) | Not measurable here |

Total: 28 episodes in 9 classes. Classes 1, 4, 5 and 6 share one cause: the main checkout, store and installed binary are all tied to the current branch of one folder.

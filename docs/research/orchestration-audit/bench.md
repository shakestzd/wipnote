# Coding benchmarks for delegation choices — findings (spk-a2f953fd)

Worker: orch-bench (dlg-fd86115e5259). Written 2026-11-29. Read-only: no project file was changed, nothing was committed.
All pages were fetched with `wipnote web fetch` on 2026-11-29 between 22:09 and 22:20 UTC. The copies are in `~/.wipnote/web`.
"Dated" below means the date the source itself shows. "No date" means the page shows none.

## Summary

- The best public sources for picking a worker are the ones that run a harness, not a bare model. They also publish cost per task. Three do both: **SWE-rebench**, the **Artificial Analysis Coding Agent Index**, and **Cognition's FrontierCode**. All three are dated 2026.
- **SWE-bench Verified is saturated and stale for this purpose.** Epoch's own runs top out near 83% (Claude Opus 4.7, run 2026-04-20). Its newest model is from 2026-06. Since 2025-11-18 it takes submissions only from academic teams.
- Several famous boards are dead or frozen: Aider polyglot (last updated 2025-11-20), SWE-Lancer (repo archived 2025-07-18), METR time horizons (no longer updated as of 2026-09-08), LiveBench (Epoch's mirror stops at 2025-11).
- **The single best machine-readable feed is Epoch AI's benchmark ZIP.** It holds one CSV per benchmark (CC BY 4.0, updated 2026-11-29). It covers FrontierCode, FrontierSWE, DeepSWE, CursorBench, WebDev Arena, Terminal-Bench, METR, SWE-bench Verified, Aider and LiveBench, with harness, effort and cost columns where the source has them.
- **No public benchmark tests Antigravity or Gemini CLI.** Claude Code and Codex appear as harnesses on SWE-rebench, AA Coding Agent, FrontierCode and Terminal-Bench.
- Locally, the delegations ledger records harness, model, profile, effort, start and end times, end reason and token columns for every run. It records **no result verdict, no gate result and no review verdict**. Cost exists only in run folders that survive the sweep: 28 of the 181 runs have a folder and 6 have `status.json`.

## Part 1 — the benchmarks

Legend for "Scores": **M** = a model in a fixed minimal scaffold. **H** = a model inside a named product harness. **S** = any system (vendor-chosen scaffold).

| Benchmark | Who runs it | What / task type | Scores | Update cadence (as seen) | Known problems | Cost / time published | Machine-readable feed, licence |
|---|---|---|---|---|---|---|---|
| SWE-bench (Full 2294, Lite 300, Verified 500) | SWE-bench team (Princeton/Stanford) | Fix real GitHub issues in Python repos; graded by hidden tests | S on the full board; M on "Bash Only" (mini-SWE-agent) | Rolling submissions. Since 2025-11-18, Verified and Multilingual accept academic submissions only | Public since 2023, so contamination risk. Saturated (top ~80%+). Results mix scaffolds. mini-SWE-agent v1 and v2 are not comparable | Yes on the site: "Resolved vs cost", step-limit charts | `github.com/SWE-bench/experiments` holds entries (`metadata.yaml`, `results/`) per split. The leaderboard page is drawn by JavaScript; I could not read scores from it. Licence not checked |
| SWE-bench Multimodal (v2, 480) | SWE-bench team | Issues with screenshots or mockups (JS/UI) | S | v2 dated 2026-09-01; open to all submitters | Browser and dependency drift (fixed in v2) | Same site charts | Same experiments repo and HF dataset |
| SWE-bench bash-only | SWE-bench team | Verified tasks, every model in mini-SWE-agent | M | With the model releases they run | It is a model test, not a harness test | Yes | The `swebench.com/bash-only.html` URL returns 404. Bash-only is now a view of Verified |
| SWE-bench Pro (public 731, private 276, held-out 858) | Scale AI | Long-horizon multi-file changes in GPL and private repos | M (mini-swe-agent, 250 turns, uncapped cost) | Page shows no date. Newest entries are Muse Spark 1.1, gpt-5.4 and claude-opus-4-6 | Copyleft sourcing reduces contamination. There are **no Claude 5.x, GPT-6.x or Gemini 4 entries**, so it lags releases | Not on the page | GitHub dataset `scaleapi/SWE-bench_Pro-os`; scores only on the HTML page |
| SWE-bench-Live | Microsoft | Fresh issues each month; Python plus MultiLang plus Windows | S (submitted) | News dated Aug 2026: trajectories required, "Verified" tag | Lite and verified splits frozen. The leaderboard JSON failed to load ("Error loading data") | Not seen | Submissions repo `swe-bench-live/submission`; HF datasets |
| SWE-rebench | Nebius | Fresh GitHub tasks in a time window (shown: 2026-05-15 to 2026-07-01, 111 problems, 65 repos) | M (fixed ReAct scaffold) **and H** (Claude Code, Codex, Junie, Cursor rows) | Roughly monthly. Last news 2026-07-01 | Flags "potential contamination". Window choice changes ranks. Lags the newest releases (Fable 5, Opus 5, Sonnet 5; no 5.x) | **Yes: cost per problem, tokens per problem, cache %** | HF dataset `nebius/SWE-rebench-leaderboard`; licence field not confirmed |
| Multi-SWE-bench (+mini, flash) | ByteDance Seed | Issue resolving in 7 or more languages | S | Repo news stops at 2025-09 | The leaderboard page is drawn by JavaScript (0 words read) | Not seen | GitHub, Apache-2.0; HF datasets |
| SWE-Lancer | OpenAI | Upwork freelance tasks valued in $, plus manager choices | M (OpenAI-run) | Dataset updated 2025-07-17. Repo archived 2025-07-18 | Vendor-run; no public live board | Value in $, not run cost | Moved to `github.com/openai/preparedness` |
| Terminal-Bench (now 4.1, 66 tasks) | Stanford / Laude Institute / Harbor | Hard terminal tasks; all tests must pass | **H** (agent column, e.g. Codex CLI, Claude Code) | Fast: 2.0 (2025-11-07), 2.1, 3.0, 4.0 (2026-08-28), 4.1 (2026-11-09) | Integrity update on 2026-04-19 against cheating and reward hacking. Versions are not comparable | Board has COST and TOKENS columns (JS, unread) | GitHub `harbor-framework/terminal-bench`; Epoch mirrors 2.0 only (newest model 2026-04) |
| Aider polyglot (225 Exercism tasks) | Aider (Paul Gauthier) | Edit code in 6 languages | M through Aider | **Last updated 2025-11-20**; newest row 2025-10-03 | Stale; saturated near 88% | **Yes: total cost, seconds per case** | YAML in the aider repo; Epoch CSV |
| LiveBench (coding category) | LiveBench team | Monthly new questions, judged automatically | M | Unclear: page is drawn by JavaScript. Epoch's copy stops at 2025-11-13 | — | No | GitHub `LiveBench/LiveBench`, HF `livebench`; licence present but not read |
| LiveCodeBench | LCB team (Berkeley et al.) | Contest problems dated after the training cutoff | M | Repo lists releases up to v6 (problems to Apr 2025) | Contest code is not repo work | No | GitHub MIT; HF datasets; leaderboard is JS |
| METR time horizons (TH 1.1) | METR | Software, ML and security tasks scaled by human hours | H-ish (METR picks the scaffold, incl. Claude Code and Codex) | **Not updated as of 2026-09-08**; last model Claude Mythos Preview (2026-05-08) | Measurements above 16 h are unreliable; coverage incomplete | No time per task given | Raw YAML `metr.org/assets/benchmark_results_1_1.yaml`, CC BY 4.0 |
| AA Intelligence Index v5.0.2 | Artificial Analysis | 9 evals; Coding is 25% (FrontierCode-AA 15%, Terminal-Bench 4.1) | M (AA's own Stirrup and mini-swe-agent harnesses) | Continuous. v5.0.2 is from November 2026 | A composite: one number hides per-task strengths. Weights change between versions | **Yes: cost per task, time per task, tokens** | REST API `artificialanalysis.ai/api/v2` (free tier: models list and headline indexes, 100 requests/day, attribution required). MCP server available |
| **AA Coding Agent Index v2.1** | Artificial Analysis | FrontierCode-AA 2.0 + Terminal-Bench 4.1 + SWE-Atlas-QnA-AA, equal weight | **H**: harness comparisons incl. Claude Code, Codex, GitHub Copilot, OpenCode, Devin CLI and others (no Antigravity) | Continuous | Pay-per-token cost, not subscription cost. Reports safety refusals and reward hacking | **Yes: cost, wall time, tokens, turns** | API endpoint `get/language/agents/coding` (tier not confirmed). Chart values are JS; I read only headline text |
| FrontierCode 2.0 (132 private tasks) | Cognition; AA runs its own copy | Would a maintainer merge the change? Tests plus rubric | **H** (claude-code, codex, devin-cli) | 2026 | Private, which limits contamination; rubric judged by an LLM | Not in Epoch's CSV | Epoch `frontiercode_external.csv` |
| FrontierSWE | frontierswe.com | Long tasks: implementation, performance, research | One harness ("proximus") | Newest row released 2026-11-18 | Very expensive runs ($20 to $1,030 per task) | **Yes: cost and duration** | Epoch CSV |
| DeepSWE | Datacurve | SWE tasks | M (mini-swe-agent) | Newest row 2026-09 | — | **Cost and agent steps** | Epoch CSV |
| CursorBench | Cursor | Cursor's own task set | Vendor harness | Newest row 2026-11-18 | **Vendor self-reported**; Cursor sells the harness | **Cost per task, tokens, steps** | Epoch CSV |
| LMArena WebDev | LMArena (arena.ai) | Human votes on generated web apps | M | Continuous | Taste and vote-based; style bias | No | `lmarena.ai` answered 403. Epoch mirrors it (`webdev_arena_external.csv`, no "last updated" value) |
| OpenRouter rankings | OpenRouter | Tokens used per week, not quality | n/a | Weekly | Popularity, cheapness and free tiers dominate | n/a | `openrouter.ai/rankings` and `llms.txt` (markdown twin). Benchmarks API `GET /api/v1/benchmarks` needs a key. No coding benchmark among its 18 |
| Epoch ECI and hub | Epoch AI | Aggregates internal and external runs | Mixed | Updated 2026-11-29 | External rows keep their original licences | Where the source has them | **ZIP of CSVs `epoch.ai/data/benchmark_data.zip`, CC BY 4.0**; Python client `epochai` |

Newer and wide-use benchmarks found in late 2026: FrontierCode 2.0, FrontierSWE, DeepSWE, CursorBench, MirrorCode (Epoch), Terminal-Bench 4.1, SWE-Atlas-QnA (Scale), Harbor-Index (2026-06-29), ProgramBench (SWE-bench team, 2026-05) and CodeClash.

**Which benchmarks test the harness:** SWE-rebench (Claude Code 60.4% at $3.39 per problem; Codex 58.0% at $1.59), the AA Coding Agent Index "Harness Comparisons" (same model across Codex, Claude Code and others), FrontierCode (harness column), Terminal-Bench (agent column; Epoch rows show Codex CLI) and METR (scaffold chosen per model). **None covers Antigravity or Gemini CLI.** Gemini models appear only in other harnesses (devin-cli, mini-swe-agent, proximus).

## Part 2 — current standings (models these harnesses can run)

Source keys: AA = artificialanalysis.ai model or eval page, read 2026-11-29. EP = Epoch ZIP updated 2026-11-29 (date = model release). RB = SWE-rebench window 2026-05-15 to 2026-07-01. AA II = Intelligence Index v5.0.2 at the stated effort.

### Claude
| Model | Scores |
|---|---|
| Fable 5.2 (rel. Nov 2026) | AA II **65** (max), #1 of 95; $26.54 and 40.6 min per II task; $8/$40 per M tokens. FrontierCode-AA **49.1%** (high, top). FrontierSWE 0.699 (max, top, $168.78/task). CursorBench 0.613 (max, $48.11/task); 0.565 (high, $10.51). Epoch ECI record (2026-11-09). RB: no 5.2 row (Fable 5 [high] 64.5%, $4.40). WebDev: no 5.2 row. METR: none |
| Opus 5.5 (rel. 2026-09-22) | AA II 59 (max), $10.04 and 24.7 min per task; $4/$20. FrontierCode (Cognition, claude-code, medium) **0.546, top in that CSV**. FrontierSWE 0.623 ($98.87). CursorBench 0.581 (max, $11.88). WebDev Arena **1820, top**. MirrorCode 0.956. RB: none (Opus 5 [high] 63.4%, $3.47) |
| Sonnet 5.5 (rel. 2026-09-28) | AA II 55 (max), $10.02 and 30.9 min; $2/$10. FrontierCode 0.521 (xhigh). FrontierSWE 0.619 ($110.45). WebDev 1786 (xhigh). MirrorCode **0.978, top**. RB: none (Sonnet 5 [high] 56.8%, $1.43) |
| Haiku 5.5 (rel. 2026-10-07) | AA II 37 (max), $0.41 and 15.2 min; $0.10/$0.50. FrontierCode 0.464 (max). FrontierSWE 0.438 ($20.55). MirrorCode 0.789. RB, WebDev, METR: none |

### OpenAI (Codex)
| Model | Scores |
|---|---|
| GPT-6.2 Astra (rel. Nov 2026) | AA II 62 (max), $4.00 and 17.0 min; $8/$40. Terminal-Bench 4.1 66.2% (xhigh). FrontierCode-AA 49.0% (xhigh). MirrorCode 0.678 |
| GPT-6 Astra (rel. 2026-09-03) | FrontierCode (codex) 0.533. DeepSWE **0.741** (xhigh, top, $4.43). FrontierSWE 0.655 (**$1,029.65/task**). WebDev 1800 |
| GPT-6.2 Sol (rel. Nov 2026) | AA II 57 (max), **$1.01** and 10.8 min |
| GPT-6.1 Sol | FrontierCode (codex, medium) 0.502. WebDev 1759 |
| GPT-6.1 Terra (rel. Oct 2026) | AA II 51 (max), $0.96. MirrorCode 0.767. (Local `~/.codex/config.toml` sets `gpt-6.1-terra`, effort high) |
| GPT-6 Luna | AA II 28 (max), $0.15 per task. OpenRouter #5 by tokens (7.4T/week) |
| GPT-5.6 Sol | RB 62.3% (medium, **$0.85**). Codex agent 58.0% ($1.59). Two local ledger runs used it |

### Google (Gemini, for Antigravity)
| Model | Scores |
|---|---|
| Gemini 4 Neon (rel. 2026-11-18) | AA II 62 (xhigh), $6.44 and 25.1 min. CursorBench **0.654, top** (xhigh, $10.67). FrontierSWE 0.624 ($96.13) |
| Gemini 4 Carbon (rel. Oct–Nov 2026) | AA II 60 (high), $7.76. Terminal-Bench 4.1 66.2% (high). CursorBench 0.615 |
| Gemini 4 Hydrogen (rel. Nov 2026) | AA II 54 (xhigh), $3.16. CursorBench 0.614 |
| Gemini 4 Argon (rel. Sep–Oct 2026) | AA II 51 (high), $7.06. FrontierCode (devin-cli) 0.476. WebDev 1680 |
| any Gemini | SWE-rebench: no current-window row (Gemini 3.5 Flash and 3.1 Pro show N/A). Pro board tops out at gemini-3.1-pro. METR tops out at Gemini 3.1 Pro (2026-04-15) |

Not runnable by these harnesses but leading: Kimi K3.1 Pro tops Terminal-Bench 4.1 at 68.2% (AA). Muse Spark 1.1 tops SWE-bench Pro at 61.5%.
Not found anywhere: METR rows for any Claude 5.x, GPT-6.x or Gemini 4 model; SWE-bench Verified (Epoch-run) rows for any of them.

## Part 3 — the local side

**How wipnote picks a worker today:** the caller picks by hand. Built-in profiles live in `internal/delegate/session/profile.go:40` on origin/main:
`simple` = haiku/low, `standard` = sonnet/medium (the default), `deep` = opus/high plus project rules, `review` = sonnet/medium read-only, `full` = no lean flags.
Users can add profiles in `~/.wipnote/config.json` under `delegate.claude.profiles`. `--model` and `--effort` override them. Codex and Antigravity workers take no profile.
Nothing reads benchmark data or past outcomes. The help text says "small work can go to a cheaper one", which is the only guidance.

**What the ledger records** (`.wipnote/delegations-ledger.html`, 181 rows, 2026-11-02 to 2026-11-29). Fields per row:
run-id, mode, harness, name, label, work-item, caller-session, worker-sessions, host, started, ended, exit, end-reason, usage-input, usage-cached, usage-output, usage-reasoning, resumed-from, model, setup (`profile=…;effort=…;tools=…`).
- Mix: 85 sonnet/standard (median wall time 3.6 min), 41 haiku/simple (1.6 min), 10 opus/deep (32.7 min), 7 codex, 3 antigravity, the rest claude-print or full.
- Only **25 of 181** rows have non-zero token usage. **24** have no model. End reasons: stop 136, exit 30, gone 12.
- Wall time for interactive workers runs until `delegate stop`, so it includes idle time. It is not task time.
- Cost: `run.status.json` (`cost_usd`, tokens) is written by the worker status line (`internal/delegate/oneshot/claude_status.go`). Only 6 of 28 surviving run folders have it; `usage` exists in 17. Folders are swept after `keepDays`, so cost history is lost. In `status.json`, `output_tokens` looks like a context-window value (27 output tokens on a $3.02 run). Treat it as suspect.
- `wipnote_cost` (an MCP tool, `cmd/wipnote/mcp_tools.go:111`) groups OTel `cost_usd` by session, model, day or work_item. This could price runs through `worker-sessions`.
- **Missing for a local benchmark:** a result label (accepted, rework, failed), the gate result, the review verdict, a task-kind label, and a diff size. Work items hold `check --gate` results and steps, but no field links them to a run. I did not verify where the gate result is stored.

## Part 4 — design

**(a) Fetch and cache.** Command `wipnote bench refresh [--source epoch,aa,swe-rebench,metr] [--max-age 7d]`. Run it from a daily scheduled job and lazily when `delegate spawn` sees stale data.
- Sources, in order: the Epoch ZIP (one CC BY 4.0 download covering most boards), the SWE-rebench HF dataset (harness rows and cost), and the AA free API (index plus price; needs the user's own key, stored in config, never in the repo).
- Store each fetch as a dated snapshot: `~/.wipnote/bench/snapshots/<source>/<YYYY-MM-DD>.json`, raw copy alongside. Write the normalised table to `~/.wipnote/bench/bench.json`. It is shared across projects, like the web cache, because the data is not project-specific.
- Each row: `{source, benchmark, version, model_id, effort, harness, score, ci, cost_per_task_usd, minutes_per_task, model_release, run_date, fetched_at, licence, url}`.
- Staleness: warn when a snapshot is older than 14 days. Separately, warn when a benchmark's newest model is more than 90 days older than the newest model we can launch (this catches SWE-bench Pro and METR today). `wipnote bench status` lists both.

**(b) Map to launchable settings.** A checked-in alias table `packages/plugin-core/bench-aliases.json` maps each source's model string to `{harness, --model, --effort}`. Example: `claude-opus-5-5_max` → `claude, opus, max`; `gpt-6.2-sol` → `codex, gpt-6.2-sol, xhigh`.
- Unmapped rows are kept but never recommended. `wipnote bench unmapped` lists them so a person adds the alias.
- Treat harness as part of the key. An H-row (Claude Code on SWE-rebench) outranks an M-row for the same model.

**(c) Task traits to a ranked list.** Command `wipnote delegate recommend --work-item <id> [--kind review|fix|research|refactor|ui] [--size s|m|l] [--risk low|high] [--json]`. `spawn --profile auto` uses it and prints the choice.
- Kind picks the benchmark mix:
  - fix-with-test → SWE-rebench and FrontierCode
  - refactor and large → FrontierSWE and the SWE-bench Pro style
  - terminal or ops → Terminal-Bench
  - UI → WebDev Arena and SWE-bench Multimodal
  - review and research → SWE-Atlas-QnA and AA Coding Agent
- Size and risk set a floor: high risk excludes tiers below a cut-off, and small size prefers cheap rows.
- Each output line shows the rank, the harness/model/effort, the expected cost per task, the minutes, the sources and their dates, and a one-line reason. Example: "Sonnet 5.5/high: 0.52 FrontierCode (Cognition, 2026-09) at about 1/4 of Opus cost; local: 12 of 14 accepted". Price is always shown next to the score.

**(d) Blend with local outcomes.** Add `outcome` (accepted, rework or failed, set by `delegate result` or the caller's review), `gate` (pass or fail from `check --gate --work-item`), `kind` and `cost_usd` (from `status.json` or `wipnote_cost` at close) to the ledger row. Do this before the run folder is swept.
- Score each candidate with a Bayesian shrink: start from the public prior (a percentile within the kind's mix), then update with local successes and failures per (harness, model, effort, kind). Local data should dominate once there are about 10 runs.
- Show "n=" so a reader sees how much local evidence there is.

**(e) Honesty.**
- Every recommendation prints its sources' dates and a "public numbers measure other repos with other scaffolds" line.
- Mark vendor-run rows (CursorBench, vendor model cards) and never use them as the only source.
- Never rank on a composite alone. Always show cost per task next to it: FrontierSWE shows GPT-6 Astra at $1,030 per task against $99 for Opus 5.5 at a 0.03 lower score.
- Say "no data" for any harness without a public row, which today means Antigravity everywhere.

**Risks**
- Vendors tune for named benchmarks. Terminal-Bench needed an integrity update; AA reports reward-hack rates. Mitigations: prefer fresh or private sets (SWE-rebench, FrontierCode, SWE-bench Pro private), and down-weight any benchmark a vendor cites in its launch post.
- A single score hides cost and time. Fable 5.2 max costs $26.54 per AA task against $1.01 for GPT-6.2 Sol, for an 8-point gap.
- Effort labels (max, xhigh, high) differ by vendor and source, so a mapping error picks the wrong effort.
- Subscription plans make pay-per-token cost misleading for this user.
- Licences: Epoch CC BY needs attribution; AA requires attribution and has terms; LMArena returned 403.
- Feeds change shape (SWE-bench-Live's loader was failing). The fetcher must fail soft and keep the last good snapshot.
- Local samples are small and biased, because the caller already routes easy work to haiku.
- Privacy: fetches must carry no project or user identifiers, and the AA key stays out of the repo.

## What I did not check
- I could not read scores from JS-drawn boards: swebench.com, tbench.ai, LiveBench, LiveCodeBench, Multi-SWE-bench and the SWE-bench-Live table. LMArena refused with 403. The AA chart values are drawn by script; I used only AA's headline text and the model pages.
- The SWE-rebench HF licence, the LiveBench licence, the SWE-bench experiments licence, and whether AA's coding-agents endpoint is on the free tier.
- The OpenRouter benchmarks API (it needs a key). METR's raw YAML (I fetched the page, not the YAML).
- Which models and efforts Antigravity can launch locally. Codex model availability beyond `~/.codex/config.toml`.
- Where `check --gate` results are stored, and whether a review verdict exists anywhere.
- I ran no web search. The URLs came from known addresses and links between pages, so newer boards may exist that I did not find.
- SWE-rebench lists Fable 5, Opus 5 and Sonnet 5 rows that its news log never announces. I did not resolve that.

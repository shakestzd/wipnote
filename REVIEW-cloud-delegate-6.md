# Sixth review: cloud delegate workers, maintainability commits

Reviewed `fix/cloud-delegate-maint` at `6c4921e32`, 13 commits on `fix/cloud-delegate-review-4` (`67fea816b`).

## Verdict: approve

**Nothing regressed, and every difference I found is intended.** The refactors keep behaviour, with one small exception: a cloud review now makes one more Git call.

**One claim is not fully met (H1).** `CheckMessage` still accepts two rare invisible characters in front of a slash command. The branch is far tighter here than the one before, and only a crafted text contains them, so I do not hold the merge. The fix is small, and I would make it next.

"Old" is `fix/cloud-delegate-review-4`, "new" is this branch. I built both and gave both the same input. All tools were fakes, except where I name the real Claude Code. No cloud session was started.

## Which input gives a different result?

| Input | Old | New | Intended and right? |
|---|---|---|---|
| `answer` text that starts with an invisible character | Typed into the worker | Refused | Yes, but two characters are missed (H1) |
| `answer` text that starts with a byte order mark or a direction mark, then normal words | Typed | Refused | Intended. It can hit a normal text (H2) |
| `spawn --cloud --force-load` | Flag dropped, worker starts | Refused | Yes |
| Cloud review with `--label` or `--force-load` | Flag dropped, review runs | Refused | Yes |
| A cloud call with a flag that is set to off or empty, such as `--queue=false` or `--model ""` | Runs | Refused | Acceptable (H3) |
| Instructions of a cloud review | Write tests, and change nothing | Change nothing | Yes |
| Instructions of a probe | Push work, and change nothing | Return the proof, and change nothing | Yes |
| Start of a cloud review | No check for existing branches | One more `git ls-remote` | Side effect (H4) |
| Refusal texts for `--cloud`, and the help of `wait` and `watch` | | New wording, same facts | Yes |

**Unchanged:** the instructions of a cloud worker and of a follow-up message. The fake tools received the same text from both builds, apart from run ids and commit ids.

## Findings

Nothing blocks the merge.

### Medium

**H1. Two invisible characters still hide a slash command.**

- **Where:** `invisible` in `internal/delegate/cloudgate/cloudgate.go`.
- **Characters:** U+1107F (Brahmi number joiner) and U+16FE4 (Khitan small script filler). Unicode counts both as marks, not as ignorable, so the check lets them through.
- **Reproduced in the gate:** `CheckMessage` returns no error for U+1107F + `/teleport session_01abc` and for U+16FE4 + `/remote-control`.
- **Reproduced in real Claude Code 2.1.358, without a network and with the harmless `/help`:** Claude removes the character and keeps `/help` in the box. A second Enter ran it. A second answer, ` ok`, made the box `/help ok`.
- **How complete:** I typed 2,199 characters in front of `/help`: every combining mark that Unicode 15.1 knows, except the variation selectors U+FE00 to U+FE0F and U+E0100 to U+E01EF, and five blank symbols. Only nine left the command in the box. The gate refuses the other seven.
- **Fix:** also refuse a text whose first visible position holds a combining mark (`unicode.M`). No normal text starts with one. Add both characters to `TestCheckMessage`.

### Low

- **H2. Some normal answers are now refused.** A file saved on Windows can start with U+FEFF, and copied Arabic or Hebrew text can start with U+200F or U+2067. `delegate answer --file` does not remove them. The message says what to do, and nothing is lost. If this annoys someone, strip a leading U+FEFF when the file is read. A few visible Arabic signs, such as U+06DD, are also called invisible.
- **H3. A flag that is switched off is refused too.** A script that always passes `--model "$MODEL"` or `--queue=false` worked with `--cloud` and now fails, with the flag named. This is stricter than "a flag that was dropped", but it is clear and easy to fix in the script.
- **H4. A review asks GitHub once more.** `begin` in `internal/delegate/cloud/cloud.go` now checks for existing branches for a review too. It is one call with a 30-second limit, and a failure now stops the review. The commit message does not mention it.

## 1. Commit by commit

| Commit | Behaviour | Proof |
|---|---|---|
| `1927c2e` refuse an invisible first character | **Changed on purpose** | Section 2 |
| `e6d979a` one pattern for a session's name | Same | The built pattern is character for character the old one |
| `7a92e8b` compare flag tables | Test and comments only | The flag tables did not change |
| `9d86662` launcher flags through the gate | Test only | |
| `8572ab9` one rule for a proof | Same | By reading: same conditions, same order, same messages. An unreadable file still counts as unproved |
| `84f2669` status 125 in one place | Same | The built shell line is byte for byte the old one |
| `edeed16` name repeated values | Same | Patterns, pages, version and branch name compared with the old text. Clone folder and refspec by reading |
| `7720930` rename the two locks | Same | Only names changed. Each call site keeps its lock |
| `f56181f` changelog | Text only | Section 4 |
| `e4724f4` instructions by kind | **Changed on purpose**, and H4 | Section 2 |
| `1136bb9` always name the environment | Same for every command | Both tools got the same words. Only an empty environment would differ, and `readSetup` refuses that |
| `187deda` refuse unused flags | **Changed on purpose** | Section 2 |
| `6c4921e` tie limits to the code | Text only | Help compared between both builds: same numbers, other line breaks |

`e4724f4` also drops the case of a Claude run without a turn number. Such a record would now get turn 2 on a follow-up. No command on the old branch could write one, and no release has the cloud commands.

## 2. The three intended changes

### Refuse every flag that a cloud call does not use (`187deda`)

- **Right:** yes. The list names what is allowed, so a new flag is refused until someone adds it.
- **Tested:** yes, for every flag of `spawn` and `run`.
- **Legitimate use:** a plain cloud start, `--base` with `--brief`, a review, a review with `--no-pane`, and `--project-dir` before or after the command all still work. The check runs only for cloud calls. Local starts are untouched: 22 local calls gave the same result on both builds. Only H3 is stricter than needed.

### Give each kind of run its own instructions (`e4724f4`)

- **Right:** yes. The text for a worker did not change. A review and a probe no longer get opposite orders.
- **Tested:** yes, for a worker, a review and a probe of each tool, and once through the command.
- **Legitimate use:** a follow-up message and its turn number are as before.

### Refuse text that starts with an invisible character (`1927c2e`)

- **Right:** yes, apart from H1.
- **Tested:** yes, with 24 characters in five positions.
- **Everything that changed:** I ran both versions over every Unicode character in front of seven endings. **No text is newly allowed.** 4,207 characters in front of a normal word are newly refused. Most of them are the 4,096 of the block U+E0000 to U+E0FFF, which nobody types.
- **Still accepted:** answers that start with 👍, ❤️, 1️⃣, 🏳️‍🌈, 👨‍👩‍👧, 🇩🇪, ⚠️ or ‼️, and answers in Arabic, Hebrew, Japanese, Korean, Hindi, Thai, Chinese and Russian.
- **Not affected:** only `delegate answer` uses this check. A worker start, `send` and a resume do not.

## 3. The earlier proof, run again

### The gate

I could not get the 219 calls of the fifth review, because they were never committed. I built a new and larger set and ran it through the real program.

| | Old | New |
|---|---|---|
| Calls that try to reach a cloud | 277 | 277 |
| Ungated calls that reached a tool | **0** | **0** |
| Refused by the gate itself | 181 | 181 |

- They cover cloud flags in both spellings, session ids, slash commands, subcommands, unknown flags, containers, queued starts, and wrappers such as `env`, `npx` and `sh -c`.
- Other rules refused the rest before the gate was asked.
- On the old build two calls reached Codex through the checked review route, because it ignored `--force-load` and `--label`. The new build refuses both. A plain review still goes through.
- The repository's own gate tests pass. They try every wipnote flag with every recorded cloud flag.
- **Local calls:** `claude -p`, `--resume`, `--continue`, `codex exec`, `codex review`, `ccx` and `agy` reached their tools. Claude and Antigravity workers got their start line. A Codex worker stopped on both builds, because my setup lacked wipnote's Codex files. The session tests cover it.

### Pending turns

I killed the real program with SIGKILL before and after every file rename and every start of an outside program.

| Flow | Kill points | Result |
|---|---|---|
| Codex start | 92 | All recover |
| Codex `send` | 28 | All recover. No old reply came back as new |
| Claude start | 114 | 111 recover. At 3, a new start is refused until the hold file is removed |
| Claude `send` | 26 | All recover. An unsettled send becomes `unknown` and can be sent again |
| Review | 130 | All recover |

**390 kills.** The three Claude points are the known finding F4 of the fourth review. They fail at the same three points on the old build. In every case `stop`, or `list` for a review, released the slot.

## 4. The changelog commit

- **Why it is here:** `41158ab`, an earlier commit of this feature, deleted the line "Groundwork for delegate workers in a Claude cloud session" from the 0.106.0 notes. Finding 8 of the maintainability review asked to put it back.
- **Correct:** yes. From 0.109.0 down, the file is now identical to `main`. Against `main`, the branch only adds entries under Unreleased.

## 5. New tests, size and ids

Each new test, run against the old production code:

| Test | On old code |
|---|---|
| `TestCheckMessage` (extended) | Fails |
| `TestBrief_FitsTheKindOfRun` | Fails for a probe. Its worker and review parts need the command's text, which moved |
| `TestCloudReview_GetsNoWorkerRules` | Fails, with both opposite orders in the output |
| `TestCloudFlags_RefusesWhatItDoesNotUse` | Fails, also because `--force-load` and `--label` are accepted |
| `TestLimits_AreWhatTheDocsSay` | Fails on the wrong Git limit in the page |
| `TestTables_TakeTheRecordedWords` | Not expected to fail. Fails when I give `--debug` another number of words |
| `TestBootArgv_PassesTheGate` | Passes, as expected. Fails when I add a launcher flag |
| Status 125, now with the real shell line | Fails when I change the number in the line alone |

I added the two flag lists and the version number to the old code, so that the tests compile there.

- **Files over 500 lines:** none among the changed Go files. The largest is `delegate_spawn.go` with 478.
- **Functions over 50 lines:** none. The longest have 48.
- **Files under `.wipnote/`:** none, also against `main`.
- **Work item ids:** none in the added lines or the commit messages.
- **Merge:** no conflict with `main`.

## Build and test output

Linux container, root, Go 1.27.5.

```text
. build exit 0
. vet exit 0
core build exit 0
core vet exit 0
```

`scripts/go-test-streaming.sh ./internal/delegate/... ./internal/gitwatch ./internal/cloudenv/... ./cmd/wipnote`, result lines only:

```text
ok  	github.com/shakestzd/wipnote/internal/delegate/cloudgate	0.069s
ok  	github.com/shakestzd/wipnote/internal/delegate/codex	1.290s
ok  	github.com/shakestzd/wipnote/internal/delegate/detect	0.040s
ok  	github.com/shakestzd/wipnote/internal/delegate/container	0.240s
ok  	github.com/shakestzd/wipnote/internal/delegate/importorch	0.085s
ok  	github.com/shakestzd/wipnote/internal/delegate/herdr	1.948s
ok  	github.com/shakestzd/wipnote/internal/delegate/runstore	0.371s
ok  	github.com/shakestzd/wipnote/internal/delegate/render	2.149s
ok  	github.com/shakestzd/wipnote/internal/delegate/spawnqueue	0.186s
ok  	github.com/shakestzd/wipnote/internal/gitwatch	2.869s
ok  	github.com/shakestzd/wipnote/internal/cloudenv/definition	0.014s
ok  	github.com/shakestzd/wipnote/internal/cloudenv/needs	0.011s
ok  	github.com/shakestzd/wipnote/internal/cloudenv/page	0.018s
--- FAIL: TestSetupScriptPassesShellcheck (0.30s)
FAIL	github.com/shakestzd/wipnote/internal/cloudenv/target	2.624s
ok  	github.com/shakestzd/wipnote/internal/delegate/cloud	24.097s
ok  	github.com/shakestzd/wipnote/internal/delegate/oneshot	28.054s
ok  	github.com/shakestzd/wipnote/internal/delegate/session	61.396s
--- FAIL: TestNoteReadOnlyLock (0.00s)
--- FAIL: TestTaskClaimWarning (0.01s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	132.835s
exit 1
```

- **`TestNoteReadOnlyLock` and `TestTaskClaimWarning`** are the two known failures as root.
- **`TestSetupScriptPassesShellcheck` is a third failure, and not from this branch.** The package fails the same way on the old branch and on `main`. This container has ShellCheck 0.9.0, which reports SC2317 ("unreachable") for functions in the setup script.

## Not checked

- **A real cloud session, a signed-in tool, or a real Herdr.** I typed into Claude with `tmux`.
- **H1 with a real cloud command,** and in Codex or Antigravity.
- **Letters and symbols that Claude might remove.** I scanned marks and five blank symbols, not all of Unicode.
- **Kills in the middle of a file write, during `wait` or `result`, or a power loss.** I ran the full kill set on the new build. On the old build I ran all review points, and 19 points of a Claude start.
- **A kill during a probe.**
- **The two root failures as a normal user,** the race detector, `wipnote check --gate`, macOS, a real dev container and CI.
- **The open findings of earlier reviews** other than F4 and G1.

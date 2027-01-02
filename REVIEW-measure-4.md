# Fourth review: fix/measure-review-3

Reviewed: `88ca861`, four commits on `fix/measure-review-2` (`2161506`). Date: 2027-01-02 UTC.

## Verdict: approve

Nothing blocks the merge. N1, N2, N4 and N5 are fixed. N3 is documented as a limit, and that limit is honest apart from one confusing sentence (P5).

| Point | Result |
|---|---|
| N1. Worktree sessions | Fixed in the report, with `--this-project` and through the real hook |
| N2. Other paths | Fixed: symlink, subfolder, emoji, project that encodes alike. A renamed folder stays as before |
| N3. Wrong clock after the floor | Not fixed, described on the design page. Honest, see P5 |
| N4. `off` is named | Fixed, in text and in JSON |
| N5. Two test gaps | Fixed |
| One rule in the whole program | For the report, `--this-project` and the launcher's picker: yes. **`wipnote ingest` still goes by folder name**, see P4 |
| Cost | Small in normal use. Slow with many live linked worktrees, see P2 |
| A warm prompt | Opens no other transcript, and takes the same time |
| Hygiene, build, tests | Clean, apart from the two known failures |

**Blocks the merge:** nothing.

**Can follow later:** P1 to P6. Start with P1, which can print a wrong sign.

## Can follow later

### P1. Another repository inside the project folder now counts

| Calls | `fix/measure-review-2` | This branch |
|---|---|---|
| Project 200k, then 80k. Nested repository 10k, then 900k | change -60%, right | **change +367%, wrong** |

- The result is the same when the nested repository has its own store.
- The hooks disagree with the rule here. A 260k session in the nested repository wrote no event into the project's store.
- It does not block, because the report names this case below the figure.

**Fix:** `linkedAt` already walks up to the nearest `.git`. If that is a directory below the project root, the session belongs to another repository. Submodules and linked worktrees have a `.git` file, so they would keep counting.

### P2. Each live linked worktree costs a git call

For a `cwd` outside the project, `Owns` asks git when the folder has a `.git` file. That is about 4 ms for each different folder:

| Transcripts in linked worktrees of another repository | `fix/measure-review-2` | This branch |
|---|---|---|
| `wipnote usage`, 100 worktrees | 41 ms | 406 ms |
| `wipnote usage`, 500 worktrees | 102 ms | 2,080 ms |

Removed worktrees do not cost this. Hooks do not use the rule.

**Fix:** remember the answer per repository, or read the main checkout from the `.git` file.

### P3. A project path of over 200 characters never matches

I started Claude Code 2.1.358 in a folder of 244 characters. It cut the name to 200 characters and added `-3k6rrc`. `ProjectFolderName` does not cut, so the report shows no calls. This was so before, for the resume size too. The report does not name it.

A long worktree path in a project with a short path does count.

### P4. `wipnote ingest` still decides by folder name

`DiscoverSessions` in `core/ingest/discover.go` turns the folder name back into a path and compares that, or only the last part of it. I tried it:

| `--project` | Folders it took |
|---|---|
| `/home/u/app` | `/home/u/app`, its worktree, **`/home/u/my-app`, `/srv/other/app`** |
| `/home/u/my-app` | none |
| `/home/u/a😀b` | none |

Without `--project` it looks up the git remote of the path it guessed, which fails in the same way for a name with a dash. `decodeClaudeProjectPath` in `cmd/wipnote/ingest.go` also guesses the path. None of this is new: the diff against `main` does not touch these files.

I found no other place. `usage_cold.go`, `delegate_callerlabel.go` and `firstCall` look up a session by its id, which is right. `claude_resume_size.go` builds a folder name to find one known file, which is right too.

### P5. One sentence about the wrong clock contradicts itself

The page rejects the rule "an event no later than the first call of its session". It says that a right event always comes after that call, and then that the rule "would drop almost every right event". If right events come after the call, a rule that drops events no later than it drops none of them. Probably the opposite rule was meant.

Two smaller points:

- The repair step names `.wipnote/usage/thresholds.jsonl`. For an app-owned store that file is under `~/.wipnote/projects/`.
- Only the page describes this limit. The report shows the date, but not that the date can be wrong.

### P6. Behaviours without a test

I broke 36 behaviours one at a time. Tests caught 30. Not caught:

| Broken on purpose | Effect |
|---|---|
| A symlink in the transcript's `cwd` is not resolved | Real gap, the page promises it |
| A session in a subfolder of an outside worktree | Real gap. It works, I ran it |
| A transcript without a `cwd` counts | Real gap, the page says "never" |
| A subagent whose session transcript is gone | Real gap |
| The picker has no limit of 20 | Real gap, only speed |
| The folder name of the unresolved path is dropped | No effect seen: Claude Code files under the real path |

## 1. N1 and N2 repeated

Built binary, made-up transcripts. "Before" is `fix/measure-review-2`. In every case `--this-project` gave the same figure as the default report.

| Calls of this project | Before | This branch |
|---|---|---|
| Worktree 200k, then 80k | no calls | **-60%** |
| The same, plus checkout 50k, then 60k | +20% | **-44%** |
| Asked from a symlinked path | no calls | **-60%** |
| `--project-dir <link>`, also with a linked parent folder | no calls | **-60%** |
| App-owned store made through a symlink | -60% | -60% |
| App-owned store, session in a worktree | no calls | **-60%** |
| Session started in a subfolder | no calls | **-60%** |
| Another project that encodes alike, 10k then 900k | +367% | **-60%** |
| A sibling `proj-copy` | -60% | -60% |
| Emoji in the path, one or joined ones | no calls | **-60%** |
| Linked worktree outside, its root or a subfolder | no calls | **-60%** |
| The same, asked from that worktree, or with an app-owned store | no calls | **-60%** |
| Linked worktree outside, then removed | left out | left out, and the report says so |
| Worktree inside the project, then removed | no calls | **-60%** |
| Renamed folder, store in the project | no calls before, 80k after | the same |
| Renamed folder, app-owned store | no switch was seen | the same |
| Linked worktree of another repository | not counted | not counted |

The expected result is -60%, or -44% in the second row.

Claude Code 2.1.358 itself gave the folder names that the code expects for both emoji paths, and used the real path when started through a symlink.

**The hook case.** I ran the real `user-prompt` hook with 260k tokens and the real clock, then added one more call and ran `wipnote usage`:

| Session in | Event goes to | Before | This branch |
|---|---|---|---|
| A worktree in the project | the main store | no calls | 260k before, 260k after |
| A linked worktree outside | the main store | no calls | 260k before, 260k after |

On this branch the store and the rule also agreed for a subfolder, a submodule, a submodule in an outside worktree, and a bare repository with worktrees. They disagree only for the nested repository of P1.

## 2. The launcher and resume

I ran the old and the new function on the same 16 folders of transcripts.

| Case | Old | New |
|---|---|---|
| Launched through a symlink | nothing | the session |
| Newest session in a linked worktree outside | the older one in the checkout | the newest, resumed in its own folder |
| 21 newer sessions of a sibling project | nothing | the session |
| 21 newer transcripts without a `cwd` | nothing | the session |
| A broken line before the first `cwd` | nothing | the session |
| The other 11, such as newest first, worktree, subfolder, removed worktree, title | | the same |

- All five changes are improvements. The existing tests changed only in the name of a function.
- The new function opens transcripts of other projects until it finds one of this project. With 500 newer ones that took 40 ms instead of 0.3 ms. With 100 in linked worktrees of another repository it took about 340 ms (P2).
- The picker is off unless `WIPNOTE_LAUNCH_PICKER=1` is set.
- **Resume size:** no change. The two folder name functions give the same name for every valid path.

## 3. Cost

The rule reads the start of each top-level transcript that changed in the window, up to the first `cwd` and at most 8 MB. With `--this-project` it also reads the start of the session transcript for each subagent file.

`wipnote usage` on 500 transcripts, median in ms, 9 runs (5 for the last two rows):

| Transcripts | Before | This branch | `--this-project` before | `--this-project` now |
|---|---|---|---|---|
| None | 23 | 24 | 24 | 24 |
| 30 KB each, a fifth in this project | 90 | 92 | 40 | 44 |
| 30 KB each, all in its worktrees | 91 | 93 | 24 (left them out) | 95 |
| 1 MB each, a fifth in this project | 1,067 | 1,080 | 240 | 252 |
| One line of 1 MB before the first `cwd` | 1,102 | 1,783 | 1,118 | 1,766 |

The last row is a made-up worst case.

The hooks, median of 25 runs in ms, warm session with 40k tokens:

| Fresh sessions | `user-prompt` before | now | `stop` before | now |
|---|---|---|---|---|
| 0 | 30.0 | 30.0 | 35.0 | 35.2 |
| 100 | 30.8 | 30.5 | 37.7 | 36.4 |
| 500 | 31.8 | 30.3 | 36.2 | 36.8 |

`strace` counted the fresh transcripts that one prompt opened. Both branches gave the same counts:

| Prompt | 100 fresh sessions | 500 fresh sessions |
|---|---|---|
| Warm, 40k or 260k tokens | **0** | **0** |
| Cold, nothing saved yet | 100 | 500 |
| The next prompt after that | 0 | 0 |

## 4. N3, N4 and N5

**N3.** The report behaves as the page says:

| Events in the store | Result |
|---|---|
| 2027-01-05, then the real one on 2027-02-10 | not shown, `--days` does not reach back to 2026-12-29 |
| The same with `--days 60` | compares the wrong two weeks, here without calls |
| The wrong line removed | the right date, change -60% |
| A clock that ran ahead, then the real event | the right date: the earlier event wins |

The main reason holds: a store with one wrong first event looks like a store that was quiet for weeks. So the limit is honest. See P5 for the sentence to correct.

**N4.** `off` adds "(the switch is off in this store now)" and `store_off: true` in JSON. `ask` and an unknown value keep the old remark. `auto` has none.

**N5.** Without `CodeRoot` the case "an app-owned store" fails. With the floor one year earlier, or one second later, `TestFirstEventPossible_IsTheReleaseBeforeTheLog` fails.

## 5. The new tests on fix/measure-review-2

I ran the three new test files on the old code. They compile there without changes, so no failure is a missing name.

| Test | On the old code |
|---|---|
| `TestUnitsPerCall_CountsEverySessionOfTheProject` | All 8 cases fail with a wrong figure |
| `TestUnitsPerCall_LeavesEveryOtherProjectOut` | All 4 fail. Three fail only because the worktree session is missing |
| `TestSwitchInAWorktreeIsCountedByTheReport` | Both cases fail, no calls |
| `TestUsageFreshStartReport_CountsTheWorktreesOfTheProject` | Fails |
| `TestUsageFreshStartReport_StoreThatIsOff`, `TestSwitchCost_SaysWhetherTheStoreIsOff` | Fail, no remark and no field |
| `TestLatestClaudeTranscriptSession_ThroughASymlink`, `..._PastManyOfASibling` | Fail, nothing found |
| `TestFirstEventPossible_IsTheReleaseBeforeTheLog` | **Passes.** It fixes a value that was already right |

- The three cases that fail for another reason do test their own subject. Each failed when I broke exactly that part of the new rule.
- `TestNotes_NameEveryExceptionOfThePage` needs a new name, so it cannot compile on the old code. It failed when I removed an exception from the list.

## 6. Hygiene

- No changed file is over 500 lines. The longest is `core/usage/freshstart.go` with 354.
- No function in a changed file is over 50 lines. The longest is `usageCmd` with 49. The longest new one is a test with 48.
- In the whole diff against `main`, five Go files are over 500 lines. These four commits touch none of them.
- The diff against `main` has no file under `.wipnote/`.
- The four commits add no work item id in code, comments or messages. `claude_resume_size.go` has an older one in an unchanged comment.
- `gofmt` has no complaint about the changed files.

## Build and test output

| Command | Root | core |
|---|---|---|
| `go build ./...` | exit 0 | exit 0 |
| `go vet ./...` | exit 0 | exit 0 |

`go test ./...` in core: exit 0, 43 packages `ok`, none failed. Among them:

```
ok  	github.com/shakestzd/wipnote/core/usage	0.624s
ok  	github.com/shakestzd/wipnote/core/workitem	0.839s
ok  	github.com/shakestzd/wipnote/core/worktree	9.991s
```

`scripts/go-test-streaming.sh ./cmd/wipnote` in the root:

```
--- FAIL: TestNoteReadOnlyLock (0.00s)
--- FAIL: TestTaskClaimWarning (0.01s)
FAIL
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	130.491s
exit 1
```

These are the two known failures as root. No other test failed.

## How I ran the reports

The comparison needs 7 days after a switch. So the report runs and their timings used a build whose clock I set to 2027-02-18, for both branches. Nothing else in it differed. The hook runs used the unchanged build and the real clock.

## Not checked

- Real transcripts with real calls. All figures come from made-up data.
- A full `wipnote claude` launch with the picker. I called its function and read the code that uses the result.
- Claude Code moving one session between worktrees, or `git worktree move`.
- macOS and Windows, file systems that ignore upper and lower case, and a slow or cold disk.
- `wipnote check --gate`, the mod tests, and root packages other than `cmd/wipnote`.
- Functions over 50 lines outside the files of these four commits, and the stack below `fix/measure-review-2`.

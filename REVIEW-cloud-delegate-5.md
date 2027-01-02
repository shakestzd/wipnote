# Fifth review: cloud delegate workers

Reviewed `fix/cloud-delegate-review-4` at `67fea816b`, two commits on top of `10884de0d`.

## Verdict: approve

**B1 and B2 are fixed, and nothing regressed. Nothing blocks the merge.**

**F1 is fixed for every spelling the fourth review listed, but it is not fully closed (G1).** An answer that starts with an invisible character still puts a live slash command into the worker's input box. One answer alone does not run it. The next answer, or a person pressing Enter, does.

I do not hold the merge for G1. It needs a deliberately crafted text, nobody types one by accident, and the branch is already much safer than the one before. Fix it next, because the fix is small.

"Reproduced" means I ran throwaway tests with fake `codex`, `claude`, `gh` and `herdr` programs and a local Git remote. They are not committed. No cloud session was started.

## The three claims

| Claim | Status | Proof |
|---|---|---|
| B1 Gate evidence is in the branch | **Fixed** | All gate tests pass in a fresh clone |
| B2 A slow fetch can finish | **Fixed** | A 40-second fetch returned the report and the commits |
| F1 `answer` cannot type a cloud command | **Mostly fixed** | All listed spellings are refused. Invisible characters get through (G1) |

The branch also fixes two other findings: F5 (the launcher's `--resume` value) and F8 (wrong advice after a killed first Codex turn).

### B1. The gate tests on a clean checkout

The lists are now `claude-flags.list` and `codex-flags.list`. Git tracks both, and `.gitignore` does not match them.

Fresh clone in a temporary folder, `go test -count=1 -v`:

```text
67fea816b25d6219132aa7df385a26ac3cccc50b
--- PASS: TestCheck_EveryRecordedFlag (0.01s)
--- PASS: TestCheck_Refuses (0.00s)
--- PASS: TestCheck_StaysLocal (0.00s)
--- PASS: TestCheckMessage (0.00s)
--- PASS: TestCheck_SaysWhatToDo (0.00s)
--- PASS: TestEveryProcessStartIsKnown (0.08s)
ok  	github.com/shakestzd/wipnote/internal/delegate/cloudgate	0.101s
--- PASS: TestCloudGate_RefusesWhatReachesTheTool (0.05s)
--- PASS: TestCloudGate_EveryFlagOfEveryCommand (0.53s)
--- PASS: TestCloudGate_LocalFlagsPass (3.03s)
--- PASS: TestCloudGate_SavedStartsAreCheckedAgain (0.43s)
--- PASS: TestCloudGate_KnowsEveryCommandWithToolWords (0.00s)
--- PASS: TestCloudGate_RefusesEveryOtherSpelling (0.69s)
--- PASS: TestCloudGate_RoutesAReview (0.80s)
ok  	github.com/shakestzd/wipnote/cmd/wipnote	5.656s
```

I also compared the lists with the real `--help` of Claude Code 2.1.358 and Codex 0.180.0. **No flag is missing.**

### B2. Slow fetches

Real program, real limits, and a remote that waits 40 seconds before it sends the work branch.

| Check | Result |
|---|---|
| `delegate result`, Claude worker | Exit 0 after 40.2 s, with the report and the commit |
| `delegate result`, Codex worker | Exit 0 after 40.2 s, with the reply and the commit |
| The report branch itself is slow | Exit 0 after 80.2 s, with the report. My fake remote waited twice |
| `list`, `wait`, `send`, `stop` during the fetch | 0.06 s, 0.06 s, 0.28 s, 0.08 s |
| Ctrl-C during `delegate result` | Ends at once. No process or lock file is left. The report stays on GitHub, and the next call collects it |
| Review, no signal | Exit 0 after 40.9 s, slot released |
| Review, one Ctrl-C | Ends after 33 s. Its limit is 30 s after Ctrl-C. Slot released |
| Review, a second Ctrl-C | Ends after 4 s. Slot released |

- **No wipnote lock is held across the fetch of a collection.** `Gather` (`internal/delegate/cloud/collect.go:209`) takes the record's lock only to save.
- **Reports come first.** `fetchBranches` (`collect.go:91`) gets them before the large branches.
- **Both new tests fail on the old tip** `10884de0d` and pass here.
- **Two things are not new.** `stop` still waits for a running `send` (F3). A Claude start still holds the lock of its clone while it fetches, which delays only another Claude start.

### F1. `delegate answer`

**Refused, with nothing typed and nothing written:** `/ultrareview`, `/teleport session_01abc`, `/remote-control`, `/ULTRAREVIEW`, `/rc`, `/code-review ultra`, `& go`, `!claude --cloud x`, and the same after a no-break space, U+2028, U+FEFF or U+200B.

I then typed texts that the gate allows into a real Claude Code 2.1.358, with no network. I used the harmless `/help` in place of a cloud command.

| Text | What Claude does |
|---|---|
| A slash command on the second line | Sends it as a prompt |
| `/help/`, `/help/x`, `Do /help`, `／help` | Sends it as a prompt |
| `please run ultrareview now`, `ultraplan this` | Sends it as a prompt |
| U+3164, U+FE0F and others, then `/help` | **Leaves `/help` in the box (G1)** |

## Blocks the merge

Nothing.

## Can follow later

### Medium

**G1. An invisible first character hides a slash command from the gate.**

- **Cause:** `CheckMessage` (`internal/delegate/cloudgate/cloudgate.go:174`) skips leading characters that Go calls "not graphic". Go calls these graphic, so the text does not seem to start with `/`: U+3164, U+115F, U+1160, U+FFA0, U+034F, U+17B4, U+180B, U+180F, U+FE00, U+FE0F and U+E0100.
- **Reproduced in wipnote:** `session.Answer` typed `U+FE0F/teleport session_01abc` and `U+3164/remote-control` unchanged.
- **Reproduced in Claude:** it removes the character, does not send, and keeps `/help` in the box. A second Enter ran `/help`. A second answer, ` ok`, ran `/help ok`.
- **Not run:** a real cloud command. With `/help` the path is complete.
- **Fix:** skip every character before the first letter, digit, punctuation mark or symbol, and treat these fillers as blank. Simpler: refuse any text that holds one of them before its first visible character. Add them to `TestCheckMessage`.

### Low

- **G2. A fetched report stays hidden until the large fetch ends.** The report arrives first, but `collect` saves it only after the second fetch (`collect.go:74`). With a very slow branch that is up to 10 minutes of silence. Ctrl-C in that time shows no report. Nothing is lost. Fix: save the report right after its own fetch, and print a line when a fetch takes long.
- **G3. The limits add up.** By reading, one collection can make four fetches of up to 10 minutes each: reports, all branches, and two missing commits. A remote that hangs ends it after the first one that times out.

**Still open from the fourth review:** F2, F3, F4, F6, F7 and F9. I saw F4 again, at one kill point.

## Regression checks

### The gate

- **219 calls through the real program**, with cloud flags, cloud session ids, slash commands, subcommands and wrappers such as `env`, `npx` and `sh -c`. **No ungated call reached a tool.** One call did reach Codex: `codex exec "do it" --cloud`, which is the checked route and used the proved environment.
- **Print mode has no gap like G1.** The gate accepts `claude -p` with U+FEFF, a no-break space or a capital letter in `/Ultrareview`. Real Claude treats those as plain text.
- **A new test guards new places that type into a worker.** `TestEveryProcessStartIsKnown` now lists them.

### Pending turns

I killed the real program with SIGKILL before and after each atomic file write, and at each start of an outside program.

| Flow | Kill points | Result |
|---|---|---|
| Codex start | 52 | All recover |
| Codex `send` | 17 | All recover. The message can be sent again, and no old reply came back as new |
| Claude start | 61 | 60 recover. One is F4: after `stop`, the next start is refused until the hold file is removed |
| Claude `send` | 14 | All recover. An old pending send becomes `unknown`, and can be sent again |
| Review | 71 | All recover |

**215 points in all. In every case the slot was released, and no Codex process was left.**

### Size and stored files

- **No changed Go file is over 500 lines and no function is over 50.** The largest file is `internal/delegate/session/spawn.go` with 498 lines. The longest function is `delegateSendCmd` with 48. No `size-ok` comment was added.
- **The branch's diff against main has no file under `.wipnote/`.** It merges into main without conflicts.

## Build and test output

Linux container, Go 1.27.5, fresh clone of `67fea816b`.

```text
. build exit 0
core build exit 0
. vet exit 0
core vet exit 0
```

`scripts/go-test-streaming.sh ./internal/delegate/cloud ./internal/delegate/cloudgate ./internal/delegate/session ./internal/gitwatch ./internal/cloudenv/definition ./cmd/wipnote`, result lines only:

```text
ok  	github.com/shakestzd/wipnote/internal/delegate/cloudgate	0.072s
ok  	github.com/shakestzd/wipnote/internal/gitwatch	3.802s
ok  	github.com/shakestzd/wipnote/internal/cloudenv/definition	0.028s
ok  	github.com/shakestzd/wipnote/internal/delegate/cloud	21.819s
ok  	github.com/shakestzd/wipnote/internal/delegate/session	58.353s
--- FAIL: TestNoteReadOnlyLock (0.00s)
--- FAIL: TestTaskClaimWarning (0.01s)
FAIL	github.com/shakestzd/wipnote/cmd/wipnote	133.883s
exit 1
```

**The two failures come from this container, not from the branch.** It runs as root, and both tests need a file that cannot be written. They fail the same way on `main` as root. On this branch they pass as a normal user:

```text
--- PASS: TestNoteReadOnlyLock (0.01s)
--- PASS: TestTaskClaimWarning (0.02s)
```

The race detector, which you did not ask for, found no race in `cloud`, `cloudgate` or `gitwatch`.

## Not checked

- **No real cloud session and no signed-in tool.** Turn handling, report branches and session pages were tested only against fakes.
- **G1 in Codex and Antigravity.** I typed only into Claude Code.
- **A real Herdr.** I used `tmux` to type and to paste. Herdr may send the text another way.
- **A fetch longer than 40 seconds,** and the real 10-minute limit. The branch's own test covers the limit with a short value.
- **Kills in the middle of a file write,** or a power loss.
- **CI.** GitHub shows no check for this commit.
- **`wipnote check --gate`** and the packages not named here.
- **macOS and a real dev container.**
- **Settings passed through to the tools,** such as `claude --settings` and `codex -c`, and the variable `CODEX_EXEC_SERVER_URL`. This is unchanged from the fourth review.

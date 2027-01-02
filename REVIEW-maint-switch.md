# Maintainability review: default switch to a fresh session

- **Range:** `origin/fix/ownership-review-5` (`9a4b0e35`) to `origin/stack/fresh-start-final` (`9cf8427f`). Line numbers are at that tip.
- **Question:** can the next person follow and change this? Correctness was not reviewed.
- **Checked by:** reading the code, searching for every copy and importer, running the related Go tests (they pass) and one mutation run (finding 5). The mod's TypeScript tests were not run.
- **Short paths:** `usage_*.go`, `handoff_ready.go` and `ownership.go` are in `core/hooks/`. `register.tsx` and `cold.tsx` are in `mods/wipnote-orchestra/hooks/`.

## Verdict

**Yes for the core, no for its edges.** `recoverDeliveries` is one way in, `reconcile` is pure, and `classifyLine`, `modelMayHold` and `needsRecall` are real single owners. What is left are rules and texts that exist twice, mostly where Go meets the mod and where code meets the user docs.

Fix 1 to 8 before a pull request. Most are small. Findings 1 and 2 already disagree today.

## Worth fixing before a pull request

### 1. The user docs describe the old behaviour, and no user doc names the new settings

The switch is on by default (`core/usage/config.go:128`). Outside `docs/design/fresh-start.md`, no doc mentions `fresh_start` or `wipnote usage keep`.

| Place | What it says | What is true now |
|---|---|---|
| `docs/guides/usage-guard.md:23` | Quotes "Handoff saved. /clear and the next session picks it up." Config keys `handoff`, `handoff_thresholds` | The message changed (`core/usage/advice.go:29`), the next prompt is held or moved, and `fresh_start` is a key too |
| `docs/guides/usage-guard.md:171-176` | `/clear` stays one keystroke. `UserPromptSubmit` cannot hold a prompt | The mod runs `/clear` by itself. The hook refuses a prompt and keeps its text |
| `docs/guides/usage-guard.md:159` | Claims move only when you asked for a fresh start | They also move after an automatic switch or a held prompt |
| `mods/wipnote-orchestra/README.md:72-104` | Covers only the cold-cache button | The automatic switch is the largest new thing the mod does |
| `mods/wipnote-orchestra/README.md:114-132`, `146-168` | Lists one generated fixture and how to record it | `tests/fixtures/replies.ts` is missing, and so is its different variable, `RECORD_MOD_REPLIES` |
| `docs/design/fresh-start.md:171-173` | Names only `"off"` | `ask`, `auto`, the fallback of an invalid value to `ask`, and `handoff: false` are not there |
| `docs/design/fresh-start.md:36` | "at 250,000 tokens" | That is the default of `handoff_thresholds[0]` |
| `docs/design/fresh-start.md:117` | Each typed prompt attaches the text again until it is confirmed | Not the first follow-up after a written start: `hand` returns without attaching (`usage_recover.go:314-317`) |

Also, `HandoffMessage` (`advice.go:29`) always says "The next prompt starts fresh". In `ask` mode, or without the mod, it is held until the person types `/clear`. The diff also removed the message's hint on how to turn the lever off. The other levers still have one.

**Do:** add a `fresh_start` row with its three modes and `usage keep` to the guide, then link to it from the README. Let the message follow the mode.

### 2. The same notice is written in several places, and one copy is wrong

- **Wrong now:** `register.tsx:947-948` runs `--cancel`, which puts the record in `returned`, and then shows "Your prompt is **held**". Go's answer to that command is "Your prompt **goes back to you**" (`cmd/wipnote/usage_switch.go:62`). The mod throws that answer away.
- **Retyped:** "Prompt held. Type /clear to switch or run wipnote usage keep." is at `cmd/wipnote/usage_switch.go:64` and again at `register.tsx:955`. The mod has Go's answer in `manual` and uses only `manual.ok`. `heldNotice` (`usage_switch.go:52`) is a third wording, with "and resend here".

**Do:** show `answer.notice` from Go and keep a local text only for when Go did not answer. Move the two texts in the command next to `heldNotice`.

### 3. Rewording a notice changes behaviour

Three decisions compare user-facing text:

| Place | Text it tests | What a reword breaks |
|---|---|---|
| `usage_delivery.go:192` | `answer.Notice != waitingNotice` | Whether the poll keeps waiting |
| `usage_clear.go:73` | `d.Reason == cancelledNotice` | Whether a just-cancelled record belongs to this clear |
| `usage_recover.go:102` | `Reason` contains `checkThere` | Whether a resend gets its warning |

`Reason` is stored on disk, so after an upgrade the new binary can compare its text with the old one's.

**Do:** store a cause (`cancelled`, `expired`, `queued`, `taken`, `changed`) and build the sentence from it. For `checkThere`, ask `modelMayHold()`, which already decides whether that sentence is added. For the poll, add a field that says "still moving".

### 4. Two readers of a transcript disagree on what a failed answer is

`classifyLine` is described as "the one rule for which transcript lines count, and as what" (`usage_line.go:35`), and the design doc says it alone decides (`fresh-start.md:103`). Both readers then add their own test to `lineAnswer`:

- `evidence` (`usage_turn.go:52`): no answer if `isApiErrorMessage` **or** the model is `<synthetic>`.
- `turnLife.see` (`usage_running.go:39`): the turn failed only if `isApiErrorMessage`.

A synthetic line without the flag is no answer for one and no end for the other. No test has such a line.

**Do:** add a `lineFailed` kind in `classifyLine` and remove both tests.

### 5. The attachment rule is copied between Go and the mod without a guard

The pattern is at `usage_switch.go:54` and `cold.tsx:72`. Neither names the other. They are equal today. I changed one alternative in the Go copy and ran the related `core/hooks` tests: all passed. This text follows Claude Code's own wording, so it will change.

**Do:** record the pattern into `replies.ts` with `TestModReplies`, or test both against one list of examples. Until then, a comment at each copy should name the other.

### 6. One ten-minute constant has four meanings, and the mod depends on it by hand

`freshStartWindow` (`usage_handoff_claim.go:25-28`) is documented only as the time between asking for a fresh start and its `/clear`. It now also sets:

1. when a held prompt expires (`usage_reconcile.go:60`),
2. how long a refusal may last (`over` and `mayBlock`, through `expired`),
3. how long a one-time refusal repeats (`usage_turn.go:169`).

The mod's `MOVE_LIMIT_MS` is 11 minutes because Go's limit is ten (`register.tsx:842-843`). Ten Go tests write `11*time.Minute`. Changing the claim window therefore changes prompt expiry, and raising it over 11 minutes lets the mod return a prompt that Go still holds when Go does not answer.

**Do:** add `heldPromptLife = freshStartWindow` with a comment that says why they are equal and names `MOVE_LIMIT_MS`. Tests should use `heldPromptLife + time.Minute`.

### 7. Who may switch, and who took a prompt back, is asked in several forms

**May this session switch?**
- `decideSwitch` (`usage_switch.go:74`) tests `Handoff`, `FreshStart == "off"` and `keptSession`, then calls `checkThreshold`, which tests the same three (`handoff_ready.go:25`).
- `preparePrompt` (`:98`) already tested `switchable` and `keptSession` before calling `decideSwitch`.
- A new reason not to switch has three possible homes. The modes are bare strings at each.

**Was the prompt taken back?**
- `kept` (`usage_turn.go:157`) asks the source, this session and the destination.
- `claimDelivery` (`usage_delivery.go:169`) and `finishMove` (`usage_clear.go:209`) ask only the source.

**May this record still block?**
- `over` (`usage_turn.go:163`) and `mayBlock` (`:214`) are opposites with different terms. The comment "mayBlock is over for the source session" reads as if they were the same.
- `latestHandoff` (`usage_session.go:368`) writes out `mayBlock` by hand.

**Do:** one `switchAllowed(dir, sid, cfg)` used by both checks, constants for the modes, one `takenBack(dir, d, sid)`, and `mayBlock` in `latestHandoff`.

### 8. Leftovers and misleading entry points

- **`fresh-pin`** (`usage_switch.go:25`): nothing in the repository writes it except one test (`usage_delivery_test.go:41`). Remove both.
- **`writeIncoming`** (`usage_clear.go:164`): `claimDelivery` writes the same file and format by hand (`usage_delivery.go:166`). The file name is a bare string in four places. Use the function and one constant.
- **`DropReturnedPrompt`** (`usage_cold.go:92`): this diff removed its only importer. Unexport it.
- **`MaySwitch`** (`usage_switch.go:125`) is two functions behind an optional argument. With `explicit` it ignores `id` and the record, and writes the handoff through `approveExplicit`. The comment above it describes only the other half. `freshStart` passes the same session twice and `""` to reach it. Export two functions.
- **`--may-switch --cancel`**: the command handles `--cancel` first, so the pair equals `--cancel` alone. `mayCancel` and `cancel` in `replies.ts` are the same text. Have the mod send `--cancel` and make the flags exclusive.

## Fine to leave

- **`register.tsx` grew from 1,020 to 1,263 lines.** The size marker gives a good reason to keep engine calls there. The pure part of the move (which answer leads to which phase) could go in a `switch.ts`, as `agents.ts` and `swap.ts` do. This would also remove the local `active` in `onThreshold` (`:965`) that hides the module's `active` and is the only reason for `activeThreshold()` (`:960`).
- **A prompt can wait in four places in the mod:** `restart.prompt`, `returned`, `owed` and `move`. `owed` and `returned` have the same session and retry logic. They differ in whether the box must be empty. Merge them when one next needs a fix.
- **`reportLaunch` repeats its caller's condition** (`register.tsx:405` and its three branches). A fourth outcome needs both. Return "handled" instead.
- **"Held prompt" means two things:** the cold guard's file (`heldPrompt`, `ClaimHeldPrompt`, `TakeHeldPrompt`) and the delivery record (`held`, `heldNotice`). `fresh_start` is also three things: a mode in the config, "an offer exists" in the cold status and a mark on a handoff.
- **Package constants `held`, `owned`, `returned`** are very general names for a package this size. `ClaimHeldPrompt` already shadows `held` (`usage_prompt_claim.go:43`). A `stateHeld` prefix and a type would help. `SwitchDecision.Action` mixes these with bare strings, and nothing lists all its values.
- **The test helper `afterClear`** (`usage_handoff_claim_family_test.go:138`) is a second version of `startOrRecover` (`ownership.go:60`). It leaves out the delegate hint and the pending move. Call the real function.
- **The comment on `facts`** (`usage_running.go:106`) says every change by a hook goes through it. `show`, `follow`, `finishMove` and `returnQueue` do not.
- **The doc on `delivery`** calls the record "the receipt", next to a type `deliveryReceipt` and the "ownership receipt".
- **`fresh-start.md` has two subjects:** a dated experiment and the living contract. Split it at line 34 when it next changes.
- **`cmd/wipnote/claim_loop_test.go`** (commit `987af61d`) is about ownership stress, not this switch. Mention it in the pull request.

## Every rule and where it is stated

"Guarded" means that a test fails when the copies differ.

| Rule | Stated in | Can the copies disagree? |
|---|---|---|
| Switch on by default | `config.go:128`. Not in the guide | **Yes, now** (1) |
| Modes `off`, `ask`, `auto` | `config.go:128`, `usage_switch.go:74,87,91`, `handoff_ready.go:25`. Doc: only `off` | **Yes** (1, 7) |
| Threshold 250,000 | `config.go:128`, `fresh-start.md:36`, guide `:23`, test literals | **Yes.** The docs give the default as the rule |
| Which threshold | Go: highest reached (`HandoffLevel`). Mod: first in the list (`usage_cold.go:58`) | Only if the configured list is not ascending |
| Size of the context | Go: transcript tail. Mod: `$.session.usage()` (`register.tsx:973`) | Yes. The mod only uses it to skip a call |
| Ten minutes | `usage_handoff_claim.go:28`, `fresh-start.md:92,94,107,136,156`, guide `:160`, ten tests | **Yes** (6) |
| Mod gives up after eleven minutes | `register.tsx:843`, `fresh-start.md:158`, `switch.test.ts:370` | **Yes** (6) |
| Approval lasts 30 seconds | `usage_reconcile.go:19`, `fresh-start.md:50` | Code against doc only |
| Poll leaves a clear alone for ten seconds | `usage_recover.go:26`, `fresh-start.md:69` | Code against doc only |
| Dead turn after one silent hour | `usage_running.go:14`, `fresh-start.md:101` | Code against doc only |
| Response limit 8,000 characters | `context_budget.go:17`, `fresh-start.md:123` | Code against doc only. `forModel` uses the constant |
| Sent text under 12 characters must be a whole line | `cold.tsx:100`, `fresh-start.md:28`, `switch.test.ts` | Code and test guarded, the doc not |
| 400 ms before the clear | `register.tsx:994`, comment at `cold.tsx:96`, `fresh-start.md:25` | **Yes.** The 12 above is derived from it, and nothing at the timer says so |
| State transitions | `reconcile`, `deliveryTransitions`, table at `fresh-start.md:46-54` | Equal today. The map stops a wrong step at run time. Only a comment ties the doc to it |
| When a prompt ran | `ran`, `fresh-start.md:74-80` | Code against doc only |
| When a turn ended | `turnOver`, `turnLife`, `fresh-start.md:96-101` | Code has one owner |
| Failed answer | `usage_turn.go:52`, `usage_running.go:39`, `usage_line.go:27` | **Yes, now** (4) |
| Attachment marks | `usage_switch.go:54`, `cold.tsx:72` | **Yes, not guarded** (5) |
| Prompt typed by a person | `holdablePrompt`, `guardPrompt` (`system`), `classifyLine`, `register.tsx:969` | Yes. Go repeats the check, so the mod's copy only saves a call |
| A second prompt stops an automatic move | `usage_delivery.go:169`, `usage_switch.go:147`, `register.tsx:967` | Yes, but each covers another moment |
| Session kept | `kept`, `usage_delivery.go:169`, `usage_clear.go:209`, `usage_switch.go:74,98,127`, `handoff_ready.go:25` | **Yes, now** (7) |
| Record may block | `over`, `mayBlock`, `usage_session.go:368` | **Yes** (7) |
| Model may hold the text | `modelMayHold` | No. One owner, with a table test |
| Cold guard goes first | `usage_switch.go:80`, `usageColdBlock`, `usageColdResume` | Yes. Two of the three are older than this diff |
| "Prompt held. Type /clear" | `usage_switch.go:52`, `cmd/.../usage_switch.go:64`, `register.tsx:955` | **Yes, two wordings now** (2) |
| "Switch cancelled" | `usage_reconcile.go:23`, `usage_switch.go:126`, `cmd/.../usage_switch.go:62`, `register.tsx:935,948` | **Yes, wrong now** (2) |
| "Check there before you send it again" | `usage_reconcile.go:21`, `register.tsx:882` | Yes, harmless |
| "Run `wipnote usage keep`" | `usage_effects.go:109`, `usage_switch.go:52,129`, `advice.go:29`, `register.tsx:844,924,955` | Yes. Some say "take back", some "stay here". Both are true |
| "Taken back, do not start it" | `recallNotice` | No. A test compares the command's output with the hook's text |
| Replies the mod's tests use | `replies.ts` | No. Guarded by `TestModReplies`. A good pattern to extend |

## Size

| Unit | Lines | More than one reason to change? |
|---|---|---|
| `register.tsx` | 1,020 to 1,263 | **Yes.** Agents, cards, runs, the button and now the move. Has a size marker |
| `deliver` (`register.tsx:871`) | 55, new | **Yes.** Times out, ends a move, restores typing and submits. Split off "end the move": the same steps are at `:879-881` and `:885-887`. `check --gate` has no function scanner for TypeScript, so it will not say so |
| `freshStart` (`register.tsx:392`) | 73 to 46 | No. Improved |

No Go file is over 500 lines, and the diff adds or grows no Go function over 50. The largest new ones are `usageSwitchCmd` (47) and `reconcile` (44). `emitCodexResponseForEvent` (59) is in a changed file but was not touched.

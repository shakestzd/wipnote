# Claim ownership and history

## Current ownership

Each work item has one holder file in the claim ledger folder. Its name is `holder-<item>.json`.
The root session holds the item. The file lists other roots and why they may share the item.
A family member, a delegate or a launcher can share. A forced start records that choice.
The file also records the switch ID, version and active episodes for each root and agent.
An empty holder means the item is free. Keep the empty file so old history cannot revive a released claim.

Read holder files to find current claims. A reader sees one decision per item.
The CLI and the database use the same view. It ignores open audit rows and overlays the host decision.
This view supplies active work items, session assignments, resumable sessions and claim reports.
A batch can cover several items. Readers can see different items at different stages of that batch.

## Writes and recovery

1. Lock the items in sorted order. Read their versions.
2. Repair missing audit rows from the previous decision.
3. Check the exact source episode and any sharing permission.
4. Compare the stored version again. Stop if it changed.
5. Write the next version to a temporary file, sync it, rename it over the holder and sync the folder.
6. Record the new episode and close the previous episode in their session files.

A transfer replaces the old root with the new root in step five.
Session end and reconciliation skip a holder if its version changed since they selected it.
An ordinary open refuses an existing foreign claim even when the session ended.
An explicit dead-session takeover checks the session ledger, expires that episode and records the reason.

Each session file stores HTML rows for attribution. Each episode has a stable ID.
The holder keeps the current episodes and the last set of closures so a retry can repair either audit write.
A retry reuses a live successor. If the successor already ended, a pending handoff opens a new episode.
The hook keeps the item locks while it verifies the successor, writes the brief and records consumption.
It syncs the brief before the receipt, so a power cut never leaves a receipt without its brief.
It checks each successor episode and holder version again before writing the receipt.
A later intentional clear leaves inherited items with that successor. The next session takes them through a new switch.
A start or handoff that takes over an ended session names that session in the output.

The first access to a legacy store reads the old session files under a migration lock.
Migration creates each missing holder under its item lock and preserves existing holder versions.
Legacy co-owners have no recorded reason. Migration labels those additional roots as forced sharing.
The migration marker records that discovery finished. A crash before the marker leaves migration safe to repeat.

Archiving selects idle session files, then locks and reads each one again before it merges and removes it.
A session that wrote after the selection keeps its file. The lock files stay, since another process may wait on one.

A named launch does not take work from a source that ended before the switch began. That end released the item.
The new session's start message names each such item that is still in progress and has no owner.

## Damaged holders

A holder that does not parse makes only its own item unavailable. Readers skip it and report its path.
Nobody can start, renew or close that item until someone restores the file. Other items keep working.
The write guard stays on. Its block message names the damaged file.
When the system refuses to read a holder and a session has no other claim, the guard allows the write.
It cannot tell whether that session holds the item.

| Reader | Malformed holder | System read failure |
| --- | --- | --- |
| Write guard | Block and name the file | Allow the write |
| Start | Refuse the start | Warn and start without a claim |
| Tasks and gate | Report an error without another claim | Report an error without another claim |

## Container proposals

A container worker never decides who owns an item. It proposes, with the host version it read.
Workers read host holders. Before migration they read legacy host rows without writing to the host.
Workers save proposals in their run folder. The host compares the version under the item lock.
It checks sharing permissions and applies closures and replacements in one write per item.
An accepted proposal is applied in that one write, which also records the proposal ID for that run.
A retry can then repair history without repeating the change, whatever other runs folded since.

A worker also reads its own proposals, marked as pending, so its write guard sees the item it started.
A pending claim never counts as an owner. Once the host applies or refuses the proposal, the worker reads only the host.

The host can have moved to another version since the worker proposed. The host then rebases the proposal itself.
Ends apply at any version, by episode ID: they are history and cannot make an owner.
A completion ends the claims that began before it, and never a later one.
A start needs a sharing reason against the current holder. At a newer version it also needs a current holder:
if the item is free again, someone may have finished it, so the start is stale.
A session has one claim per item and agent. A start from a resumed session's new run folder replaces its old claim.

The host refuses the starts of a proposal, all of them, when one has no such reason.
It also refuses a completion that found only later claims. The ends in a refused proposal still reach the host.
It saves the reason as `refused-<item>.json` in the run folder.
Folds report refusals until the worker proposes again. A one-shot pane shows the refusal there. Other folds use standard error.
The worker's write guard and its next claim command print the same reason.
Other items, gate results and sessions still fold.

A finished worker cannot propose again. Once its run has an exit file, the host decides a refused start for the last time.
It records the claim as expired history and never opens it, so a finished worker cannot become an owner by a rebase.
A sweep keeps a run folder until the host applied each proposal or recorded every row of it.
A damaged or invalid proposal cannot be recorded, so its folder stays and every fold reports it.

Each worker write reads the host version again. A settled or stale proposal restarts from that version.
An unapplied proposal keeps its rows, so the worker's history survives. A claim the host ended stays ended.
The worker checks the ownership it can see. Its family information can differ from the host’s.
A container worker can force a local start, but the host still checks the proposal without that override.

## Worker notices and damaged routes

Worker notices use at-least-once delivery. A watch checks the route and prints without holding the route lock.
The receiver uses the stable `task=` value to drop a repeated terminal result.
The run or queue ID identifies work that has no mailbox task yet.
The ledger records the last acknowledged task after output succeeds.
A watch revisits a closed worker until the latest task has a receipt.
A worker that never had a task is reported by its run ID when it closes.
Closing a run marks its notice as due. Runs that an older version closed have no mark, so a watch skips them.
`delegate wait` and `delegate watch` record receipts after printing done, gone or stopped. A ready, blocked or asking worker gets none.
A crash between output and acknowledgement can repeat a line. An in-flight line can finish after a route changes.

A missing ID, missing time or malformed switch index blocks new switches.
The reader preserves the damaged bytes beside the index with a `.corrupt` suffix and reports the path.
Restore the index from a known good copy before resuming switches.

# Claim ownership and history

## Current ownership

Each work item has one holder file in the claim ledger folder. Its name is `holder-<item>.json`.
The root session holds the item. The file lists other roots and why they may share the item.
A family member, a delegate or a launcher can share. A forced start records that choice.
The file also records the switch ID, version and active episodes for each root and agent.
An empty holder means the item is free. Keep the empty file so old history cannot revive a released claim.

Read holder files to find current claims. A reader sees one decision per item.
A batch can cover several items. Readers can see different items at different stages of that batch.

## Writes and recovery

1. Lock the items in sorted order. Read their versions.
2. Repair missing audit rows from the previous decision.
3. Check the exact source episode and any sharing permission.
4. Compare the stored version again. Stop if it changed.
5. Write the next version to a temporary file, sync it and rename it over the holder.
6. Record the new episode and close the previous episode in their session files.

A transfer replaces the old root with the new root in step five.
Session end and reconciliation skip a holder if its version changed since they selected it.
An ordinary open refuses an existing foreign claim even when the session ended.
An explicit dead-session takeover checks the session ledger, expires that episode and records the reason.

Each session file stores HTML rows for attribution. Each episode has a stable ID.
The holder keeps the current episodes and the last set of closures so a retry can repair either audit write.
A retry reuses a live successor. If the successor already ended, a pending handoff opens a new episode.
The hook renders the brief after moving ownership and records consumption last.

The first access to a legacy store reads the old session files under a migration lock.
Migration creates each missing holder under its item lock and preserves existing holder versions.
Legacy co-owners have no recorded reason. Migration labels those additional roots as forced sharing.
The migration marker records that discovery finished. A crash before the marker leaves migration safe to repeat.

Container workers write local holders and history in their run folder.
The host checks each incoming claim against its own holder under the shared item lock.

## Worker notices and damaged routes

Worker notices use at-least-once delivery. A watch checks the route and prints without holding the route lock.
The receiver uses the stable `task=` value to drop a repeated terminal result.
The run or queue ID identifies work that has no mailbox task yet.
The ledger records the last acknowledged task after output succeeds.
A crash between output and acknowledgement can repeat a line. An in-flight line can finish after a route changes.

A missing ID, missing time or malformed switch index blocks new switches.
The reader preserves the damaged bytes beside the index with a `.corrupt` suffix and reports the path.
Restore the index from a known good copy before resuming switches.

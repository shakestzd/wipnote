package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/arch"
)

// ledgerCommitAction is what a ledger OnCommit seam does with one write.
type ledgerCommitAction int

const (
	// ledgerCommitSkip neither commits nor queues: WIPNOTE_ARTIFACT_COMMIT_POLICY=none.
	ledgerCommitSkip ledgerCommitAction = iota
	// ledgerCommitQueue records a coalescing commit intent for the commit queue.
	ledgerCommitQueue
	// ledgerCommitDirect commits the ledger file now (legacy "separate" policy).
	ledgerCommitDirect
)

// ledgerCommitActionForEnv maps the artifact commit policy onto a ledger write
// (bug-37c5cac2). "none" always wins: it skips commits AND queueing, even in the
// SessionEnd light mode. With honorLight, light mode queues under any other
// policy so the hook never spends its budget on a direct commit.
func ledgerCommitActionForEnv(honorLight bool) ledgerCommitAction {
	switch policy := workitemArtifactCommitPolicyForEnv(); {
	case policy == workitemArtifactCommitPolicyNone:
		return ledgerCommitSkip
	case policy == workitemArtifactCommitPolicyDefer, honorLight && commitIntentLight.Load():
		return ledgerCommitQueue
	default:
		return ledgerCommitDirect
	}
}

// persistLedgerWrite is the shared body of the run, claim, session and
// delegation ledger OnCommit seams. action tags the queued intent; label prefixes
// the debug messages. Hooks call these seams, so an error stays quiet unless
// WIPNOTE_DEBUG is set.
func persistLedgerWrite(wipnoteDir, relPath, msg, action, label string) {
	if err := recordLedgerWrite(wipnoteDir, []string{relPath}, msg, action, label); err != nil && os.Getenv("WIPNOTE_DEBUG") == "1" {
		fmt.Fprintf(stderr, "%v\n", err)
	}
}

// recordLedgerWrite queues or commits the files of one ledger write together under the artifact commit
// policy. Its error starts with "<label> defer" for the queue and "<label>" for
// a direct commit.
func recordLedgerWrite(wipnoteDir string, relPaths []string, msg, action, label string) error {
	var err error
	switch ledgerCommitActionForEnv(true) {
	case ledgerCommitSkip:
		return nil
	case ledgerCommitQueue:
		label += " defer"
		err = enqueueLedgerCommitIntents(wipnoteDir, relPaths, msg, action, label)
	default:
		err = commitWipnotePaths(wipnoteDir, relPaths, msg)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	return nil
}

// initArchLedgerCommitSeam routes architecture card writes to the commit queue,
// like the other canonical ledgers. Without it `wipnote arch add` left
// architecture.html modified, and a later flush reported success without ever
// having had an intent for it (bug-9967732a).
func initArchLedgerCommitSeam() {
	arch.OnCommit = persistArchLedgerWrite
}

// persistArchLedgerWrite records an architecture card write for commit under the
// artifact commit policy. Every card shares the ledger file, so a session's card
// writes coalesce into one pending intent. A legacy card file that moved into the
// ledger is in the same intent: its deletion must not be committed without the
// ledger that replaces it.
//
// A person or agent runs the command that gets here, so a failure is always
// printed: the change is on disk with nothing left to commit it.
func persistArchLedgerWrite(wipnoteDir string, relPaths []string, action string) {
	repoRoot := filepath.Dir(wipnoteDir)
	var known []string
	for _, rel := range relPaths {
		// git never held this removed file, so naming it would fail the commit.
		if goneFromDisk(repoRoot, rel) && !pathInHEAD(repoRoot, rel) {
			continue
		}
		known = append(known, rel)
	}
	if len(known) == 0 {
		return
	}
	msg := "wipnote: " + action + " architecture cards"
	if err := recordLedgerWrite(wipnoteDir, known, msg, "arch", "architecture ledger commit"); err != nil {
		fmt.Fprintf(stderr, "warning: %v\n  the card is saved; commit the change to %s yourself\n", err, strings.Join(known, " and "))
	}
}

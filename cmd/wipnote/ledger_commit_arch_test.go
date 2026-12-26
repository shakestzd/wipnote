package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/arch"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/gateledger"
	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/runledger"
	"github.com/shakestzd/wipnote/core/sessionledger"
)

// legacyCard is a card file from before cards moved into the ledger.
const (
	legacyCard     = ".wipnote/arch/card-one.yaml"
	legacyCardBody = "name: card-one\nkind: decision\nbody: An old card.\ncreated_by: test\n"
)

// deprecateLegacyCard writes a legacy card file, commits it when tracked is set,
// and deprecates the card through the store with the commit seam installed.
func deprecateLegacyCard(t *testing.T, tracked bool) (repoRoot string) {
	t.Helper()
	repoRoot, wipnoteDir := ledgerPolicyRepo(t, legacyCard)
	if err := os.WriteFile(filepath.Join(repoRoot, legacyCard), []byte(legacyCardBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if tracked {
		gitMustCommitInitial(t, repoRoot)
	}
	orig := arch.OnCommit
	t.Cleanup(func() { arch.OnCommit = orig })
	initArchLedgerCommitSeam()

	store, err := arch.NewStore(wipnoteDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Deprecate("card-one", ""); err != nil {
		t.Fatalf("Deprecate: %v", err)
	}
	return repoRoot
}

// TestArchWrite_QueuesRemovedCardFile: a card's first change moves it into the
// ledger and removes its old file. Both go into ONE intent. A file git never held
// is left out, because committing it can only fail.
func TestArchWrite_QueuesRemovedCardFile(t *testing.T) {
	const ledger = ".wipnote/" + arch.LedgerFilename
	for name, tc := range map[string]struct {
		tracked bool
		want    []string
	}{
		"tracked":   {true, []string{ledger, legacyCard}},
		"untracked": {false, []string{ledger}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("WIPNOTE_ARTIFACT_COMMIT_POLICY", "defer")
			repoRoot := deprecateLegacyCard(t, tc.tracked)
			ob, err := openCommitOutbox(repoRoot)
			if err != nil {
				t.Fatal(err)
			}
			pending, err := ob.Pending()
			if err != nil {
				t.Fatal(err)
			}
			if len(pending) != 1 || len(pending[0].RelPaths) != len(tc.want) {
				t.Fatalf("queued %+v, want one intent for %v", pending, tc.want)
			}
			got := pending[0].RelPaths
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("queued %v, want %v", got, tc.want)
				}
			}
		})
	}
}

// TestArchWrite_SeparatePolicyCommitsRemovedCardFile: with direct commits, the
// deletion is committed next to the ledger.
func TestArchWrite_SeparatePolicyCommitsRemovedCardFile(t *testing.T) {
	t.Setenv("WIPNOTE_ARTIFACT_COMMIT_POLICY", "separate")
	repoRoot := deprecateLegacyCard(t, true)
	if pathInHEAD(repoRoot, legacyCard) {
		t.Error("the removed card file is still in the last commit")
	}
	if !pathInHEAD(repoRoot, ".wipnote/"+arch.LedgerFilename) {
		t.Error("the ledger was not committed")
	}
}

// wireLedgerSeams installs the seams the way the real binary does, so a ledger
// missing from that list fails here, and restores them afterwards.
func wireLedgerSeams(t *testing.T) {
	t.Helper()
	a, c, d, g, l, r, s := arch.OnCommit, claimledger.OnCommit, delegationledger.OnCommit,
		gateledger.OnCommit, lane.OnCommit, runledger.OnCommit, sessionledger.OnCommit
	t.Cleanup(func() {
		arch.OnCommit, claimledger.OnCommit, delegationledger.OnCommit = a, c, d
		gateledger.OnCommit, lane.OnCommit, runledger.OnCommit, sessionledger.OnCommit = g, l, r, s
	})
	initLedgerCommitSeams()
}

// TestArchWrite_FailedEnqueueIsPrinted: with the outbox unusable, the card is
// saved with no intent, and the command has to say so.
func TestArchWrite_FailedEnqueueIsPrinted(t *testing.T) {
	repoRoot, _ := setupFlushRepo(t)
	writeStoreFile(t, repoRoot, ".wipnote/architecture.html", "<table></table>")
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	writeStoreFile(t, filepath.Dir(blocker), "not-a-dir", "")
	commitOutboxPath = func(string) (string, error) { return filepath.Join(blocker, "outbox.ndjson"), nil }
	var errBuf strings.Builder
	origStderr := stderr
	stderr = &errBuf
	t.Cleanup(func() { stderr = origStderr })
	t.Setenv("WIPNOTE_DEBUG", "")

	persistArchLedgerWrite(filepath.Join(repoRoot, ".wipnote"), []string{".wipnote/architecture.html"}, "update")

	if !strings.Contains(errBuf.String(), ".wipnote/architecture.html") {
		t.Fatalf("a lost intent must be printed, got %q", errBuf.String())
	}
}

// TestFlush_CommitsArchitectureLedger is the bug-9967732a regression: an arch
// card write was never queued, so a flush reported success with the
// architecture ledger still uncommitted.
func TestFlush_CommitsArchitectureLedger(t *testing.T) {
	repoRoot, ob := setupFlushRepo(t)
	wireLedgerSeams(t)
	feature := queueFeature(t, ob, repoRoot, "feat-other")

	store, err := arch.NewStore(filepath.Join(repoRoot, ".wipnote"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&arch.Card{Name: "card-one", Kind: "decision", Body: "Flush commits this.", CreatedBy: "test"}); err != nil {
		t.Fatalf("create card: %v", err)
	}

	out, err := runCommitQueueFlushCmd(t)
	if err != nil {
		t.Fatalf("flush: %v", err)
	}
	if !strings.Contains(out, "committed=2 failed=0") {
		t.Errorf("flush should commit the feature and the ledger:\n%s", out)
	}
	for _, rel := range []string{feature, ".wipnote/" + arch.LedgerFilename} {
		if st := gitStatusOf(t, repoRoot, rel); st != "" {
			t.Errorf("%s is still uncommitted after the flush: %q", rel, st)
		}
	}
}

// TestFlush_CommitsRemovedCardFile: the first change to an old card file removes
// it, and the flush commits that deletion. Someone may commit it by hand first,
// and the intent then drains instead of failing forever.
func TestFlush_CommitsRemovedCardFile(t *testing.T) {
	for _, byHand := range []bool{false, true} {
		repoRoot, ob := setupFlushRepo(t)
		wireLedgerSeams(t)
		writeStoreFile(t, repoRoot, legacyCard, legacyCardBody)
		gitCommitPaths(t, repoRoot, legacyCard)
		store, err := arch.NewStore(filepath.Join(repoRoot, ".wipnote"))
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Deprecate("card-one", ""); err != nil {
			t.Fatal(err)
		}
		if byHand {
			gitCommitPaths(t, repoRoot, legacyCard)
		}

		if out, err := runCommitQueueFlushCmd(t); err != nil || !strings.Contains(out, "committed=1 failed=0") {
			t.Errorf("by hand %v: err %v, output:\n%s", byHand, err, out)
		}
		if n, _ := ob.Depth(); n != 0 || pathInHEAD(repoRoot, legacyCard) {
			t.Errorf("by hand %v: depth %d, card file still in HEAD: %v", byHand, n, pathInHEAD(repoRoot, legacyCard))
		}
	}
}

// TestArchWrite_DeletionNeverCommittedWithoutLedger: when the ledger cannot be
// committed, the old card file has to stay in the last commit. Otherwise a fresh
// checkout has neither. A later card write must not split the two either.
func TestArchWrite_DeletionNeverCommittedWithoutLedger(t *testing.T) {
	const ledger = ".wipnote/" + arch.LedgerFilename
	blocks := map[string]func(t *testing.T, repoRoot string){
		"ledger ignored": func(t *testing.T, repoRoot string) {
			writeStoreFile(t, repoRoot, ".gitignore", ledger+"\n")
		},
		"hook rejects ledger": func(t *testing.T, repoRoot string) {
			installHook(t, repoRoot, "pre-commit", "! git diff --cached --name-only | grep -q "+arch.LedgerFilename)
		},
	}
	for name, block := range blocks {
		for _, policy := range []string{"defer", "separate"} {
			t.Run(name+"/"+policy, func(t *testing.T) {
				repoRoot, _ := setupFlushRepo(t)
				wireLedgerSeams(t)
				recordStderr(t)
				t.Setenv("WIPNOTE_ARTIFACT_COMMIT_POLICY", policy)
				writeStoreFile(t, repoRoot, legacyCard, legacyCardBody)
				gitCommitPaths(t, repoRoot, legacyCard)
				block(t, repoRoot)
				store, err := arch.NewStore(filepath.Join(repoRoot, ".wipnote"))
				if err != nil {
					t.Fatal(err)
				}
				if err := store.Deprecate("card-one", ""); err != nil {
					t.Fatal(err)
				}
				if err := store.Create(&arch.Card{Name: "card-two", Kind: "decision", Body: "New.", CreatedBy: "test"}); err != nil {
					t.Fatal(err)
				}
				if _, err := runCommitQueueFlushCmd(t); err != nil {
					t.Fatal(err)
				}
				if !pathInHEAD(repoRoot, legacyCard) {
					t.Error("the deletion was committed without the ledger")
				}
				if st := gitStatusOf(t, repoRoot, legacyCard); st != "D "+legacyCard {
					t.Errorf("status %q: the deletion must be left unstaged", st)
				}
			})
		}
	}
}

// TestArchCardMigration_CommitsBothTogether: the .md migration announces the
// ledger and the removed file in one call.
func TestArchCardMigration_CommitsBothTogether(t *testing.T) {
	repoRoot := t.TempDir()
	writeStoreFile(t, repoRoot, ".wipnote/arch/card-md.md", "---\nname: card-md\nkind: decision\ncreated_by: test\n---\nAn old card.\n")
	var got [][]string
	orig := arch.OnCommit
	t.Cleanup(func() { arch.OnCommit = orig })
	arch.OnCommit = func(_ string, rels []string, _ string) { got = append(got, rels) }

	if migrated, _, _, err := runArchCardMigration(filepath.Join(repoRoot, ".wipnote"), false); err != nil || migrated != 1 {
		t.Fatalf("migrated = %d, err = %v, want one card", migrated, err)
	}
	if len(got) != 1 || len(got[0]) != 2 {
		t.Errorf("announced %v, want the ledger and the removed file in one call", got)
	}
}

// cardCommitters are the commands that commit a removed card file later.
var cardCommitters = map[string]func(t *testing.T, repoRoot string){
	"flush": func(t *testing.T, _ string) {
		if _, err := runCommitQueueFlushCmd(t); err != nil {
			t.Fatal(err)
		}
	},
	"sync": func(t *testing.T, repoRoot string) {
		files, err := dirtyWipnoteFiles(repoRoot)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			return
		}
		if _, err := commitSyncFiles(repoRoot, files, io.Discard); err != nil {
			t.Fatal(err)
		}
	},
}

// TestCardDeletionNeedsItsCardInTheLedger: someone puts an earlier ledger back
// before the deletion is committed. The deletion must then wait, whichever
// command commits it, and go in once the card is in the ledger again.
func TestCardDeletionNeedsItsCardInTheLedger(t *testing.T) {
	const ledger = ".wipnote/" + arch.LedgerFilename
	for name, commit := range cardCommitters {
		t.Run(name, func(t *testing.T) {
			repoRoot, _ := setupFlushRepo(t)
			wireLedgerSeams(t)
			recordStderr(t)
			t.Setenv("WIPNOTE_ARTIFACT_COMMIT_POLICY", "defer")
			store, err := arch.NewStore(filepath.Join(repoRoot, ".wipnote"))
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Create(&arch.Card{Name: "card-two", Kind: "decision", Body: "Other.", CreatedBy: "test"}); err != nil {
				t.Fatal(err)
			}
			writeStoreFile(t, repoRoot, legacyCard, legacyCardBody)
			gitCommitPaths(t, repoRoot, ledger, legacyCard)
			before, err := os.ReadFile(filepath.Join(repoRoot, ledger))
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Deprecate("card-one", ""); err != nil {
				t.Fatal(err)
			}
			migrated, err := os.ReadFile(filepath.Join(repoRoot, ledger))
			if err != nil {
				t.Fatal(err)
			}

			writeStoreFile(t, repoRoot, ledger, string(before))
			commit(t, repoRoot)
			if !pathInHEAD(repoRoot, legacyCard) {
				t.Fatal("the deletion was committed while the ledger lacks the card")
			}

			writeStoreFile(t, repoRoot, ledger, string(migrated))
			commit(t, repoRoot)
			if pathInHEAD(repoRoot, legacyCard) || gitStatusOf(t, repoRoot, ledger) != "" {
				t.Error("the ledger and the deletion were not committed once the card was back")
			}
		})
	}
}

// The ledger can hold another card with the name of the file.
func TestCardDeletionIsNotHiddenByAnotherCard(t *testing.T) {
	const ledger, file = ".wipnote/" + arch.LedgerFilename, ".wipnote/arch/old.yaml"
	for name, commit := range cardCommitters {
		t.Run(name, func(t *testing.T) {
			repoRoot, _ := setupFlushRepo(t)
			recordStderr(t)
			store, err := arch.NewStore(filepath.Join(repoRoot, ".wipnote"))
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Create(&arch.Card{Name: "old", Kind: "decision", Body: "Other.", CreatedBy: "test"}); err != nil {
				t.Fatal(err)
			}
			writeStoreFile(t, repoRoot, file, legacyCardBody) // holds card-one
			gitCommitPaths(t, repoRoot, ledger, file)
			if err := os.Remove(filepath.Join(repoRoot, file)); err != nil {
				t.Fatal(err)
			}
			if err := recordCommitIntent(repoRoot, []string{ledger, file}, "m", "", "update"); err != nil {
				t.Fatal(err)
			}
			commit(t, repoRoot)
			if !pathInHEAD(repoRoot, file) {
				t.Error("the deletion was committed while the ledger lacks card-one")
			}
		})
	}
}

// A card's own name can differ from its file's, and a file under arch/ need not
// be a card at all.
func TestCardDeletionGoesByTheCardsOwnName(t *testing.T) {
	const ledger, renamed, notes = ".wipnote/" + arch.LedgerFilename, ".wipnote/arch/old.yaml", ".wipnote/arch/notes.txt"
	for name, commit := range cardCommitters {
		t.Run(name, func(t *testing.T) {
			repoRoot, _ := setupFlushRepo(t)
			wireLedgerSeams(t)
			recordStderr(t)
			t.Setenv("WIPNOTE_ARTIFACT_COMMIT_POLICY", "defer")
			writeStoreFile(t, repoRoot, renamed, legacyCardBody)
			writeStoreFile(t, repoRoot, notes, "mine")
			gitCommitPaths(t, repoRoot, renamed, notes)
			store, err := arch.NewStore(filepath.Join(repoRoot, ".wipnote"))
			if err != nil {
				t.Fatal(err)
			}
			if got := migrateArchCard(store, filepath.Join(repoRoot, renamed), map[string]bool{}, false); got != archCardMigrated {
				t.Fatalf("outcome %v", got)
			}
			if err := os.Remove(filepath.Join(repoRoot, notes)); err != nil {
				t.Fatal(err)
			}
			commit(t, repoRoot)
			if pathInHEAD(repoRoot, renamed) || gitStatusOf(t, repoRoot, ledger) != "" {
				t.Error("the migration was not committed")
			}
			if !pathInHEAD(repoRoot, notes) {
				t.Error("the deletion of a file that is no card was committed")
			}
			// The intent can still wait after sync committed the same files.
			if res, err := runCommitQueueFlushCmd(t); err != nil || !strings.Contains(res, "failed=0") {
				t.Errorf("flush after the commit: %q, %v", res, err)
			}
		})
	}
}

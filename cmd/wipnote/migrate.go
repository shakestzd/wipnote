package main

import (
	"fmt"
	"os"
	"path/filepath"

	corearch "github.com/shakestzd/wipnote/core/arch"
	"github.com/spf13/cobra"
)

// migrateCmd groups the one-shot data migrations that still have canonical
// artifacts to migrate.
//
// Two subcommands were removed in feat-fc3cc9e0 because their only input was
// the per-project SQLite file that no longer exists:
//
//   - `migrate sessions` rendered HTML for sessions that existed as SQLite rows
//     and nothing else. There is no such session: a session's canonical record
//     is its ledger entry and its HTML, both of which are written at session
//     start.
//   - `migrate attribution-fix` rewrote agent_events.agent_id rows misattributed
//     by a hook-environment bug fixed long before this change. agent_events is
//     rebuilt per process from canonical activity logs, so there is no durable
//     row left to rewrite.
//
// Neither was replaced. Reintroducing them as no-ops would leave two commands
// that print a success line and do nothing, which is the failure mode this
// whole change exists to remove.
func migrateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "One-shot data migrations",
	}
	cmd.AddCommand(migrateNormalizePathsCmd())
	cmd.AddCommand(migrateRestorePathsCmd())
	cmd.AddCommand(migrateArchCardsCmd())
	return cmd
}

// migrateArchCardsCmd wires `wipnote migrate arch-cards` onto the parent
// migrate command. It ingests every .md arch card found under
// .wipnote/arch/ into the canonical architecture.html ledger and removes
// the migrated .md file. The operation is idempotent — cards already present
// in the ledger are skipped.
func migrateArchCardsCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "arch-cards",
		Short: "Ingest legacy arch markdown cards into architecture.html",
		Long: `Walk .wipnote/arch/*.md and migrate each card into the canonical
HTML ledger (architecture.html). Cards whose slug already exists in the
ledger are skipped (idempotent). On success the .md file is removed.

Run twice — the second run is a no-op.`,
		RunE: func(_ *cobra.Command, _ []string) error {
			return runMigrateArchCards(dryRun)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would happen but make no changes")
	return cmd
}

func runMigrateArchCards(dryRun bool) error {
	wipnoteDir, err := findWipnoteDir()
	if err != nil {
		return err
	}
	printProjectHeaderIfDifferent(wipnoteDir)
	migrated, skipped, errCount, err := runArchCardMigration(wipnoteDir, dryRun)
	if err != nil {
		return err
	}
	if dryRun {
		fmt.Printf("\nDry run: %d card(s) would be migrated\n", migrated)
		return nil
	}
	fmt.Printf("\nMigrated %d / skipped %d / errors %d\n", migrated, skipped, errCount)
	return nil
}

// runArchCardMigration is the reusable core for arch-card migration.
// It walks wipnoteDir/arch/*.md, ingests each card into the HTML ledger, and
// removes the .md file on success. It is called by both `wipnote migrate
// arch-cards` and `wipnote clean`. Returns per-item counts; progress lines are
// printed to stdout as each card is processed.
func runArchCardMigration(wipnoteDir string, dryRun bool) (migrated, skipped, errCount int, err error) {
	archDir := filepath.Join(wipnoteDir, "arch")
	entries, rdErr := os.ReadDir(archDir)
	if rdErr != nil {
		if os.IsNotExist(rdErr) {
			fmt.Println("  arch-cards: no .wipnote/arch/ directory — nothing to migrate.")
			return 0, 0, 0, nil
		}
		return 0, 0, 0, fmt.Errorf("read arch dir: %w", rdErr)
	}

	var mdFiles []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".md" {
			mdFiles = append(mdFiles, filepath.Join(archDir, e.Name()))
		}
	}

	if len(mdFiles) == 0 {
		fmt.Println("  arch-cards: no .md arch cards found — nothing to migrate.")
		return 0, 0, 0, nil
	}

	// Build the set of slugs already in the ledger for idempotency.
	ledgerSlugs := make(map[string]bool)
	if existing, readErr := corearch.ReadLedger(corearch.LedgerPath(wipnoteDir)); readErr == nil {
		for _, c := range existing {
			ledgerSlugs[c.Name] = true
		}
	}

	store, openErr := corearch.NewStore(wipnoteDir)
	if openErr != nil {
		return 0, 0, 0, fmt.Errorf("open arch store: %w", openErr)
	}

	for _, path := range mdFiles {
		switch migrateArchCard(store, path, ledgerSlugs, dryRun) {
		case archCardMigrated:
			migrated++
		case archCardSkipped:
			skipped++
		default:
			errCount++
		}
	}
	return migrated, skipped, errCount, nil
}

type archCardOutcome int

const (
	archCardFailed archCardOutcome = iota
	archCardSkipped
	archCardMigrated
)

// migrateArchCard moves one .md card into the ledger and prints its outcome. It
// adds the card to ledgerSlugs, the slugs the ledger already holds.
func migrateArchCard(store *corearch.Store, path string, ledgerSlugs map[string]bool, dryRun bool) archCardOutcome {
	card, err := corearch.ParseFile(path)
	if err != nil {
		fmt.Printf("  arch-cards  %s: ERROR parsing: %v\n", filepath.Base(path), err)
		return archCardFailed
	}
	// Advisory path warnings (non-blocking).
	for _, w := range corearch.ValidatePaths(card.Paths) {
		fmt.Printf("  arch-cards  %s: WARNING %s\n", card.Name, w)
	}
	if ledgerSlugs[card.Name] {
		fmt.Printf("  arch-cards  %s: skipped (already in ledger)\n", card.Name)
		return archCardSkipped
	}
	if dryRun {
		fmt.Printf("  arch-cards  %s: would-migrate -> architecture.html\n", card.Name)
		return archCardMigrated
	}
	if err := store.CreateFromFile(card, path); err != nil {
		fmt.Printf("  arch-cards  %s: ERROR %v\n", card.Name, err)
		return archCardFailed
	}
	ledgerSlugs[card.Name] = true
	fmt.Printf("  arch-cards  %s: migrated\n", card.Name)
	return archCardMigrated
}

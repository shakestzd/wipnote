// Package retention implements the session data retention policy for wipnote.
//
// On serve startup and every 24h it walks .wipnote/sessions/, finds sessions
// whose DB status is 'completed' and whose completed_at is older than
// WIPNOTE_SESSION_RETAIN_DAYS (default 30), archives events.ndjson into
// .wipnote/archive/<yyyy-mm>/<sid>.tar.gz and its other files into
// .wipnote/session-files/<sid>.tar.gz, and removes the live session dir.
//
// Dry-run mode (WIPNOTE_RETENTION_DRYRUN=1) logs intended actions without
// moving any files.
package retention

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/sessionledger"
)

const (
	defaultRetainDays = 30
	runInterval       = 24 * time.Hour
)

// Run executes one retention pass over .wipnote/sessions/.
// It queries the DB for completed sessions older than the retention window,
// archives events.ndjson, and removes the live session directory.
// When dryRun is true, actions are logged but no files are moved.
func Run(database *sql.DB, wipnoteDir string, dryRun bool) error {
	retainDays := retainDaysFromEnv()
	cutoff := time.Now().UTC().Add(-time.Duration(retainDays) * 24 * time.Hour)

	rows, err := database.Query(`
		SELECT session_id, completed_at
		FROM sessions
		WHERE status = 'completed'
		  AND completed_at IS NOT NULL
		  AND completed_at < ?
		ORDER BY completed_at ASC`,
		cutoff.Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("retention query: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var sessionID, completedAtStr string
		if err := rows.Scan(&sessionID, &completedAtStr); err != nil {
			continue
		}
		completedAt, err := time.Parse(time.RFC3339, completedAtStr)
		if err != nil {
			continue
		}
		if err := archiveSession(wipnoteDir, sessionID, completedAt, dryRun); err != nil {
			fmt.Fprintf(os.Stderr, "retention: archive session %s: %v\n", sessionID, err)
		}
	}
	return rows.Err()
}

// Sweep runs a full disk-retention pass over a project's .wipnote/ dir:
//  1. log rotation/cap for serve-auto.log, serve-<id>.log, and debug.log,
//  2. the DB-status='completed' archive pass (Run), and
//  3. the ndjson coverage sweep for inactive+ingested sessions that never
//     reached completed_at (crashed / disconnected / stale-active).
//
// It is cheap, idempotent, and fail-safe — every step degrades to a no-op on
// error and never deletes un-ingested or active-session data. activeSessionID
// may be "" when no live session is known (e.g. manual `wipnote prune`).
// Returns the SweepResult from the ndjson pass for caller reporting.
func Sweep(database *sql.DB, wipnoteDir, activeSessionID string, dryRun bool) (SweepResult, error) {
	projectDir := filepath.Dir(wipnoteDir)
	cfg := LoadConfig(projectDir)

	if n, err := rotateProjectLogs(wipnoteDir, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "retention: log rotation: %v\n", err)
	} else if n > 0 {
		fmt.Fprintf(os.Stderr, "retention: reclaimed %d bytes from oversized logs\n", n)
	}

	if database != nil {
		if err := Run(database, wipnoteDir, dryRun); err != nil {
			fmt.Fprintf(os.Stderr, "retention: completed-session archive: %v\n", err)
		}
	}

	return SweepNDJSON(wipnoteDir, activeSessionID, cfg, dryRun)
}

// StartLoop runs an initial retention pass at startup, then repeats every 24h.
// It returns immediately and runs in the background until ctx is cancelled.
func StartLoop(ctx context.Context, database *sql.DB, wipnoteDir string) {
	dryRun := os.Getenv("WIPNOTE_RETENTION_DRYRUN") == "1"
	go func() {
		// Run once at startup.
		if _, err := Sweep(database, wipnoteDir, "", dryRun); err != nil {
			fmt.Fprintf(os.Stderr, "retention: startup pass: %v\n", err)
		}
		ticker := time.NewTicker(runInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := Sweep(database, wipnoteDir, "", dryRun); err != nil {
					fmt.Fprintf(os.Stderr, "retention: periodic pass: %v\n", err)
				}
			}
		}
	}()
}

// archiveSession archives what the session's folder holds and then removes the
// folder. The events go to .wipnote/archive/<yyyy-mm>/<sid>.tar.gz, which git may
// hold. The other files stay private, in .wipnote/session-files/<sid>.tar.gz.
// It validates the session ID before joining it into any filesystem path,
// making this the enforcement choke point for all callers (Run, ArchiveSession,
// and any future caller of this helper).
func archiveSession(wipnoteDir, sessionID string, completedAt time.Time, dryRun bool) error {
	if err := ValidateSessionID(sessionID); err != nil {
		return fmt.Errorf("invalid session ID: %w", err)
	}
	sessDir := filepath.Join(wipnoteDir, "sessions", sessionID)

	if !dryRun {
		// Two runs at once could each take the other's half-removed folder for all
		// there is to archive.
		release, err := filelock.GuardStrict(filepath.Join(wipnoteDir, "session-archive"))
		if err != nil {
			return fmt.Errorf("lock the session archive: %w", err)
		}
		defer release()
	}

	info, err := os.Stat(sessDir)
	if err != nil {
		return nil // nothing to archive
	}
	// One listing decides everything. A file made later, events too, stays.
	held, err := listSessionDir(sessDir)
	if err != nil {
		return fmt.Errorf("list session dir: %w", err)
	}
	hasEvents := slices.ContainsFunc(held, func(e sessionEntry) bool { return e.rel == eventsName })
	if !hasEvents {
		completedAt = info.ModTime()
	} else if !indexerCaughtUp(sessDir, filepath.Join(sessDir, eventsName)) {
		return nil // indexer still processing — skip this cycle
	}

	// Never "" here, so an ID stays known after its folder is gone.
	archivePath := filesArchivePath(wipnoteDir, sessionID)
	if hasEvents {
		archivePath = archivePathFor(wipnoteDir, sessionID, completedAt)
	}
	if dryRun {
		fmt.Printf("retention: [dry-run] would archive %s -> %s\n", sessDir, archivePath)
		fmt.Printf("retention: [dry-run] would remove %s\n", sessDir)
		return nil
	}

	if err := archiveListed(wipnoteDir, sessionID, archivePath, held); err != nil {
		return err
	}
	beforeRemoval()
	if err := removeListed(held); err != nil {
		return fmt.Errorf("session %s is archived, but its folder stays: %w", sessionID, err)
	}

	// Enrich the session's canonical ledger row with where its raw events went.
	// This is the moment the live directory stops existing, so it is the last
	// point at which anything knows the tarball's location; without it the row
	// survives but the pointer back to the detail does not.
	//
	// completedAt is events.ndjson's mtime — the last observed activity — which
	// is the best end time available here and the only one the tarball itself
	// preserves. Enrich never overwrites an end already stamped by SessionEnd.
	recordArchiveInLedger(wipnoteDir, sessionID, archivePath, completedAt)

	return nil
}

// recordArchiveInLedger writes the archive location onto the session's row,
// creating the row when the session predates the ledger. Best-effort: retention
// reclaims disk and must not fail because canonical history could not be
// updated, and it runs fire-and-forget from the SessionStart sweep where there
// is nowhere to report an error to.
func recordArchiveInLedger(wipnoteDir, sessionID, archivePath string, completedAt time.Time) {
	store := sessionledger.NewStore(wipnoteDir)
	rel := archivePath
	if r, err := filepath.Rel(filepath.Dir(wipnoteDir), archivePath); err == nil {
		rel = filepath.ToSlash(r)
	}
	_, _ = store.Enrich(sessionID, sessionledger.Enrichment{
		ArchivePath: rel,
		EndedAt:     completedAt,
		// completedAt is events.ndjson's mtime — the last write to the session's
		// own event log, so a genuine last-activity signal. It is NOT the tarball
		// mtime, which is merely when this function ran.
		EndSource: sessionledger.EndSourceLastActivity,
	})
}

// indexerCaughtUp returns true when the indexer has fully processed the
// events.ndjson file (offset == file size). Prevents archiving data that
// hasn't been indexed yet.
func indexerCaughtUp(sessDir, eventsFile string) bool {
	offsetData, err := os.ReadFile(filepath.Join(sessDir, ".index-offset"))
	if err != nil {
		return false // no checkpoint means indexer hasn't started
	}
	offset, err := strconv.ParseInt(string(offsetData), 10, 64)
	if err != nil {
		return false
	}
	info, err := os.Stat(eventsFile)
	if err != nil {
		return false
	}
	return offset >= info.Size()
}

// ValidateSessionID rejects session IDs that could cause path traversal when
// joined with a base directory. It requires that the ID contains no path
// separators ('/' or '\'), is not "." or "..", and that filepath.Base(sessionID)
// equals the sessionID itself. Returns a descriptive error on rejection.
func ValidateSessionID(sessionID string) error {
	if sessionID == "" {
		return fmt.Errorf("session ID must not be empty")
	}
	if sessionID == "." || sessionID == ".." {
		return fmt.Errorf("invalid session ID %q: . and .. are not allowed", sessionID)
	}
	if strings.ContainsAny(sessionID, `/\`) {
		return fmt.Errorf("invalid session ID %q: path separators are not allowed", sessionID)
	}
	if filepath.IsAbs(sessionID) {
		return fmt.Errorf("invalid session ID %q: absolute paths are not allowed", sessionID)
	}
	if filepath.Base(sessionID) != sessionID {
		return fmt.Errorf("invalid session ID %q: must be a plain filename with no directory components", sessionID)
	}
	return nil
}

// ArchiveSession is the exported entry-point for archiving a single session on
// demand (e.g. `wipnote session archive <id>`). It delegates to archiveSession
// using the session's mtime as the timestamp for the archive subdirectory, and
// honours dryRun. Returns an error when the session dir does not exist, when the
// indexer has not yet caught up (un-ingested data would be lost), or when the
// underlying tar/remove operations fail.
//
// The caller is responsible for ensuring the session is not the active session
// before calling this function — ArchiveSession does not check.
func ArchiveSession(wipnoteDir, sessionID string, dryRun bool) error {
	if err := ValidateSessionID(sessionID); err != nil {
		return err
	}
	sessDir := filepath.Join(wipnoteDir, "sessions", sessionID)
	eventsFile := filepath.Join(sessDir, "events.ndjson")

	// Determine the timestamp to use for the archive subdirectory. Prefer the
	// mtime of events.ndjson; fall back to now when the file is absent (empty
	// session dir case — archiveSession will handle clean-up).
	ts := time.Now()
	if info, err := os.Stat(eventsFile); err == nil {
		ts = info.ModTime()
	}

	return archiveSession(wipnoteDir, sessionID, ts, dryRun)
}

// IndexerCaughtUp reports whether the indexer has fully consumed events.ndjson
// for the given session directory (i.e. the .index-offset marker equals the
// file size). Exported for use by `wipnote session prune`.
func IndexerCaughtUp(sessDir, eventsFile string) bool {
	return indexerCaughtUp(sessDir, eventsFile)
}

// SessionDir returns the absolute path of the live session directory for sid.
// Returns an empty string if sid fails ValidateSessionID.
func SessionDir(wipnoteDir, sid string) string {
	if ValidateSessionID(sid) != nil {
		return ""
	}
	return filepath.Join(wipnoteDir, "sessions", sid)
}

// retainDaysFromEnv reads WIPNOTE_SESSION_RETAIN_DAYS, defaulting to 30.
func retainDaysFromEnv() int {
	if v := os.Getenv("WIPNOTE_SESSION_RETAIN_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return defaultRetainDays
}

// ExtractArchive extracts a session's archives, the one with its events and the
// private one with its other files, back into
// .wipnote/sessions/<sid>/ so the indexer can pick it up on next replay. A live
// file is never overwritten: one that differs is an error, after the rest is back.
func ExtractArchive(wipnoteDir, sessionID string) error {
	paths, err := findArchives(wipnoteDir, sessionID)
	if err != nil {
		return fmt.Errorf("find archive for session %s: %w", sessionID, err)
	}
	if len(paths) == 0 {
		return fmt.Errorf("archive not found for session %s: %w", sessionID, fs.ErrNotExist)
	}
	sessDir := filepath.Join(wipnoteDir, "sessions", sessionID)
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		return fmt.Errorf("create session dir: %w", err)
	}
	var kept error
	for _, path := range paths {
		kept = errors.Join(kept, extractTarGz(path, filepath.Join(wipnoteDir, "sessions")))
	}
	return kept
}

// FindArchive is the path of an archive of sessionID, or "" when it has none. A
// folder it cannot read is an error, because the archive may be in there.
func FindArchive(wipnoteDir, sessionID string) (string, error) {
	paths, err := findArchives(wipnoteDir, sessionID)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// findArchives is the session's archives that exist: of its events, then of its
// other files.
func findArchives(wipnoteDir, sessionID string) ([]string, error) {
	if ValidateSessionID(sessionID) != nil {
		return nil, nil
	}
	var paths []string
	events, err := findArchive(filepath.Join(wipnoteDir, "archive"), sessionID)
	if err == nil {
		paths = append(paths, events)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	files := filesArchivePath(wipnoteDir, sessionID)
	if _, err := os.Stat(files); err == nil {
		paths = append(paths, files)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("look for the session's files: %w", err)
	}
	return paths, nil
}

// findArchive searches month subdirectories under archiveRoot for <sid>.tar.gz.
// A session archived again in a later month has two, and the last one wins.
// It returns fs.ErrNotExist only when every folder could be searched.
func findArchive(archiveRoot, sessionID string) (string, error) {
	target := sessionID + ".tar.gz"
	entries, err := os.ReadDir(archiveRoot)
	if err != nil {
		return "", fmt.Errorf("read archive dir: %w", err)
	}
	var unread error
	for _, e := range slices.Backward(entries) {
		if !e.IsDir() {
			continue
		}
		candidate := filepath.Join(archiveRoot, e.Name(), target)
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			unread = fmt.Errorf("look in archive dir: %w", err)
		}
	}
	if unread != nil {
		return "", unread
	}
	return "", fmt.Errorf("archive not found for session %s: %w", sessionID, fs.ErrNotExist)
}

// extractTarGz extracts all entries from a .tar.gz file into destDir. It leaves
// files alone that are there already, and reports those that differ.
func extractTarGz(archivePath, destDir string) (kept error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("gzip reader: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar entry: %w", err)
		}

		target := filepath.Join(destDir, filepath.Clean("/"+hdr.Name))
		if !strings.HasPrefix(target, filepath.Clean(destDir)+string(os.PathSeparator)) {
			return fmt.Errorf("tar entry %q escapes destination directory", hdr.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("mkdir for %s: %w", hdr.Name, err)
		}

		differs, err := extractFile(target, hdr, tr)
		if err != nil {
			return err
		}
		kept = errors.Join(kept, differs)
	}
	return kept
}

// extractFile writes one archived file. When target is there already it stays,
// and differs says so if it is not what the archive holds.
func extractFile(target string, hdr *tar.Header, saved io.Reader) (differs, err error) {
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_EXCL, hdr.FileInfo().Mode().Perm()|0o600)
	if errors.Is(err, fs.ErrExist) {
		live, liveErr := os.ReadFile(target)
		want, err := io.ReadAll(saved)
		if err := errors.Join(liveErr, err); err != nil {
			return nil, fmt.Errorf("compare %s: %w", target, err)
		}
		if !bytes.Equal(live, want) {
			differs = fmt.Errorf("%s was kept: it differs from the archive", target)
		}
		return differs, nil
	}
	if err != nil {
		return nil, fmt.Errorf("create %s: %w", target, err)
	}
	_, err = io.Copy(out, saved)
	if err := errors.Join(err, out.Close()); err != nil {
		// A part of a file would pass for a live one at the next restore.
		return nil, errors.Join(fmt.Errorf("extract %s: %w", hdr.Name, err), os.Remove(target))
	}
	return nil, nil
}

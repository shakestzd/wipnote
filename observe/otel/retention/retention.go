// Package retention implements the session data retention policy for wipnote.
//
// Each retention pass walks .wipnote/sessions/, finds sessions
// whose DB status is 'completed' and whose completed_at is older than
// WIPNOTE_SESSION_RETAIN_DAYS (default 30), archives events.ndjson into
// .wipnote/archive/<yyyy-mm>/<sid>.tar.gz, and removes the archived file and its marker.
//
// Dry-run mode (WIPNOTE_RETENTION_DRYRUN=1) logs intended actions without
// moving any files.
package retention

import (
	"archive/tar"
	"compress/gzip"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/sessionledger"
)

const (
	defaultRetainDays = 30
)

// Run executes one retention pass over .wipnote/sessions/.
// It queries the DB for completed sessions older than the retention window,
// archives events.ndjson, and removes the archived file and its marker.
// It skips activeSessionID: a resumed session can still have an old completed row.
// When dryRun is true, actions are logged but no files are moved.
func Run(database *sql.DB, wipnoteDir, activeSessionID string, dryRun bool) error {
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
		if activeSessionID != "" && sessionID == activeSessionID {
			continue
		}
		completedAt, err := time.Parse(time.RFC3339, completedAtStr)
		if err != nil {
			continue
		}
		if _, err := archiveSession(wipnoteDir, sessionID, completedAt, dryRun); err != nil {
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
// may be "" when no live session is known.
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
		if err := Run(database, wipnoteDir, activeSessionID, dryRun); err != nil {
			fmt.Fprintf(os.Stderr, "retention: completed-session archive: %v\n", err)
		}
	}

	return SweepNDJSON(wipnoteDir, activeSessionID, cfg, dryRun)
}

// archiveSession archives events.ndjson for the given session into
// .wipnote/archive/<yyyy-mm>/<sid>.tar.gz, then removes the archived file and its marker.
// It validates the session ID before joining it into any filesystem path,
// making this the enforcement choke point for all callers (Run, ArchiveSession,
// and any future caller of this helper). archived is false when it skipped the
// session: no events, an indexer that is still behind, or a dry run.
func archiveSession(wipnoteDir, sessionID string, completedAt time.Time, dryRun bool) (archived bool, err error) {
	if err := ValidateSessionID(sessionID); err != nil {
		return false, fmt.Errorf("invalid session ID: %w", err)
	}
	sessDir := filepath.Join(wipnoteDir, "sessions", sessionID)
	eventsFile := filepath.Join(sessDir, "events.ndjson")

	if err := refuseLink(sessDir); err != nil {
		return false, err
	}
	// Nothing to archive if session dir or events file doesn't exist.
	before, err := os.Stat(eventsFile)
	if os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("stat events file: %w", err)
	}

	if !indexerCaughtUp(sessDir, eventsFile) {
		return false, nil // indexer still processing — skip this cycle
	}

	archiveDir := filepath.Join(wipnoteDir, "archive", completedAt.Format("2006-01"))
	archivePath := filepath.Join(archiveDir, sessionID+".tar.gz")

	if dryRun {
		fmt.Printf("retention: [dry-run] would archive %s -> %s\n", eventsFile, archivePath)
		fmt.Printf("retention: [dry-run] would remove %s and its .index-offset marker\n", eventsFile)
		return false, nil
	}

	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return false, fmt.Errorf("create archive dir: %w", err)
	}

	archivePath, err = writeArchivePart(archivePath, sessionID, eventsFile)
	if err != nil {
		return false, fmt.Errorf("write archive: %w", err)
	}

	if err := removeArchived(sessDir, archivePath, before); err != nil {
		return false, err
	}

	// completedAt is events.ndjson's mtime — the last observed activity — which
	// is the best end time available here and the only one the tarball itself
	// preserves. Enrich never overwrites an end already stamped by SessionEnd.
	recordArchiveInLedger(wipnoteDir, sessionID, archivePath, completedAt)
	return true, nil
}

// recordArchiveInLedger writes the archive location onto the session's row,
// creating the row when the session predates the ledger. Best-effort: retention
// reclaims disk and must not fail because canonical history could not be
// updated. It reports the failure on stderr, as the sweep does for an archive.
func recordArchiveInLedger(wipnoteDir, sessionID, archivePath string, completedAt time.Time) {
	store := sessionledger.NewStore(wipnoteDir)
	rel := archivePath
	if r, err := filepath.Rel(filepath.Dir(wipnoteDir), archivePath); err == nil {
		rel = filepath.ToSlash(r)
	}
	_, err := store.Enrich(sessionID, sessionledger.Enrichment{
		ArchivePath: rel,
		EndedAt:     completedAt,
		// completedAt is events.ndjson's mtime — the last write to the session's
		// own event log, so a genuine last-activity signal. It is NOT the tarball
		// mtime, which is merely when this function ran.
		EndSource: sessionledger.EndSourceLastActivity,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "retention: session %s is archived in %s, but its ledger row was not updated: %v\n", sessionID, rel, err)
	}
}

func compressEvents(f io.Writer, sessionID, eventsFile string) error {
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)

	src, err := os.Open(eventsFile)
	if err != nil {
		return fmt.Errorf("open events file: %w", err)
	}
	defer src.Close()

	info, err := src.Stat()
	if err != nil {
		return fmt.Errorf("stat events file: %w", err)
	}

	hdr := &tar.Header{
		Name:    sessionID + "/events.ndjson",
		Mode:    0o644,
		Size:    info.Size(),
		ModTime: info.ModTime(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return fmt.Errorf("write tar header: %w", err)
	}
	if _, err := io.Copy(tw, src); err != nil {
		return fmt.Errorf("copy events data: %w", err)
	}

	if err := tw.Close(); err != nil {
		return fmt.Errorf("finalize tar: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("finalize gzip: %w", err)
	}
	return nil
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
// honours dryRun. Missing or partially indexed telemetry stays untouched.
//
// The caller is responsible for ensuring the session is not the active session
// before calling this function — ArchiveSession does not check.
func ArchiveSession(wipnoteDir, sessionID string, dryRun bool) (archived bool, err error) {
	if err := ValidateSessionID(sessionID); err != nil {
		return false, err
	}
	sessDir := filepath.Join(wipnoteDir, "sessions", sessionID)
	eventsFile := filepath.Join(sessDir, "events.ndjson")

	// Determine the timestamp to use for the archive subdirectory. Prefer the
	// mtime of events.ndjson; fall back to now when the file is absent.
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

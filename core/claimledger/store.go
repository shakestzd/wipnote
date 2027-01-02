package claimledger

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/fsprobe"
)

// DirName is the git-tracked directory holding the claim ledger shards.
//
// It is deliberately NOT under .wipnote/sessions/: that tree is gitignored
// runtime telemetry, so a ledger placed there would vanish on a fresh clone —
// which would defeat the entire point of recording durable claim history.
const DirName = "claims"

// ArchiveFilename is the compacted ledger holding episodes rolled up out of
// closed sessions' shards. It lives in the same directory and is read by the
// same reader, so archived episodes stay queryable.
const ArchiveFilename = "archive.html"

// shardPrefix namespaces per-session shard filenames so no session ID can ever
// produce a file that collides with ArchiveFilename.
const shardPrefix = "sess-"

// ErrNoOpenEpisode is returned by Close when the ledger holds no open episode
// matching the given session/agent/work item. Callers treat it as benign: it
// means the episode was already closed (a repeated complete, or a reconcile
// that ran first), not that anything failed.
var ErrNoOpenEpisode = errors.New("claimledger: no open episode")

// OnCommit, when non-nil, is invoked after a successful ledger mutation with
// the wipnote dir, the repo-relative path of the file that changed, and the
// transition verb. cmd/wipnote sets it to the commit-queue producer so ledger
// writes get committed like every other canonical artifact.
//
// It is a package-level seam (the same shape as core/hooks.ReapCollectorFn)
// because core/ may not import internal/commitqueue, while every writer — CLI
// and hook handler alike — runs inside the wipnote binary that does.
var OnCommit func(wipnoteDir, relPath, action string)

// Store reads and writes the claim ledger for one project.
type Store struct {
	wipnoteDir string
	dir        string
}

// NewStore returns a Store rooted at the claims subdirectory of wipnoteDir.
// The directory is created lazily on first write, not here — a read-only
// consumer must not leave an empty directory behind.
func NewStore(wipnoteDir string) *Store {
	return &Store{wipnoteDir: wipnoteDir, dir: filepath.Join(wipnoteDir, DirName)}
}

// Dir returns the absolute path to the claims directory.
func (s *Store) Dir() string { return s.dir }

// ShardPath returns the ledger file for a root session.
func (s *Store) ShardPath(rootSessionID string) string {
	return filepath.Join(s.shardDir(), shardPrefix+slugify(rootSessionID)+".html")
}

// ArchivePath returns the compacted archive ledger path.
func (s *Store) ArchivePath() string { return filepath.Join(s.dir, ArchiveFilename) }

// RelPath returns path relative to the repo root (the parent of .wipnote), for
// git staging and commit intents. Absolute host paths must never leak into
// wipnote descriptions or commit messages, so callers use this, not the
// absolute path.
func (s *Store) RelPath(path string) string {
	repoRoot := filepath.Dir(s.wipnoteDir)
	if rel, err := filepath.Rel(repoRoot, path); err == nil {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(filepath.Join(filepath.Base(s.wipnoteDir), DirName, filepath.Base(path)))
}

// slugify maps a session ID onto a safe single path component. Session IDs are
// UUIDs in practice, but they arrive from harness payloads and environment
// variables, so anything outside the allowlist — including "/" and ".." — is
// folded to "-" rather than trusted into a path.
func slugify(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := b.String()
	if strings.Trim(out, "-") == "" {
		return "unknown"
	}
	return out
}

// NewEpisodeID mints a fragment-safe episode identifier.
func NewEpisodeID() string { return "ep-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16] }

// Open returns the current episode and whether it wrote a row. Renewing
// the newest open claim for this session and agent writes nothing. Switching
// back releases the older episode and appends its replacement in one locked
// rewrite. Switches advance by at least one on-disk nanosecond, even on a tie.
func (s *Store) Open(rootSessionID string, e Episode, sharing ...Sharing) (Episode, bool, error) {
	var result Episode
	var opened bool
	err := s.WithItems([]string{e.WorkItemID}, func(open OpenFunc) error {
		var err error
		result, opened, err = open(rootSessionID, e, sharing...)
		return err
	})
	return result, opened, err
}

// Close records the END of the open episode for (session, agent, work item).
//
// This is a read-modify-write: the row is updated IN PLACE so one episode stays
// one row. It is rarer than Open by construction (an episode is opened before
// it can be closed, and renewals open nothing), so paying the serialize cost
// here keeps it off the frequent path.
//
// Returns ErrNoOpenEpisode when nothing matched.
func (s *Store) Close(rootSessionID, sessionID, agentID, workItemID string, outcome Outcome, endedAt time.Time) (Episode, error) {
	return s.CloseForSwitch(rootSessionID, sessionID, agentID, workItemID, outcome, endedAt, "")
}

// Shards returns the per-session shard paths, sorted, excluding the archive.
// Inside a container worker they are its own shards plus the shared ones it
// has none of its own for (read only).
func (s *Store) Shards() ([]string, error) {
	shared, err := shardsIn(s.dir)
	if err != nil {
		return nil, err
	}
	own, ok := ownDir(s.wipnoteDir)
	if !ok {
		return shared, nil
	}
	mine, err := shardsIn(own)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, p := range mine {
		have[filepath.Base(p)] = true
	}
	for _, p := range shared {
		if !have[filepath.Base(p)] {
			mine = append(mine, p)
		}
	}
	return mine, nil
}

func shardsIn(dir string) ([]string, error) {
	fsprobe.Touch(fsprobe.OpRead, dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("claimledger: read %s: %w", dir, err)
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".html") || !strings.HasPrefix(name, shardPrefix) {
			continue
		}
		out = append(out, filepath.Join(dir, name))
	}
	return out, nil
}

// Files returns every ledger file to read, shards plus the archive. This is the
// set the reindex pass ingests — archived episodes are read by exactly the same
// code path as live ones, which is what keeps them queryable.
func (s *Store) Files() ([]string, error) {
	files, err := s.Shards()
	if err != nil {
		return nil, err
	}
	archive := s.ArchivePath()
	if _, statErr := os.Stat(archive); statErr == nil {
		files = append(files, archive)
	}
	return files, nil
}

// RootSessionOf returns the SLUGIFIED root session key encoded in a shard's
// filename, or "" when the path is not a shard. It is a fallback identity only
// — see rawRootSession, which prefers the unslugified ID recorded in the rows.
func RootSessionOf(path string) string {
	base := filepath.Base(path)
	if !strings.HasPrefix(base, shardPrefix) || !strings.HasSuffix(base, ".html") {
		return ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(base, shardPrefix), ".html")
}

// rawRootSession returns the shard's root session ID as it was actually
// observed, taken from the rows rather than reconstructed from the filename.
//
// This distinction is load-bearing: slugify is lossy, so a filename cannot be
// turned back into a session ID, and callers that hand the result to the
// sessions/claims tables (liveness checks, reconcile, archive eligibility)
// would silently miss every session whose ID contained a folded character.
// Falls back to the filename key when the shard has no rows to read it from.
func rawRootSession(shardPath string, episodes []Episode) string {
	for _, e := range episodes {
		if e.RootSessionID != "" {
			return e.RootSessionID
		}
	}
	for _, e := range episodes {
		if e.SessionID != "" {
			return e.SessionID
		}
	}
	return RootSessionOf(shardPath)
}

// LatestOpen reads a shard in ledger order, newest first.
func LatestOpen(rows []Episode, session, agent string) Episode {
	if i := latestOpen(rows, session, agent, nil); i >= 0 {
		return rows[i]
	}
	return Episode{}
}

func latestOpen(rows []Episode, session, agent string, item *string) int {
	for i := len(rows) - 1; i >= 0; i-- {
		e := rows[i]
		if e.IsOpen() && e.SessionID == session && e.AgentID == agent && (item == nil || e.WorkItemID == *item) {
			return i
		}
	}
	return -1
}

func (s *Store) notify(path, action string) {
	if OnCommit == nil || containerwrite.Active() { // the host commits the folded shard
		return
	}
	OnCommit(s.wipnoteDir, s.RelPath(path), action)
}

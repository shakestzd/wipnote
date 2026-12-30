package scratch

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// SessionImport reports what an import did for one session.
type SessionImport struct {
	SessionID string
	Gone      bool           // the scratchpad its manifest names no longer exists
	Unproven  bool           // nothing ties that folder to the session: nothing was copied
	Saved     int            // files copied, or that a dry run would copy
	Skipped   map[string]int // files listed and not copied, by Skip reason
	Failed    []error        // copies that could not be written
}

// Import runs one pass for every session of the store whose scratchpad still
// exists, and saves what earlier passes only listed. It opens the folder each
// manifest records and no other, and only when usedBy ties it to the session. A
// person waits for it, so it has no time or file-count limit; every other limit
// of a Stop pass holds. A dry run counts the same and writes nothing. The error
// names what failed, beside the result of every manifest that could be read.
func Import(storeDir string, dryRun bool) ([]SessionImport, error) {
	lim := defaultLimits()
	lim.maxFiles, lim.budget = math.MaxInt, math.MaxInt64
	var done []SessionImport
	err := eachManifest(storeDir, func(session string, m Manifest) error {
		got := SessionImport{SessionID: session}
		var err error
		switch {
		case m.ScratchpadDir == "" || !isRealDir(m.ScratchpadDir):
			got.Gone = true
		case !usedBy(m.ScratchpadDir, session, m.Files):
			got.Unproven = true
		default:
			var res Result
			res, err = capture(Request{StoreDir: storeDir, SessionID: session, ScratchpadDir: m.ScratchpadDir, dryRun: dryRun}, lim)
			got.Saved, got.Skipped, got.Failed = res.Saved, res.Skipped, res.Failed
		}
		done = append(done, got)
		return err
	})
	return done, err
}

// usedBy reports whether dir can be tied to the session: the session id is a
// folder in its path, or it still holds a file the session recorded, with the
// same size and time. Why: a manifest is a file on disk, and one that names any
// other folder must not copy that folder into the store.
func usedBy(dir, session string, recorded []Row) bool {
	if slices.Contains(strings.Split(filepath.ToSlash(filepath.Clean(dir)), "/"), session) {
		return true
	}
	root, err := os.OpenRoot(dir) // a recorded path cannot lead out of it
	if err != nil {
		return false
	}
	defer root.Close()
	return slices.ContainsFunc(recorded, func(r Row) bool {
		info, err := root.Lstat(filepath.FromSlash(r.Path))
		return err == nil && info.Mode().IsRegular() && info.Size() == r.Size && stamp(info.ModTime()) == r.MTime
	})
}

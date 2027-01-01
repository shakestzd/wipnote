package scratch

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
)

// This file is the one place that relies on the harness's temp layout:
//
//	<temp root>/claude-<uid>/<encoded working folder>/<session id>/scratchpad

// TempRoot is the folder that holds the harness's temp folders:
// CLAUDE_CODE_TMPDIR when it is set, or the system's own.
func TempRoot() string {
	if dir := os.Getenv("CLAUDE_CODE_TMPDIR"); dir != "" {
		return dir
	}
	if runtime.GOOS == "darwin" {
		return "/private/tmp"
	}
	return "/tmp"
}

// LocateRequest says whose scratchpads to find.
type LocateRequest struct {
	StoreDir string
	TempRoot string
	UID      int
	Folders  []string // the project folder and its worktrees
}

// UserDir is the temp folder of the request's user.
func (r LocateRequest) UserDir() string {
	return filepath.Join(r.TempRoot, "claude-"+strconv.Itoa(r.UID))
}

// Location is where one known session's scratchpad is.
type Location struct {
	SessionID string
	Dir       string   // "" when the scratchpad is gone
	Others    []string // older scratchpads of the same session, not chosen
}

// Locate finds the scratchpad of every session the store knows, by session
// id. A manifest's recorded path is used when there is one. For any other
// session it looks for the session's own folder below the temp folders named
// for the project, and never lists what else they hold. An error can come
// with locations, as from Drafts.
func Locate(req LocateRequest) ([]Location, error) {
	manifests, manifestErr := readManifests(req.StoreDir, "")
	recorded := map[string]string{}
	for _, m := range manifests {
		recorded[m.SessionID] = m.ScratchpadDir
	}
	ids, err := knownSessions(req.StoreDir)
	if err != nil {
		return nil, err
	}
	for id := range recorded {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	folders, err := req.projectFolders()
	if err != nil {
		return nil, err
	}
	var out []Location
	for _, id := range slices.Compact(ids) {
		l := Location{SessionID: id}
		if pad := recorded[id]; pad == "" {
			l.Dir, l.Others = newestPad(folders, id)
		} else if isRealDir(pad) {
			l.Dir = pad
		}
		out = append(out, l)
	}
	return out, manifestErr
}

// knownSessions are the ids in the store's sessions folder, where a session
// has a folder, a page, or both.
func knownSessions(storeDir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(storeDir, "sessions"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("scratch: list known sessions: %w", err)
	}
	var ids []string
	for _, e := range entries {
		id, isPage := strings.CutSuffix(e.Name(), ".html")
		if (e.IsDir() || isPage) && SafeSessionID(id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// projectFolders are the temp folders named for one of req.Folders, or for a
// folder whose name extends it after a separator, such as a worktree inside
// the project. The encoding turns / and - into the same character, so a
// neighbour like app-two can match app. The session id then decides.
func (r LocateRequest) projectFolders() ([]string, error) {
	entries, err := os.ReadDir(r.UserDir())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("scratch: list temp folders: %w", err)
	}
	var out []string
	for _, e := range entries {
		named := slices.ContainsFunc(r.Folders, func(folder string) bool {
			rest, ok := strings.CutPrefix(e.Name(), paths.EncodeProjectPath(folder))
			return ok && (rest == "" || rest[0] == '-')
		})
		if e.IsDir() && named {
			out = append(out, filepath.Join(r.UserDir(), e.Name()))
		}
	}
	return out, nil
}

// newestPad is the session's scratchpad below folders. A session that ran in
// two folders has two: one manifest describes one scratchpad, so the newer
// one is chosen and the others are returned for the caller to report.
func newestPad(folders []string, sessionID string) (dir string, others []string) {
	type pad struct {
		dir string
		at  time.Time
	}
	var pads []pad
	for _, f := range folders {
		session := filepath.Join(f, sessionID)
		dir := filepath.Join(session, "scratchpad")
		if !isRealDir(session) || !isRealDir(dir) {
			continue
		}
		if info, err := os.Lstat(dir); err == nil {
			pads = append(pads, pad{dir, info.ModTime()})
		}
	}
	if len(pads) == 0 {
		return "", nil
	}
	slices.SortStableFunc(pads, func(a, b pad) int { return cmp.Or(b.at.Compare(a.at), cmp.Compare(a.dir, b.dir)) })
	for _, p := range pads[1:] {
		others = append(others, p.dir)
	}
	return pads[0].dir, others
}

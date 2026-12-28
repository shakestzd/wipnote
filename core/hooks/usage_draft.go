package hooks

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// A draft is text the person typed in the old session's prompt box and never
// sent. A fresh start carries it to the new session's box, still unsent. Each
// launch has a draft file of its own and is told its name, so no launch takes
// or deletes another's. The new session's mod takes the draft, because only it
// can put text in the box. The claimed file stays until the box holds the text.

const (
	// HandoffDraftEnv names, to the orchestra mod of the session a launch
	// starts, that launch's draft file.
	HandoffDraftEnv = "WIPNOTE_HANDOFF_DRAFT"

	draftPrefix     = "draft-prompt."
	draftClaimedExt = ".claimed"
)

// SaveDraft stores text for one launch, readable by this user only, and returns
// the file's name.
func SaveDraft(projectDir, sessionID, text string) (file string, err error) {
	file = draftPrefix + uuid.New().String() + ".md"
	path, err := sessionFilePath(projectDir, sessionID, file)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		_ = os.Remove(path) // part of a draft is no draft
		return "", err
	}
	return file, nil
}

// ClaimDraft takes the draft in file of session source, atomically. The text is
// "" when it was taken or dropped before.
func ClaimDraft(projectDir, source, file string) (string, error) {
	path, err := draftPath(projectDir, source, file)
	if err != nil {
		return "", err
	}
	if err := os.Rename(path, path+draftClaimedExt); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	data, err := os.ReadFile(path + draftClaimedExt)
	return string(data), err
}

// DropDraft deletes the draft in file of session source: the claimed one once
// the box holds its text, or the one no session claimed. One that is not there
// is no error.
func DropDraft(projectDir, source, file string, claimed bool) error {
	path, err := draftPath(projectDir, source, file)
	if err != nil {
		return err
	}
	if claimed {
		path += draftClaimedExt
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func draftPath(projectDir, source, file string) (string, error) {
	id, ok := strings.CutPrefix(strings.TrimSuffix(file, ".md"), draftPrefix)
	if !ok || id == "" || !usableSessionID(source) || !usableSessionID(file) {
		return "", fmt.Errorf("%q of session %q is not a draft", file, source)
	}
	return filepath.Join(projectDir, ".wipnote", "sessions", source, file), nil
}

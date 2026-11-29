package oneshot

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/filelock"
)

// AntigravitySettingsPath is the per-user agy settings file, or "" when the
// home folder is unknown.
func AntigravitySettingsPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
}

// PreseedAntigravityTrust adds dir to trustedWorkspaces in the agy settings
// file, the list agy itself extends when a person picks "Yes, I trust this
// folder" (bug-dbcf915b). A spawn is the person's choice to run an agent in
// dir, so the worker starts with no trust dialog.
func PreseedAntigravityTrust(dir string) error {
	return preseedAntigravity(AntigravitySettingsPath(), dir)
}

// preseedAntigravity changes only the trustedWorkspaces key. Every other key
// keeps its value. A file that is not a JSON object is left alone.
func preseedAntigravity(path, dir string) error {
	abs, err := absFolder(dir)
	if err != nil {
		return err
	}
	if path == "" {
		return errors.New("agy trust: no settings path")
	}
	// No lock file: agy takes none, and one would be litter in its folder.
	// The write is a rename, so agy never reads half a file.
	settings := map[string]json.RawMessage{}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case len(bytes.TrimSpace(raw)) > 0:
		if err := json.Unmarshal(raw, &settings); err != nil || settings == nil {
			return fmt.Errorf("agy trust: %s is not a JSON object; it was left alone", path)
		}
	}
	var trusted []string
	if v, ok := settings["trustedWorkspaces"]; ok {
		if err := json.Unmarshal(v, &trusted); err != nil {
			return fmt.Errorf("agy trust: trustedWorkspaces in %s is not a list of folders; it was left alone", path)
		}
	}
	for _, t := range trusted {
		if t == abs {
			return nil // trusted already: write nothing
		}
	}
	list, err := json.Marshal(append(trusted, abs))
	if err != nil {
		return err
	}
	settings["trustedWorkspaces"] = list
	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return filelock.WriteFileAtomic(path, append(out, '\n'), 0o600)
}

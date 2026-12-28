package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// agyModeFlags are the agy flags that already decide how it asks for
// approval. Any of them keeps wipnote's --mode auto out.
var agyModeFlags = []string{"mode", "sandbox", "dangerously-skip-permissions"}

// AgyAutoMode puts --mode auto in front of an Antigravity worker's flags:
// nobody watches a delegated worker, so an approval prompt would stop it until
// a person finds its pane (bug-9ebfb576, owner decision 2026-12-28). boot calls
// it on every start and never records the result, so a resume that inherits
// the old run's flags does not pass the mode twice.
//
// It changes nothing when the flags choose a mode, when the settings file at
// settingsPath holds a saved agentMode (--mode would override it), or when
// help, the text of agy --help, does not list auto for --mode.
func AgyAutoMode(info Info, settingsPath string, help func() (string, error)) Info {
	if info.Harness != HarnessAntigravity || agyModeChosen(info.Flags) || agyModeSaved(settingsPath) {
		return info
	}
	if text, err := help(); err != nil || !agyListsAutoMode(text) {
		return info
	}
	info.Flags = append([]string{"--mode", "auto"}, info.Flags...)
	return info
}

// agyModeChosen reads flags up to a "--". agy takes one dash or two.
func agyModeChosen(flags []string) bool {
	for _, f := range flags {
		if f == "--" {
			return false
		}
		name, _, _ := strings.Cut(f, "=")
		if strings.HasPrefix(name, "-") && slices.Contains(agyModeFlags, strings.TrimLeft(name, "-")) {
			return true
		}
	}
	return false
}

// agyModeSaved reports whether the user's agy settings hold an agentMode. A
// file wipnote cannot read may hold one, so it counts as a choice.
func agyModeSaved(path string) bool {
	if path == "" {
		return false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return false
	}
	var settings map[string]json.RawMessage
	if json.Unmarshal(raw, &settings) != nil {
		return true
	}
	_, saved := settings["agentMode"]
	return saved
}

// agyListsAutoMode looks for the word auto on the --mode line of agy --help.
// An agy older than Auto mode lists --mode without it.
func agyListsAutoMode(help string) bool {
	for line := range strings.Lines(help) {
		words := strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(" \t\r\n(),", r) })
		if len(words) > 0 && words[0] == "--mode" {
			return slices.Contains(words, "auto")
		}
	}
	return false
}

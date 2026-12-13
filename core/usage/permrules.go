package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
)

// The Bash wrapper must never move a command out from under a deny or ask
// rule. Claude Code checks those rules against the rewritten command, and
// `wipnote clip -- 'git log'` no longer starts with `git log`, so a command
// any such rule could name is left as it is. The rules are read from the
// settings files Claude Code reads; rules given on the command line
// (--disallowedTools, --settings) are not visible to a hook, which is one
// reason the wrapper is limited to usage.clip_bash_modes.

// BashGuardRules are the literal command prefixes of the Bash deny and ask
// rules in effect. All is true when a rule covers every command.
type BashGuardRules struct {
	Prefixes []string
	All      bool
}

// settingsPaths are the Claude Code settings files for projectDir, lowest
// precedence first. Which one wins does not matter here: a rule in any of
// them is honoured.
func settingsPaths(projectDir string) []string {
	var paths []string
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		paths = append(paths, filepath.Join(dir, "settings.json"))
	} else if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".claude", "settings.json"))
	}
	// Claude Code reads project settings from the checkout it was started
	// in, which hooks get as CLAUDE_PROJECT_DIR. projectDir may be an
	// app-owned shadow store's owner, so map it back to its checkout too.
	seen := map[string]bool{}
	for _, dir := range []string{os.Getenv("CLAUDE_PROJECT_DIR"), projectDir, codeRoot(projectDir)} {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		paths = append(paths,
			filepath.Join(dir, ".claude", "settings.json"),
			filepath.Join(dir, ".claude", "settings.local.json"))
	}
	if ManagedSettingsPath != "" {
		paths = append(paths, ManagedSettingsPath)
	}
	return paths
}

// ManagedSettingsPath is where Claude Code reads admin-managed settings on
// this OS. A variable so tests can point it away from the machine's own.
var ManagedSettingsPath = func() string {
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/ClaudeCode/managed-settings.json"
	case "windows":
		return `C:\Program Files\ClaudeCode\managed-settings.json`
	default:
		return "/etc/claude-code/managed-settings.json"
	}
}()

func codeRoot(projectDir string) string {
	if projectDir == "" {
		return ""
	}
	return paths.CodeRoot(projectDir)
}

// LoadBashGuardRules reads the Bash deny and ask rules for projectDir. A
// settings file that exists but does not parse counts as covering every
// command, so a broken file never lets the wrapper hide a command from it.
func LoadBashGuardRules(projectDir string) BashGuardRules {
	var r BashGuardRules
	for _, p := range settingsPaths(projectDir) {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var s struct {
			Permissions struct {
				Deny []string `json:"deny"`
				Ask  []string `json:"ask"`
			} `json:"permissions"`
		}
		if err := json.Unmarshal(data, &s); err != nil {
			r.All = true
			continue
		}
		for _, rule := range append(s.Permissions.Deny, s.Permissions.Ask...) {
			r.add(rule)
		}
	}
	return r
}

func (r *BashGuardRules) add(rule string) {
	rule = strings.TrimSpace(rule)
	if rule == "Bash" {
		r.All = true
		return
	}
	if !strings.HasPrefix(rule, "Bash(") || !strings.HasSuffix(rule, ")") {
		return
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(rule, "Bash("), ")")
	// The literal part before any wildcard: a command that starts with it
	// could match the rule.
	if i := strings.IndexByte(inner, '*'); i >= 0 {
		inner = inner[:i]
	}
	inner = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(inner), ":"))
	if inner == "" {
		r.All = true
		return
	}
	r.Prefixes = append(r.Prefixes, inner)
}

// Covers reports whether any rule could apply to a segment of cmd: the
// segment, with or without its leading VAR=value assignments, starts with a
// rule's literal prefix.
func (r BashGuardRules) Covers(cmd string) bool {
	if r.All {
		return true
	}
	segs := append(Segments(cmd), rawSegments(cmd)...)
	for _, seg := range segs {
		for _, p := range r.Prefixes {
			if strings.HasPrefix(seg, p) {
				return true
			}
		}
	}
	return false
}

func rawSegments(cmd string) []string {
	var out []string
	for _, seg := range segmentSep.Split(strings.TrimSpace(cmd), -1) {
		if f := strings.Fields(seg); len(f) > 0 {
			out = append(out, strings.Join(f, " "))
		}
	}
	return out
}

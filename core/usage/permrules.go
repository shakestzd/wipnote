package usage

import (
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"github.com/shakestzd/wipnote/core/claudesettings"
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

// LoadBashGuardRules reads the Bash deny and ask rules for projectDir. A
// settings file that exists but cannot be read or does not parse counts as
// covering every command, so a broken file never lets the wrapper hide a command
// from it.
func LoadBashGuardRules(projectDir string) BashGuardRules {
	var r BashGuardRules
	// projectDir may be an app-owned shadow store's owner, so map it back to its
	// checkout too.
	files, err := claudesettings.Files(claudesettings.LaunchDir(), projectDir, paths.CodeRoot(projectDir))
	if err != nil {
		r.All = true // a rule can be in the folder that cannot be read
	}
	for _, p := range files {
		data, err := claudesettings.Read(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			r.All = true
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

// add takes in a rule about Bash. Claude Code skips a malformed rule, and so
// does the guard.
func (r *BashGuardRules) add(text string) {
	rule, err := claudesettings.ParseRule(text)
	if err != nil || rule.Tool != "Bash" {
		return
	}
	inner := rule.Arguments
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

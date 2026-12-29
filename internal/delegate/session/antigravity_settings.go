package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/worktree"
)

// agySettings are the settings.json keys wipnote passes to agy with
// --settings: agy applies them to that one session and never saves them.
type agySettings struct {
	Permissions *AgyRules `json:"permissions,omitempty"`
	Trusted     []string  `json:"trustedWorkspaces,omitempty"`
}

// AgyRules are agy's permission rules. A deny rule wins over an allow rule.
type AgyRules struct {
	Allow []string `json:"allow"`
	Ask   []string `json:"ask,omitempty"`
	Deny  []string `json:"deny,omitempty"`
}

// AgySettingsArgs is the --settings flag that applies rules and trusts the
// folders in trusted. Nothing to set means no flag.
func AgySettingsArgs(rules AgyRules, trusted ...string) []string {
	if len(rules.Allow) == 0 && len(trusted) == 0 {
		return nil
	}
	s := agySettings{Trusted: trusted}
	if len(rules.Allow) > 0 {
		s.Permissions = &rules
	}
	js, err := json.Marshal(s)
	if err != nil {
		return nil
	}
	return []string{"--settings", string(js)}
}

// AgyWorkerGrant gives an Antigravity worker the rules of AgyGrant for this
// start. boot calls it on a spawn and on a resume and never records the
// result. owner owns the store the run is in: a linked worktree can hold a
// tracked copy of .wipnote that the run ignores, so it is not looked up again.
func AgyWorkerGrant(info Info, owner, settingsPath string) (Info, string) {
	if info.Harness != HarnessAntigravity || info.Cwd == "" {
		return info, ""
	}
	flags := append(append([]string(nil), info.Args...), info.Flags...)
	var note string
	info.agyRules, note = AgyGrant(owner, info.Cwd, flags, settingsPath)
	return info, note
}

// AgyGrant is the permission rules for the places an agy session in cwd needs
// outside its workspace: owner's store and, in a linked worktree, the git
// folders a commit writes. agy's Auto mode runs commands in a sandbox that
// hides them, so a worktree worker could not read its work item, answer or
// commit. A read-only choice in flags or in the settings file at settingsPath
// gets none. The note says what was left out for another reason.
//
// agy replaces the user's saved permission rules with the ones it is passed, so
// a grant carries the saved ones too. Without it, a worker would lose the
// user's own denials.
func AgyGrant(owner, cwd string, flags []string, settingsPath string) (rules AgyRules, note string) {
	if owner == "" || !agyMayWrite(flags, settingsPath) {
		return AgyRules{}, ""
	}
	saved, ok := agySavedRules(settingsPath)
	if !ok {
		return AgyRules{}, "wipnote: opened no folder to agy, because it could not read the permission rules in your agy settings."
	}
	var notes []string
	if store := paths.WorkerStoreDir(owner); store != "" {
		if agyRuleSafe(store) {
			rules.Allow = agyReadWrite(store)
			if marker := paths.WorkerStoreMarker(owner); marker != "" {
				rules.Allow = append(rules.Allow, "read_file("+marker+")")
			}
		} else {
			notes = append(notes, fmt.Sprintf("wipnote: did not open the store to agy (%v), so this worker cannot read or write it.", errAgyRule(store)))
		}
	}
	git, err := agyGitRules(owner, cwd)
	if err != nil {
		notes = append(notes, fmt.Sprintf("wipnote: opened no git folder to agy (%v), so this worker cannot commit.", err))
	}
	rules.Allow = append(rules.Allow, git.Allow...)
	if len(rules.Allow) > 0 {
		rules = AgyRules{Allow: append(rules.Allow, saved.Allow...), Ask: saved.Ask, Deny: append(git.Deny, saved.Deny...)}
	}
	return rules, strings.Join(notes, "\n")
}

// agySavedRules are the permission rules in the user's agy settings. ok is
// false for rules in a form wipnote does not know.
func agySavedRules(settingsPath string) (rules AgyRules, ok bool) {
	settings, ok := agySaved(settingsPath)
	raw, set := settings["permissions"]
	if !ok || !set {
		return rules, ok
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	err := dec.Decode(&rules)
	return rules, err == nil
}

// agyGitDenied are the names in a worktree's own git dir that choose the config
// git runs with. commondir and gitdir point at other folders, and modules holds
// the config and hooks of submodules.
var agyGitDenied = []string{"config.worktree", "commondir", "gitdir", "modules"}

// agyGitRules let a session in a linked worktree write the folders a Codex
// worker may write (worktree.WorkerGitRoots) and read the rest of the shared
// git folder. git reads its config, packed refs and info on every commit, and
// agy's sandbox hides those too. They stay read-only, and so does agyGitDenied:
// a config the worker could write can name a hooks folder, and git would run
// those hooks outside the sandbox.
func agyGitRules(owner, cwd string) (rules AgyRules, err error) {
	c, err := worktree.LinkedCheckout(paths.WorkerCodeRoot(owner), cwd)
	if errors.Is(err, worktree.ErrNotLinked) {
		return rules, nil
	}
	if err != nil {
		return rules, err
	}
	for _, dir := range []string{c.CommonDir, c.GitDir} {
		if !agyRuleSafe(dir) {
			return rules, errAgyRule(dir)
		}
	}
	roots, err := c.WorkerGitRoots(true)
	if err != nil {
		return rules, err
	}
	rules.Allow = append(agyReadWrite(roots...), "read_file("+c.CommonDir+")")
	for _, name := range agyGitDenied {
		rules.Deny = append(rules.Deny, "write_file("+filepath.Join(c.GitDir, name)+")")
	}
	return rules, nil
}

// agyReadWrite turns folders into agy's permission rules. A folder rule covers
// everything in the folder, and agy adds it to the sandbox's own list.
func agyReadWrite(dirs ...string) []string {
	var rules []string
	for _, d := range dirs {
		rules = append(rules, "read_file("+d+")", "write_file("+d+")")
	}
	return rules
}

// agyRuleSafe reports whether agy can only read dir as itself in a rule. Its
// rules are action(target) strings with a "*" wildcard and no documented
// escaping, so letters with their accents, digits and a few plain signs pass
// and all else does not. A space passes inside a name, as in agy's own
// command(git status), but not at the end, where it could be trimmed.
func agyRuleSafe(dir string) bool {
	return !strings.HasSuffix(dir, " ") && !strings.ContainsFunc(dir, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) && !strings.ContainsRune("/._-+@ ", r)
	})
}

func errAgyRule(dir string) error {
	return fmt.Errorf("agy's rules could misread the path %q", dir)
}

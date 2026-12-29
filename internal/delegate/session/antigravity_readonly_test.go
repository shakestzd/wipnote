package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An explicit read-only choice wins over the grant, whether it is a flag or a
// setting the user saved in agy. agy 1.6.4 reads its flags with Go's flag
// package: one dash or two, a ParseBool value after "=", and the last of a
// repeated flag wins. A flag wins over the saved setting of the same thing.
// wipnote:size-ok: one table of flag spellings and saved settings.
func TestAgyGrant_ReadOnlyChoiceWins(t *testing.T) {
	repo := extRepo(t)
	inRepoStore(t, repo)
	wt := filepath.Join(filepath.Dir(repo), "wt")
	extGit(t, repo, "worktree", "add", "-q", "-b", "w", wt)
	for _, c := range []struct {
		flags, saved string // saved "" writes no settings file
		granted      bool
	}{
		{flags: "", granted: true},
		{flags: "--mode plan"},
		{flags: "-mode=plan"},
		{flags: "--sandbox"},
		{flags: "-sandbox=TRUE"},
		{flags: "--mode auto --mode plan"},
		{flags: "--sandbox=false -sandbox"},
		{flags: "--dangerously-skip-permissions --mode plan"},
		// The words after -p and -- are the flag's value and the prompt.
		{flags: "--mode plan -p --mode=auto"},
		{flags: "-p --sandbox", granted: true},
		{flags: "--add-dir --sandbox", granted: true},
		{flags: "-- --mode plan"},
		// Unclear: a mode, a value or a flag this list does not know, a word
		// agy would stop at, a flag with no value.
		{flags: "--mode bogus"},
		{flags: "--mode="},
		{flags: "--mode Plan"},
		{flags: "--sandbox=maybe"},
		{flags: "--brand-new"},
		{flags: "-p x stray --mode plan"},
		{flags: "-p x --mode"},
		// The caller's own settings replace the ones that carry the grant.
		{flags: "--settings {}"},
		{flags: "-settings={}"},
		// Clearly not read-only.
		{flags: "--mode plan --mode auto", granted: true},
		{flags: "--mode=accept-edits", granted: true},
		{flags: "--sandbox --sandbox=0", granted: true},
		{flags: "--model flash --add-dir /x -c", granted: true},

		{saved: `{"agentMode":"plan"}`},
		{saved: `{"enableTerminalSandbox":true}`},
		{saved: `{"agentMode":"plan"}`, flags: "--model flash"},
		{saved: `{"agentMode":"plan"}`, flags: "--dangerously-skip-permissions"},
		{saved: `{"agentMode":"later-mode"}`},
		{saved: `{"agentMode":7}`},
		{saved: `{"enableTerminalSandbox":"yes"}`},
		{saved: `{`},
		{saved: `{"agentMode":""}`, granted: true},
		{saved: `{"agentMode":"accept-edits","enableTerminalSandbox":false}`, granted: true},
		{saved: `{"colorScheme":"dark"}`, granted: true},
		{saved: "\n", granted: true},
		{saved: `{"agentMode":"plan"}`, flags: "--mode auto", granted: true},
		{saved: `{"enableTerminalSandbox":true}`, flags: "--sandbox=false", granted: true},
		{saved: `{"enableTerminalSandbox":true}`, flags: "--mode auto"},
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if c.saved != "" {
			if err := os.WriteFile(path, []byte(c.saved), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		rules, note := AgyGrant(repo, wt, strings.Fields(c.flags), path)
		if (len(rules.Allow)+len(rules.Deny) > 0) != c.granted || note != "" {
			t.Errorf("flags %q, saved %q: rules %q (note %q), want granted %v", c.flags, c.saved, rules, note, c.granted)
		}
	}
}

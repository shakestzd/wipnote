// Package prready checks a branch before its pull request opens: its
// commits, its text and the description. Read gathers the facts from git, and
// Check judges them without any further read.
package prready

import (
	"slices"

	"github.com/shakestzd/wipnote/core/gitlink"
)

// The rules, by the names that a finding, the "pr" settings and an override use.
const (
	RuleCommits   = "commit-count"
	RuleFix       = "fix-commit"
	RuleFile      = "file-twice"
	RuleStacked   = "stacked-branch"
	RuleChangelog = "changelog-section"
	RuleItemID    = "item-id"
	RuleHome      = "home-path"
	RuleSecret    = "credential"
	RuleSections  = "description"
)

type rule struct {
	name  string
	check func(Input) []Finding
}

// rules is every rule with its check, in the order findings are reported.
var rules = []rule{
	{RuleCommits, tooManyCommits},
	{RuleFix, fixCommits},
	{RuleFile, filesChangedTwice},
	{RuleStacked, sharesAnotherBranch},
	{RuleChangelog, changelogLines},
	{RuleItemID, privateText(itemIDIn)},
	{RuleHome, privateText(homePathIn)},
	{RuleSecret, privateText(credentialIn)},
	{RuleSections, missingSections},
}

// DefaultMaxCommits is the commit limit of a project that sets none.
const DefaultMaxCommits = 10

// Settings is the "pr" object of the wipnote config.
type Settings struct {
	MaxCommits int      `json:"maxCommits"`
	Off        []string `json:"off"` // rules that are turned off
}

// Finding is one reason not to ask for a review yet, with the command that
// fixes it. A notice has the same form and is no reason: what the check is not
// sure of (Notices). Both can quote a credential from the branch, which
// the command masks. Neither shows the home folder of the user.
type Finding struct {
	Rule   string
	Reason string
	Fix    string
	hits   []hit
	shown  []hit // what Reason sums up, for NoticeLines
	notice bool
}

// Input is what Check judges.
type Input struct {
	Branch      Branch
	Title, Body string
	Reasons     []string // the person's reasons for overrides: the description shows them
	Settings
	// KnownID returns the first item id in a text that the project's store
	// holds. In a test file only these count, because the others are invented.
	KnownID func(text string) string
	// StoreIDs allows item ids in wipnote's own store when a branch carries it:
	// the project keeps its records in git and lets ids appear there.
	StoreIDs bool
	// NoReader says that nobody reads the change before it is public. Then a
	// credential that the check is not sure of is a finding too.
	NoReader bool
	// OpenPulls tells whose the commits are that the branch shares with another.
	OpenPulls OpenPulls
}

// NewInput is the input for a branch of the project that owner's store serves.
// owner is "" where there is no store. The caller adds the text of the pull request.
func NewInput(owner string, b Branch) (Input, error) {
	settings, err := LoadSettings(owner)
	return Input{Branch: b, Settings: settings,
		KnownID: func(text string) string {
			if owner == "" {
				return ""
			}
			return gitlink.ItemIDIn(owner, text)
		},
		StoreIDs: owner != "" && gitlink.IDsAllowed(owner)}, err
}

// Check returns the findings of every rule that is on.
func Check(in Input) []Finding {
	return slices.DeleteFunc(judge(in), func(f Finding) bool { return f.notice })
}

// Notices returns what the rules match and are not sure of. It refuses nothing.
func Notices(in Input) []Finding {
	return slices.DeleteFunc(judge(in), func(f Finding) bool { return !f.notice })
}

func judge(in Input) []Finding {
	var out []Finding
	for _, r := range rules {
		if slices.Contains(in.Off, r.name) {
			continue
		}
		for _, f := range r.check(in) {
			f.Rule, f.Reason, f.Fix = r.name, hideHome(f.Reason), hideHome(f.Fix)
			out = append(out, f)
		}
	}
	return out
}

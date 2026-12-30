// Package prready checks a branch before its pull request opens: its
// commits, its text and the description. Read gathers the facts from git, and
// Check judges them without any further read.
package prready

import "slices"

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
// fixes it. It can quote a credential from the branch, which the command masks.
type Finding struct {
	Rule   string
	Reason string
	Fix    string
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
}

// Check returns the findings of every rule that is on.
func Check(in Input) []Finding {
	var out []Finding
	for _, r := range rules {
		if slices.Contains(in.Off, r.name) {
			continue
		}
		for _, f := range r.check(in) {
			f.Rule = r.name
			out = append(out, f)
		}
	}
	return out
}

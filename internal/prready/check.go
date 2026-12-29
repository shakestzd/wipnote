// Package prready checks a branch before its pull request opens: its
// commits, its text and the description. Read gathers the facts from git, and
// Check judges them without any further read.
package prready

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/gitlink"
)

// The rules, by the names that a finding, the "pr" settings and an override use.
const (
	RuleCommits   = "commit-count"
	RuleFix       = "fix-commit"
	RuleFile      = "file-twice"
	RuleStacked   = "stacked-branch"
	RulePrefix    = "commit-prefix"
	RuleLogged    = "changelog-entry"
	RuleStructure = "structure-first"
	RuleMerge     = "merge-by-hand"
	RuleChangelog = "changelog-section"
	RuleItemID    = "item-id"
	RuleHome      = "home-path"
	RuleSecret    = "credential"
	RuleSections  = "description"
)

type rule struct {
	name  string
	check func(Input) []Finding
	says  func(Input) string // the rule with its limit, for a person to read
}

func always(text string) func(Input) string { return func(Input) string { return text } }

// rules is every rule with its check, in the order findings are reported.
var rules = []rule{
	{RuleCommits, tooManyCommits, func(in Input) string {
		return fmt.Sprintf("a push publishes at most %d commits", in.MaxCommits)
	}},
	{RuleFix, fixCommits, always("no commit fixes code that the branch added, repeats a subject or waits for an autosquash")},
	{RuleFile, filesChangedTwice, always("one commit changes a file")},
	{RuleStacked, sharesAnotherBranch, always("no commit is shared with another branch")},
	{RulePrefix, missingPrefix, prefixLimit},
	{RuleLogged, missingLogEntry, logLimit},
	{RuleStructure, structureAfterBehavior, always("commits that start with " + structurePrefix + " come before the others")},
	{RuleMerge, handMadeMerges, always("a merge holds nothing that git's own merge would not give")},
	{RuleChangelog, changelogLines, always("a new changelog line goes under Unreleased")},
	{RuleItemID, privateText(itemIDIn), always("no wipnote item id in anything that becomes public")},
	{RuleHome, privateText(homePathIn), always("no home folder path in anything that becomes public")},
	{RuleSecret, privateText(credentialIn), always("no text that looks like a credential in anything that becomes public")},
	{RuleSections, missingSections, func(in Input) string {
		return "text under each section: " + strings.Join(wantedSections(in.Branch), ", ")
	}},
}

// DefaultMaxCommits is the commit limit of a project that sets none.
const DefaultMaxCommits = 10

// Settings is the "pr" object of the wipnote config.
type Settings struct {
	MaxCommits int      `json:"maxCommits"`
	Off        []string `json:"off"` // rules that are turned off
	// Hooks turns the check of an agent's git commit and gh pr commands on or
	// off. Unset, it is on in a wipnote project and off elsewhere.
	Hooks *bool `json:"hooks"`
}

// Finding is one reason not to ask for a review yet, with the command that
// fixes it. It can quote a credential from the branch, which the command masks.
type Finding struct {
	Rule   string
	Reason string
	Fix    string
	// Touches are the commits that the fix rewrites.
	Touches []string
	hits    []hit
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

// Without returns the input with more rules turned off.
func (in Input) Without(names ...string) Input {
	in.Off = slices.Concat(in.Off, names)
	return in
}

// TextOnly returns the input with only the rules about private text left on.
func (in Input) TextOnly() Input {
	for _, r := range rules {
		if r.name != RuleItemID && r.name != RuleHome && r.name != RuleSecret {
			in = in.Without(r.name)
		}
	}
	return in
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

// Limits says each rule with its limit for this branch, one line each.
func Limits(in Input) []string {
	var out []string
	for _, r := range rules {
		text := r.says(in)
		if slices.Contains(in.Off, r.name) {
			text = "off in the settings"
		}
		out = append(out, fmt.Sprintf("%-18s %s", r.name, text)) // a colon would mask the text after "credential"
	}
	return out
}

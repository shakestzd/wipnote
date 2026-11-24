package main

// The commit range a `wipnote pr` command works on: merge-base(base, HEAD)
// to HEAD, oldest first. Each commit carries the work item ids that
// parseTrailers finds in its message, so attribution matches `wipnote
// reindex` and the commit autolink (feat-a2deb179).

import (
	"regexp"
	"strconv"
	"strings"
)

// prFileStat is one file's line counts in one commit.
type prFileStat struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// prCommit is one commit in the range.
type prCommit struct {
	SHA        string       `json:"sha"`
	Short      string       `json:"short"`
	Subject    string       `json:"subject"`
	Message    string       `json:"-"`
	Parents    []string     `json:"-"`
	IDs        []string     `json:"ids"`
	Owner      string       `json:"owner,omitempty"`
	Also       []string     `json:"also_references,omitempty"`
	Files      []prFileStat `json:"files"`
	Added      int          `json:"added"`
	Removed    int          `json:"removed"`
	AuthorDate string       `json:"-"`
	FixupOf    string       `json:"-"` // SHA of the earlier commit a fixup targets
	Tree       string       `json:"-"`
}

// prRange is the base, merge base and commits a pr command reads.
type prRange struct {
	Base      string
	MergeBase string
	Head      string
	Commits   []prCommit
}

// prCodeItemRe keeps the ids of items that carry code. parseTrailers also
// accepts track and plan ids in trailers, which name no single change.
var prCodeItemRe = regexp.MustCompile(`^(feat|bug|spk)-[0-9a-f]{8}$`)

// prCommitIDs returns the work item ids a commit message names.
func prCommitIDs(message string) []string {
	var ids []string
	for _, id := range parseTrailers(message) {
		if prCodeItemRe.MatchString(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// prCommitOwner picks the work item that owns a commit. A spike beside
// exactly one feat- or bug- id is only a reference: the feature or bug owns
// the commit. A spike alone owns it. Two feat or bug ids, or two spikes
// alone, leave the commit with no owner.
func prCommitOwner(ids []string) (owner string, also []string) {
	var code, spikes []string
	for _, id := range ids {
		if strings.HasPrefix(id, "spk-") {
			spikes = append(spikes, id)
		} else {
			code = append(code, id)
		}
	}
	switch {
	case len(code) == 1:
		return code[0], spikes
	case len(code) == 0 && len(spikes) == 1:
		return spikes[0], nil
	}
	return "", nil
}

// prCommitItems is the items a commit counts for: its owner, or every id it
// names when it has none.
func prCommitItems(c prCommit) []string {
	if c.Owner != "" {
		return []string{c.Owner}
	}
	return c.IDs
}

// prFixupTarget returns the subject a fixup!, squash! or amend! commit
// targets, with every such prefix removed, and whether it was one.
func prFixupTarget(subject string) (string, bool) {
	found := false
	for {
		trimmed := subject
		for _, p := range []string{"fixup! ", "squash! ", "amend! "} {
			trimmed = strings.TrimPrefix(trimmed, p)
		}
		if trimmed == subject {
			return subject, found
		}
		subject, found = trimmed, true
	}
}

var prWipRe = regexp.MustCompile(`(?i)^wip(\b|$)`)

// prIsWIP reports a subject that starts with the word wip.
func prIsWIP(subject string) bool {
	return prWipRe.MatchString(strings.TrimSpace(subject))
}

const prLogSep = "\x1e"

// prRecordRe marks the start of a log record. A commit message can hold the
// separator byte but never a NUL, so the separator, a full hash and a NUL
// together cannot occur inside a message.
var prRecordRe = regexp.MustCompile(`\x1e[0-9a-f]{40,64}\x00`)

// loadPRRange reads the commits in merge-base(base, HEAD)..HEAD.
func loadPRRange(dir, base string) (*prRange, error) {
	base = resolvePRBase(dir, base)
	mb, err := prMergeBase(dir, base)
	if err != nil {
		return nil, err
	}
	head, err := prGit(dir, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	out, err := prGit(dir, "log", "--reverse", "--no-renames", "--numstat",
		"--format="+prLogSep+"%H%x00%P%x00%T%x00%aI%x00%s%x00%B%x00", mb+"..HEAD")
	if err != nil {
		return nil, err
	}
	r := &prRange{Base: base, MergeBase: mb, Head: head}
	starts := prRecordRe.FindAllStringIndex(out, -1)
	for i, m := range starts {
		end := len(out)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		r.Commits = append(r.Commits, parsePRCommit(out[m[0]+len(prLogSep):end]))
	}
	prResolveFixups(r.Commits)
	return r, nil
}

// prResolveFixups links each fixup!, squash! or amend! commit to the earlier
// commit it targets. `git commit --fixup` writes no body, so a fixup that
// names no work item takes its target's.
func prResolveFixups(commits []prCommit) {
	for i := range commits {
		target, ok := prFixupTarget(commits[i].Subject)
		if !ok {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			e := commits[j]
			if e.Subject != target && (len(target) < 7 || !strings.HasPrefix(e.SHA, target)) {
				continue
			}
			commits[i].FixupOf = e.SHA
			if len(commits[i].IDs) == 0 {
				commits[i].IDs, commits[i].Owner, commits[i].Also = e.IDs, e.Owner, e.Also
			}
			break
		}
	}
}

// parsePRCommit parses one log record: six NUL-ended fields, then numstat.
// The subject is git's own %s, the text `git commit --fixup` copies.
func parsePRCommit(rec string) prCommit {
	f := strings.SplitN(rec, "\x00", 7)
	for len(f) < 7 {
		f = append(f, "")
	}
	msg := strings.TrimRight(f[5], "\n")
	c := prCommit{
		SHA: f[0], Parents: strings.Fields(f[1]), Tree: f[2], AuthorDate: f[3],
		Message: msg, Subject: f[4], IDs: prCommitIDs(msg),
	}
	c.Owner, c.Also = prCommitOwner(c.IDs)
	c.Short = c.SHA
	if len(c.Short) > 9 {
		c.Short = c.Short[:9]
	}
	for _, line := range strings.Split(f[6], "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		fs := prFileStat{Path: parts[2], Added: prNum(parts[0]), Removed: prNum(parts[1])}
		c.Files = append(c.Files, fs)
		c.Added += fs.Added
		c.Removed += fs.Removed
	}
	return c
}

// prNum reads a numstat count. A binary file shows "-", which counts as 0.
func prNum(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// prChangedFiles lists the files that differ between the merge base and HEAD.
// It turns rename detection off, as the commit rows do, so both lists agree.
func prChangedFiles(dir, mergeBase string) ([]string, error) {
	out, err := prGit(dir, "diff", "--name-only", "--no-renames", mergeBase, "HEAD", "--")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

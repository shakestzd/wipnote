package prready

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// Commit is one commit that a push of the branch makes public.
type Commit struct {
	SHA   string
	Raw   string // the whole commit object: message, names, merged tags
	Merge bool
	// Files are the files with the lines that no parent of the commit has.
	Files    []filePatch
	Rewrites []Rewrite
	// HandMade are the files of a merge that git's own merge would not give.
	HandMade []string
}

// Message is the commit's message: what follows the header.
func (c Commit) Message() string {
	_, message, _ := strings.Cut(c.Raw, "\n\n")
	return strings.TrimSpace(message)
}

// Subject is the first line of the message.
func (c Commit) Subject() string {
	s, _, _ := strings.Cut(c.Message(), "\n")
	return strings.TrimSpace(s)
}

// changed are the files that the rules about files judge. A merge and
// wipnote's store are not the author's change of the code.
func (c Commit) changed() []filePatch {
	if c.Merge {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(c.Files), func(f filePatch) bool { return inStore(f.Path) })
}

// authored reports a commit whose message and shape the author chose. git
// writes a merge, wipnote a commit of its store, and an autosquash commit goes
// away.
func (c Commit) authored() bool {
	_, squash := SquashTarget(c.Subject())
	return !c.Merge && !c.storeOnly() && !squash
}

// storeOnly reports a commit that holds wipnote's records and nothing else.
func (c Commit) storeOnly() bool {
	return len(c.Files) > 0 && !slices.ContainsFunc(c.Files, func(f filePatch) bool { return !inStore(f.Path) })
}

func (c Commit) hasPrefix(prefixes ...string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return startsWith(c.Subject(), p) })
}

// logs reports a commit that adds a line to a changelog.
func (c Commit) logs() bool {
	return slices.ContainsFunc(c.Files, func(f filePatch) bool { return isChangelog(f.Path) && len(f.Added) > 0 })
}

// Rewrite is code of an earlier commit of the branch that a later one changes.
type Rewrite struct{ SHA, Path string }

// inStore reports a file of wipnote's own store.
func inStore(file string) bool { return strings.HasPrefix(file, storeDir+"/") }

// readCommits reads every commit that the base lacks, merges and the store
// included. A text that a later commit removes is still in the history.
func (g *repo) readCommits(b *Branch) {
	out := g.line("rev-list", "--topo-order", "--reverse", "--parents", b.BaseSHA+".."+b.Head)
	seen := map[string]bool{} // files that earlier commits changed
	own := map[string]bool{}  // earlier commits
	for _, line := range strings.Split(out, "\n") {
		shas := strings.Fields(line)
		if len(shas) == 0 || g.err != nil {
			return
		}
		c := Commit{SHA: shas[0], Raw: g.git("cat-file", "commit", shas[0]), Merge: len(shas) > 2}
		if len(shas) == 1 {
			c.Files = parsePatch(g.diff("--root", "--no-commit-id", "-a", "-U0", c.SHA))
		}
		for i, parent := range shas[1:] {
			files := parsePatch(g.diff("-a", "-U0", parent, c.SHA))
			if i > 0 {
				files = inBoth(c.Files, files)
			}
			c.Files = files
		}
		if c.Merge {
			c.HandMade = g.handMade(c.SHA)
		}
		changed := c.changed()
		for _, f := range changed {
			if seen[f.Path] && !f.New && !f.Repo && len(f.Hunks) > 0 {
				for _, sha := range rewritten(f.Hunks, g.lineOwners(b.Fork, c.SHA, f.Path), own) {
					c.Rewrites = append(c.Rewrites, Rewrite{sha, f.Path})
				}
			}
		}
		for _, f := range changed {
			seen[f.Path] = true
		}
		own[c.SHA] = true
		b.Commits = append(b.Commits, c)
	}
}

// handMade are the files where a merge differs from what git makes of its
// parents. --remerge-diff came with git 2.35.
func (g *repo) handMade(sha string) []string {
	args := slices.Concat([]string{"show", "--remerge-diff", "--format=", "--no-show-signature", "--no-ext-diff", "--no-textconv",
		"--name-only", "-z", sha}, notStore)
	return strings.FieldsFunc(g.git(args...), func(r rune) bool { return r == 0 || r == '\n' })
}

// inBoth keeps what is new against both parents of a merge. The rest comes
// from a parent, which is public already or a commit of its own in the list.
func inBoth(a, b []filePatch) []filePatch {
	var out []filePatch
	for _, f := range a {
		i := slices.IndexFunc(b, func(o filePatch) bool { return o.Path == f.Path })
		if i < 0 {
			continue
		}
		other := map[AddedLine]bool{}
		for _, l := range b[i].Added {
			other[l] = true
		}
		f.New = f.New && b[i].New
		f.Gone, f.Removed = false, nil // a parent can have taken it out
		f.Added = slices.DeleteFunc(f.Added, func(l AddedLine) bool { return !other[l] })
		out = append(out, f)
	}
	return out
}

// lineOwners is the commit that wrote each line of file as sha found it.
func (g *repo) lineOwners(fork, sha, file string) []string {
	if g.err != nil {
		return nil
	}
	out, err := gitwatch.Git(g.ctx, g.r, "blame", "-l", "-s", fork+".."+sha+"^", "--", file)
	if err != nil {
		g.err = fmt.Errorf("read who wrote %s before commit %s: %w", file, short(sha), err)
		return nil
	}
	var owners []string
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		owner, _, _ := strings.Cut(line, " ")
		owners = append(owners, owner) // git marks a line older than fork with ^
	}
	return owners
}

// rewritten are the commits in own whose lines the hunks change. Lines put
// in between two lines change code when one commit wrote both.
func rewritten(hunks []hunk, owners []string, own map[string]bool) []string {
	var out []string
	add := func(sha string) {
		if own[sha] && !slices.Contains(out, sha) {
			out = append(out, sha)
		}
	}
	at := func(line int) string { return owners[min(max(line, 1), len(owners))-1] }
	for _, h := range hunks {
		if len(owners) == 0 {
			break
		}
		if h.Count == 0 && at(h.Start) == at(h.Start+1) {
			add(at(h.Start))
		}
		for i := range h.Count {
			add(at(h.Start + i))
		}
	}
	return out
}

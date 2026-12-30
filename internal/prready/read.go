package prready

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/shakestzd/wipnote/core/usage"
	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// Branch is the checked-out branch as Check and the review see it.
type Branch struct {
	Name     string
	BaseName string // the base branch as the pull request names it
	Base     string // the ref it was compared with: origin/<BaseName>
	BaseSHA  string // the commit that Base was; every read uses it
	Head     string
	Tree     string   // fingerprint of the reviewed files of Head
	Fork     string   // where the branch left the base
	Commits  []Commit // every one that a push makes public, oldest first
	// Patch is the whole change as a reviewer judges it, without wipnote's store.
	Patch   string
	Stacked *Stacked
	// Changelogs are the changelog files the branch adds lines to.
	Changelogs  []File
	HasTemplate bool // the base has a pull request template
	Template    string
}

// Stacked is another branch with commits of this one that the base lacks. Git
// does not say which of the two they were made for.
type Stacked struct {
	Name   string
	Shared []string // each as "<short sha> <subject>", oldest first
	Last   string   // the last shared commit
}

// File is a file at the head of the branch, with the lines the branch adds.
type File struct {
	Path, Text string
	Added      []AddedLine
}

// shortSHA is how much of a commit's name a finding shows.
const shortSHA = 10

func short(sha string) string { return sha[:min(shortSHA, len(sha))] }

// storeDir is wipnote's own store.
const storeDir = ".wipnote"

// notStore leaves the store out of what counts as the change: no person
// reviews its records. What a push publishes includes them (readCommits).
var notStore = []string{"--", ":(top)", ":(top,exclude)" + storeDir}

// repo runs git reads and keeps the first error, so Read stays one list.
type repo struct {
	ctx context.Context
	r   gitwatch.Runner
	err error
}

func (g *repo) git(args ...string) string {
	if g.err != nil {
		return ""
	}
	out, err := gitwatch.Git(g.ctx, g.r, args...)
	g.err = err
	return out
}

// diff compares commits as they are pushed: a diff driver and a text filter of
// this clone change nothing.
func (g *repo) diff(args ...string) string {
	return g.git(slices.Concat([]string{"diff-tree", "-r", "-p", "--no-renames", "--no-ext-diff", "--no-textconv"}, args)...)
}

func (g *repo) line(args ...string) string { return strings.TrimSpace(g.git(args...)) }

// ReviewTree fingerprints the paths, modes and object IDs outside the store.
// Diff against the empty tree so neither history nor the index enters the
// result. Git supplies the empty tree ID for this repository's object format.
func ReviewTree(ctx context.Context, r gitwatch.Runner, head string) (string, error) {
	g := &repo{ctx: ctx, r: r}
	empty := g.line("hash-object", "-t", "tree", "--stdin")
	args := []string{"diff-tree", "-r", "--raw", "-z", "--no-abbrev", "--no-renames",
		"--no-relative", "--ignore-submodules=none", "-O" + os.DevNull, empty, head}
	files := g.git(slices.Concat(args, notStore)...)
	if g.err != nil {
		return "", fmt.Errorf("fingerprint files at %s: %w", head, g.err)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(files))), nil
}

// Read reads the checked-out branch against origin's base, as this clone last
// fetched it. r must run in the top folder of the checkout.
func Read(ctx context.Context, r gitwatch.Runner, base string) (Branch, error) {
	g := &repo{ctx: ctx, r: r}
	b := Branch{BaseName: base, Base: "origin/" + base}
	if b.Name = g.line("branch", "--show-current"); g.err != nil {
		return b, g.err
	}
	if b.Name == "" {
		return b, errors.New("no branch is checked out: git switch <branch>")
	}
	if b.Name == base {
		return b, fmt.Errorf("the branch is %s itself: git switch -c <new-branch>", base)
	}
	// One commit for every read: the branch or the base can move meanwhile.
	if b.BaseSHA = g.line("rev-parse", "--verify", "refs/remotes/"+b.Base+"^{commit}"); g.err != nil {
		return b, fmt.Errorf("this clone has no copy of origin's %s to compare with\n  fix: git fetch origin %s", base, usage.ShellQuote(base))
	}
	b.Head = g.line("rev-parse", "--verify", "refs/heads/"+b.Name+"^{commit}")
	if g.err == nil {
		b.Tree, g.err = ReviewTree(ctx, r, b.Head)
	}
	b.Fork = g.line("merge-base", b.BaseSHA, b.Head)
	b.Patch = g.diff(slices.Concat([]string{"--full-index", b.Fork, b.Head}, notStore)...)
	if g.err == nil && b.Patch == "" {
		return b, fmt.Errorf("the branch %s has no change that %s lacks", b.Name, b.Base)
	}
	g.readCommits(&b)
	for _, f := range parsePatch(b.Patch) {
		if len(f.Added) > 0 && isChangelog(f.Path) {
			b.Changelogs = append(b.Changelogs, File{f.Path, g.git("show", b.Head+":"+f.Path), f.Added})
		}
	}
	g.readStacked(&b)
	g.readTemplate(&b)
	return b, g.err
}

func isChangelog(file string) bool {
	name := path.Base(file)
	return strings.EqualFold(strings.TrimSuffix(name, path.Ext(name)), "changelog")
}

// readStacked finds another branch that holds the oldest commit of this one
// and not its head: the two share work that the base lacks.
func (g *repo) readStacked(b *Branch) {
	if g.err != nil {
		return
	}
	out := g.git("for-each-ref", "--contains", b.Commits[0].SHA, "--no-contains", b.Head,
		"--format=%(refname)", "refs/heads", "refs/remotes")
	for _, ref := range strings.Fields(out) {
		name, local := strings.CutPrefix(ref, "refs/heads/")
		if !local {
			_, name, _ = strings.Cut(strings.TrimPrefix(ref, "refs/remotes/"), "/")
		}
		if name == b.Name || name == "HEAD" {
			continue
		}
		s := &Stacked{Name: name, Last: g.line("merge-base", ref, b.Head)}
		shared := g.line("log", "--no-show-signature", "--topo-order", "--reverse", "--abbrev="+strconv.Itoa(shortSHA), "--format=%h %s", b.BaseSHA+".."+s.Last)
		s.Shared = strings.Split(shared, "\n")
		b.Stacked = s
		return
	}
}

// readTemplate reads the pull request template from the base, in the folders
// where GitHub looks for it.
func (g *repo) readTemplate(b *Branch) {
	for _, dir := range []string{".github/", "", "docs/"} {
		args := []string{"ls-tree", "-z", "--name-only", b.BaseSHA}
		if dir != "" {
			args = append(args, dir)
		}
		for _, file := range strings.Split(g.git(args...), "\x00") {
			if strings.EqualFold(path.Base(file), "pull_request_template.md") {
				b.HasTemplate, b.Template = true, g.git("show", b.BaseSHA+":"+file)
				return
			}
		}
	}
}

// Unchanged is an error when a tracked file of the working tree differs from
// the commit head, wipnote's store aside: a reviewer reads the files there.
func Unchanged(ctx context.Context, r gitwatch.Runner, head string) error {
	out, err := gitwatch.Git(ctx, r, slices.Concat([]string{"diff", "--name-only", head}, notStore)...)
	if err != nil {
		return err
	}
	if files := strings.Split(strings.TrimSpace(out), "\n"); files[0] != "" {
		return fmt.Errorf("the working tree differs from commit %s in %d files, first %s: commit or stash the change",
			short(head), len(files), files[0])
	}
	return nil
}

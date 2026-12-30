package prready

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// Staging is what a git commit that has not run yet takes.
type Staging struct {
	Dir     string // where it runs, which its paths start from
	Adds    []Add  // git add commands that run before it
	All     bool   // -a
	Paths   []string
	Include bool // -i: Paths join the staged change and do not replace it
	Only    bool // -o: an amend with no Paths takes nothing
	Amend   bool
	Message string // "" with Amend keeps the old one
}

// Add is a git add that has not run yet.
type Add struct {
	Dir  string
	Args []string
}

// ReadStaged reads the branch name as it is and as the commit will leave it.
// It makes that commit with a copy of the index and an object folder of its
// own, which it deletes: the clone stays as it was, and the rules need no
// second way to read a change. It leaves out Tree and what only RuleSections
// and RuleStacked use, which judge no commit. r must run in the top folder of the checkout.
func ReadStaged(ctx context.Context, r gitwatch.ExecRunner, base, name string, s Staging) (before, after Branch, err error) {
	g := &repo{ctx: ctx, r: r}
	from := g.against(base, name)
	before = from
	if g.readChange(&before, "HEAD"); g.err != nil {
		return before, after, g.err
	}
	dir, err := os.MkdirTemp("", "wipnote-staged-")
	if err != nil {
		return before, after, err
	}
	defer os.RemoveAll(dir)
	w, err := newScratch(ctx, r, dir)
	if err != nil {
		return before, after, err
	}
	w.stage(s)
	sha := w.commit(s)
	if w.err != nil {
		return before, after, fmt.Errorf("read the staged change: %w", w.err)
	}
	after = from
	w.readChange(&after, sha)
	after.Staged = sha
	return before, after, w.err
}

// newScratch returns git reads and writes that leave the clone alone: new
// objects and the index go to dir.
func newScratch(ctx context.Context, r gitwatch.ExecRunner, dir string) (*repo, error) {
	g := &repo{ctx: ctx, r: r}
	index := g.line("rev-parse", "--path-format=absolute", "--git-path", "index")
	objects := g.line("rev-parse", "--path-format=absolute", "--git-path", "objects")
	if g.err != nil {
		return nil, g.err
	}
	own := filepath.Join(dir, "objects")
	if err := os.Mkdir(own, 0o700); err != nil {
		return nil, err
	}
	r.Env = slices.Concat(r.Env, []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "index"),
		"GIT_OBJECT_DIRECTORY=" + own, "GIT_ALTERNATE_OBJECT_DIRECTORIES=" + objects})
	g.r = r
	data, err := os.ReadFile(index)
	if errors.Is(err, os.ErrNotExist) { // nothing was ever staged
		return g, nil
	}
	if err != nil {
		return nil, err
	}
	return g, os.WriteFile(filepath.Join(dir, "index"), data, 0o600)
}

// onlyPaths reports a commit that takes its paths and leaves the stage out.
func (s Staging) onlyPaths() bool { return s.Only || len(s.Paths) > 0 && !s.Include }

// stage makes the index the one that the commit takes.
func (g *repo) stage(s Staging) {
	git := func(dir string, args ...string) string {
		return g.git(slices.Concat([]string{"-C", dir}, args)...)
	}
	for _, a := range s.Adds {
		git(a.Dir, slices.Concat([]string{"add"}, a.Args)...)
	}
	if s.All {
		git(s.Dir, "add", "-u", "--", ":/")
	}
	if !s.onlyPaths() {
		if len(s.Paths) > 0 {
			git(s.Dir, slices.Concat([]string{"add", "-u", "--"}, s.Paths)...)
		}
		return
	}
	// git commit takes the files that the stage or HEAD knows, and no new one.
	var known []string
	if len(s.Paths) > 0 {
		out := git(s.Dir, slices.Concat([]string{"ls-files", "-z", "-t", "--with-tree=HEAD", "--"}, s.Paths)...)
		for _, entry := range strings.Split(out, "\x00") {
			if tag, file, ok := strings.Cut(entry, " "); ok && tag != "S" { // S: a sparse checkout leaves it out
				known = append(known, file)
			}
		}
	}
	g.git("read-tree", "HEAD")
	for files := range slices.Chunk(known, 500) { // a command line has a limit
		git(s.Dir, slices.Concat([]string{"update-index", "--add", "--remove", "--"}, files)...)
	}
}

// commit makes the commit from the index.
func (g *repo) commit(s Staging) string {
	parents, message := "HEAD", s.Message
	if s.Amend {
		parents = "HEAD^@"
		if message == "" {
			message = g.line("log", "-1", "--no-show-signature", "--format=%B")
		}
	}
	args := []string{"commit-tree", g.line("write-tree"), "-m", message}
	for _, p := range strings.Fields(g.line("rev-parse", parents)) {
		args = append(args, "-p", p)
	}
	return g.line(args...)
}

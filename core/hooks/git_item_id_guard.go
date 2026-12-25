package hooks

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/paths"
)

const idReason = " is a wipnote work item id, and this repo keeps ids out of git and GitHub. "

// maxUntracked bounds how many new files the guard reads while the agent waits.
const maxUntracked = 200

// fileFlags name a file that holds a message or a body.
var fileFlags = []string{"-F", "--file", "--body-file"}

// branchFlags are the options that name a new branch, by git subcommand.
var branchFlags = map[string][]string{
	"checkout": {"-b", "-B", "--orphan"},
	"switch":   {"-c", "-C", "--create", "--force-create", "--orphan"},
	"worktree": {"-b", "-B"},
}

// checkGitItemIDGuard refuses a command that would put a work item id into
// git or onto GitHub, in a repo that keeps them out: in a commit message, a
// line the commit adds, a branch or tag name, pull request text or any commit
// a push would publish.
func checkGitItemIDGuard(event *CloudEvent, projectDir string) string {
	if !isShellTool(event.ToolName) {
		return ""
	}
	calls := shellCalls(shellCommand(event.ToolInput), event.CWD)
	if len(calls) == 0 || gitlink.RulesFor(projectDir) == "" {
		return ""
	}
	owner, _ := paths.Roots(projectDir)
	g := &itemIDGuard{owner: owner, read: map[string]bool{}, tops: map[string]string{}}
	for i, call := range calls {
		if reason := g.checkCall(call, calls[:i]); reason != "" {
			return reason
		}
	}
	return ""
}

// itemIDGuard judges the commands of one shell line, none of which has run yet.
type itemIDGuard struct {
	owner string
	read  map[string]bool   // git commands whose output was judged already
	tops  map[string]string // checkout of each folder
}

func (g *itemIDGuard) checkCall(call shellCall, before []shellCall) string {
	refuse := func(text, what, fix string) string {
		if id := gitlink.ItemIDIn(g.owner, text); id != "" {
			return "Blocked: " + what + id + idReason + fix
		}
		return ""
	}
	const again = "Remove it and run the command again."
	if call.tool == "gh" {
		if _, publishes := valueOptions["gh "+call.sub]; !publishes {
			return ""
		}
		return refuse(call.text(), "", again)
	}
	if reason := refuse(call.substituted(call.newBranch()), "the new branch name holds an id. ", "Name the branch after what it does."); reason != "" {
		return reason
	}
	switch call.sub {
	case "commit":
		message := call
		message.operands = nil // paths; committedLines reads what git will name them
		if reason := refuse(message.text(), "", again+" wipnote links the commit to the item in its own store."); reason != "" {
			return reason
		}
		return refuse(g.committedLines(call, before), "a line the commit adds holds an id. ",
			"State the reason in plain words instead, stage the change and commit again.")
	case "tag":
		if call.has("-d", "--delete") {
			return ""
		}
		return refuse(call.text(), "", again)
	case "merge":
		// Git's default message names the merged branch, so a branch from
		// before the rule needs a message.
		messages := call.values("-m", "--message")
		files := call.values(fileFlags...)
		if len(messages)+len(files) == 0 && !call.has("--squash", "--ff-only") {
			return refuse(strings.Join(call.operands, " "), "git would name the branch in the merge message. ", "Give the merge its own message with -m.")
		}
		return refuse(call.substituted(strings.Join(messages, "\n"))+call.fileText(), "", again)
	case "push":
		return g.checkPush(call, before)
	}
	return ""
}

// newBranch is the name of the branch a git command makes, or "".
func (c shellCall) newBranch() string {
	if name := c.values(branchFlags[c.sub]...); len(name) > 0 {
		return name[0]
	}
	switch n := len(c.operands); {
	case c.sub == "worktree" && n == 2 && c.operands[0] == "add" && !c.has("-d", "--detach"):
		return filepath.Base(c.operands[1]) // git names the branch after the folder
	case c.sub != "branch" || n == 0 || c.has("-d", "-D", "--delete", "-l", "--list", "--contains", "--no-contains",
		"--merged", "--no-merged", "--points-at", "-u", "--set-upstream-to", "--unset-upstream", "--edit-description"):
		return ""
	case c.has("-m", "-M", "--move", "-c", "-C", "--copy"):
		return c.operands[n-1]
	}
	return c.operands[0]
}

// text is a command's arguments, with each file it takes text from in place of
// that file's path.
func (c shellCall) text() string {
	text := strings.Join(c.operands, "\n")
	for _, o := range c.options {
		if !slices.Contains(fileFlags, o.name) {
			text += "\n" + o.value
		}
	}
	return c.substituted(text) + c.fileText()
}

// wipnoteRe matches a wipnote command, whose arguments may name an item.
var wipnoteRe = regexp.MustCompile(`\bwipnote [^\n;&|]*`)

// fileReaders print the files they are given.
var fileReaders = []string{"cat", "head", "tail", "sed"}

// raw is the shell line and the files it reads. It stands in for text that only
// running the line would show. It leaves out wipnote commands and the paths of
// worktrees, whose folders wipnote names after an item.
func (c shellCall) raw() string {
	text := ""
	for _, source := range c.sources {
		line, read := wipnoteRe.ReplaceAllString(source.line, ""), ""
		for _, simple := range parseShellCommands(source.line, source.dirs...) {
			name, args := resolveShellCommand(simple.words)
			files := simple.reads
			if slices.Contains(fileReaders, name) {
				files = slices.Concat(files, args)
			}
			for _, dir := range simple.dirs {
				read += readAll(dir, files)
			}
			if name == "echo" || name == "printf" {
				continue // their arguments are text, not paths
			}
			for _, arg := range slices.Concat(args, simple.reads) {
				if strings.Contains(arg, ".claude/worktrees/") {
					line = strings.Replace(line, arg, "", 1)
				}
			}
		}
		text += "\n" + line + read
	}
	return text
}

// substituted adds the raw line to text that holds a command's output, such as
// a message written as "$(cat <<EOF ...)".
func (c shellCall) substituted(text string) string {
	if strings.Contains(text, substitutionMark) {
		return text + c.raw()
	}
	return text
}

// fileText is the content of the files a command takes text from. Standard
// input and substitutions count as the whole shell line, which feeds them.
func (c shellCall) fileText() string {
	files := c.values(fileFlags...)
	if slices.Contains(files, "-") || strings.Contains(strings.Join(files, ""), substitutionMark) {
		return c.raw() + readAll(c.dir, files)
	}
	return readAll(c.dir, files)
}

func readAll(dir string, files []string) string {
	var b strings.Builder
	for _, f := range files {
		b.WriteString("\n" + readText(joinDir(dir, f)))
	}
	return b.String()
}

// readText returns a regular file's content, up to a size no hand-written
// source file reaches.
func readText(path string) string {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return ""
	}
	data, _ := os.ReadFile(path)
	return string(data)
}

// guardGit runs git for a guard, which must answer while the agent waits.
func guardGit(dir string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(out), "\n")
}

// fromExistingDir is the call seen from the nearest folder that is there, since
// git cannot be asked from one that the line has yet to make. A folder held in a
// variable may be anywhere, and one in a checkout that the line makes has a stage
// of its own.
func (c shellCall) fromExistingDir(before []shellCall) shellCall {
	if strings.Contains(c.dir, "$") || !isDir(c.dir) && slices.ContainsFunc(before, c.inCheckoutOf) {
		return c
	}
	from := c.dir
	for !isDir(from) && filepath.Dir(from) != from {
		from = filepath.Dir(from)
	}
	if from != c.dir && (c.sub == "add" || c.sub == "commit") {
		paths := slices.Clone(c.operands)
		for i, path := range paths {
			if !strings.HasPrefix(path, ":") { // not a path but a pattern of git's
				paths[i] = joinDir(c.dir, path)
			}
		}
		c.operands = paths
	}
	c.dir = from
	return c
}

// inCheckoutOf reports whether c runs in a checkout that maker, an earlier
// command, makes.
func (c shellCall) inCheckoutOf(maker shellCall) bool {
	if maker.sub != "worktree" && maker.sub != "clone" && maker.sub != "init" {
		return false
	}
	if maker.sub == "init" && len(maker.operands) == 0 {
		maker.operands = []string{"."}
	}
	return slices.ContainsFunc(maker.operands, func(name string) bool {
		if maker.sub == "clone" && len(maker.operands) == 1 {
			name = strings.TrimSuffix(filepath.Base(name), ".git")
		}
		return strings.HasPrefix(c.dir+"/", joinDir(maker.dir, name)+"/")
	})
}

// once is guardGit for output the guard judges. Asked again, it returns "": the
// answer is the same, and it held no id.
func (g *itemIDGuard) once(dir string, args ...string) string {
	key := dir + "\x00" + strings.Join(args, "\x00")
	if g.read[key] {
		return ""
	}
	g.read[key] = true
	return guardGit(dir, args...)
}

// addedLines runs a git command that prints a patch and returns its + lines and
// the name of each file it leaves behind, which a binary or empty one has too.
func (g *itemIDGuard) addedLines(dir string, args ...string) string {
	args = slices.Insert(args, 1, "-p", "--raw", "-U0", "--no-color", "--no-ext-diff")
	var text strings.Builder
	for _, line := range strings.Split(g.once(dir, args...), "\n") {
		fields := strings.Split(line, "\t") // ":modes blobs status", the old name if it moved, the name
		switch {
		case strings.HasPrefix(line, "+"):
			text.WriteString("\n" + line)
		case strings.HasPrefix(line, ":") && !strings.HasSuffix(fields[0], " D"):
			text.WriteString("\n" + fields[len(fields)-1])
		}
	}
	return text.String()
}

// committedLines returns the lines the commit would add. A path given to the
// commit is taken without staging it, and nothing else is. A `git add` earlier in
// the same line has not run yet, so the files it names in this repo count too.
func (g *itemIDGuard) committedLines(call shellCall, before []shellCall) string {
	if call.dir == "" {
		return ""
	}
	call = call.fromExistingDir(before)
	named := expandHomes(call.operands)
	text := ""
	unstaged := func(dir string, files []string) {
		text += "\n" + g.addedLines(dir, append([]string{"diff", "HEAD", "--"}, files...)...)
	}
	if len(call.operands) > 0 {
		unstaged(call.dir, named)
	}
	switch {
	case call.has("-a", "--all"):
		text += g.addedLines(call.dir, "diff", "HEAD")
	case len(call.operands) == 0 || call.has("-i", "--include"):
		text += g.addedLines(call.dir, "diff", "--cached")
	}
	for _, add := range before {
		if add.sub != "add" || add.has("-n", "--dry-run") || !g.sameWorktree(add.fromExistingDir(before).dir, call.dir) {
			continue
		}
		add = add.fromExistingDir(before)
		added := expandHomes(add.operands)
		if len(named) > 0 && !call.has("-i", "--include") {
			add.dir, added = call.dir, named // only these are committed
		}
		unstaged(add.dir, added)
		if !add.has("-u", "--update") {
			untracked := g.once(add.dir, append([]string{"ls-files", "-o", "--exclude-standard", "-z", "--"}, added...)...)
			files := strings.Split(strings.Trim(untracked, "\x00"), "\x00")
			for _, f := range files[:min(len(files), maxUntracked)] {
				text += "\n" + f + "\n" + readText(filepath.Join(add.dir, f)) // git's own path, so a ~ in it is a name
			}
		}
	}
	return text
}

// sameWorktree reports whether two folders share a checkout, and so a stage.
func (g *itemIDGuard) sameWorktree(a, b string) bool {
	top := func(dir string) string {
		return cachedGitValue(g.tops, dir, func(dir string) string { return guardGit(dir, "rev-parse", "--show-toplevel") })
	}
	return a == b || top(a) == top(b)
}

func expandHomes(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = expandHome(p)
	}
	return out
}

// checkPush refuses a push that would publish an id: in the name of a branch
// the remote does not have yet, or in a commit it does not have yet. This also
// catches a commit made where no hook runs.
func (g *itemIDGuard) checkPush(call shellCall, before []shellCall) string {
	if call.dir == "" || call.has("-d", "--delete", "--dry-run", "-n") {
		return ""
	}
	call = call.fromExistingDir(before)
	remote, refs := pushedRefs(call)
	for src, name := range refs {
		if id := gitlink.ItemIDIn(g.owner, name); id != "" &&
			guardGit(call.dir, "for-each-ref", "refs/remotes/"+remote+"/"+name) == "" {
			return "Push blocked: the branch name " + name + " holds " + id + ". It" + idReason +
				"Push it under a plain name: git push " + remote + " HEAD:<plain-name>"
		}
		rng := []string{src, "--not", "--remotes=" + remote}
		text := guardGit(call.dir, append([]string{"log", "--format=%B"}, rng...)...) + "\n" +
			g.addedLines(call.dir, append([]string{"log", "--format="}, rng...)...)
		if id := gitlink.ItemIDIn(g.owner, text); id != "" {
			return "Push blocked: a commit it would publish holds " + id + ". It" + idReason +
				"Find it with `git log -p " + src + " --not --remotes=" + remote + "`, reword or amend that commit, and push again."
		}
	}
	return ""
}

// pushedRefs returns the remote and, for each local ref a push sends, the
// branch name it gets there.
func pushedRefs(call shellCall) (remote string, refs map[string]string) {
	current := guardGit(call.dir, "branch", "--show-current")
	ops := call.operands
	if len(ops) > 0 {
		remote = ops[0]
	}
	for _, key := range []string{"branch." + current + ".pushRemote", "remote.pushDefault", "branch." + current + ".remote"} {
		if remote == "" {
			remote = guardGit(call.dir, "config", "--get", key)
		}
	}
	if remote == "" {
		remote = "origin"
	}
	refs = map[string]string{}
	if call.has("--all", "--branches", "--mirror") {
		for _, name := range strings.Fields(guardGit(call.dir, "for-each-ref", "--format=%(refname:short)", "refs/heads")) {
			refs[name] = name
		}
		return remote, refs
	}
	if len(ops) < 2 {
		refs["HEAD"] = current
		return remote, refs
	}
	for _, spec := range ops[1:] {
		src, dst, mapped := strings.Cut(strings.TrimPrefix(spec, "+"), ":")
		if !mapped {
			dst = src
		}
		if dst == "HEAD" {
			dst = current
		}
		if src != "" { // an empty source deletes the remote branch
			refs[src] = strings.TrimPrefix(dst, "refs/heads/")
		}
	}
	return remote, refs
}

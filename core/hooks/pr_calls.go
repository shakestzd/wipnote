package hooks

import (
	"cmp"
	"os"
	"slices"
	"strconv"
	"strings"
)

// prCall reads a command that the gate judges, given the commands before it in
// the line. ok is false for any other command and for one that changes nothing.
func (c shellCall) prCall(before []shellCall) (call PRCall, ok bool) {
	if c.on("--help", "-h", "--dry-run") || c.tool == "git" && slices.ContainsFunc(c.globals, asksAboutGit) {
		return call, false
	}
	switch c.tool + " " + c.sub {
	case "git commit":
		call.Action, call.Commit = PRActionCommit, c.commitTakes(before)
	case "gh pr create":
		call.Action, call.Head, call.Base = PRActionOpen, last(c.values("-H", "--head")), last(c.values("-B", "--base"))
	case "gh pr ready":
		if c.on("--undo") {
			return call, false
		}
		call.Action, call.Head = PRActionReady, last(c.operands)
	default:
		return call, false
	}
	if c.tool == "gh" {
		call.Repo, call.Host = c.namedRepo(), cmp.Or(c.assignment("GH_HOST"), os.Getenv("GH_HOST"))
	}
	call.Dir = c.fromExistingDir(before).dir
	return call, true
}

// asksAboutGit reports an option in front of the subcommand with which git
// prints something and does not run it.
func asksAboutGit(global string) bool {
	return slices.Contains([]string{"--help", "-h", "--version", "-v"}, global)
}

// on reports a yes or no option that is set. gh takes --undo=false too. A value
// that the line does not show counts as set.
func (c shellCall) on(names ...string) bool {
	value := last(c.values(names...))
	set, err := strconv.ParseBool(value)
	return c.has(names...) && (set || err != nil)
}

func last(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[len(values)-1]
}

// namedRepo is the repository that a gh command names, or "": in the address
// of a pull request, with -R, or in GH_REPO here or in the environment, in gh's
// own order.
func (c shellCall) namedRepo() string {
	for _, o := range c.operands {
		if repo, _, ok := strings.Cut(o, "/pull/"); ok && strings.Contains(repo, "://") {
			return repo
		}
	}
	return cmp.Or(last(c.values("-R", "--repo")), c.assignment("GH_REPO"), os.Getenv("GH_REPO"))
}

// assignment is the value that an assignment in front of the command gives a
// variable, or "".
func (c shellCall) assignment(name string) string {
	value := ""
	for _, a := range c.assigned {
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			value = v
		}
	}
	return value
}

func (c shellCall) commitTakes(before []shellCall) PRCommit {
	out := PRCommit{Message: c.commitMessage(), Unknown: c.unknownFiles(before), Squash: c.has("--fixup", "--squash"),
		All: c.has("-a", "--all"), Include: c.has("-i", "--include"), Only: c.has("-o", "--only"), Amend: c.has("--amend")}
	if len(c.operands) > 0 {
		out.Paths = expandHomes(c.fromExistingDir(before).operands)
	}
	for _, b := range before {
		if b.tool != "git" || b.sub != "add" || b.has("-n", "--dry-run") {
			continue
		}
		b = b.fromExistingDir(before)
		var args []string
		for _, o := range b.options {
			args = append(args, o.name)
		}
		out.Adds = append(out.Adds, PRAdd{b.dir, slices.Concat(args, []string{"--"}, expandHomes(b.operands))})
	}
	return out
}

// movers are the git commands that leave a branch, its files or its stage in
// another state. An add is no mover: the check can stage the same files.
var movers = []string{"am", "apply", "checkout", "cherry-pick", "commit", "merge", "mv", "pull", "rebase", "reset", "restore", "revert", "rm", "stash", "switch"}

// addOptions are the options of a git add that the check can run as well.
var addOptions = []string{"-A", "--all", "-u", "--update", "-f", "--force", "-N", "--intent-to-add", "-v", "--verbose"}

// unknownFiles says why the check cannot tell what the commit takes, or "".
func (c shellCall) unknownFiles(before []shellCall) string {
	for _, b := range before {
		if b.tool == "git" && slices.Contains(movers, b.sub) {
			return "git " + b.sub + " comes before it in the line. Commit in a call of its own to have it checked."
		}
	}
	for _, b := range append(slices.Clone(before), c) {
		if b.tool != "git" || b.sub != "add" && b.sub != "commit" {
			continue
		}
		odd := slices.IndexFunc(b.options, func(o shellOption) bool { return b.sub == "add" && !slices.Contains(addOptions, o.name) })
		switch {
		case b.worksElsewhere():
			return "git " + b.sub + " may work on another checkout or stage."
		case b.has("--pathspec-from-file"):
			return "The files are named with --pathspec-from-file."
		case !knownText(strings.Join(b.written().operands, " ")):
			return "The shell expands a path of git " + b.sub + "."
		case odd >= 0:
			return "The check does not follow git add " + b.options[odd].name + "."
		case b.sub == "commit" && b.has("-p", "--patch", "--interactive"):
			return "git commit asks which changes to take."
		}
	}
	return ""
}

// worksElsewhere reports a git command whose checkout or stage is not the one
// of its folder.
func (c shellCall) worksElsewhere() bool {
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		if c.assignment(name) != "" {
			return true
		}
	}
	return slices.ContainsFunc(c.globals, func(g string) bool {
		return strings.HasPrefix(g, "--git-dir") || strings.HasPrefix(g, "--work-tree") || strings.HasPrefix(g, "-C") && g != "-C"
	})
}

// written is the call with the text of its words, where unknownText marks what
// only the shell knows.
func (c shellCall) written() shellCall {
	out := shellCall{tool: c.tool, sub: c.sub}
	out.parse(c.texts)
	return out
}

// commitMessage is the message the command gives, "" when an amend keeps the
// old one, or nil when only a run of the command shows it. A person or a program
// can change it in an editor, and --cleanup takes lines out.
func (c shellCall) commitMessage() *string {
	given, text := c.written(), ""
	files, parts := given.values("-F", "--file"), given.values("-m", "--message")
	switch {
	case c.has("-e", "--edit", "--cleanup"):
		text = unknownText
	case len(files) > 0:
		text = strings.TrimSpace(c.fileOf(files[len(files)-1]))
	case len(parts) > 0:
		text = strings.Join(parts, "\n\n")
	case !c.has("--amend") || !c.has("--no-edit") || c.has("-C", "--reuse-message", "-c", "--reedit-message"):
		text = unknownText
	}
	if !knownText(text) {
		return nil
	}
	return &text
}

// fileOf is the text of a file that the command reads, - being its input. A
// line that names the file twice may write it first.
func (c shellCall) fileOf(name string) string {
	if name == "-" && c.stdin != nil {
		return *c.stdin
	}
	twice := func(s shellSource) bool { return strings.Count(s.line, name) > 1 }
	if name == "-" || !knownText(name) || slices.ContainsFunc(c.sources, twice) {
		return unknownText
	}
	if text := readText(joinDir(c.dir, name)); text != "" {
		return text
	}
	return unknownText
}

// connectorCall reads a connector's create_pull_request. A connector works on
// github.com. One for another host is not told apart here, and passes there.
func connectorCall(event *CloudEvent) PRCall {
	call := PRCall{Action: PRActionOpen, Dir: event.CWD}
	owner, _ := event.ToolInput["owner"].(string)
	repo, _ := event.ToolInput["repo"].(string)
	if owner != "" && repo != "" {
		call.Repo = "github.com/" + owner + "/" + repo
	}
	call.Head, _ = event.ToolInput["head"].(string)
	call.Base, _ = event.ToolInput["base"].(string)
	return call
}

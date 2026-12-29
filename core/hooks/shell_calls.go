package hooks

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// shellCall is one git or gh command of a shell line, and the folder it runs in.
type shellCall struct {
	tool, sub string
	options   []shellOption
	operands  []string
	dir       string
	sources   []shellSource
	// globals are the options before sub, with their values.
	globals []string
	// texts are the words after sub with their text (shell_texts.go). assigned
	// are the assignments in front of the command and stdin is its here-document.
	texts    []string
	assigned []string
	stdin    *string
	// elsewhere marks a copy of the command in a less likely folder.
	elsewhere bool
}

// shellSource is a whole shell line and the folders it may start in. A call from an
// inline script has more: the script, and each line around it, which may feed it.
type shellSource struct {
	line string
	dirs []string
}

// shellOption is one option of a command, such as -m or --file, and its value.
type shellOption struct{ name, value string }

// globalOptions are the options before the subcommand that take the next word.
var globalOptions = map[string]string{
	"git": "-C -c --git-dir --work-tree --namespace",
	"gh":  "-R --repo",
}

// valueOptions are the options whose value may be the next word, by command.
// It lists every gh command that publishes text.
var valueOptions = map[string]string{
	"git add":          "--pathspec-from-file",
	"git branch":       "-u --set-upstream-to --contains --no-contains --points-at --sort --format",
	"git checkout":     "-b -B --orphan --conflict",
	"git commit":       "-m --message -F --file -C --reuse-message -c --reedit-message -t --template --author --date --fixup --squash --trailer --pathspec-from-file",
	"git merge":        "-m --message -F --file -s --strategy -X --strategy-option --into-name",
	"git push":         "-o --push-option --repo --receive-pack --exec",
	"git switch":       "-c --create -C --force-create --orphan --conflict",
	"git tag":          "-m --message -F --file -u --local-user --trailer",
	"git worktree":     "-b -B --reason",
	"gh issue comment": "-b --body -F --body-file -R --repo",
	"gh issue create":  "-t --title -b --body -F --body-file -a --assignee -l --label -m --milestone -p --project -T --template -R --repo",
	"gh issue edit":    "-t --title -b --body -F --body-file -m --milestone -R --repo",
	"gh pr comment":    "-b --body -F --body-file -R --repo",
	"gh pr create": "-t --title -b --body -F --body-file -a --assignee -l --label -m --milestone -p --project -T --template -R --repo " +
		"-B --base -H --head -r --reviewer",
	"gh pr edit":   "-t --title -b --body -F --body-file -m --milestone -B --base -R --repo",
	"gh pr merge":  "-t --subject -b --body -F --body-file -A --author-email --match-head-commit -R --repo",
	"gh pr review": "-b --body -F --body-file -R --repo",
}

// shellCalls returns the git and gh commands of a shell line in order,
// each in the folder that `cd` and `git -C` put it in. A command that may run in
// several folders is there once for each, the likeliest last. The sub of a gh
// command is two words.
//
// wipnote:size-ok: one pass over a command's words; each step consumes the words the last one left.
func shellCalls(cmd string, cwds ...string) []shellCall {
	var calls []shellCall
	source := shellSource{line: cmd, dirs: cwds}
	for _, simple := range parseShellCommands(cmd, cwds...) {
		tool, words := resolveShellCommand(simple.words)
		if script := inlineScript(tool, words); script != "" && script != cmd {
			for _, call := range shellCalls(script, simple.dirs...) {
				call.sources = append(call.sources, source)
				calls = append(calls, call)
			}
			continue
		}
		if len(words) == 0 {
			continue
		}
		call := shellCall{tool: tool, sources: []shellSource{source}, assigned: simple.assigned, stdin: simple.stdin}
		valued, known := globalOptions[call.tool]
		if !known {
			continue
		}
		var moves, globals []string
		skipGlobals := func() {
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				if len(words) > 1 && slices.Contains(strings.Fields(valued), words[0]) {
					if words[0] == "-C" {
						moves = append(moves, words[1])
					}
					globals, words = append(globals, words[0]), words[1:]
				}
				globals, words = append(globals, words[0]), words[1:]
			}
		}
		if skipGlobals(); len(words) == 0 {
			continue
		}
		call.sub, words, call.globals = words[0], words[1:], globals
		if call.tool == "gh" {
			if skipGlobals(); len(words) > 0 {
				call.sub, words = call.sub+" "+words[0], words[1:]
			}
			if call.sub == "pr new" { // gh's other name for it
				call.sub = "pr create"
			}
		}
		call.texts = simple.texts[len(simple.texts)-len(words):]
		if call.tool == "gh" { // it takes them after the subcommand too
			words = slices.Concat(globals, words)
		}
		call.parse(words)
		for i := range simple.dirs {
			call.dir, call.elsewhere = simple.dirs[i], i < len(simple.dirs)-1
			for _, dir := range moves {
				call.dir = joinDir(call.dir, dir)
			}
			calls = append(calls, call)
		}
	}
	return calls
}

// joinDir resolves a path of a command run in cwd, as the shell does.
func joinDir(cwd, dir string) string {
	dir = expandHome(dir)
	if filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(cwd, dir)
}

// expandHome replaces a leading ~ with the home folder. The words have lost
// their quotes by now, so a quoted "~/x", which the shell leaves alone, is
// expanded too. That matters only where a folder is really named ~.
func expandHome(path string) string {
	home := os.Getenv("HOME")
	if home == "" || path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}
	return filepath.Join(home, path[1:])
}

// parse sorts args into options and operands as git and gh do: a value follows
// its option as the next word, after a =, or joined to a short one, and short
// options may share a dash.
func (c *shellCall) parse(args []string) {
	valued := strings.Fields(valueOptions[c.tool+" "+c.sub])
	if c.tool == "gh" {
		valued = append(valued, strings.Fields(globalOptions["gh"])...)
	}
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		// Git takes the start of a long option for the whole one.
		full := func(name string) string {
			for _, option := range valued {
				if c.tool == "git" && len(name) > 2 && name != "--force" && strings.HasPrefix(option, name) {
					return option
				}
			}
			return name
		}
		next := func(name string) {
			opt := shellOption{name: name}
			if slices.Contains(valued, name) && len(args) > 0 {
				opt.value, args = args[0], args[1:]
			}
			c.options = append(c.options, opt)
		}
		switch {
		case arg == "--":
			c.operands = append(c.operands, args...)
			return
		case strings.HasPrefix(arg, "--"):
			if name, value, joined := strings.Cut(arg, "="); joined {
				c.options = append(c.options, shellOption{full(name), value})
			} else {
				next(full(name))
			}
		case len(arg) > 1 && arg[0] == '-':
			for i := 1; i < len(arg); i++ {
				name := "-" + arg[i:i+1]
				if rest := arg[i+1:]; rest != "" && slices.Contains(valued, name) {
					c.options = append(c.options, shellOption{name, strings.TrimPrefix(rest, "=")})
					break
				}
				next(name)
			}
		default:
			c.operands = append(c.operands, arg)
		}
	}
}

func (c shellCall) has(names ...string) bool {
	return slices.ContainsFunc(c.options, func(o shellOption) bool { return slices.Contains(names, o.name) })
}

// values are the values given to the named options.
func (c shellCall) values(names ...string) []string {
	var values []string
	for _, o := range c.options {
		if slices.Contains(names, o.name) {
			values = append(values, o.value)
		}
	}
	return values
}

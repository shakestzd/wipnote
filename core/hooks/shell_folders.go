package hooks

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// A move may not happen: after ||, in an if, in a function nobody calls, or to
// a folder that is not there. The guards then judge every folder the shell may
// be in, so shellWalk follows the ones it is in after a command that worked
// and after one that failed.

// shellPlace is a folder a shell may be in, and those it can go back to.
type shellPlace struct {
	dir      string
	previous string   // for `cd -`, "" when the line has not moved yet
	pushed   []string // for popd, the newest last
}

type shellFolders []shellPlace

// maxShellFolders bounds how many places are followed, since each costs a guard
// a few git commands.
const maxShellFolders = 8

// or returns the places in f and g, those of g last. When they are too many,
// those whose folder is not there go first.
func (f shellFolders) or(g shellFolders) shellFolders {
	all := slices.Clone(f)
	for _, p := range g {
		same := func(q shellPlace) bool {
			return p.dir == q.dir && p.previous == q.previous && slices.Equal(p.pushed, q.pushed)
		}
		all = append(slices.DeleteFunc(all, same), p)
	}
	for len(all) > maxShellFolders {
		missing := slices.IndexFunc(all, func(p shellPlace) bool { return !isDir(p.dir) })
		all = slices.Delete(all, max(missing, 0), max(missing, 0)+1)
	}
	return all
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func (f shellFolders) dirs() []string {
	var dirs []string
	for _, p := range f {
		if !slices.Contains(dirs, p.dir) {
			dirs = append(dirs, p.dir)
		}
	}
	return dirs
}

// shellWalk is how far a shell has got in a line, and where that leaves it.
type shellWalk struct {
	worked, failed shellFolders // after the last command, by how it ended
	list           shellFolders // where the current list began
	join           string       // the && or || before the current command
	inPipe         bool         // a pipe feeds the current command
	group          bool         // the current command is a ( ... )
	function       bool         // a function's name came last, so its body is next
	open           []shellCompound
}

// shellCompound is a { ... }, if, loop or case that has not ended.
type shellCompound struct {
	outer  shellWalk    // the walk when it began
	before shellFolders // where it leaves the shell when no branch runs
	ends   shellFolders // where the branches before this one left it
	kind   string
	maybe  bool // it may run in part or not at all
}

func newShellWalk(at shellFolders) shellWalk {
	return shellWalk{worked: at, failed: at, list: at}
}

// subshell returns the walk of a subshell that starts at the current command.
func (w *shellWalk) subshell() shellWalk { return newShellWalk(w.here()) }

// here returns where the current command runs.
func (w *shellWalk) here() shellFolders {
	switch {
	case w.join == "&&" && len(w.worked) > 0:
		return w.worked
	case w.join == "||" && len(w.failed) > 0:
		return w.failed
	}
	return w.failed.or(w.worked)
}

// next passes the command in words and the operator op that ends it, and
// returns the folders the command runs in.
func (w *shellWalk) next(words []string, op string) []string {
	hadWords, negated := len(words) > 0, slices.Contains(words, "!")
	words, closed := w.keywords(words)
	if len(words) > 0 {
		w.function = op == "(" && len(words) == 1
	}
	at := w.here()
	switch {
	case len(words) > 0 || w.group && op != "(":
		worked, failed := at.move(resolveShellCommand(words))
		if negated {
			worked, failed = failed, worked
		}
		w.ran(at, worked, failed, op)
	case closed != nil:
		w.ran(at, closed, closed, op)
	case hadWords || op == "(" || op == "\n" && (w.join != "" || w.inPipe):
		return at.dirs() // the command is still to come
	default:
		w.ran(at, at, at, op)
	}
	return at.dirs()
}

// ran records where a command that started at `at` leaves the shell.
func (w *shellWalk) ran(at, worked, failed shellFolders, op string) {
	w.group = false
	if op == "|" || op == "|&" { // runs in a subshell
		w.inPipe = true
		return
	}
	if w.inPipe { // bash runs the last command of a pipe in a subshell, zsh does not
		worked, failed = at.or(worked), at.or(failed)
	}
	switch w.join {
	case "&&":
		failed = w.failed.or(failed)
	case "||":
		worked = w.worked.or(worked)
	}
	w.worked, w.failed, w.join, w.inPipe = worked, failed, "", false
	switch op {
	case "&&", "||":
		w.join = op
	case "&": // the whole list ran in a subshell
		w.startList(w.list)
	default:
		end := failed.or(worked)
		if n := len(w.open); n > 0 && w.open[n-1].kind == "case" {
			end = w.open[n-1].before.or(end) // the next branch starts afresh
		}
		w.startList(end)
	}
}

func (w *shellWalk) startList(at shellFolders) {
	w.worked, w.failed, w.list, w.join, w.inPipe = at, at, at, "", false
}

// keywords takes the shell keywords off the front of words. When they end a
// compound command, closed is where that leaves the shell.
func (w *shellWalk) keywords(words []string) (rest []string, closed shellFolders) {
	for len(words) > 0 {
		word := words[0]
		switch word {
		case "{", "if", "while", "until", "for", "select", "case":
			w.begin(word)
			if word == "for" || word == "select" || word == "case" {
				return nil, nil // names and values, no command
			}
		case "function":
			w.function = true
			words = words[min(1, len(words)-1):] // its name
		case "then", "do":
			if n := len(w.open); n > 0 {
				w.open[n-1].before = w.here()
			}
		case "else", "elif":
			if n := len(w.open); n > 0 {
				last := &w.open[n-1]
				last.ends = last.ends.or(w.here())
				w.startList(last.before)
				if word == "else" {
					last.before = nil // one branch runs for sure
				}
			}
		case "}", "fi", "done", "esac":
			if n := len(w.open); n > 0 {
				last, end := w.open[n-1], w.failed.or(w.worked)
				if last.maybe {
					end = last.before.or(last.ends).or(end)
				}
				*w = last.outer
				closed = end
			}
		case "!":
		default:
			return words, closed
		}
		words = words[1:]
	}
	return nil, closed
}

func (w *shellWalk) begin(kind string) {
	at := w.here()
	outer := *w
	outer.group, outer.function = false, false
	w.open = append(w.open, shellCompound{outer: outer, before: at, kind: kind, maybe: kind != "{" || w.function})
	w.group, w.function = false, false
	w.startList(at)
}

// move returns where cd, pushd and popd leave the shell, by whether they
// worked. Any other command leaves it in place.
func (f shellFolders) move(name string, args []string) (worked, failed shellFolders) {
	if name != "cd" && name != "pushd" && name != "popd" {
		return f, f
	}
	physical, stay := false, false
	for len(args) > 0 && len(args[0]) > 1 && args[0][0] == '-' && !isStackIndex(args[0]) {
		flag := args[0]
		args = args[1:]
		if flag == "--" {
			break
		}
		physical = physical || strings.Contains(flag, "P")
		stay = stay || flag == "-n"
	}
	for _, p := range f {
		moved := p.move(name, args, physical, stay)
		if moved.dir != "" {
			worked = worked.or(shellFolders{moved})
		}
		// A folder held in a variable is taken to be there.
		known := strings.Contains(moved.dir, "$") || isDir(moved.dir)
		if !known || len(args) > 1 {
			failed = failed.or(shellFolders{p})
		}
	}
	return worked, failed
}

// isStackIndex reports whether a word is the +1 or -1 of pushd and popd.
func isStackIndex(word string) bool {
	return len(word) > 1 && (word[0] == '+' || word[0] == '-') && strings.Trim(word[1:], "0123456789") == ""
}

// numbered returns the place after a pushd or popd of +N, counted from the
// folder the shell is in, or -N, counted from the oldest.
func (p shellPlace) numbered(name, index string) shellPlace {
	stack := append(slices.Clone(p.pushed), p.dir)
	slices.Reverse(stack)
	n, err := strconv.Atoi(index[1:])
	if index[0] == '-' {
		n = len(stack) - 1 - n
	}
	if err != nil || n < 0 || n >= len(stack) || name == "popd" && len(stack) == 1 {
		return shellPlace{}
	}
	if name == "pushd" {
		stack = append(slices.Clone(stack[n:]), stack[:n]...)
	} else {
		stack = slices.Delete(stack, n, n+1)
		if n > 0 { // the shell does not move
			slices.Reverse(stack)
			return shellPlace{dir: p.dir, previous: p.previous, pushed: stack[:len(stack)-1]}
		}
	}
	dir := stack[0]
	slices.Reverse(stack)
	return shellPlace{dir: dir, previous: p.dir, pushed: stack[:len(stack)-1]}
}

// move returns the place after a cd, pushd or popd, with no dir when there is
// nowhere to go. With stay (-n) only the pushed folders change.
func (p shellPlace) move(name string, args []string, physical, stay bool) shellPlace {
	if name != "cd" && len(args) > 0 && isStackIndex(args[0]) {
		if stay {
			return p
		}
		return p.numbered(name, args[0])
	}
	target := ""
	last := len(p.pushed) - 1
	pushed := slices.Clip(p.pushed)
	switch {
	case name == "popd" || name == "pushd" && len(args) == 0:
		if last < 0 || stay && name == "pushd" {
			break
		}
		target, pushed = p.pushed[last], slices.Clip(p.pushed[:last])
	case len(args) == 0:
		target = os.Getenv("HOME")
	case args[0] == "-":
		target = p.previous
	case args[0] != "":
		target = joinDir(p.dir, p.expandTilde(args[0]))
		if real, err := filepath.EvalSymlinks(target); physical && err == nil {
			target = real
		}
	}
	switch {
	case target == "":
		return shellPlace{}
	case stay && name == "pushd":
		return shellPlace{dir: p.dir, previous: p.previous, pushed: append(pushed, target)}
	case stay && name == "popd":
		return shellPlace{dir: p.dir, previous: p.previous, pushed: pushed}
	case name == "pushd":
		pushed = append(pushed, p.dir)
	}
	return shellPlace{dir: target, previous: p.dir, pushed: pushed}
}

// expandTilde replaces a leading ~- or ~+, the previous and the current folder.
func (p shellPlace) expandTilde(path string) string {
	for tilde, dir := range map[string]string{"~-": p.previous, "~+": p.dir} {
		if rest, ok := strings.CutPrefix(path, tilde); ok && dir != "" && (rest == "" || rest[0] == '/') {
			return dir + rest
		}
	}
	return path
}

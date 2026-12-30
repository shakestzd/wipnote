package hooks

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Store guard: decides whether a shell command MUTATES the managed .wipnote/
// store (GH-#180). parseShellCommands reads the line as the shell would, and
// the decision is made per simple command on resolved operation targets:
// redirect destinations, arguments of file-mutating commands, and the pathspecs
// of path-taking git subcommands. The store path merely appearing in a message,
// a comment, a heredoc body or quoted prose is never a target, so documenting
// the rule cannot trip the guard. Runtime scratch directories the store never
// commits (.wipnote/logs/) are exempt, see isWipnoteRuntimeExemptPath, and so
// is the workshop, see inWorkshopEntry.
//
// The guard keeps an agent on the sanctioned path. It is not a sandbox: a
// `git add -A`, a `cd` into the store, a script file, or a target produced by
// command substitution like `rm "$(printf /tmp/p/.wipnote/bugs/a.html)"` passes.

// bashCommandWritesWipnoteStore reports whether any command in cmd mutates the
// store. The wipnote CLI is the sanctioned writer and passes because it is not
// one of the commands judged here (commitWipnoteArtifact runs inside that
// process, so its git calls never reach this hook). A shell redirect of its
// output into the store is still a direct write.
func bashCommandWritesWipnoteStore(cmd string) bool {
	return scriptWritesWipnoteStore(cmd, maxNestedScripts)
}

// maxNestedScripts is how many `sh -c` and `eval` scripts inside one another
// the guard reads. Each level reads its text again, so the depth is bounded.
const maxNestedScripts = 4

func scriptWritesWipnoteStore(script string, nested int) bool {
	for _, c := range parseShellCommands(script) {
		name, args := resolveShellCommand(c.words)
		if anyWipnoteStorePath(c.writes) || commandMutatesWipnoteStore(name, args) {
			return true
		}
		if inner := inlineScript(name, args); inner != "" && nested > 0 && scriptWritesWipnoteStore(inner, nested-1) {
			return true
		}
	}
	return false
}

// heredocStartRe matches a heredoc operator (<<EOF, <<-EOF, <<'EOF', <<"EOF",
// <<\EOF). The leading (?:^|[^<]) keeps here-strings (<<<) from matching.
var heredocStartRe = regexp.MustCompile(`(?:^|[^<])<<-?\s*(?:'([^']+)'|"([^"]+)"|\\?([A-Za-z_][A-Za-z0-9_]*))`)

// stripHeredocBodies removes the body lines of every heredoc in cmd, keeping
// the line that carries the operator (its redirects are still targets).
func stripHeredocBodies(cmd string) string {
	if !strings.Contains(cmd, "<<") {
		return cmd
	}
	lines := strings.Split(cmd, "\n")
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		out = append(out, lines[i])
		m := heredocStartRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		delim := m[1] + m[2] + m[3]
		for i+1 < len(lines) {
			i++
			if strings.TrimSpace(lines[i]) == delim {
				break
			}
		}
	}
	return strings.Join(out, "\n")
}

// commandMutatesWipnoteStore reports whether running name with args changes a
// file inside the store.
func commandMutatesWipnoteStore(name string, args []string) bool {
	switch name {
	case "rm", "mv", "touch", "chmod", "mkdir", "tee":
		return anyWipnoteStorePath(args)
	case "cp":
		return isWipnoteStorePath(cpDestination(args))
	case "sed":
		return anyWipnoteStorePath(sedEditedFiles(args))
	case "python", "python2", "python3":
		return pythonInlineCodeWritesStore(args)
	case "git":
		return gitMutatesWipnoteStore(args)
	}
	return false
}

// cpDestination returns where cp writes: the -t value, or the last operand.
// Copying out of the store only reads it.
func cpDestination(args []string) string {
	last := ""
	for i, a := range args {
		if a == "-t" || a == "--target-directory" {
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		}
		if dir, ok := strings.CutPrefix(a, "--target-directory="); ok {
			return dir
		}
		if dir, ok := strings.CutPrefix(a, "-t"); ok {
			return dir
		}
		if !strings.HasPrefix(a, "-") {
			last = a
		}
	}
	return last
}

// splitShellCommandArgs returns the command word and its arguments, skipping
// leading env assignments, redirect operators with their targets, and leading
// subshell/group punctuation.
func splitShellCommandArgs(words []string) (string, []string) {
	var plain []string
	for i := 0; i < len(words); i++ {
		w := words[i]
		if isOutputRedirectOp(w) {
			i++ // skip the redirect target
			continue
		}
		plain = append(plain, w)
	}
	for len(plain) > 0 {
		first := strings.TrimLeft(plain[0], "({ ")
		if first == "" {
			plain = plain[1:]
			continue
		}
		if strings.Contains(first, "=") && !strings.HasPrefix(first, "-") {
			plain = plain[1:]
			continue
		}
		return first, plain[1:]
	}
	return "", nil
}

// isOutputRedirectOp reports whether a token is a stdout-style redirect
// operator produced by tokenizeShellWords: >, >>, 1>, 2>>, &>, &>>.
func isOutputRedirectOp(tok string) bool {
	trimmed := strings.TrimRight(tok, ">")
	if len(trimmed) == len(tok) {
		return false
	}
	if trimmed == "" || trimmed == "&" {
		return true
	}
	return strings.Trim(trimmed, "0123456789") == ""
}

// isWipnoteStorePath reports whether a single argument is a path inside the
// managed store: ".wipnote", ".wipnote/…", or ".wipnote/" as a path element
// after "/" or "=". ".wipnote/" inside prose or a sed/regex expression (e.g.
// 's|.wipnote/|x|') is not a target.
func isWipnoteStorePath(arg string) bool {
	arg = strings.TrimRight(arg, ")};")
	if inWorkshopEntry(arg) {
		return false
	}
	if arg == ".wipnote" || strings.HasSuffix(arg, "/.wipnote") {
		return true // the store root itself, not a runtime subpath under it
	}
	if rel, ok := strings.CutPrefix(arg, ".wipnote/"); ok {
		return !isWipnoteRuntimeExemptPath(rel)
	}
	// The last element decides: an app-owned store's path is
	// ~/.wipnote/projects/<name>/.wipnote/<rel>, with .wipnote/ in it twice.
	for end := len(arg); end > 0; {
		idx := strings.LastIndex(arg[:end], ".wipnote/")
		if idx <= 0 {
			break
		}
		if prev := arg[idx-1]; prev == '/' || prev == '=' {
			return !isWipnoteRuntimeExemptPath(arg[idx+len(".wipnote/"):])
		}
		end = idx
	}
	return false
}

// wipnoteRuntimeExemptPrefixes are .wipnote/ subdirectories that are
// gitignored runtime scratch space (see .wipnote/.gitignore's "Runtime/
// session directories" section) rather than committed store content — the
// guard's job is protecting the canonical, git-tracked work-item artifacts,
// and a plain Bash write under one of these can never mutate anything that
// exists to protect. "logs/" is the concrete case: the context-pack Act-First
// preamble (feat-a4f1332a) mandates `mkdir`/`>>` into .wipnote/logs/progress/
// as an agent's literal first tool call, before `wipnote start` has even run.
var wipnoteRuntimeExemptPrefixes = []string{"logs/"}

func isWipnoteRuntimeExemptPath(rel string) bool {
	for _, prefix := range wipnoteRuntimeExemptPrefixes {
		if strings.HasPrefix(path.Clean(rel)+"/", prefix) {
			return true
		}
	}
	return false
}

func anyWipnoteStorePath(args []string) bool {
	for _, a := range args {
		if isWipnoteStorePath(a) {
			return true
		}
	}
	return false
}

// sedEditedFiles returns the files sed changes: its operands without the
// script when it edits in place, and none otherwise.
func sedEditedFiles(args []string) []string {
	var operands []string
	inPlace, hasScriptFlag := false, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "": // the suffix of BSD `sed -i ''`
		case a == "--expression" || a == "--file":
			hasScriptFlag = true
			i++
		case strings.HasPrefix(a, "--"):
			inPlace = inPlace || strings.HasPrefix(a, "--in-place")
			hasScriptFlag = hasScriptFlag || strings.HasPrefix(a, "--expression") || strings.HasPrefix(a, "--file")
		case strings.HasPrefix(a, "-"):
			// The rest of the word after i, e or f is that flag's value.
			end := strings.IndexAny(a, "ief")
			if end < 0 {
				continue
			}
			if a[end] == 'i' {
				inPlace = true
				continue
			}
			hasScriptFlag = true
			if end == len(a)-1 {
				i++
			}
		default:
			operands = append(operands, a)
		}
	}
	if !inPlace {
		return nil
	}
	if !hasScriptFlag && len(operands) > 0 {
		return operands[1:]
	}
	return operands
}

// pythonStoreWrite matches the calls that change files: open for writing, the
// pathlib, os and shutil writers, and running another program.
var pythonStoreWrite = regexp.MustCompile(
	`open\((?:[^)]*,)?\s*(?:mode\s*=\s*)?['"](?:[wax][bt+]*|r[bt]*\+[bt]*)['"]` +
		`|\.(?:write_text|write_bytes|unlink|mkdir|touch|rmdir|rename|chmod|symlink_to|hardlink_to)\(` +
		`|\b(?:pathlib\.)?Path\([^)]*\)\.replace\(` +
		`|\.replace\(\s*(?:target\s*=\s*)?[^,=()]+\s*\)` +
		`|\bos\.(?:remove|replace|rename|renames|rmdir|unlink|mkdir|makedirs|chmod|symlink|link|system|truncate)\(` +
		`|\bshutil\.(?:move|rmtree)\(` +
		`|\bshutil\.copy\w*\([^,]*,[^)]*\.wipnote/` +
		`|\bsubprocess\.`)

// pythonInlineCodeWritesStore reports whether a `python -c <code>` literal
// names the store and also changes files. It does not work out which file is
// changed, so code that reads the store and writes elsewhere counts too, as
// does any subprocess call. A one-positional-argument or target-keyword
// .replace is assumed to be pathlib; a regex cannot tell receiver types or
// aliases. Other reads do not count.
func pythonInlineCodeWritesStore(args []string) bool {
	for i, a := range args {
		if a == "-c" && i+1 < len(args) {
			code := args[i+1]
			return codeNamesStore(code) && pythonStoreWrite.MatchString(code)
		}
	}
	return false
}

// tokenizeShellWords splits one shell segment into words with POSIX-style
// quote handling ('…', "…", backslash). Quotes are removed from the returned
// words. Output redirect operators (>, >>, N>, N>>, &>, &>>) are emitted as
// their own words so callers can pair them with their target.
func tokenizeShellWords(segment string) []string {
	var words []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			words = append(words, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(segment); i++ {
		c := segment[i]
		switch {
		case c == ' ' || c == '\t':
			flush()
		case c == '\\' && i+1 < len(segment):
			i++
			cur.WriteByte(segment[i])
		case c == '\'':
			end := strings.IndexByte(segment[i+1:], '\'')
			if end < 0 {
				end = len(segment) - i - 1
			}
			cur.WriteString(segment[i+1 : i+1+end])
			i += end + 1
		case c == '"':
			i = readDoubleQuoted(segment, i+1, &cur)
		case c == '&' && i+1 < len(segment) && segment[i+1] == '>':
			flush()
			cur.WriteByte('&')
		case c == '>':
			if s := cur.String(); s != "&" && strings.Trim(s, "0123456789") != "" {
				flush()
			}
			cur.WriteByte('>')
			if i+1 < len(segment) && segment[i+1] == '>' {
				cur.WriteByte('>')
				i++
			}
			flush()
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return words
}

// readDoubleQuoted appends the body of a double-quoted string starting at
// segment[start] to cur and returns the index of the closing quote (or the
// last index when unterminated).
func readDoubleQuoted(segment string, start int, cur *strings.Builder) int {
	i := start
	for ; i < len(segment); i++ {
		c := segment[i]
		if c == '\\' && i+1 < len(segment) && strings.IndexByte(`"\$`+"`", segment[i+1]) >= 0 {
			i++
			cur.WriteByte(segment[i])
			continue
		}
		if c == '"' {
			return i
		}
		cur.WriteByte(c)
	}
	return i
}

// gitOptions describes the options of a git subcommand that change how the
// store guard reads its arguments.
type gitOptions struct {
	// takesValue options are followed by a message, a branch or a ref, which
	// is never a pathspec.
	takesValue []string
	// dryRun options make git only print what it would do.
	dryRun []string
}

// gitStoreMutations lists the git subcommands that stage, commit or change the
// paths they are given. For commit, "-n" skips the hooks and is no dry run.
var gitStoreMutations = map[string]gitOptions{
	"add":      {dryRun: []string{"-n", "--dry-run"}},
	"checkout": {takesValue: []string{"-b", "-B", "--orphan", "--conflict"}},
	"clean":    {takesValue: []string{"-e", "--exclude"}, dryRun: []string{"-n", "--dry-run"}},
	"commit": {takesValue: []string{"-m", "--message", "-F", "--file", "-C", "--reuse-message",
		"-c", "--reedit-message", "-t", "--template", "--author", "--date", "--fixup", "--squash", "--trailer"},
		dryRun: []string{"--dry-run", "--short", "--porcelain", "--long"}},
	"mv":      {dryRun: []string{"-n", "--dry-run"}},
	"restore": {takesValue: []string{"-s", "--source", "--conflict"}},
	"rm":      {dryRun: []string{"-n", "--dry-run"}},
	"stash":   {takesValue: []string{"-m", "--message"}},
}

// gitGlobalValueFlags are the options before the subcommand that take a
// separate argument.
var gitGlobalValueFlags = []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env"}

// gitMutatesWipnoteStore reports whether a git invocation runs one of
// gitStoreMutations on a pathspec inside the store, or anywhere when -C puts it
// inside the store. Dry runs, the stash forms that take no pathspec, and
// pathspecs that exclude the store are not mutations.
func gitMutatesWipnoteStore(args []string) bool {
	sub, rest, dir := gitSubcommand(args)
	opts, mutates := gitStoreMutations[sub]
	if !mutates {
		return false
	}
	if sub == "stash" && len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		if rest[0] != "push" {
			return false
		}
		rest = rest[1:]
	}
	specs, dryRun := gitPathspecs(rest, opts)
	if dryRun {
		return false
	}
	return isWipnoteStorePath(dir) || anyWipnoteStorePath(specs)
}

// gitSubcommand returns the subcommand, its arguments and the folder the -C
// options select.
func gitSubcommand(args []string) (sub string, rest []string, dir string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			return a, args[i+1:], dir
		}
		if !slices.Contains(gitGlobalValueFlags, a) || i+1 >= len(args) {
			continue
		}
		i++
		if a == "-C" {
			if path.IsAbs(args[i]) {
				dir = ""
			}
			dir = path.Join(dir, args[i])
		}
	}
	return "", nil, dir
}

// gitPathspecs returns the paths a subcommand is given and whether it is a dry
// run. Refs come back as paths too: git tells them apart only by looking at the
// repository.
func gitPathspecs(args []string, opts gitOptions) (specs []string, dryRun bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			for _, spec := range args[i+1:] {
				specs = append(specs, includedGitPath(spec))
			}
			break
		}
		if !strings.HasPrefix(a, "-") {
			specs = append(specs, includedGitPath(a))
			continue
		}
		flags, valueFollows := splitGitFlags(a, opts.takesValue)
		for _, flag := range flags {
			dryRun = dryRun || slices.Contains(opts.dryRun, flag)
		}
		if valueFollows {
			i++
		}
	}
	return specs, dryRun
}

// splitGitFlags splits an option word into its flags ("-am" is "-a" and "-m")
// and reports whether the last one takes the next word as its value. In
// "-mtext" the rest of the word is the value.
func splitGitFlags(word string, takesValue []string) (flags []string, valueFollows bool) {
	if strings.HasPrefix(word, "--") {
		return []string{word}, slices.Contains(takesValue, word)
	}
	for i := 1; i < len(word); i++ {
		flag := "-" + word[i:i+1]
		flags = append(flags, flag)
		if slices.Contains(takesValue, flag) {
			return flags, i == len(word)-1
		}
	}
	return flags, false
}

// includedGitPath strips pathspec magic (":/", ":(top)") from spec and returns
// "" for one that excludes its path (":!", ":^", ":(exclude)").
func includedGitPath(spec string) string {
	if magic, ok := strings.CutPrefix(spec, ":("); ok {
		words, rest, _ := strings.Cut(magic, ")")
		if slices.Contains(strings.Split(words, ","), "exclude") {
			return ""
		}
		return rest
	}
	short, ok := strings.CutPrefix(spec, ":")
	if !ok {
		return spec
	}
	rest := strings.TrimLeft(short, "/!^")
	if strings.ContainsAny(short[:len(short)-len(rest)], "!^") {
		return ""
	}
	return rest
}

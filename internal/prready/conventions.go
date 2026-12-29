package prready

import (
	"fmt"
	"regexp"
	"strings"
)

// Conventions are the rules that a repository states in its own files. A
// repository without the line does not have the rule.
type Conventions struct {
	Prefixes    []string // "Prefix every commit:" and the prefixes it names
	LogEvery    bool     // "Log every change:"
	NoForcePush bool     // "Never force-push"
}

// conventionFiles hold a repository's rules. The first one with a line wins.
var conventionFiles = []string{"AGENTS.md", "CLAUDE.md", "CONTRIBUTING.md"}

const (
	linePrefix  = "Prefix every commit:"
	lineLog     = "Log every change:"
	lineNoForce = "Never force-push"
)

// readConventions reads them from the base: a branch does not change the
// rules that it is judged by.
func (g *repo) readConventions(b *Branch) {
	present := map[string]bool{}
	for _, file := range strings.Split(g.git("ls-tree", "-z", "--name-only", b.BaseSHA), "\x00") {
		present[file] = true
	}
	for _, file := range conventionFiles {
		if !present[file] {
			continue
		}
		c := conventionsIn(g.git("show", b.BaseSHA+":"+file))
		if len(b.Prefixes) == 0 {
			b.Prefixes = c.Prefixes
		}
		b.LogEvery = b.LogEvery || c.LogEvery
		b.NoForcePush = b.NoForcePush || c.NoForcePush
	}
}

func conventionsIn(markdown string) Conventions {
	var c Conventions
	if rest, ok := statedLine(markdown, linePrefix); ok {
		c.Prefixes = prefixesIn(rest)
	}
	_, c.LogEvery = statedLine(markdown, lineLog)
	// "Never force-push to main" says nothing about other branches.
	rest, ok := statedLine(markdown, lineNoForce)
	c.NoForcePush = ok && !strings.HasPrefix(strings.TrimSpace(rest), "to ")
	return c
}

// lineStart is the Markdown that may come before a rule: a list or quote mark.
var lineStart = regexp.MustCompile(`^[\s>*+#-]*(?:\d+[.)]\s+)?`)

// statedLine finds the line that starts with start and returns the rest of it.
// A line in a code block is an example.
func statedLine(markdown, start string) (rest string, ok bool) {
	fenced := false
	for _, line := range strings.Split(markdown, "\n") {
		if fence.MatchString(line) {
			fenced = !fenced
		}
		line = strings.NewReplacer("**", "", "__", "").Replace(line)
		line = line[len(lineStart.FindString(line)):]
		if !fenced && len(line) >= len(start) && strings.EqualFold(line[:len(start)], start) {
			return strings.TrimSpace(line[len(start):]), true
		}
	}
	return "", false
}

var quotedCode = regexp.MustCompile("`([^`\\s]+)`")

// prefixesIn reads the prefixes that a line names: the words that end in a
// colon, or else the words in backticks. <type>: is a placeholder and no prefix.
func prefixesIn(text string) []string {
	var quoted, colons []string
	for _, m := range quotedCode.FindAllStringSubmatch(text, -1) {
		if !strings.Contains(m[1], "<") {
			quoted = append(quoted, m[1])
		}
	}
	words := quoted
	if len(words) == 0 {
		words = strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" \t\r,;/|", r) })
	}
	for _, w := range words {
		if len(w) > 1 && strings.HasSuffix(w, ":") && !strings.ContainsAny(w, "<`") {
			colons = append(colons, w)
		}
	}
	if len(colons) > 0 {
		return colons
	}
	return quoted
}

// startsWith reports a subject with the prefix. One that ends in a colon also
// takes a scope or a mark before it: feat(cli)!: is a feat: commit.
func startsWith(subject, prefix string) bool {
	word, colon := strings.CutSuffix(prefix, ":")
	rest, ok := strings.CutPrefix(subject, word)
	if !ok || !colon {
		return ok
	}
	if strings.HasPrefix(rest, "(") {
		_, rest, ok = strings.Cut(rest, ")")
	}
	return ok && strings.HasPrefix(strings.TrimPrefix(rest, "!"), ":")
}

func missingPrefix(in Input) []Finding {
	b := in.Branch
	var out []Finding
	for _, c := range b.Commits {
		if len(b.Prefixes) == 0 || !c.authored() || c.hasPrefix(b.Prefixes...) {
			continue
		}
		out = append(out, Finding{Reason: fmt.Sprintf("%s has none of the prefixes %s: %q", b.name(c.SHA), strings.Join(b.Prefixes, " "), c.Subject()),
			Fix: rewordCommand(b, c.SHA), hits: about(c.Subject()), Touches: []string{c.SHA}})
	}
	return out
}

func prefixLimit(in Input) string {
	if len(in.Branch.Prefixes) == 0 {
		return noLine(linePrefix)
	}
	return "each commit starts with one of " + strings.Join(in.Branch.Prefixes, " ")
}

func logLimit(in Input) string {
	if !in.Branch.LogEvery {
		return noLine(lineLog)
	}
	return "each commit adds a line to a changelog, which more than one commit may then change"
}

func noLine(start string) string {
	return fmt.Sprintf("not a rule here, because no line %q is in %s", start, strings.Join(conventionFiles, ", "))
}

// missingLogEntry counts the commits with no entry: one more is new to Grown, and
// a commit with other words is not.
func missingLogEntry(in Input) []Finding {
	b := in.Branch
	var out []Finding
	for _, c := range b.Commits {
		if !b.LogEvery || !c.authored() || len(c.changed()) == 0 || c.logs() {
			continue
		}
		fix := "add the line to the changelog, stage it and commit again"
		if c.SHA != b.Staged {
			fix = fmt.Sprintf("add the line to the changelog, then git commit --fixup=%s -- <changelog> && %s", short(c.SHA), autosquashCommand(b))
		}
		out = append(out, Finding{Reason: fmt.Sprintf("%s adds no line to a changelog: %q", b.name(c.SHA), c.Subject()),
			Fix: fix, hits: about(""), Touches: []string{c.SHA}})
	}
	return out
}

// structurePrefix marks a commit that changes the structure of the code and
// not what it does. The author gives it, so every repository has the rule.
const structurePrefix = "tidy:"

// structureAfterBehavior finds a structure commit after one that is not: a
// reviewer reads the structure first and the behavior on top of it.
func structureAfterBehavior(in Input) []Finding {
	b := in.Branch
	var out []Finding
	behavior := ""
	for _, c := range b.Commits {
		if !c.authored() || len(c.changed()) == 0 {
			continue
		}
		if !c.hasPrefix(structurePrefix) {
			if behavior == "" {
				behavior = c.SHA
			}
			continue
		}
		if behavior == "" {
			continue
		}
		fix := fmt.Sprintf("%s  # move %s above %s", rebaseCommand(b), short(c.SHA), short(behavior))
		if c.SHA == b.Staged {
			fix = fmt.Sprintf("git stash && %s  # put a break line above %s, then git stash pop --index, commit and git rebase --continue",
				rebaseCommand(b), short(behavior))
		}
		out = append(out, Finding{Reason: fmt.Sprintf("%s changes structure after %s changed behavior: %q", b.name(c.SHA), b.name(behavior), c.Subject()),
			Fix: fix, hits: about(c.Subject()), Touches: []string{behavior, c.SHA}})
	}
	return out
}

// handMadeMerges finds merges that hold more than git's own merge of the two
// sides. A review of the commits does not show such a change.
func handMadeMerges(in Input) []Finding {
	b := in.Branch
	var out []Finding
	for _, c := range b.Commits {
		if len(c.HandMade) == 0 {
			continue
		}
		out = append(out, Finding{Reason: fmt.Sprintf("merge %s holds changes made by hand in %s", b.name(c.SHA), strings.Join(c.HandMade, ", ")),
			Fix: fmt.Sprintf("read them: git show --remerge-diff %s\n"+
				"         Put them in a commit of their own, or drop the merge: %s", short(c.SHA), "git rebase "+quotedBase(b)),
			hits: about(c.HandMade...), Touches: []string{c.SHA}})
	}
	return out
}

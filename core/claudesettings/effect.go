package claudesettings

import (
	"regexp"
	"slices"
	"strings"
)

// Effect is what a rule does for one tool, in words for a person and for JSON.
type Effect string

const (
	None       Effect = "" // the rule does not name the tool, or Claude Code skips it
	Allows     Effect = "allows"
	Asks       Effect = "asks"
	Exempts    Effect = "exempts paths"    // from the rules before it
	DeniesSome Effect = "denies some uses" // which ones is not worked out here
	DeniesAll  Effect = "denies every use"
)

// A session keeps this tool while it has another one, and no ask rule prompts for it.
const endConversation = "EndConversation"

var (
	// contentField is the field of a tool that no rule can name as a parameter.
	contentField = map[string]string{
		"Bash": "command", "PowerShell": "command", "Read": "file_path", "Edit": "file_path", "Write": "file_path",
		"Grep": "path", "Glob": "path", "NotebookEdit": "notebook_path", "WebFetch": "url",
	}
	// pathless tools have no rule for a path: Edit and Read rules stand for them.
	pathless = []string{"Write", "NotebookEdit", "MultiEdit", "Glob", "Grep"}

	// coveredBy names the tools whose rules can also stop a tool.
	coveredBy = map[string][]string{
		"Edit": {"Read"}, "Write": {"Read", "Edit"}, "NotebookEdit": {"Edit"}, "MultiEdit": {"Edit"}, "Glob": {"Read"}, "Grep": {"Read"},
		"Bash":                 {"Read", "Edit"},                                    // for redirections and commands such as cat and tee
		"Artifact":             {"WebFetch"},                                        // for the domains of artifacts
		"mcp__workspace__bash": {"Bash"}, "mcp__workspace__web_fetch": {"WebFetch"}, // Cowork's own tools
	}

	// drivePath is a path on Windows, whose colon ends no parameter name.
	drivePath = regexp.MustCompile(`^\s*[A-Za-z]:[/\\]`)

	paramName = regexp.MustCompile(`^\s*\w+\s*$`)

	oneServer = regexp.MustCompile(`^mcp__[^*?\[\\]+?__`)
)

// CoveredBy names the other tools whose rules can also stop tool. Effect does not
// look at those rules, because what they stop depends on the use.
func CoveredBy(tool string) []string { return append([]string{}, coveredBy[tool]...) }

// Effect is what r does for tool when it is in list: deny, ask or allow. It
// follows https://code.claude.com/docs/en/permissions. A rule that names another
// tool is None, also where it covers tool, as Edit(docs/**) covers Write.
func (r Rule) Effect(list, tool string) Effect {
	switch {
	case r.skipped(list), !r.names(list, tool), tool == endConversation && list == "ask":
		return None
	case list != "allow" && r.exception():
		return Exempts
	case list == "ask":
		return Asks
	case list != "deny":
		return Allows
	case r.whole() && tool != endConversation:
		return DeniesAll
	}
	return DeniesSome
}

// skipped reports a rule that Claude Code reads and then never matches.
func (r Rule) skipped(list string) bool {
	param, value, ok := strings.Cut(r.Arguments, ":")
	server, isMCP := strings.CutPrefix(r.Tool, "mcp__")
	drive := !isMCP && drivePath.MatchString(r.Arguments)                // an MCP rule takes no path
	ok = ok && paramName.MatchString(param) && !drive && list != "allow" // an allow rule names no parameter
	switch {
	case isMCP && (r.empty || r.Arguments != ""):
		return !ok || isGlob(r.Tool) || !strings.Contains(server, "__")
	case list == "allow" && isGlob(r.Tool) && !oneServer.MatchString(r.Tool):
		return true
	case ok && strings.TrimSpace(param) == contentField[r.Tool]:
		return param != "command" || value != "*" // Bash(command:*) is Bash(command *)
	}
	return !ok && r.Arguments != "" && r.Arguments != "*" && slices.Contains(pathless, r.Tool)
}

func isGlob(name string) bool { return strings.ContainsAny(name, `*?[\`) }

// currentName is Agent for Task, its name before version 2.1.63, which rules can
// still use: https://code.claude.com/docs/en/sub-agents
func currentName(tool string) string {
	if tool == "Task" {
		return "Agent"
	}
	return tool
}

// names reports whether the tool name of r stands for tool. A deny or ask rule
// for mcp__a__b also covers every tool of a server named a__b.
func (r Rule) names(list, tool string) bool {
	if matchesName(currentName(r.Tool), currentName(tool)) {
		return true
	}
	server, ok := strings.CutPrefix(r.Tool, "mcp__")
	if !ok || server == "" || r.Arguments != "" {
		return false
	}
	return (list != "allow" || !strings.Contains(server+"_", "__")) && strings.HasPrefix(tool, r.Tool+"__")
}

// whole reports a rule for every use of its tool: one without arguments, or a
// form that Claude Code documents as matching every command or every fetch.
func (r Rule) whole() bool {
	stars := strings.Trim(r.Arguments, "*") == "" // each * stands for any text
	return r.Arguments == "" || stars && (r.Tool == "Bash" || r.Tool == "PowerShell") || r.Arguments == "domain:*" && r.Tool == "WebFetch"
}

// exception reports a rule such as Read(!sample.env). It denies nothing. Only
// Read and Edit rules are such path patterns.
func (r Rule) exception() bool {
	return (r.Tool == "Read" || r.Tool == "Edit") && strings.HasPrefix(strings.TrimSpace(r.Arguments), "!")
}

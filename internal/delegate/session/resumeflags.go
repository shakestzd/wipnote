package session

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// A resume changes only what it was given. Rebuilding the flags from the new
// choices alone would drop the old run's access flags, and so give a read-only
// worker write access that nobody chose (bug-9ebfb576).

// inheritSetup gives a resume the old run's setup, with the resume's own
// choices on top. A new --profile is a new setup and inherits nothing.
func inheritSetup(o *SpawnOptions, info Info) error {
	if o.Harness == HarnessCodex && hasFlag(info.Flags, "--dangerously-bypass-hook-trust") {
		return fmt.Errorf("%w: cannot resume with --dangerously-bypass-hook-trust", ErrBadFlag)
	}
	if o.Profile != "" {
		return nil
	}
	if err := checkExtra(*o); err != nil {
		return err
	}
	old := info.Setup
	if o.choseSetup() {
		return inheritLists(o, info)
	}
	given := append(modelEffortFlags(o), o.Extra...)
	units := flagUnits(o.Harness, given)
	o.Flags, o.Lean, o.inherited = changeFlags(o.Harness, info.Flags, given, liftedDenials(old, units)), info.Lean, true
	if o.settings = old.Settings; hasFlag(given, "--settings") {
		o.settings = settingsCaller
	}
	o.Profile, o.Full = old.Profile, old.Profile == ProfileFull
	if old.Profile == ProfileReview && leavesReview(o.Harness, units) {
		o.Profile = ""
	}
	o.Tools, o.MCP, o.Plugins, o.UserRules, o.ProjectRules, o.CacheTTL = old.Tools, old.MCP, old.Plugins, old.UserRules, old.ProjectRules, old.CacheTTL
	inheritModelEffort(o, info)
	o.Extra = nil // they are in Flags now
	return nil
}

// inheritLists is a resume that adds a tool, server, plugin or rule: spawn
// builds the lean flags again, from the old profile and both lists. The flags
// the caller gave the old run are kept aside for carriedFlags.
func inheritLists(o *SpawnOptions, info Info) error {
	old := info.Setup
	newMCP := len(o.MCP) > 0
	inSettings := newMCP || len(o.Plugins) > 0 || o.UserRules || o.ProjectRules || o.CacheTTL != ""
	inheritModelEffort(o, info)
	given := flagUnits(o.Harness, append(modelEffortFlags(o), o.Extra...))
	lifted := liftedDenials(old, given)
	for _, u := range flagUnits(o.Harness, info.Flags) {
		switch {
		case u.name == "" || u.name == "model" || replaced(o.Harness, u.name, given):
			continue
		case u.name == "effort":
			if o.Effort == "" {
				o.Effort = u.value()
			}
			continue
		case u.name == "strict-mcp-config" && info.Lean && newMCP:
			continue // spawn decides again: a connector cannot load under it
		case u.name == "mcp-config" && strings.Contains(u.value(), "/delegate/runs/") && strings.HasSuffix(u.value(), "/mcp.json"):
			continue // writeMCPConfig's file; the new run writes its own
		case u.name == "settings" && generatedSettings(u.value(), old):
			denied, _ := deniedServers(u.value())
			o.oldDenied = withoutNames(denied, o.MCP)
			continue
		case u.name == "settings" && inSettings:
			return fmt.Errorf("%w: the old run was started with its own --settings, which replaces the file that --mcp, --plugin, --user-rules, --project-rules and --cache-ttl write to; pass --settings again after -- to replace it, or start a new setup with --profile", ErrBadSetup)
		}
		o.oldFlags = append(o.oldFlags, u.without(lifted)...)
	}
	o.newTools = o.Tools
	o.Profile = old.Profile
	o.Tools, o.MCP, o.Plugins = unionNames(old.Tools, o.Tools), unionNames(old.MCP, o.MCP), unionNames(old.Plugins, o.Plugins)
	o.UserRules, o.ProjectRules = o.UserRules || old.UserRules, o.ProjectRules || old.ProjectRules
	if o.CacheTTL == "" {
		o.CacheTTL = old.CacheTTL
	}
	return nil
}

// generatedSettings reports whether wipnote wrote an old run's --settings. A
// run records that. For one from before the record it is JSON that holds only
// what LeanSpec.settings can have written for that run.
func generatedSettings(value string, old Setup) bool {
	if old.Settings != "" {
		return old.Settings == settingsWipnote
	}
	var got, known map[string]json.RawMessage
	all := LeanSpec{Home: "/", Deny: []string{"s"}}
	if len(old.Plugins) > 0 {
		all.Plugins = map[string]bool{"p": true}
	}
	if json.Unmarshal([]byte(value), &got) != nil || json.Unmarshal([]byte(all.settings()), &known) != nil {
		return false
	}
	for k := range got {
		if _, ok := known[k]; !ok {
			return false
		}
	}
	_, marked := got["syncClaudeAiPlugins"]
	_, named := deniedServers(value)
	return marked && named
}

// deniedServers is the MCP servers a --settings value denies. It is false when
// an entry is not a plain server name, the only kind wipnote writes.
func deniedServers(value string) ([]string, bool) {
	var got struct {
		Denied []map[string]string `json:"deniedMcpServers"`
	}
	if json.Unmarshal([]byte(value), &got) != nil {
		return nil, false
	}
	var names []string
	for _, d := range got.Denied {
		if d["serverName"] == "" || len(d) != 1 {
			return nil, false
		}
		names = append(names, d["serverName"])
	}
	return names, true
}

// inheritModelEffort fills the model and effort the resume did not give.
func inheritModelEffort(o *SpawnOptions, info Info) {
	if inExtra := FlagValue(o.Extra); o.Model == "" && inExtra == "" {
		o.Model = info.Model
	} else if o.Model == "" && o.inherited {
		o.Model = inExtra
	}
	if o.Effort == "" && !hasFlag(o.Extra, "--effort") {
		o.Effort = info.Setup.Effort
	}
}

// carriedFlags is what a resume that rebuilds a Claude worker's flags keeps of
// the caller's old ones: all of them, with the new tools added to the tool
// lists. A tool the profile removes stays out, as at spawn.
func (o *SpawnOptions) carriedFlags() []string {
	var out, denied []string
	units := flagUnits(o.Harness, o.oldFlags)
	for _, u := range units {
		switch u.name {
		case "tools": // below, once the denied list is known
		case "disallowedTools":
			denied = unionNames(withoutNames(u.list(), o.newTools), o.Disallowed)
			if len(denied) > 0 {
				out = append(out, "--disallowedTools", strings.Join(denied, ","))
			}
		default:
			out = append(out, u.words...)
		}
	}
	for _, u := range units {
		if u.name != "tools" {
			continue
		}
		tools := unionNames(u.list(), o.newTools)
		if len(o.MCP) > 0 {
			tools = unionNames(tools, []string{"ToolSearch"})
		}
		if len(o.Plugins) > 0 {
			tools = unionNames(tools, []string{"Skill"})
		}
		out = append(out, "--tools", strings.Join(withoutNames(tools, unionNames(denied, o.Disallowed)), ","))
	}
	return out
}

// flagUnit is one flag with the words that follow it up to the next flag.
type flagUnit struct {
	name  string // no dashes, one name per alias; "c:KEY" for a Codex -c override
	words []string
}

// list is the unit's value as names: "A,B", "A B" and "--flag=A,B" are the same.
func (u flagUnit) list() []string {
	words := u.words[1:]
	if _, v, ok := strings.Cut(u.words[0], "="); ok {
		words = append([]string{v}, words...)
	}
	depth := 0 // a comma or space inside Bash(git push *) belongs to the name
	return unionNames(strings.FieldsFunc(strings.Join(words, ","), func(r rune) bool {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		}
		return depth <= 0 && (r == ',' || r == ' ')
	}))
}

// without is the unit's words, less the lifted names when it denies tools.
func (u flagUnit) without(lifted []string) []string {
	if u.name != "disallowedTools" || len(lifted) == 0 {
		return u.words
	}
	kept := withoutNames(u.list(), lifted)
	if len(kept) == 0 {
		return nil
	}
	return []string{"--disallowedTools", strings.Join(kept, ",")}
}

// liftedDenials is the denied tools that new --tools give back: the exact
// names they hold. "default" also gives back what the review profile took.
func liftedDenials(old Setup, given []flagUnit) []string {
	var names []string
	for _, u := range given {
		if u.name == "tools" {
			names = unionNames(names, u.list())
		}
	}
	if old.Profile == ProfileReview && slices.Contains(names, "default") {
		names = unionNames(names, builtinProfiles[ProfileReview].Disallowed)
	}
	return names
}

// value is the unit's first value: "--flag V" or "--flag=V".
func (u flagUnit) value() string {
	if _, v, ok := strings.Cut(u.words[0], "="); ok {
		return v
	}
	if len(u.words) > 1 {
		return u.words[1]
	}
	return ""
}

// flagAliases gives each flag one name, so a resume's -m replaces the old
// --model. Codex also takes a short flag with its value attached.
var flagAliases = map[string]map[string]string{
	HarnessCodex:  {"m": "model", "s": "sandbox", "a": "ask-for-approval", "p": "profile", "C": "cd", "i": "image", "c": "config"},
	HarnessClaude: {"allowed-tools": "allowedTools", "disallowed-tools": "disallowedTools", "no-chrome": "chrome"},
}

// flagGroups are flags that decide one thing together: a new one of a group
// replaces every old one.
var flagGroups = map[string][][]string{
	HarnessCodex: {
		append([]string{"sandbox", "c:sandbox_mode", "c:default_permissions"}, codexPresets...),
		append([]string{"ask-for-approval", "c:approval_policy"}, codexPresets...),
		append([]string{"c:approvals_reviewer"}, codexPresets...),
	},
	HarnessAntigravity: {{"mode", "dangerously-skip-permissions"}},
	// --allow-dangerously-skip-permissions is not here: it only makes the bypass
	// mode selectable, so it replaces no --permission-mode.
	HarnessClaude: {{"permission-mode", "dangerously-skip-permissions"}},
}

// codexPresets each choose a sandbox, an approval policy and who approves.
var codexPresets = []string{"full-auto", "approve-for-me", "not-so-yolo", "yolo", "dangerously-bypass-approvals-and-sandbox"}

// repeatableFlags add up, so a new one leaves the old ones.
var repeatableFlags = []string{"add-dir", "plugin-dir", "enable", "disable", "image"}

// ownFlags is args up to a "--"; the words after it are prompt text.
func ownFlags(args []string) []string {
	if i := slices.Index(args, "--"); i >= 0 {
		return args[:i]
	}
	return args
}

// flagUnits splits args, up to a "--", into flags with their values.
func flagUnits(harness string, args []string) []flagUnit {
	var out []flagUnit
	for _, w := range ownFlags(args) {
		if len(out) > 0 && !strings.HasPrefix(w, "-") {
			out[len(out)-1].words = append(out[len(out)-1].words, w)
			continue
		}
		out = append(out, flagUnit{words: []string{w}})
	}
	for i := range out {
		out[i].name = unitName(harness, out[i].words)
	}
	return out
}

func unitName(harness string, words []string) string {
	first := words[0]
	if !strings.HasPrefix(first, "-") {
		return ""
	}
	name, value := flagParts(harness, words)
	if harness != HarnessCodex || name != "config" {
		return name
	}
	key, _, _ := strings.Cut(value, "=")
	return "c:" + strings.TrimSpace(key)
}

func flagParts(harness string, words []string) (string, string) {
	first := words[0]
	name, value, _ := strings.Cut(strings.TrimLeft(first, "-"), "=")
	if harness == HarnessCodex && !strings.HasPrefix(first, "--") && len(first) > 2 {
		name, value = first[1:2], strings.TrimPrefix(first[2:], "=") // -sread-only, -c=k=v
	}
	if long, ok := flagAliases[harness][name]; ok {
		name = long
	}
	if value == "" && len(words) > 1 {
		value = words[1]
	}
	return name, value
}

// replaced reports whether one of the given flags takes the place of the old
// flag called name.
func replaced(harness, name string, given []flagUnit) bool {
	return name != "" && slices.ContainsFunc(given, func(g flagUnit) bool {
		if g.name == name {
			return !slices.Contains(repeatableFlags, name)
		}
		return slices.ContainsFunc(flagGroups[harness], func(group []string) bool {
			return slices.Contains(group, name) && slices.Contains(group, g.name)
		})
	})
}

// changeFlags is old with the given flags in place of the ones they replace,
// and without the denials they lift.
func changeFlags(harness string, old, given, lifted []string) []string {
	own := ownFlags(old)
	units := flagUnits(harness, given)
	var out []string
	for _, u := range flagUnits(harness, own) {
		if !replaced(harness, u.name, units) {
			out = append(out, u.without(lifted)...)
		}
	}
	return slices.Concat(out, given, old[len(own):])
}

// leavesReview reports whether the given flags choose other access than the
// read-only review profile: a Claude tool list, or a Codex sandbox that is
// not read-only.
func leavesReview(harness string, given []flagUnit) bool {
	return slices.ContainsFunc(given, func(u flagUnit) bool {
		if harness == HarnessClaude {
			return u.name == "tools"
		}
		return harness == HarnessCodex && slices.Contains(flagGroups[HarnessCodex][0], u.name) &&
			!strings.Contains(strings.Join(u.words, " "), "read-only")
	})
}

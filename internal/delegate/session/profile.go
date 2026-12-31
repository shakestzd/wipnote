package session

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
)

// ProfileFull is Claude's own start: no lean flags, the user's model and
// effort, and the orchestrator prompt.
const ProfileFull = "full"

// DefaultProfile is used when neither --profile nor the user config names one.
const DefaultProfile = "standard"

// Profile is a named worker setup. Flags add to or override it.
type Profile struct {
	Model        string   `json:"model,omitempty"`
	Effort       string   `json:"effort,omitempty"`
	Tools        []string `json:"tools,omitempty"`
	MCP          []string `json:"mcp,omitempty"`
	Plugins      []string `json:"plugins,omitempty"`
	UserRules    bool     `json:"userRules,omitempty"`
	ProjectRules bool     `json:"projectRules,omitempty"`
	CacheTTL     string   `json:"cacheTTL,omitempty"`
	// Disallowed are built-in tools the worker never gets, even by --tool.
	Disallowed []string `json:"disallowedTools,omitempty"`
}

// ProfileReview is the read-only profile (feat-8f910039, bug-9f3b580f): a Claude
// worker has no tool that writes a file (no Bash, Edit, Write or NotebookEdit),
// and a Codex worker runs in the read-only sandbox. Bash is out because a shell
// can write any file. It is for reviews, where a worker that edits hides what it found.
const ProfileReview = "review"

// builtinProfiles are the profiles every install has. full is special: it
// turns the lean flags off (see Setup.Full).
var builtinProfiles = map[string]Profile{
	"simple":      {Model: "haiku", Effort: "low"},
	"standard":    {Model: "sonnet", Effort: "medium"},
	"deep":        {Model: "opus", Effort: "high", ProjectRules: true},
	ProfileReview: {Model: "sonnet", Effort: "medium", Disallowed: []string{"Bash", "Edit", "Write", "NotebookEdit"}},
	ProfileFull:   {},
}

// ClaudeModel recognizes the aliases used by spawn's built-in profiles.
func ClaudeModel(name string) bool {
	if strings.HasPrefix(name, "claude-") {
		return true
	}
	for _, profile := range builtinProfiles {
		if name != "" && name == profile.Model {
			return true
		}
	}
	return false
}

// ClaudeConfig is delegate.claude in ~/.wipnote/config.json.
type ClaudeConfig struct {
	DefaultProfile string             `json:"defaultProfile"`
	Profiles       map[string]Profile `json:"profiles"`
}

type DelegateConfig struct {
	Claude              ClaudeConfig
	HarnessOrder        []string
	InvalidHarnessOrder bool
}

func LoadClaudeConfig(path string) ClaudeConfig {
	return LoadDelegateConfig(path).Claude
}

// LoadDelegateConfig reads worker preferences from a wipnote config file. A missing
// or malformed file is an empty config: the built-in profiles apply.
func LoadDelegateConfig(path string) DelegateConfig {
	var f struct {
		Delegate struct {
			Claude       ClaudeConfig    `json:"claude"`
			HarnessOrder json.RawMessage `json:"harnessOrder"`
		} `json:"delegate"`
	}
	if data, err := os.ReadFile(path); path != "" && err == nil {
		_ = json.Unmarshal(data, &f)
	}
	cfg := DelegateConfig{Claude: f.Delegate.Claude}
	if raw := f.Delegate.HarnessOrder; raw != nil {
		cfg.HarnessOrder, cfg.InvalidHarnessOrder = parseHarnessOrder(raw)
	}
	return cfg
}

// Decode pointers so a JSON null cannot silently become an empty name.
func parseHarnessOrder(raw json.RawMessage) (order []string, invalid bool) {
	var names []*string
	if json.Unmarshal(raw, &names) != nil || names == nil {
		return nil, true
	}
	for _, name := range names {
		if name == nil {
			return nil, true
		}
		order = append(order, *name)
	}
	return order, false
}

// ProfileNames lists every profile name, sorted.
func (c ClaudeConfig) ProfileNames() []string {
	seen := map[string]bool{}
	for n := range builtinProfiles {
		seen[n] = true
	}
	for n := range c.Profiles {
		seen[n] = true
	}
	return sortedKeys(seen)
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Resolve returns the named profile (the config default, then standard, when
// name is empty); a user profile overrides a built-in of the same name. An
// unknown name is refused with the valid ones listed.
func (c ClaudeConfig) Resolve(name string) (string, Profile, error) {
	if name == "" {
		name = c.DefaultProfile
	}
	if name == "" {
		name = DefaultProfile
	}
	if p, ok := c.Profiles[name]; ok {
		if name == ProfileReview {
			p.Disallowed = unionNames(builtinProfiles[ProfileReview].Disallowed, p.Disallowed)
		}
		return name, p, nil
	}
	if p, ok := builtinProfiles[name]; ok {
		return name, p, nil
	}
	return "", Profile{}, fmt.Errorf("%w: unknown profile %q; valid: %s", ErrBadSetup, name, strings.Join(c.ProfileNames(), ", "))
}

// Setup is what a Claude worker was given, as spawn reports and records it.
type Setup struct {
	Profile      string   `json:"profile,omitempty"`
	Model        string   `json:"model,omitempty"`
	Effort       string   `json:"effort,omitempty"`
	Tools        []string `json:"tools,omitempty"`
	MCP          []string `json:"mcp,omitempty"`
	Plugins      []string `json:"plugins,omitempty"`
	UserRules    bool     `json:"user_rules,omitempty"`
	ProjectRules bool     `json:"project_rules,omitempty"`
	CacheTTL     string   `json:"cache_ttl,omitempty"`
	// Settings is who wrote the worker's --settings: settingsCaller or
	// settingsWipnote. A resume builds only wipnote's again. "" is a run with
	// none, or one from before this record.
	Settings string `json:"settings,omitempty"`
}

const (
	settingsCaller  = "caller"
	settingsWipnote = "wipnote"
)

// String is the ledger's setup column: names only.
func (s Setup) String() string {
	var parts []string
	add := func(k, v string) {
		if v != "" {
			parts = append(parts, k+"="+v)
		}
	}
	add("profile", s.Profile)
	add("effort", s.Effort)
	add("tools", strings.Join(s.Tools, ","))
	add("mcp", strings.Join(s.MCP, ","))
	add("plugins", strings.Join(s.Plugins, ","))
	add("cache-ttl", s.CacheTTL)
	if s.UserRules {
		add("user-rules", "yes")
	}
	if s.ProjectRules {
		add("project-rules", "yes")
	}
	return strings.Join(parts, ";")
}

// setup is the Setup a spawn chose.
func (o SpawnOptions) setup() Setup {
	if o.Harness == HarnessCodex {
		for _, u := range flagUnits(o.Harness, o.Flags) {
			if u.name == "c:model_reasoning_effort" {
				_, pair := flagParts(o.Harness, u.words)
				_, value, _ := strings.Cut(pair, "=")
				o.Effort = strings.Trim(strings.TrimSpace(value), "\"'")
			}
		}
	}
	return Setup{Profile: o.Profile, Model: o.Model, Effort: o.Effort, Tools: o.Tools, MCP: o.MCP,
		Plugins: o.Plugins, UserRules: o.UserRules, ProjectRules: o.ProjectRules, CacheTTL: o.CacheTTL, Settings: o.settings}
}

// applyProfile merges a profile with a spawn's flags into the options harnessFlags
// reads. A model or effort the user passed after -- (raw) wins over the profile,
// and --model/--effort win over both. Lists add; --user-rules and --project-rules OR.
func applyProfile(o *SpawnOptions, name string, p Profile) {
	o.Profile = name
	o.Full = name == ProfileFull
	if o.Model == "" && FlagValue(o.Extra) == "" {
		o.Model = p.Model
	}
	if o.Effort == "" && !hasFlag(o.Extra, "--effort") {
		o.Effort = p.Effort
	}
	o.Tools = unionNames(p.Tools, o.Tools)
	o.MCP = unionNames(p.MCP, o.MCP)
	o.Plugins = unionNames(p.Plugins, o.Plugins)
	o.Disallowed = unionNames(p.Disallowed, o.Disallowed)
	o.UserRules = p.UserRules || o.UserRules
	o.ProjectRules = p.ProjectRules || o.ProjectRules
	if o.CacheTTL == "" {
		o.CacheTTL = p.CacheTTL
	}
}

// unionNames joins lists in order, dropping repeats.
func unionNames(lists ...[]string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range lists {
		for _, n := range l {
			if n = strings.TrimSpace(n); n != "" && !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}

var codexProfiles = []string{DefaultProfile, ProfileReview, ProfileFull}

func CodexProfileNames() string { return strings.Join(codexProfiles, ", ") }

// checkSetup refuses what a Codex or Antigravity worker cannot take.
func checkSetup(o SpawnOptions) error {
	if o.Harness == HarnessAntigravity {
		// No agy profile is verified, the read-only review profile included.
		if (o.Profile != "" && o.Profile != DefaultProfile) || o.choseSetup() {
			return fmt.Errorf("%w: --profile, --tool, --mcp, --plugin, --user-rules, --project-rules and --cache-ttl are unavailable on Antigravity; --model and --effort work on Antigravity", ErrBadSetup)
		}
		return nil
	}
	if o.Harness != HarnessCodex {
		return nil
	}
	if o.Profile != "" && !slices.Contains(codexProfiles, o.Profile) {
		return fmt.Errorf("%w: unknown Codex profile %q, valid profiles are %s", ErrBadSetup, o.Profile, CodexProfileNames())
	}
	// A plain resume carries the required wipnote plugin in its saved setup.
	savedDefault := o.inherited && slices.Equal(o.Plugins, []string{CodexPluginID})
	if o.Profile == ProfileReview && (len(o.MCP) > 0 || (len(o.Plugins) > 0 && !savedDefault)) {
		return fmt.Errorf("%w: --plugin and --mcp can write outside the review sandbox. Use --profile standard", ErrBadSetup)
	}
	if o.Profile == ProfileFull && !o.inherited && len(o.Plugins)+len(o.MCP) > 0 {
		return fmt.Errorf("%w: --profile full cannot be combined with --plugin or --mcp", ErrBadSetup)
	}
	if o.claudeFlags() {
		return fmt.Errorf("%w: --tool, --user-rules, --project-rules and --cache-ttl are for Claude workers; --model and --effort work on Codex", ErrBadSetup)
	}
	return nil
}

// RequiresClaude identifies setup choices unavailable to both other workers.
func (o SpawnOptions) RequiresClaude() bool {
	return (o.Profile != "" && !slices.Contains(codexProfiles, o.Profile)) || o.claudeFlags()
}

func (o SpawnOptions) claudeFlags() bool {
	return len(o.Tools) > 0 || o.UserRules || o.ProjectRules || o.CacheTTL != ""
}

// choseSetup reports that the spawn asked for capabilities itself.
func (o SpawnOptions) choseSetup() bool {
	return len(o.MCP)+len(o.Plugins) > 0 || o.claudeFlags()
}

// ProfileRow is one line of the table delegate profiles prints.
type ProfileRow struct {
	Name   string   `json:"name"`
	Model  string   `json:"model,omitempty"`
	Effort string   `json:"effort,omitempty"`
	Tools  []string `json:"tools"`
	Note   string   `json:"note,omitempty"`
}

// ProfileTable is every profile, built-in or from the config, sorted by name.
// It is read from the same map spawn resolves, so it cannot drift.
func (c ClaudeConfig) ProfileTable() []ProfileRow {
	var rows []ProfileRow
	for _, n := range c.ProfileNames() {
		_, p, _ := c.Resolve(n)
		row := ProfileRow{Name: n, Model: p.Model, Effort: p.Effort}
		if n == ProfileFull {
			row.Tools = []string{"all of Claude's own"}
			row.Note = "no lean flags: your model, effort, CLAUDE.md, MCP and skills"
		} else {
			row.Tools = withoutNames(unionNames(leanTools, p.Tools), p.Disallowed)
		}
		if n == ProfileReview {
			row.Note = "read-only: no Bash, Edit, Write or NotebookEdit; --tools, --allowedTools, --disallowedTools and permission flags are refused; the final message is saved as the result; a Codex worker gets --sandbox read-only and refuses --sandbox"
		}
		rows = append(rows, row)
	}
	return rows
}

// reviewWideningFlags are passthrough flags, by flagUnit name, that change what
// a worker may do. The review profile refuses them (bug-9f3b580f) because each
// one can give back a tool that writes files.
var reviewWideningFlags = map[string][]string{
	HarnessClaude: {"tools", "allowedTools", "disallowedTools",
		"permission-mode", "dangerously-skip-permissions", "allow-dangerously-skip-permissions"},
	HarnessCodex: flagGroups[HarnessCodex][0],
}

// checkReviewExtra refuses a flag after -- that would widen the review
// profile's read-only setup.
func checkReviewExtra(o SpawnOptions) error {
	if o.Profile != ProfileReview {
		return nil
	}
	for _, u := range flagUnits(o.Harness, o.Extra) {
		if slices.Contains(reviewWideningFlags[o.Harness], u.name) {
			return fmt.Errorf("%w: %s is refused on the review profile, which is read-only; use another profile or drop the flag", ErrBadSetup, strings.Join(u.words, " "))
		}
	}
	return nil
}

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// fullStartupEnv set to 1 skips launch.claude.startup for one launch.
const fullStartupEnv = "WIPNOTE_FULL_STARTUP"

// startupLoad is launch.claude.startup in ~/.wipnote/config.json: what a
// Claude session launched by wipnote leaves out of its context. Everything here is
// sent again after each compaction, so it sets how full a session restarts.
type startupLoad struct {
	DenyMCPServers  []string `json:"denyMcpServers"`  // exact names, as `claude mcp list` prints them
	DisablePlugins  []string `json:"disablePlugins"`  // name@marketplace
	DisallowedTools []string `json:"disallowedTools"` // built-in or mcp__server__tool names
	// SkillListingFraction is the share of the context window the skill list
	// may use (Claude Code's default is 0.01). Every skill keeps its name;
	// the least used lose their descriptions.
	SkillListingFraction *float64 `json:"skillListingFraction"`
	// HoldConnectors false connects every claude.ai connector at the start.
	// Unset holds them: the wipnote-connectors mod turns one on when asked.
	HoldConnectors *bool `json:"holdConnectors"`
	// folders are folders outside the project the session may read and write.
	// They go into the settings and not into --add-dir, because Claude Code
	// loads skills, commands and subagents from an --add-dir folder, and an
	// agent can write these.
	folders []string
}

// holdConnectorsEnv set to 1 makes the wipnote-connectors mod hold the
// claude.ai connectors back at the start of the session.
const holdConnectorsEnv = "WIPNOTE_HOLD_CONNECTORS"

// holdsConnectors reports whether a launch with these caller args starts with
// the claude.ai connectors off. A delegate worker keeps the connectors its
// recipe gives it. An unreadable config holds none; withStartupLoad warns.
func holdsConnectors(extra []string, getenv func(string) string, cfgPath string) bool {
	if getenv(fullStartupEnv) == "1" || getenv(session.RunEnv) != "" || hasClaudeFlag(extra, "--settings") {
		return false
	}
	load, err := readStartupLoad(cfgPath)
	return err == nil && (load.HoldConnectors == nil || *load.HoldConnectors)
}

// withStartupLoad returns extra with the flags for launch.claude.startup
// prepended. A caller that passes --settings brings its own setup, so nothing
// is added: lean and one-shot delegate workers do this. Every other delegate
// worker keeps its tools, because one without Bash cannot reply. A caller's
// --disallowedTools replaces only that flag. An unreadable value warns once on
// warn and trims nothing. The session gets file access to folders in every case
// but the caller's own --settings.
func withStartupLoad(extra []string, getenv func(string) string, cfgPath string, warn io.Writer, folders ...string) []string {
	if hasClaudeFlag(extra, "--settings") {
		return extra
	}
	var load startupLoad
	if getenv(fullStartupEnv) != "1" {
		var err error
		if load, err = readStartupLoad(cfgPath); err != nil {
			fmt.Fprintf(warn, "wipnote: ignoring launch.claude.startup in ~/.wipnote/config.json: %v\n", err)
			load = startupLoad{}
		}
	}
	load.folders = slices.DeleteFunc(folders, func(dir string) bool { return dir == "" })
	var flags []string
	if s := load.settings(); s != "" {
		flags = append(flags, "--settings", s)
	}
	// The = form: the flag is variadic, so a following prompt would be read as a tool.
	if len(load.DisallowedTools) > 0 && getenv(session.RunEnv) == "" && !hasClaudeFlag(extra, "--disallowedTools", "--disallowed-tools") {
		flags = append(flags, "--disallowedTools="+strings.Join(load.DisallowedTools, ","))
	}
	return append(flags, extra...)
}

// settings is the --settings JSON, or "" when no setting is needed.
func (l startupLoad) settings() string {
	m := map[string]any{}
	if len(l.DenyMCPServers) > 0 {
		deny := make([]map[string]string, 0, len(l.DenyMCPServers))
		for _, n := range l.DenyMCPServers {
			deny = append(deny, map[string]string{"serverName": n})
		}
		m["deniedMcpServers"] = deny
	}
	if len(l.DisablePlugins) > 0 {
		off := map[string]bool{}
		for _, p := range l.DisablePlugins {
			off[p] = false
		}
		m["enabledPlugins"] = off
	}
	if l.SkillListingFraction != nil {
		m["skillListingBudgetFraction"] = *l.SkillListingFraction
	}
	if len(l.folders) > 0 {
		m["permissions"] = map[string][]string{"additionalDirectories": l.folders}
	}
	if len(m) == 0 {
		return ""
	}
	data, _ := json.Marshal(m) // strings, bools and a checked number cannot fail
	return string(data)
}

// readStartupLoad reads launch.claude.startup. A missing file or key is the
// zero value.
func readStartupLoad(path string) (startupLoad, error) {
	var load startupLoad
	if path == "" {
		return load, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return load, nil
	}
	if err != nil {
		return load, err
	}
	var f struct {
		Launch struct {
			Claude struct {
				Startup json.RawMessage `json:"startup"`
			} `json:"claude"`
		} `json:"launch"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return load, err
	}
	if f.Launch.Claude.Startup == nil {
		return load, nil
	}
	return decodeStartupLoad(f.Launch.Claude.Startup)
}

// decodeStartupLoad decodes the value of launch.claude.startup and checks it.
func decodeStartupLoad(raw json.RawMessage) (startupLoad, error) {
	var load startupLoad
	if string(raw) == "null" {
		return load, errors.New("it is null")
	}
	// Decoding skips a null, so its key would look applied.
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return load, err
	}
	for k, v := range keys {
		if string(v) == "null" {
			return load, fmt.Errorf("%s is null", k)
		}
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields() // a misspelled key must not look applied
	if err := dec.Decode(&load); err != nil {
		return startupLoad{}, err
	}
	if n := load.SkillListingFraction; n != nil && (*n <= 0 || *n > 1) {
		return startupLoad{}, fmt.Errorf("skillListingFraction %v is not above 0 and at most 1", *n)
	}
	for _, n := range slices.Concat(load.DenyMCPServers, load.DisablePlugins, load.DisallowedTools) {
		if n == "" || strings.TrimSpace(n) != n {
			return startupLoad{}, fmt.Errorf("the name %q is empty or has a space around it", n)
		}
	}
	return load, nil
}

// hasClaudeFlag reports whether args hold one of flags, bare or as
// flag=value, before a -- separator.
func hasClaudeFlag(args []string, flags ...string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		for _, f := range flags {
			if a == f || strings.HasPrefix(a, f+"=") {
				return true
			}
		}
	}
	return false
}

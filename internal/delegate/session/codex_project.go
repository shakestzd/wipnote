package session

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
)

// Project settings outrank the profile. Recompute overrides on resume.
func (o *SpawnOptions) projectOverrides() (string, error) {
	if o.Harness != HarnessCodex || o.Container {
		return "", nil
	}
	if o.CodexProjectDirs == nil {
		return o.applyProjectDirs(nil)
	}
	// Boot passes --worktree only for an explicit work directory.
	dir := cmp.Or(o.WorkDir, paths.CodeRoot(o.Root), o.Cwd)
	return o.applyProjectDirs(o.CodexProjectDirs(o.codexHome, dir, o.Flags))
}

func readProjectInventory(dirs []string) (codexInventory, error) {
	var project codexInventory
	// Apply parent settings before child settings.
	for _, dir := range slices.Backward(dirs) {
		root := filepath.Join(dir, ".codex")
		if st, err := os.Stat(root); err == nil && !st.IsDir() {
			continue
		}
		next, err := readCodexInventory(filepath.Join(root, "config.toml"))
		if err != nil {
			return project, err
		}
		project.overlay(next)
	}
	return project, nil
}

func (o *SpawnOptions) applyProjectDirs(dirs []string) (string, error) {
	project, err := readProjectInventory(dirs)
	if err != nil {
		return "", err
	}
	have := o.codexBase
	have.overlay(project)
	overrides, err := workerFeatureFlags(o.Flags)
	if err != nil {
		return "", err
	}
	have.overlay(overrides)
	if key := disabledWorkerFeature(have.Features); key != "" {
		return "", fmt.Errorf("%w: Codex disables %s in the merged config.toml settings. Remove the feature opt-out before starting a worker", ErrBadSetup, key)
	}
	if o.Profile == ProfileFull {
		on := have.Plugins[CodexPluginID].Enabled
		if o.codexBase.path != "" && (on == nil || !*on) && project.Plugins[CodexPluginID].Enabled == nil {
			return "", fmt.Errorf("%w: --profile full requires %s enabled in config.toml. Use --profile standard or enable the plugin first", ErrBadSetup, CodexPluginID)
		}
		o.Plugins = unionNames(enabledNames(have.Plugins, false), []string{CodexPluginID})
		o.MCP = enabledNames(have.MCP, true)
	}
	warnings := o.projectEntries("plugins", project.Plugins, o.Plugins)
	warnings = append(warnings, o.projectEntries("mcp_servers", project.MCP, o.MCP)...)
	if slices.Contains(warnings, CodexPluginID) {
		return "", fmt.Errorf("%w: enable %s in the project config.toml", ErrBadSetup, CodexPluginID)
	}
	if len(warnings) > 0 && o.Profile == ProfileReview {
		return "", fmt.Errorf("%w: --profile review cannot disable %s. Please rename the entries or use --profile standard", ErrBadSetup, strings.Join(warnings, ", "))
	}
	if len(warnings) > 0 {
		return "Codex project settings may override the selection for " + strings.Join(warnings, ", ") + ".", nil
	}
	return "", nil
}

// Codex splits -c keys on dots and treats quote characters literally.
func (o *SpawnOptions) projectEntries(group string, entries map[string]codexToggle, selected []string) []string {
	var skipped []string
	for _, name := range sortedKeys(entries) {
		required := group == "plugins" && name == CodexPluginID
		if o.Profile == ProfileFull && !required {
			continue
		}
		short, _, _ := strings.Cut(name, "@")
		want := required || slices.Contains(selected, name) || (group == "plugins" && slices.Contains(selected, short))
		on := entries[name].Enabled
		if (on != nil && *on == want) || (on == nil && (want || group == "plugins")) {
			continue
		}
		if name == "" || strings.ContainsAny(name, ".=\r\n") {
			skipped = append(skipped, name)
			continue
		}
		value := fmt.Sprintf("%s.%s.enabled=%t", group, name, want)
		if !slices.Contains(o.codexOverrides, value) {
			o.codexOverrides = append(o.codexOverrides, "-c", value)
		}
	}
	return skipped
}

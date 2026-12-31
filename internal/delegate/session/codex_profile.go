package session

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/shakestzd/wipnote/core/filelock"
)

// MarshalJSON keeps empty Codex selections visible while preserving other harnesses' output.
func (s Spawned) MarshalJSON() ([]byte, error) {
	type result Spawned
	if s.Harness != HarnessCodex {
		return json.Marshal(result(s))
	}
	if !s.selectionUnknown {
		s.MCP = append([]string{}, s.MCP...)
		s.Plugins = append([]string{}, s.Plugins...)
	}
	return json.Marshal(struct {
		result
		MCP     []string `json:"mcp"`
		Plugins []string `json:"plugins"`
	}{result(s), s.MCP, s.Plugins})
}

const CodexPluginID = "wipnote@wipnote"

// Keep plugin and server commands and environment variables out of the layer.
type codexToggle struct {
	Enabled *bool `toml:"enabled"`
}

type codexInventory struct {
	Features map[string]any `toml:"features,omitempty"`
	path     string
	Plugins  map[string]codexToggle `toml:"plugins"`
	MCP      map[string]codexToggle `toml:"mcp_servers"`
}

func enabledNames(entries map[string]codexToggle, fallback bool) []string {
	var names []string
	for _, key := range sortedKeys(entries) {
		on := entries[key].Enabled
		if (on == nil && fallback) || (on != nil && *on) {
			names = append(names, key)
		}
	}
	return names
}

// codexSelection resolves aliases before the worker is placed or any file is written.
func codexSelection(have codexInventory, want Profile, full bool) (Profile, error) {
	if full {
		return Profile{Plugins: enabledNames(have.Plugins, false), MCP: enabledNames(have.MCP, true)}, nil
	}
	plugins := make(map[string]bool)
	for key := range have.Plugins {
		plugins[key] = true
	}
	selected := Profile{Plugins: []string{CodexPluginID}}
	for _, name := range want.Plugins {
		if name == CodexPluginID {
			continue
		}
		key, err := matchPlugin(name, plugins)
		if err != nil {
			return Profile{}, err
		}
		selected.Plugins = unionNames(selected.Plugins, []string{key})
	}
	for _, name := range want.MCP {
		if _, ok := have.MCP[name]; !ok {
			return Profile{}, fmt.Errorf("%w: unknown MCP server %q. Add project-only servers to the Codex home config.toml first. Valid: %s", ErrBadSetup, name, strings.Join(sortedKeys(have.MCP), ", "))
		}
	}
	selected.MCP = unionNames(want.MCP)
	return selected, nil
}

func codexToggles(entries map[string]codexToggle, selected []string) map[string]codexToggle {
	out := make(map[string]codexToggle)
	for _, name := range unionNames(sortedKeys(entries), selected) {
		enabled := slices.Contains(selected, name)
		out[name] = codexToggle{Enabled: &enabled}
	}
	return out
}

// CodexSelectionEnv carries only names into a container with its own Codex home.
const CodexSelectionEnv = "WIPNOTE_CODEX_WORKER_SELECTION"

func selectionJSON(plugins, mcp []string) string {
	data, _ := json.Marshal(Profile{Plugins: sortedList(plugins), MCP: sortedList(mcp)})
	return string(data)
}

// Hash the selection so simultaneous launches with different choices never
// share a profile. Replace the whole file even when a resume reuses the name.
func selectionName(selection string) string {
	return fmt.Sprintf("wipnote-worker-%.16x", sha256.Sum256([]byte(selection)))
}

// CodexConfigReader defers reading until spawn has resolved the harness.
func CodexConfigReader(path string) func() (codexInventory, error) {
	absolute, err := filepath.Abs(path)
	return func() (codexInventory, error) {
		if err != nil {
			return codexInventory{}, err
		}
		return readCodexInventory(absolute)
	}
}

func readCodexInventory(path string) (codexInventory, error) {
	var config struct {
		codexInventory
		LegacyProfile any `toml:"profile"`
	}
	config.path = path
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return config.codexInventory, nil
	}
	if err != nil {
		return codexInventory{}, fmt.Errorf("read Codex worker config: %w", err)
	}
	if err := toml.Unmarshal(data, &config); err != nil {
		return codexInventory{}, fmt.Errorf("%w: parse Codex config %s: %w", ErrBadSetup, path, err)
	}
	if config.LegacyProfile != nil {
		return codexInventory{}, fmt.Errorf("%w: remove the unsupported top-level profile key from %s and move named settings to NAME.config.toml", ErrBadSetup, path)
	}
	return config.codexInventory, nil
}

func (o *SpawnOptions) codexLayer() error {
	if o.Container {
		if o.Profile != ProfileFull {
			o.Plugins = unionNames([]string{CodexPluginID}, o.Plugins)
			o.setCodexProfile()
		}
		return nil
	}
	have, err := o.ReadCodexConfig()
	if err != nil {
		return err
	}
	if err := have.resolveBase(o.CodexSystemConfig); err != nil {
		return err
	}
	o.codexHome = filepath.Dir(have.path)
	o.codexBase = have
	if o.CheckCodexPlugin != nil {
		if err := o.CheckCodexPlugin(o.codexHome); err != nil {
			return err
		}
	}
	selected, err := codexSelection(have, Profile{Plugins: o.Plugins, MCP: o.MCP}, o.Profile == ProfileFull)
	if err != nil {
		return err
	}
	o.Plugins, o.MCP = selected.Plugins, selected.MCP
	if o.Profile == ProfileFull {
		return nil
	}
	return writeCodexLayer(o.setCodexProfile(), have, selected)
}

func (o *SpawnOptions) setCodexProfile() string {
	name := selectionName(selectionJSON(o.Plugins, o.MCP))
	o.Flags = changeFlags(HarnessCodex, o.Flags, []string{"--profile", name}, nil)
	return name
}

type ContainerCodexLayer struct {
	Name      string
	Overrides []string
	Warning   string
}

// WriteContainerCodexLayer resolves the selection against the container's
// own inventory and trusted project directories.
func WriteContainerCodexLayer(path, selection, system string, dirs []string, flags ...string) (ContainerCodexLayer, error) {
	var layer ContainerCodexLayer
	have, err := readCodexInventory(path)
	if err != nil {
		return layer, err
	}
	if err := have.resolveBase(system); err != nil {
		return layer, err
	}
	o := SpawnOptions{Profile: ProfileFull, codexBase: have, Flags: flags}
	if selection != "" {
		var want Profile
		if err := json.Unmarshal([]byte(selection), &want); err != nil {
			return layer, fmt.Errorf("decode Codex worker selection: %w", err)
		}
		selected, err := codexSelection(have, want, false)
		if err != nil {
			return layer, err
		}
		o.Profile, o.Plugins, o.MCP = DefaultProfile, selected.Plugins, selected.MCP
		layer.Name = selectionName(selectionJSON(o.Plugins, o.MCP))
		if err := writeCodexLayer(layer.Name, have, selected); err != nil {
			return layer, err
		}
	}
	layer.Warning, err = o.applyProjectDirs(dirs)
	layer.Overrides = o.codexOverrides
	return layer, err
}

func writeCodexLayer(name string, have codexInventory, selected Profile) error {
	layer, err := toml.Marshal(map[string]map[string]codexToggle{
		"plugins":     codexToggles(have.Plugins, selected.Plugins),
		"mcp_servers": codexToggles(have.MCP, selected.MCP),
	})
	if err != nil {
		return fmt.Errorf("%w: cannot encode Codex worker profile", ErrBadSetup)
	}
	if err := filelock.WriteFileAtomic(filepath.Join(filepath.Dir(have.path), name+".config.toml"), layer, 0600); err != nil {
		return fmt.Errorf("write Codex worker profile: %w", err)
	}
	return nil
}

// Overlay only explicit toggles. A higher layer can add transport settings
// without replacing the enabled value from a lower one.
func (have *codexInventory) overlay(next codexInventory) {
	features := make(map[string]any)
	maps.Copy(features, have.Features)
	maps.Copy(features, next.Features)
	have.Features = features
	have.Plugins = overlayToggles(have.Plugins, next.Plugins)
	have.MCP = overlayToggles(have.MCP, next.MCP)
}

func overlayToggles(base, next map[string]codexToggle) map[string]codexToggle {
	if base == nil {
		return next
	}
	for name, toggle := range next {
		if _, ok := base[name]; !ok || toggle.Enabled != nil {
			base[name] = toggle
		}
	}
	return base
}

func (have *codexInventory) resolveBase(path string) error {
	if path == "" {
		return nil
	}
	system, err := readCodexInventory(path)
	if err != nil {
		return err
	}
	system.overlay(*have)
	have.Features, have.Plugins, have.MCP = system.Features, system.Plugins, system.MCP
	return nil
}

package main

import (
	"os"
	"path/filepath"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
)

// codexSandboxChoice is what the user already decided about the Codex sandbox
// for this launch. The launcher reads it only to stay out of the way: a set
// choice is never replaced (bug-fc843d71).
type codexSandboxChoice struct {
	WorkspaceWrite bool   // the choice explicitly selects a writable workspace
	Set            bool   // a flag, an override, a profile, a config layer or a trust entry decides
	ReadOnly       bool   // the decision is a read-only sandbox
	Source         string // where the decision came from, for the note
	Trust          bool   // only the project's trust entry decides, so the user named no sandbox
	Untrusted      bool   // that trust entry marks the project untrusted
}

// codexSandboxLayer is the part of one Codex config file that selects the
// sandbox or the approval mode. Pointers tell an absent key from an empty one.
type codexSandboxLayer struct {
	RootMarkers        []any
	SandboxMode        *string
	DefaultPermissions *string
	ApprovalSet        bool // approval_policy or approvals_reviewer is present, in any form
	Profile            string
	Profiles           map[string]codexSandboxLayer
	Trust              map[string]string // project path to trust_level
	WritableRoots      []string          // the workspace-write folders; nil when the key is absent
	Unreadable         bool              // the file exists and is not valid TOML
}

// readCodexSandboxLayer reads one config file. It decodes into a plain map:
// a typed struct stops at the first key of another type, such as the table
// form of approval_policy, and loses every key after it (feat-c1c93fd2 review).
func readCodexSandboxLayer(path string) codexSandboxLayer {
	if path == "" {
		return codexSandboxLayer{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return codexSandboxLayer{}
	}
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return codexSandboxLayer{Unreadable: true}
	}
	return codexSandboxLayerFrom(raw, filepath.Dir(path))
}

// codexSandboxLayerFrom reads one decoded config file from the folder dir.
func codexSandboxLayerFrom(raw map[string]any, dir string) codexSandboxLayer {
	l := codexSandboxLayer{
		SandboxMode:        codexConfigWord(raw, "sandbox_mode"),
		DefaultPermissions: codexConfigWord(raw, "default_permissions"),
		WritableRoots:      codexLayerRoots(raw, dir),
	}
	l.RootMarkers, _ = raw["project_root_markers"].([]any)
	_, policy := raw["approval_policy"]
	_, reviewer := raw["approvals_reviewer"]
	l.ApprovalSet = policy || reviewer
	l.Profile, _ = raw["profile"].(string)
	if profiles, ok := raw["profiles"].(map[string]any); ok {
		l.Profiles = map[string]codexSandboxLayer{}
		for name, v := range profiles {
			if table, ok := v.(map[string]any); ok {
				l.Profiles[name] = codexSandboxLayerFrom(table, dir)
			}
		}
	}
	if projects, ok := raw["projects"].(map[string]any); ok {
		l.Trust = map[string]string{}
		for path, v := range projects {
			if table, ok := v.(map[string]any); ok {
				l.Trust[path], _ = table["trust_level"].(string)
			}
		}
	}
	return l
}

// codexConfigWord returns the string at key, or nil when the key is absent.
// A value of another type counts as present and empty.
func codexConfigWord(raw map[string]any, key string) *string {
	v, ok := raw[key]
	if !ok {
		return nil
	}
	s, _ := v.(string)
	return &s
}

// codexOverride returns the -c override that sets one of names, at the top
// level or inside a profile table (profiles.<profile>.<name>).
func codexOverride(overrides map[string]string, names ...string) (key, value string, ok bool) {
	for _, name := range names {
		if v, found := overrides[name]; found {
			return name, v, true
		}
	}
	for _, name := range names {
		for k, v := range overrides {
			if strings.HasPrefix(k, "profiles.") && strings.HasSuffix(k, "."+name) {
				return k, v, true
			}
		}
	}
	return "", "", false
}

func sandboxSetting(value, source string, mode bool) codexSandboxChoice {
	return codexSandboxChoice{
		Set: true, Source: source,
		WorkspaceWrite: mode && value == codexWorkspaceWrite,
		ReadOnly:       strings.Contains(value, "read-only"),
	}
}

// choice is the sandbox this layer selects, if it selects one.
func (l codexSandboxLayer) choice(source string) (codexSandboxChoice, bool) {
	for _, v := range []*string{l.SandboxMode, l.DefaultPermissions} {
		if v != nil {
			return sandboxSetting(*v, source, v == l.SandboxMode), true
		}
	}
	return codexSandboxChoice{}, false
}

// readCodexSandboxChoice finds the user's sandbox decision, highest precedence
// first: launch flags, -c overrides, the active profile, the project config,
// the user config, the system config, then the project's trust entry.
//
// It reads the project layer although Codex may ignore it for an untrusted
// project. The error then is only that wipnote adds no sandbox, which is the
// behaviour before this code existed.
func readCodexSandboxChoice(opts codexLaunchOpts) codexSandboxChoice {
	args := opts.ExtraArgs
	if v := codexRequestedSandbox(args); v != "" {
		return codexSandboxChoice{Set: true, WorkspaceWrite: v == codexWorkspaceWrite, ReadOnly: v == "read-only", Source: "--sandbox " + v}
	}
	if flag := codexPresetFlag(args); flag != "" {
		return codexSandboxChoice{Set: true, WorkspaceWrite: true, Source: flag}
	}
	overrides := codexConfigOverrides(args)
	if key, v, ok := codexOverride(overrides, "sandbox_mode", "default_permissions"); ok {
		return sandboxSetting(v, "-c "+key, key == "sandbox_mode")
	}
	layers, user, launchDir := codexConfigLayers(opts, overrides)
	for _, l := range layers {
		if c, ok := l.layer.choice(l.source); ok {
			// Even an ignored project setting suppresses our defaults.
			c.WorkspaceWrite = c.WorkspaceWrite && l.canGrantRoots(user)
			return c
		}
	}
	// A config file wipnote cannot read may hold a choice. Count it as one, so
	// wipnote adds no sandbox and no approval preset over it.
	for _, l := range layers {
		if l.layer.Unreadable {
			return codexSandboxChoice{Set: true, Source: l.source + ", which wipnote could not read"}
		}
	}
	return codexTrustChoice(user, launchDir)
}

// codexSourcedLayer is one Codex config layer and the words that name it in a
// note.
type codexSourcedLayer struct {
	layer      codexSandboxLayer
	source     string
	projectDir string // the folder that holds a project's .codex, or ""
}

func (l codexSourcedLayer) canGrantRoots(user codexSandboxLayer) bool {
	return l.projectDir == "" || codexProjectTrusted(user, l.projectDir)
}

// codexConfigLayers returns the config layers that apply to this launch,
// highest precedence first: the active profile, the project config, the user
// config and the system config. It also returns the user layer, which holds
// the trust entries, and the folder Codex starts in.
func codexConfigLayers(opts codexLaunchOpts, overrides map[string]string) (layers []codexSourcedLayer, user codexSandboxLayer, launchDir string) {
	home := codexHomeDir()
	user = readCodexSandboxLayer(codexHomeConfigPath())
	system := readCodexSandboxLayer(codexSystemConfigPath)
	user.inheritMarkers(system)
	launchDir = codexLaunchDir(opts)
	add := func(l codexSandboxLayer, source string) {
		layers = append(layers, codexSourcedLayer{layer: l, source: source})
	}
	if profile := firstNonEmpty(codexProfileFromArgs(opts.ExtraArgs), overrides["profile"], user.Profile, system.Profile); profile != "" {
		add(readCodexSandboxLayer(filepath.Join(home, profile+".config.toml")), "profile "+profile)
		add(user.Profiles[profile], "profile "+profile)
	}
	for _, dir := range user.projectDirs(launchDir) {
		add(readCodexSandboxLayer(filepath.Join(dir, ".codex", "config.toml")), "the project's .codex/config.toml")
		layers[len(layers)-1].projectDir = dir
	}
	add(user, "your Codex config")
	add(system, codexSystemConfigPath)
	return layers, user, launchDir
}

// codexApprovalChosen reports whether the user already decided how Codex asks
// for approval: -a, an approval_policy or approvals_reviewer override, or
// either key in a config layer.
func codexApprovalChosen(opts codexLaunchOpts) bool {
	for _, a := range opts.ExtraArgs {
		if a == "--" {
			break
		}
		if a == "-a" || a == "--ask-for-approval" || strings.HasPrefix(a, "--ask-for-approval=") || (strings.HasPrefix(a, "-a") && !strings.HasPrefix(a, "--")) {
			return true
		}
	}
	overrides := codexConfigOverrides(opts.ExtraArgs)
	if _, _, ok := codexOverride(overrides, "approval_policy", "approvals_reviewer"); ok {
		return true
	}
	layers, _, _ := codexConfigLayers(opts, overrides)
	for _, l := range layers {
		if l.layer.ApprovalSet || l.layer.Unreadable {
			return true
		}
	}
	return false
}

// codexTrustChoice turns the project's trust entry into a sandbox decision.
// With an entry, trusted or untrusted, Codex 0.172.0 accepts --add-dir with no
// sandbox flag (probed with an isolated CODEX_HOME). Only a project with no
// entry gets the read-only default that refuses it, so an entry settles the
// question and its absence leaves it open.
//
// Entries nest. Codex 0.178.0 reads the launch folder's entry, then the one of
// the project root, then the main repo's (decision_for_dir in
// codex-rs/config/src/loader/mod.rs), so this does too. An entry on any other
// parent counts last, nearest first.
func codexTrustChoice(user codexSandboxLayer, launchDir string) codexSandboxChoice {
	order := append(user.trustDirs(launchDir), withParents(resolvedPath(launchDir))...)
	if level := codexTrustLevel(user, order); level != "" {
		return codexSandboxChoice{Set: true, Trust: true, Untrusted: level != "trusted", Source: "project marked " + level}
	}
	return codexSandboxChoice{}
}

// codexTrustLevel is the level of the first of dirs that has a trust entry.
func codexTrustLevel(user codexSandboxLayer, dirs []string) string {
	levels := map[string]string{}
	for path, level := range user.Trust {
		// One folder under two names: the untrusted entry wins.
		if p := resolvedPath(path); level != "" && (levels[p] == "" || levels[p] == "trusted") {
			levels[p] = level
		}
	}
	for _, dir := range dirs {
		if levels[dir] != "" {
			return levels[dir]
		}
	}
	return ""
}

// trustDirs lists the folders whose entry Codex reads for dir: dir, its
// project root and the main repo.
func (user codexSandboxLayer) trustDirs(dir string) []string {
	dirs := user.projectDirs(dir)
	root := dirs[len(dirs)-1]
	order := []string{dirs[0], root}
	if common, err := gitCommonDir(root); err == nil && filepath.Base(common) == ".git" {
		order = append(order, filepath.Dir(common))
	}
	return order
}

func (user *codexSandboxLayer) inheritMarkers(system codexSandboxLayer) {
	if user.RootMarkers == nil {
		user.RootMarkers = system.RootMarkers
	}
}

// projectDirs returns the launch folder through the nearest marker, nearest first.
// An explicit empty list limits lookup to the launch folder.
func (user codexSandboxLayer) projectDirs(launchDir string) []string {
	dirs := withParents(resolvedPath(launchDir))
	for i, dir := range dirs {
		if user.RootMarkers != nil {
			for _, value := range user.RootMarkers {
				if marker, ok := value.(string); ok && marker != "" {
					if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
						return dirs[:i+1]
					}
				}
			}
			continue
		}
		dotGit := filepath.Join(dir, ".git")
		info, err := os.Stat(dotGit)
		if err == nil && info.IsDir() {
			_, err = os.Stat(filepath.Join(dotGit, "HEAD"))
		}
		if err == nil {
			return dirs[:i+1]
		}
	}
	return dirs[:1]
}

// withParents is dir and every folder above it, nearest first.
func withParents(dir string) []string {
	out := []string{dir}
	for filepath.Dir(dir) != dir {
		dir = filepath.Dir(dir)
		out = append(out, dir)
	}
	return out
}

// codexLaunchDir is the folder Codex works in: the -C folder when the launch
// names one, because Codex reads that folder's config and trust entry.
func codexLaunchDir(opts codexLaunchOpts) string {
	dir := firstNonEmpty(opts.WorktreeRoot, opts.ProjectRoot)
	if dir == "" {
		dir, _ = os.Getwd()
	}
	cd := codexCdFromArgs(opts.ExtraArgs)
	if cd == "" || filepath.IsAbs(cd) {
		return firstNonEmpty(cd, dir)
	}
	return filepath.Join(dir, cd)
}

// codexCdFromArgs returns the -C or --cd folder in args, or "".
func codexCdFromArgs(args []string) string {
	for i, a := range args {
		switch {
		case a == "--":
			return ""
		case (a == "-C" || a == "--cd") && i+1 < len(args):
			return args[i+1]
		case strings.HasPrefix(a, "--cd="):
			return strings.TrimPrefix(a, "--cd=")
		case strings.HasPrefix(a, "-C") && len(a) > 2:
			return strings.TrimPrefix(strings.TrimPrefix(a, "-C"), "=")
		}
	}
	return ""
}

func resolvedPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}

// codexPresetFlag returns the flag in args that selects a writable sandbox as
// part of a preset, or "".
func codexPresetFlag(args []string) string {
	for _, a := range args {
		switch a {
		case "--":
			return ""
		case "--approve-for-me", "--not-so-yolo", "--full-auto":
			return a
		}
	}
	return ""
}

// codexConfigOverrides collects the key=value overrides in args, in each
// spelling Codex accepts: -c K=V, -cK=V, -c=K=V, --config K=V and
// --config=K=V, with optional spaces round "=" and quotes round V. A later override replaces an
// earlier one, as it does in Codex.
func codexConfigOverrides(args []string) map[string]string {
	out := map[string]string{}
	for i := 0; i < len(args); i++ {
		var kv string
		switch a := args[i]; {
		case a == "--":
			return out
		case a == "-c" || a == "--config":
			if i+1 < len(args) {
				i++
				kv = args[i]
			}
		case strings.HasPrefix(a, "--config="):
			kv = strings.TrimPrefix(a, "--config=")
		case strings.HasPrefix(a, "-c") && !strings.HasPrefix(a, "--"):
			kv = strings.TrimPrefix(strings.TrimPrefix(a, "-c"), "=")
		}
		if k, v, ok := strings.Cut(kv, "="); ok {
			out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return out
}

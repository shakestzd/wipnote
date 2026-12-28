package main

import (
	"path/filepath"
	"slices"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
)

const codexWritableRootsKey = "sandbox_workspace_write.writable_roots"

// codexResumes reports whether the launch resumes a session, through wipnote's
// own flags or Codex's resume subcommand.
func codexResumes(opts codexLaunchOpts) bool {
	if opts.ResumeID != "" || opts.ResumeLast {
		return true
	}
	words := passthroughLaunchers[harnessCodex].positionals(opts.ExtraArgs)
	return len(words) > 0 && words[0] == "resume"
}

// codexResumeArgs is the caller's args for a resume, with every extra writable
// folder in one writable_roots override. Codex 0.178.0 exits when a resume has
// --add-dir beside any permission override (codex-rs/tui/src/app/startup.rs),
// and --approve-for-me is one, so the store could never be passed that way.
//
// The list replaces the user's own, so it starts with that one. It goes last,
// because Codex keeps the last override of a key.
func codexResumeArgs(opts codexLaunchOpts) []string {
	flags, prompt := opts.ExtraArgs, []string(nil)
	if at := slices.Index(flags, "--"); at >= 0 {
		flags, prompt = flags[:at], flags[at:]
	}
	flags, added := cutCodexAddDirs(flags)
	for i, dir := range added {
		added[i] = codexConfigPathFrom(codexLaunchDir(opts), dir)
	}
	added = slices.DeleteFunc(slices.Concat(opts.WritableRoots, added), func(dir string) bool { return dir == "" })
	if len(added) == 0 {
		return opts.ExtraArgs
	}
	var roots []string
	for _, dir := range append(codexConfiguredRoots(opts), added...) {
		if quoted := tomlBasicString(dir); !slices.Contains(roots, quoted) {
			roots = append(roots, quoted)
		}
	}
	return slices.Concat(flags, []string{"-c", codexWritableRootsKey + "=[" + strings.Join(roots, ", ") + "]"}, prompt)
}

// cutCodexAddDirs takes each --add-dir out of flags and returns its folders.
func cutCodexAddDirs(flags []string) (rest, dirs []string) {
	for i := 0; i < len(flags); i++ {
		if dir, ok := strings.CutPrefix(flags[i], "--add-dir="); ok {
			dirs = append(dirs, dir)
		} else if flags[i] == "--add-dir" && i+1 < len(flags) {
			i++
			dirs = append(dirs, flags[i])
		} else {
			rest = append(rest, flags[i])
		}
	}
	return rest, dirs
}

// codexConfiguredRoots is the writable_roots list Codex would use without
// wipnote: the -c override, else the first config layer that sets the key.
// Codex reads a project's config before the profile's, and only in a trusted
// project. Without that check a repository could make folders writable here.
func codexConfiguredRoots(opts codexLaunchOpts) []string {
	overrides := codexConfigOverrides(opts.ExtraArgs)
	layers, user, launchDir := codexConfigLayers(opts, overrides)
	for _, text := range []string{
		codexWritableRootsKey + " = " + overrides[codexWritableRootsKey],
		"sandbox_workspace_write = " + overrides["sandbox_workspace_write"],
	} {
		var raw map[string]any
		if toml.Unmarshal([]byte(text), &raw) == nil {
			if roots := codexLayerRoots(raw, launchDir); roots != nil {
				return roots
			}
		}
	}
	for _, project := range []bool{true, false} {
		for _, l := range layers {
			if l.layer.WritableRoots == nil || (l.projectDir != "") != project {
				continue
			}
			if !project || codexTrustLevel(user, codexTrustDirs(l.projectDir)) == "trusted" {
				return l.layer.WritableRoots
			}
		}
	}
	return nil
}

// codexLayerRoots is the writable_roots list in raw config, or nil when the
// config does not set it. A relative path starts at base.
func codexLayerRoots(raw map[string]any, base string) []string {
	table, _ := raw["sandbox_workspace_write"].(map[string]any)
	list, ok := table["writable_roots"].([]any)
	if !ok {
		return nil
	}
	roots := []string{}
	for _, v := range list {
		if dir, ok := v.(string); ok {
			roots = append(roots, codexConfigPathFrom(base, dir))
		}
	}
	return roots
}

// codexConfigPathFrom resolves dir from base. Codex itself expands "~".
func codexConfigPathFrom(base, dir string) string {
	if dir == "" || dir == "~" || strings.HasPrefix(dir, "~/") || filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(base, dir)
}

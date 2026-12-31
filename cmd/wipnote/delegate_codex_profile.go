package main

import (
	"fmt"
	"path/filepath"
	"slices"
)

// Both host spawn and container startup check the installation they will use.
// Hook trust remains a Codex decision for the owner.
func checkWorkerPlugin(home string) error {
	expected, err := bundledWorkerHooks()
	if err != nil {
		return fmt.Errorf("read bundled Codex hooks: %w", err)
	}
	return checkCachedWorkerPlugin(home, expected)
}

func checkCachedWorkerPlugin(home string, expected *codexHooksFile) error {
	dir := codexInstalledPluginDirAt(codexPluginCachePathAt(home))
	if dir == "" {
		return fmt.Errorf("Codex needs the wipnote plugin. Run wipnote codex --init before starting a worker")
	}
	if _, err := readWorkerPlugin(dir, expected); err != nil {
		return fmt.Errorf("run wipnote codex --init to repair plugin: %w", err)
	}
	return nil
}

func readWorkerPlugin(dir string, expected *codexHooksFile) (*codexHooksFile, error) {
	if err := checkCodexManifest(dir); err != nil {
		return nil, fmt.Errorf("read plugin manifest: %w", err)
	}
	source, err := readPluginHooks(dir)
	if err != nil {
		return nil, err
	}
	// The bundle must supply a command for each event before it can serve as a reference.
	if expected == nil {
		expected = source
	}
	for _, event := range []string{"SessionStart", "Stop", "SessionEnd"} {
		if !hasWorkerHook(source.Hooks[event], expected.Hooks[event]) {
			return nil, fmt.Errorf("the wipnote plugin lacks a %s hook", event)
		}
	}
	return source, nil
}

func bundledWorkerHooks() (*codexHooksFile, error) {
	tree, err := resolveSharedTreePath("codex-marketplace")
	if err != nil {
		return nil, err
	}
	dir, err := codexPluginDirFromMarketplace(codexManifestPath(tree), tree)
	if err != nil {
		return nil, err
	}
	return readWorkerPlugin(dir, nil)
}

func hasWorkerHook(groups, expected []codexHookGroup) bool {
	for _, bundled := range expected {
		for _, group := range groups {
			if group.Matcher != "" && group.Matcher != bundled.Matcher {
				continue
			}
			for _, hook := range bundled.Hooks {
				if hook.Type == "command" && hook.Command != "" && slices.ContainsFunc(group.Hooks, func(actual codexHookEntry) bool {
					return actual.Type == "command" && actual.Command == hook.Command
				}) {
					return true
				}
			}
		}
	}
	return false
}

func workerProjectDirs(home, cwd string, flags []string) []string {
	user := readCodexSandboxLayer(filepath.Join(home, "config.toml"))
	user.inheritMarkers(readCodexSandboxLayer(codexSystemConfigPath))
	dirs := user.projectDirs(codexLaunchDir(codexLaunchOpts{ProjectRoot: cwd, ExtraArgs: flags}))
	return slices.DeleteFunc(dirs, func(dir string) bool { return !codexProjectTrusted(user, dir) })
}

func codexProjectTrusted(user codexSandboxLayer, dir string) bool {
	return codexTrustLevel(user, user.trustDirs(dir)) == "trusted"
}

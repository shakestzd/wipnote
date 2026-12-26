package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// marketplaceArtifactDirs returns all artifact directories that may be removed
// by removeMarketplaceWipnote (wipnote and legacy htmlgraph scopes).
func marketplaceArtifactDirs() []string {
	home, _ := os.UserHomeDir()
	return []string{
		filepath.Join(home, ".claude", "plugins", "marketplaces", "wipnote"),
		filepath.Join(home, ".claude", "plugins", "cache", "wipnote"),
		filepath.Join(home, ".claude", "plugins", "cache", "local-marketplace", "wipnote"),
		filepath.Join(home, ".claude", "plugins", "marketplaces", "htmlgraph"),
		filepath.Join(home, ".claude", "plugins", "cache", "htmlgraph"),
		filepath.Join(home, ".claude", "plugins", "cache", "local-marketplace", "htmlgraph"),
	}
}

// marketplaceWipnotePresent reports whether any marketplace wipnote artifact
// exists that would need removing before a dev-mode launch. It checks:
//   - isAnyMarketplacePluginInstalledAt() — all registry scopes that
//     removeMarketplaceWipnote handles (wipnote@wipnote, wipnote@local-marketplace,
//     htmlgraph@htmlgraph, htmlgraph@local-marketplace)
//   - all artifact directories that removeMarketplaceWipnote would remove
//
// When this returns false, removeMarketplaceWipnote can skip all subprocess
// calls immediately. Pure-ish (reads files + os.Stat) so it is unit-testable.
func marketplaceWipnotePresent() bool {
	if isAnyMarketplacePluginInstalledAt(installedPluginsJSONPath()) {
		return true
	}
	for _, dir := range marketplaceArtifactDirs() {
		if _, err := os.Stat(dir); err == nil {
			return true
		}
	}
	return false
}

// removeMarketplaceWipnote fully removes the wipnote marketplace plugin so it
// cannot shadow --plugin-dir agents/skills during dev mode. Belt-and-braces:
// uninstall removes the install record, disable flips the enabled flag, and
// RemoveAll wipes any cloned/cached files that linger even after uninstall.
//
// Fast-path: when marketplaceWipnotePresent() is false all subprocess calls
// are skipped entirely (~4s saved on every --dev launch when never installed).
func removeMarketplaceWipnote() {
	if !marketplaceWipnotePresent() {
		return
	}
	fmt.Println("Removing marketplace wipnote plugin for dev mode...")
	// Legacy htmlgraph scopes are still removed so old marketplace installs
	// cannot shadow local wipnote dev plugins.
	scopes := []string{"wipnote@wipnote", "wipnote@local-marketplace", "htmlgraph@htmlgraph", "htmlgraph@local-marketplace"}
	total := len(scopes) * 2 // uninstall + disable per scope
	step := 0
	for _, scope := range scopes {
		step++
		fmt.Fprintf(os.Stderr, "wipnote: cleaning legacy marketplace plugin (%d/%d)...\r", step, total)
		if out, err := exec.Command("claude", "plugin", "uninstall", scope).CombinedOutput(); err != nil {
			msg := strings.ToLower(strings.TrimSpace(string(out)))
			if !strings.Contains(msg, "not found") && !strings.Contains(msg, "not installed") && !strings.Contains(msg, "already uninstalled") {
				fmt.Fprintf(os.Stdout, "warning: plugin uninstall %s: %v (%s)\n", scope, err, strings.TrimSpace(string(out)))
			}
		}
		step++
		fmt.Fprintf(os.Stderr, "wipnote: cleaning legacy marketplace plugin (%d/%d)...\r", step, total)
		if out, err := exec.Command("claude", "plugin", "disable", scope).CombinedOutput(); err != nil {
			msg := strings.ToLower(strings.TrimSpace(string(out)))
			if !strings.Contains(msg, "not found") && !strings.Contains(msg, "not installed") && !strings.Contains(msg, "already disabled") {
				fmt.Fprintf(os.Stdout, "warning: plugin disable %s: %v (%s)\n", scope, err, strings.TrimSpace(string(out)))
			}
		}
	}
	fmt.Fprintln(os.Stderr) // terminate the \r line
	for _, dir := range marketplaceArtifactDirs() {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintf(os.Stdout, "warning: could not remove %s: %v\n", dir, err)
		}
	}
	fmt.Println("Marketplace wipnote removed (uninstalled, disabled, cache wiped).")
}

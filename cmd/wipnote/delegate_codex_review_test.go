package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReviewContainerRoot(t *testing.T) {
	root := delegateSessionProject(t)
	writeFiles(t, root, map[string]string{"sub/.codex/config.toml": "[features]\nhooks=false", "other/.codex/config.toml": "[mcp_servers.other]\ncommand='true'", ".codex/config.toml": "[mcp_servers.root]\ncommand='true'"})
	installedWorkerHome(t, "[projects.'"+root+"']\ntrust_level='trusted'\n[projects.'"+root+"/sub']\ntrust_level='trusted'\n[projects.'"+root+"/other']\ntrust_level='trusted'", workerHooks)
	t.Chdir(filepath.Join(root, "sub"))
	for _, name := range []string{"root", "other"} {
		args := []string{"--profile", "placeholder"}
		if name == "other" {
			args = append(args, "-C", "other")
		}
		if err := prepareContainerProfile(codexConfigPath(), root, "{}", &args); err != nil || !slices.Contains(args, "mcp_servers."+name+".enabled=false") {
			t.Errorf("%s: %v %v", name, args, err)
		}
	}
}

func TestReviewRepair(t *testing.T) {
	for _, mode := range []string{"init", "container"} {
		for _, damage := range []string{"missing", "broken", "old"} {
			t.Run(mode+"/"+damage, func(t *testing.T) {
				tree := filepath.Join(repoRootDir(t), "port/packages/codex-marketplace")
				cfg := "[marketplaces.wipnote]\nsource='" + tree + "'\n[plugins.'wipnote@wipnote']\nenabled=true\n[hooks.state]\nfixture='unchanged'\n"
				home := installedWorkerHome(t, cfg, strings.ReplaceAll(workerHooks, " --harness codex", ""))
				file := filepath.Join(home, "plugins/cache/wipnote/wipnote/1/hooks.json")
				if damage == "missing" {
					if err := os.Remove(file); err != nil {
						t.Fatal(err)
					}
				}
				if damage == "broken" {
					writeFiles(t, home, map[string]string{"plugins/cache/wipnote/wipnote/1/hooks.json": "{"})
				}
				if checkWorkerPlugin(home) == nil {
					t.Fatal("accepted damaged cache")
				}
				if mode == "init" {
					codexInitPluginCache(codexConfigPath(), false)
				} else if _, err := prepareCodexBundledMarketplace(codexConfigPath()); err != nil {
					t.Fatal(err)
				}
				if err := checkWorkerPlugin(home); err != nil {
					t.Error(err)
				}
				if b, err := os.ReadFile(codexConfigPath()); err != nil || string(b) != cfg {
					t.Error("changed trust settings")
				}
			})
		}
	}
}

func TestReviewMatchers(t *testing.T) {
	for _, event := range []string{"SessionStart", "Stop"} {
		key := "\"" + event + "\":[{"
		home := installedWorkerHome(t, "", strings.Replace(workerHooks, key, key+`"matcher":"resume",`, 1))
		if err := checkWorkerPlugin(home); err == nil || !strings.Contains(err.Error(), event) {
			t.Errorf("%s resume-only group: %v", event, err)
		}
	}
}

func TestReviewMarkers(t *testing.T) {
	root := resolvedPath(t.TempDir())
	dir := filepath.Join(root, "nested")
	writeFiles(t, root, map[string]string{"marker": "", "nested/file": ""})
	trust := "\n[projects.'" + root + "']\ntrust_level='trusted'\n"
	home := installedWorkerHome(t, "project_root_markers=['marker']"+trust, workerHooks)
	if got := workerProjectDirs(home, dir, nil); !slices.Equal(got, []string{dir, root}) {
		t.Errorf("custom markers: %v", got)
	}
	home = installedWorkerHome(t, trust, workerHooks)
	writeFiles(t, filepath.Dir(codexSystemConfigPath), map[string]string{"config.toml": "project_root_markers=['marker']"})
	if got := workerProjectDirs(home, dir, nil); !slices.Equal(got, []string{dir, root}) {
		t.Errorf("system markers: %v", got)
	}
	writeFiles(t, root, map[string]string{".git/HEAD": "ref: refs/heads/main"})
	home = installedWorkerHome(t, "project_root_markers=[]"+trust+"[projects.'"+dir+"']\ntrust_level='trusted'", workerHooks)
	if got := workerProjectDirs(home, dir, nil); !slices.Equal(got, []string{dir}) {
		t.Errorf("empty markers: %v", got)
	}
}

func TestReviewSystemPlugin(t *testing.T) {
	installedWorkerHome(t, "", workerHooks)
	writeFiles(t, filepath.Dir(codexSystemConfigPath), map[string]string{"config.toml": "[plugins.'wipnote@wipnote']\nenabled=true"})
	if err := prepareContainerProfile(codexConfigPath(), t.TempDir(), "", &[]string{}); err != nil {
		t.Fatal(err)
	}
}

func TestReviewMCPDocs(t *testing.T) {
	data, err := os.ReadFile("../../docs/design/delegate.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{delegateSpawnCmd().Long, delegateProfilesCmd().Long, string(data)} {
		if !strings.Contains(s, "/etc/codex/config.toml") {
			t.Error("missing system MCP path")
		}
	}
}

func TestReviewBundledMatcher(t *testing.T) {
	group := codexHookGroup{Matcher: "startup|resume", Hooks: []codexHookEntry{{Type: "command", Command: "wipnote hook session-start --harness codex"}}}
	expected := []codexHookGroup{group}
	if !hasWorkerHook([]codexHookGroup{group}, expected) {
		t.Error("refused bundled matcher")
	}
	group.Matcher = ""
	if !hasWorkerHook([]codexHookGroup{group}, expected) {
		t.Error("refused unrestricted group")
	}
}

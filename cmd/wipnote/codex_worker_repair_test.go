package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeRepairPlugin(t *testing.T, dir string) {
	t.Helper()
	writeFiles(t, dir, map[string]string{".codex-plugin/plugin.json": `{"name":"wipnote","hooks":"./hooks.json"}`, "hooks.json": workerHooks})
}

func repairSource(t *testing.T, marker string) string {
	t.Helper()
	dir := t.TempDir()
	writeRepairPlugin(t, dir)
	writeFiles(t, dir, map[string]string{marker: "complete"})
	return dir
}

func checkRepairCache(t *testing.T, cache string) string {
	t.Helper()
	dir := codexInstalledPluginDirAt(cache)
	if _, err := readWorkerPlugin(dir, nil); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Dir(cache))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != filepath.Base(cache) {
			t.Error("left staged directory", entry.Name())
		}
	}
	return dir
}

func repairReference(t *testing.T) *codexHooksFile {
	t.Helper()
	t.Setenv("WIPNOTE_CODEX_DIR", filepath.Join(repoRootDir(t), "port", "packages", "codex-marketplace"))
	expected, err := bundledWorkerHooks()
	if err != nil {
		t.Fatal(err)
	}
	return expected
}

func TestCodexRepairFailure(t *testing.T) {
	expected := repairReference(t)
	for _, failure := range []string{"copy", "hooks", "command"} {
		t.Run(failure, func(t *testing.T) {
			cache := filepath.Join(t.TempDir(), "cache")
			if err := installCodexPluginCache(repairSource(t, "old"), cache, expected); err != nil {
				t.Fatal(err)
			}
			src := repairSource(t, "new")
			if failure == "copy" {
				if err := os.Symlink("missing", filepath.Join(src, "zzz")); err != nil {
					t.Fatal(err)
				}
			} else if failure == "command" {
				writeFiles(t, src, map[string]string{"hooks.json": strings.Replace(workerHooks, "hook stop", "hook session-start", 1)})
			} else {
				writeFiles(t, src, map[string]string{"hooks.json": "{}"})
			}
			if err := installCodexPluginCache(src, cache, expected); err == nil {
				t.Error("accepted broken replacement")
			}
			dir := checkRepairCache(t, cache)
			if _, err := os.Stat(filepath.Join(dir, "old")); err != nil {
				t.Error("lost previous plugin")
			}
		})
	}
}

func TestCodexConcurrentRepairs(t *testing.T) {
	expected := repairReference(t)
	cache := filepath.Join(t.TempDir(), "cache")
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, marker := range []string{"first", "second"} {
		src := repairSource(t, marker)
		go func() { <-start; done <- installCodexPluginCache(src, cache, expected) }()
	}
	close(start)
	for range 2 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	dir := checkRepairCache(t, cache)
	_, a := os.Stat(filepath.Join(dir, "first"))
	_, b := os.Stat(filepath.Join(dir, "second"))
	if (a == nil) == (b == nil) {
		t.Error("expected one complete plugin")
	}
}
